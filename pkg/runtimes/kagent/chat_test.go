package kagent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

func newTestA2AClient(t *testing.T, serverURL string, token TokenSource) a2aClient {
	t.Helper()
	client, err := newRESTClient(runtimeConfig{URL: serverURL}, token)
	require.NoError(t, err)
	chatClient, ok := client.(a2aClient)
	require.True(t, ok, "restClient must implement a2aClient")
	return chatClient
}

func TestRESTClientSendA2AMessageRequestShape(t *testing.T) {
	var gotPath, gotUser, gotAuth, gotContentType string
	var gotBody a2aRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser = r.Header.Get("X-User-Id")
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		assert.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"x","result":{"kind":"message","contextId":"ctx-1","parts":[{"kind":"text","text":"hi"}]}}`))
	}))
	defer server.Close()

	reply, err := newTestA2AClient(t, server.URL, staticToken("tkn")).
		sendA2AMessage(context.Background(), "kagent", "helloagent", "hello there", "ctx-0")
	require.NoError(t, err)

	assert.Equal(t, "/api/a2a/kagent/helloagent/", gotPath)
	assert.Equal(t, defaultUserID, gotUser)
	assert.Equal(t, "Bearer tkn", gotAuth)
	assert.Equal(t, "application/json", gotContentType)
	assert.Equal(t, "2.0", gotBody.JSONRPC)
	assert.Equal(t, "message/send", gotBody.Method)
	assert.NotEmpty(t, gotBody.ID)
	assert.Equal(t, gotBody.ID, gotBody.Params.Message.MessageID)
	assert.Equal(t, "message", gotBody.Params.Message.Kind)
	assert.Equal(t, "user", gotBody.Params.Message.Role)
	assert.Equal(t, "ctx-0", gotBody.Params.Message.ContextID)
	assert.Equal(t, []a2aPart{{Kind: "text", Text: "hello there"}}, gotBody.Params.Message.Parts)
	assert.Equal(t, a2aReply{Text: "hi", ContextID: "ctx-1"}, reply)
}

func TestRESTClientSendA2AMessageOmitsEmptyContextAndAuth(t *testing.T) {
	var raw map[string]any
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&raw))
		_, _ = w.Write([]byte(`{"result":{"kind":"message","parts":[{"kind":"text","text":"ok"}]}}`))
	}))
	defer server.Close()

	reply, err := newTestA2AClient(t, server.URL, nil).
		sendA2AMessage(context.Background(), "kagent", "helloagent", "hello", "")
	require.NoError(t, err)

	assert.Empty(t, gotAuth)
	message := raw["params"].(map[string]any)["message"].(map[string]any)
	assert.NotContains(t, message, "contextId", "a new conversation must not send a contextId")
	assert.Empty(t, reply.ContextID, "no context supplied or returned")
}

func TestRESTClientSendA2AMessageReplies(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		body        string
		wantText    string
		wantContext string
		wantErr     string
		wantIs      error
	}{
		{
			name:        "task artifact",
			status:      http.StatusOK,
			body:        `{"result":{"kind":"task","contextId":"c1","status":{"state":"completed"},"artifacts":[{"parts":[{"kind":"text","text":"rolled a 2"}]}]}}`,
			wantText:    "rolled a 2",
			wantContext: "c1",
		},
		{
			name:     "multiple artifacts are joined",
			status:   http.StatusOK,
			body:     `{"result":{"kind":"task","status":{"state":"completed"},"artifacts":[{"parts":[{"kind":"text","text":"one"}]},{"parts":[{"kind":"text","text":"two"}]}]}}`,
			wantText: "one\n\ntwo",
		},
		{
			name:     "direct message",
			status:   http.StatusOK,
			body:     `{"result":{"kind":"message","contextId":"c2","parts":[{"kind":"text","text":"a"},{"kind":"text","text":"b"}]}}`,
			wantText: "a\nb", wantContext: "c2",
		},
		{
			name:     "non-text parts are ignored",
			status:   http.StatusOK,
			body:     `{"result":{"kind":"message","parts":[{"kind":"data"},{"kind":"text","text":"only text"}]}}`,
			wantText: "only text",
		},
		{
			name:     "input required falls back to status message",
			status:   http.StatusOK,
			body:     `{"result":{"kind":"task","status":{"state":"input-required","message":{"parts":[{"kind":"text","text":"which die?"}]}}}}`,
			wantText: "which die?",
		},
		{
			name:    "failed task surfaces status message",
			status:  http.StatusOK,
			body:    `{"result":{"kind":"task","status":{"state":"failed","message":{"parts":[{"kind":"text","text":"model unavailable"}]}}}}`,
			wantErr: "task failed: model unavailable",
		},
		{
			name:    "failed task without details",
			status:  http.StatusOK,
			body:    `{"result":{"kind":"task","status":{"state":"rejected"}}}`,
			wantErr: "task rejected: no details provided",
		},
		{
			name:    "json-rpc error",
			status:  http.StatusOK,
			body:    `{"error":{"code":-32603,"message":"internal"}}`,
			wantErr: "a2a error -32603: internal",
		},
		{
			name:    "missing result",
			status:  http.StatusOK,
			body:    `{}`,
			wantErr: "empty a2a result",
		},
		{
			name:    "task without any text",
			status:  http.StatusOK,
			body:    `{"result":{"kind":"task","status":{"state":"completed"}}}`,
			wantErr: "returned no text",
		},
		{
			name:    "invalid json",
			status:  http.StatusOK,
			body:    `not json`,
			wantErr: "decode a2a response",
		},
		{
			name:    "agent not found",
			status:  http.StatusNotFound,
			body:    `no such agent`,
			wantErr: "not registered with kagent",
			wantIs:  errNotFound,
		},
		{
			name:    "auth expired",
			status:  http.StatusUnauthorized,
			wantErr: "authentication expired",
			wantIs:  ErrAuthExpired,
		},
		{
			name:    "upstream failure",
			status:  http.StatusBadGateway,
			body:    `upstream agent unreachable`,
			wantErr: "returned 502: upstream agent unreachable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			reply, err := newTestA2AClient(t, server.URL, nil).
				sendA2AMessage(context.Background(), "kagent", "helloagent", "hello", "")
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				if tt.wantIs != nil {
					assert.ErrorIs(t, err, tt.wantIs)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantText, reply.Text)
			assert.Equal(t, tt.wantContext, reply.ContextID)
		})
	}
}

func TestRESTClientSendA2AMessageTruncatesUpstreamErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("x", 5000)))
	}))
	defer server.Close()

	_, err := newTestA2AClient(t, server.URL, nil).
		sendA2AMessage(context.Background(), "kagent", "helloagent", "hello", "")
	require.Error(t, err)
	assert.Less(t, len(err.Error()), 600, "error text must not echo an unbounded upstream body")
}

func TestRESTClientSendA2AMessageDoesNotLeakControllerAddress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	serverURL := server.URL
	hostPort := strings.TrimPrefix(serverURL, "http://")
	server.Close() // connection refused from here on

	_, err := newTestA2AClient(t, serverURL, nil).
		sendA2AMessage(context.Background(), "kagent", "helloagent", "hello", "")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), serverURL, "controller URL must not appear in errors returned to API callers")
	assert.NotContains(t, err.Error(), hostPort, "controller host:port must not appear in errors returned to API callers")
	assert.Contains(t, err.Error(), "kagent/helloagent")
	assert.Contains(t, err.Error(), "unreachable")
}

func TestRESTClientSendA2AMessageTimeout(t *testing.T) {
	old := a2aChatTimeout
	a2aChatTimeout = 50 * time.Millisecond
	t.Cleanup(func() { a2aChatTimeout = old })

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)

	_, err := newTestA2AClient(t, server.URL, nil).
		sendA2AMessage(context.Background(), "kagent", "helloagent", "hello", "")
	require.ErrorIs(t, err, context.DeadlineExceeded, "a slow agent must surface as a deadline error, not a generic failure")
}

func TestRESTClientSendA2AMessageCallerCancellation(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := newTestA2AClient(t, server.URL, nil).sendA2AMessage(ctx, "kagent", "helloagent", "hello", "")
	require.ErrorIs(t, err, context.Canceled)
}

func TestRESTClientSendA2AMessageRejectsEmptyToken(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()

	_, err := newTestA2AClient(t, server.URL, staticToken("")).
		sendA2AMessage(context.Background(), "kagent", "helloagent", "hello", "")
	require.ErrorContains(t, err, "empty token")
	assert.False(t, called, "no request may be sent without a usable token")
}

// fakeChatClient is a kagentClient that also speaks A2A.
type fakeChatClient struct {
	*fakeClient
	reply a2aReply
	err   error

	gotNamespace, gotName, gotMessage, gotContextID string
	calls                                           int
}

func (f *fakeChatClient) sendA2AMessage(_ context.Context, namespace, name, message, contextID string) (a2aReply, error) {
	f.calls++
	f.gotNamespace, f.gotName, f.gotMessage, f.gotContextID = namespace, name, message, contextID
	return f.reply, f.err
}

func testChatAdapter(client kagentClient) *adapter {
	return newAdapter(func(runtimeConfig) (kagentClient, error) { return client, nil })
}

func chatInput() types.ChatInput {
	return types.ChatInput{
		Deployment: &types.DeploymentRecord{Deployment: &v1alpha1.Deployment{
			Metadata: v1alpha1.ObjectMeta{Name: "my-deploy", Namespace: "default"},
			Spec: v1alpha1.DeploymentSpec{
				TargetRef: v1alpha1.ResourceRef{Kind: v1alpha1.KindAgent, Name: "my-agent"},
			},
		}},
		Runtime: &v1alpha1.Runtime{Spec: v1alpha1.RuntimeSpec{
			Type:   RuntimeType,
			Config: map[string]any{"kagentUrl": "http://kagent:8083", "namespace": "kagent"},
		}},
		Message: "hello",
	}
}

func TestChatUsesRecordedWorkloadIdentity(t *testing.T) {
	client := &fakeChatClient{fakeClient: newFakeClient(), reply: a2aReply{Text: "hi", ContextID: "ctx-9"}}
	in := chatInput()
	in.ContextID = "ctx-1"
	in.Deployment.InternalMeta = types.DeploymentInternalMeta{RuntimeID: "agent-rt", RuntimeNamespace: "agents"}

	result, err := testChatAdapter(client).Chat(context.Background(), in)
	require.NoError(t, err)

	assert.Equal(t, &types.ChatResult{Reply: "hi", ContextID: "ctx-9"}, result)
	assert.Equal(t, "agents", client.gotNamespace, "recorded runtime namespace wins")
	assert.Equal(t, "agent-rt", client.gotName, "recorded runtime id wins")
	assert.Equal(t, "hello", client.gotMessage)
	assert.Equal(t, "ctx-1", client.gotContextID)
}

func TestChatDerivesIdentityWhenNotMaterialized(t *testing.T) {
	client := &fakeChatClient{fakeClient: newFakeClient(), reply: a2aReply{Text: "hi"}}

	_, err := testChatAdapter(client).Chat(context.Background(), chatInput())
	require.NoError(t, err)

	// Same derivation Apply and Remove use when no runtime id was recorded.
	assert.Equal(t, "kagent", client.gotNamespace, "falls back to the Runtime's namespace")
	assert.Equal(t, "my-deploy-b1e349716edf", client.gotName)
}

func TestChatPropagatesClientError(t *testing.T) {
	boom := errors.New("agent down")
	client := &fakeChatClient{fakeClient: newFakeClient(), err: boom}

	_, err := testChatAdapter(client).Chat(context.Background(), chatInput())
	require.ErrorIs(t, err, boom)
}

func TestChatRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*types.ChatInput)
		wantErr string
	}{
		{"nil deployment", func(in *types.ChatInput) { in.Deployment = nil }, "deployment is required"},
		{"nil runtime", func(in *types.ChatInput) { in.Runtime = nil }, "runtime is required"},
		{"mcp server target", func(in *types.ChatInput) { in.Deployment.Spec.TargetRef.Kind = v1alpha1.KindMCPServer }, "unsupported target kind"},
		{"blank message", func(in *types.ChatInput) { in.Message = "  \n" }, "message is required"},
		{"missing kagent url", func(in *types.ChatInput) { in.Runtime.Spec.Config = map[string]any{} }, "kagentUrl is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeChatClient{fakeClient: newFakeClient(), reply: a2aReply{Text: "hi"}}
			in := chatInput()
			tt.mutate(&in)

			_, err := testChatAdapter(client).Chat(context.Background(), in)
			require.ErrorContains(t, err, tt.wantErr)
			assert.Zero(t, client.calls, "invalid input must not reach the agent")
		})
	}
}

func TestChatRequiresA2AClient(t *testing.T) {
	// fakeClient alone does not implement a2aClient.
	_, err := testChatAdapter(newFakeClient()).Chat(context.Background(), chatInput())
	require.ErrorContains(t, err, "does not support A2A")
}

func TestChatBuildsClientError(t *testing.T) {
	boom := errors.New("no credentials")
	a := newAdapter(func(runtimeConfig) (kagentClient, error) { return nil, boom })

	_, err := a.Chat(context.Background(), chatInput())
	require.ErrorIs(t, err, boom)
}
