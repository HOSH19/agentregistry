package deploymentchat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agentregistry-dev/agentregistry/internal/registry/api/handlers/v0/deploymentchat"
	deploymentsvc "github.com/agentregistry-dev/agentregistry/internal/registry/service/deployment"
	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/resource"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

type fakeReader struct {
	row *v1alpha1.RawObject
	err error

	calls          int
	gotNS, gotName string
}

// problemDetail decodes the "detail" of a problem+json response so assertions
// aren't thrown off by JSON string escaping (e.g. embedded quotes).
func problemDetail(t *testing.T, body string) string {
	t.Helper()
	var p struct {
		Detail string `json:"detail"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &p), body)
	return p.Detail
}

func (f *fakeReader) GetLatest(_ context.Context, namespace, name string) (*v1alpha1.RawObject, error) {
	f.calls++
	f.gotNS, f.gotName = namespace, name
	return f.row, f.err
}

type fakeResolver struct {
	result *types.ChatResult
	err    error

	calls     int
	gotRecord *types.DeploymentRecord
	gotInput  types.ChatInput
}

func (f *fakeResolver) Chat(_ context.Context, record *types.DeploymentRecord, in types.ChatInput) (*types.ChatResult, error) {
	f.calls++
	f.gotRecord, f.gotInput = record, in
	return f.result, f.err
}

// agentDeploymentRow is a stored, Ready Agent Deployment with recorded runtime
// identity.
func agentDeploymentRow(t *testing.T) *v1alpha1.RawObject {
	t.Helper()
	spec, err := json.Marshal(v1alpha1.DeploymentSpec{
		TargetRef:  v1alpha1.ResourceRef{Kind: v1alpha1.KindAgent, Name: "helloagent"},
		RuntimeRef: v1alpha1.ResourceRef{Kind: v1alpha1.KindRuntime, Name: "kagent-rt"},
	})
	require.NoError(t, err)
	status := v1alpha1.DeploymentStatus{}
	status.SetCondition(v1alpha1.Condition{Type: "Ready", Status: v1alpha1.ConditionTrue})
	statusJSON, err := json.Marshal(status)
	require.NoError(t, err)
	internal, err := json.Marshal(types.DeploymentInternalMeta{RuntimeID: "helloagent-rt", RuntimeNamespace: "agents"})
	require.NoError(t, err)
	return &v1alpha1.RawObject{
		Metadata:     v1alpha1.ObjectMeta{Namespace: "default", Name: "helloagent-dep"},
		Spec:         spec,
		Status:       statusJSON,
		InternalMeta: internal,
	}
}

func newAPI(t *testing.T, cfg deploymentchat.Config) humatest.TestAPI {
	t.Helper()
	cfg.BasePrefix = "/v0"
	_, api := humatest.New(t)
	deploymentchat.Register(api, cfg)
	return api
}

func TestChat_Success(t *testing.T) {
	reader := &fakeReader{row: agentDeploymentRow(t)}
	resolver := &fakeResolver{result: &types.ChatResult{Reply: "rolled a 4", ContextID: "ctx-2"}}
	api := newAPI(t, deploymentchat.Config{Store: reader, ChatResolver: resolver})

	resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{
		"message": "roll a die", "contextId": "ctx-1",
	})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	var body struct {
		Reply     string `json:"reply"`
		ContextID string `json:"contextId"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	assert.Equal(t, "rolled a 4", body.Reply)
	assert.Equal(t, "ctx-2", body.ContextID)

	assert.Equal(t, "default", reader.gotNS, "namespace defaults to 'default'")
	assert.Equal(t, "helloagent-dep", reader.gotName)
	assert.Equal(t, "roll a die", resolver.gotInput.Message)
	assert.Equal(t, "ctx-1", resolver.gotInput.ContextID)
	require.NotNil(t, resolver.gotRecord)
	assert.Equal(t, "helloagent-dep", resolver.gotRecord.Metadata.Name)
	assert.Equal(t, "helloagent-rt", resolver.gotRecord.InternalMeta.RuntimeID,
		"the resolver must receive the record with its internal metadata, not just the public envelope")
	assert.Equal(t, "agents", resolver.gotRecord.InternalMeta.RuntimeNamespace)
}

func TestChat_NamespaceQuery(t *testing.T) {
	reader := &fakeReader{row: agentDeploymentRow(t)}
	api := newAPI(t, deploymentchat.Config{Store: reader, ChatResolver: &fakeResolver{result: &types.ChatResult{Reply: "ok"}}})

	resp := api.Post("/v0/deployments/helloagent-dep/chat?namespace=team-a", map[string]any{"message": "hi"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Equal(t, "team-a", reader.gotNS)
}

func TestChat_OmitsEmptyContextID(t *testing.T) {
	api := newAPI(t, deploymentchat.Config{
		Store:        &fakeReader{row: agentDeploymentRow(t)},
		ChatResolver: &fakeResolver{result: &types.ChatResult{Reply: "ok"}},
	})

	resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": "hi"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.NotContains(t, resp.Body.String(), "contextId")
}

func TestChat_ErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantDetail string
	}{
		{
			name:       "not ready",
			err:        &deploymentsvc.DeploymentNotReadyError{Name: "helloagent-dep"},
			wantStatus: http.StatusConflict,
			wantDetail: `deployment "helloagent-dep" is not ready`,
		},
		{
			name:       "runtime cannot chat",
			err:        &deploymentsvc.UnsupportedDeploymentChatError{Type: "Mystery"},
			wantStatus: http.StatusNotImplemented,
			wantDetail: "chat is not supported by the Mystery runtime",
		},
		{
			// UnsupportedDeploymentRuntimeError unwraps to ErrInvalidInput; it must
			// still be a 501, not a 400.
			name:       "no adapter for runtime",
			err:        &deploymentsvc.UnsupportedDeploymentRuntimeError{Type: "Mystery"},
			wantStatus: http.StatusNotImplemented,
			wantDetail: "unsupported deployment runtime: Mystery",
		},
		{
			name:       "invalid input",
			err:        fmt.Errorf("%w: only Agent deployments can be chatted with", pkgdb.ErrInvalidInput),
			wantStatus: http.StatusBadRequest,
			wantDetail: "only Agent deployments",
		},
		{
			name:       "agent timed out",
			err:        fmt.Errorf("a2a request: %w", context.DeadlineExceeded),
			wantStatus: http.StatusGatewayTimeout,
			wantDetail: "did not reply in time",
		},
		{
			name:       "upstream failure",
			err:        errors.New("kagent controller unreachable"),
			wantStatus: http.StatusBadGateway,
			wantDetail: "agent chat failed: kagent controller unreachable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := newAPI(t, deploymentchat.Config{
				Store:        &fakeReader{row: agentDeploymentRow(t)},
				ChatResolver: &fakeResolver{err: tt.err},
			})

			resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": "hi"})
			require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
			assert.Contains(t, problemDetail(t, resp.Body.String()), tt.wantDetail)
		})
	}
}

func TestChat_DeploymentLookupErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		resolver := &fakeResolver{}
		api := newAPI(t, deploymentchat.Config{Store: &fakeReader{err: pkgdb.ErrNotFound}, ChatResolver: resolver})

		resp := api.Post("/v0/deployments/ghost/chat", map[string]any{"message": "hi"})
		require.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
		assert.Contains(t, problemDetail(t, resp.Body.String()), `Deployment "default"/"ghost" not found`)
		assert.Zero(t, resolver.calls)
	})
	t.Run("store failure", func(t *testing.T) {
		resolver := &fakeResolver{}
		api := newAPI(t, deploymentchat.Config{Store: &fakeReader{err: errors.New("db down")}, ChatResolver: resolver})

		resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": "hi"})
		require.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
		assert.Zero(t, resolver.calls)
	})
	t.Run("corrupt row", func(t *testing.T) {
		row := agentDeploymentRow(t)
		row.Spec = json.RawMessage(`{not json`)
		resolver := &fakeResolver{}
		api := newAPI(t, deploymentchat.Config{Store: &fakeReader{row: row}, ChatResolver: resolver})

		resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": "hi"})
		require.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
		assert.Zero(t, resolver.calls)
	})
}

func TestChat_RespectsAuthorize(t *testing.T) {
	var got []resource.AuthorizeInput
	authorize := func(_ context.Context, in resource.AuthorizeInput) error {
		got = append(got, in)
		if in.Name == "secret" {
			return huma.Error403Forbidden("denied")
		}
		return nil
	}
	reader := &fakeReader{row: agentDeploymentRow(t)}
	resolver := &fakeResolver{result: &types.ChatResult{Reply: "ok"}}
	api := newAPI(t, deploymentchat.Config{Store: reader, ChatResolver: resolver, Authorize: authorize})

	resp := api.Post("/v0/deployments/secret/chat", map[string]any{"message": "hi"})
	require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
	assert.Zero(t, reader.calls, "the gate must fire before the row is read, so 403 vs 404 leaks nothing")
	assert.Zero(t, resolver.calls)

	resp = api.Post("/v0/deployments/helloagent-dep/chat?namespace=team-a", map[string]any{"message": "hi"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	require.Len(t, got, 2)
	assert.Equal(t, resource.AuthorizeInput{
		Verb: "get", Kind: v1alpha1.KindDeployment, Namespace: "team-a", Name: "helloagent-dep",
	}, got[1])
}

func TestChat_NilAuthorizeAllowsThrough(t *testing.T) {
	api := newAPI(t, deploymentchat.Config{
		Store:        &fakeReader{row: agentDeploymentRow(t)},
		ChatResolver: &fakeResolver{result: &types.ChatResult{Reply: "ok"}},
		Authorize:    nil,
	})

	resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": "hi"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
}

func TestChat_UnconfiguredResolverIsNotImplemented(t *testing.T) {
	reader := &fakeReader{row: agentDeploymentRow(t)}
	api := newAPI(t, deploymentchat.Config{Store: reader})

	resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": "hi"})
	require.Equal(t, http.StatusNotImplemented, resp.Code, resp.Body.String())
	assert.Zero(t, reader.calls)
}

func TestChat_RequestValidation(t *testing.T) {
	tests := []struct {
		name       string
		body       map[string]any
		wantStatus int
	}{
		{"missing message", map[string]any{}, http.StatusUnprocessableEntity},
		{"empty message", map[string]any{"message": ""}, http.StatusUnprocessableEntity},
		{"blank message", map[string]any{"message": "   \n\t"}, http.StatusBadRequest},
		{"oversized message", map[string]any{"message": strings.Repeat("a", 16001)}, http.StatusUnprocessableEntity},
		{"oversized context id", map[string]any{"message": "hi", "contextId": strings.Repeat("c", 129)}, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &fakeReader{row: agentDeploymentRow(t)}
			resolver := &fakeResolver{result: &types.ChatResult{Reply: "ok"}}
			api := newAPI(t, deploymentchat.Config{Store: reader, ChatResolver: resolver})

			resp := api.Post("/v0/deployments/helloagent-dep/chat", tt.body)
			require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
			assert.Zero(t, resolver.calls, "an invalid request must never reach the agent")
		})
	}
}

func TestChat_MaxLengthMessageIsAccepted(t *testing.T) {
	resolver := &fakeResolver{result: &types.ChatResult{Reply: "ok"}}
	api := newAPI(t, deploymentchat.Config{Store: &fakeReader{row: agentDeploymentRow(t)}, ChatResolver: resolver})

	resp := api.Post("/v0/deployments/helloagent-dep/chat", map[string]any{"message": strings.Repeat("a", 16000)})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Len(t, resolver.gotInput.Message, 16000)
}
