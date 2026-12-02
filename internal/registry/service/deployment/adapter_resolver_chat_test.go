package deployment

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agentregistry-dev/agentregistry/internal/registry/runtimes/noop"
	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

// chatAdapter is a noop adapter that can also chat.
type chatAdapter struct {
	*noop.Adapter
	result *types.ChatResult
	err    error

	got   types.ChatInput
	calls int
}

func (a *chatAdapter) Chat(_ context.Context, in types.ChatInput) (*types.ChatResult, error) {
	a.calls++
	a.got = in
	return a.result, a.err
}

func readyAgentRecord() *types.DeploymentRecord {
	deployment := &v1alpha1.Deployment{
		Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "helloagent-dep"},
		Spec: v1alpha1.DeploymentSpec{
			TargetRef:  v1alpha1.ResourceRef{Kind: v1alpha1.KindAgent, Name: "helloagent"},
			RuntimeRef: v1alpha1.ResourceRef{Kind: v1alpha1.KindRuntime, Name: "kagent-rt"},
		},
	}
	deployment.Status.SetCondition(v1alpha1.Condition{Type: "Ready", Status: v1alpha1.ConditionTrue})
	return &types.DeploymentRecord{Deployment: deployment}
}

// runtimeGetter resolves every runtimeRef to a Runtime of the given type and
// counts lookups.
func runtimeGetter(runtimeType string, lookups *int) v1alpha1.GetterFunc {
	return func(_ context.Context, ref v1alpha1.ResourceRef) (v1alpha1.Object, error) {
		*lookups++
		return &v1alpha1.Runtime{
			Metadata: v1alpha1.ObjectMeta{Namespace: ref.Namespace, Name: ref.Name},
			Spec:     v1alpha1.RuntimeSpec{Type: runtimeType},
		}, nil
	}
}

func TestAdapterResolver_ChatDispatchesToAdapter(t *testing.T) {
	adapter := &chatAdapter{Adapter: noop.New(), result: &types.ChatResult{Reply: "hi", ContextID: "ctx"}}
	var lookups int
	resolver := NewAdapterResolver(ResolverDependencies{
		Adapters: map[string]types.DeploymentAdapter{noop.RuntimeType: adapter},
		Getter:   runtimeGetter(noop.RuntimeType, &lookups),
	})
	record := readyAgentRecord()

	result, err := resolver.Chat(context.Background(), record, types.ChatInput{Message: "hello", ContextID: "ctx-0"})
	require.NoError(t, err)

	assert.Equal(t, &types.ChatResult{Reply: "hi", ContextID: "ctx"}, result)
	assert.Same(t, record, adapter.got.Deployment, "the full record, including internal metadata, reaches the adapter")
	require.NotNil(t, adapter.got.Runtime)
	assert.Equal(t, "kagent-rt", adapter.got.Runtime.Metadata.Name)
	assert.Equal(t, "default", adapter.got.Runtime.Metadata.Namespace, "blank runtimeRef namespace inherits the deployment's")
	assert.Equal(t, "hello", adapter.got.Message)
	assert.Equal(t, "ctx-0", adapter.got.ContextID)
}

func TestAdapterResolver_ChatRejectsBeforeReachingRuntime(t *testing.T) {
	tests := []struct {
		name    string
		record  func() *types.DeploymentRecord
		wantErr func(t *testing.T, err error)
	}{
		{
			name:   "nil record",
			record: func() *types.DeploymentRecord { return nil },
			wantErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, pkgdb.ErrInvalidInput)
			},
		},
		{
			name:   "record without deployment",
			record: func() *types.DeploymentRecord { return &types.DeploymentRecord{} },
			wantErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, pkgdb.ErrInvalidInput)
			},
		},
		{
			name: "mcp server target",
			record: func() *types.DeploymentRecord {
				r := readyAgentRecord()
				r.Spec.TargetRef.Kind = v1alpha1.KindMCPServer
				return r
			},
			wantErr: func(t *testing.T, err error) {
				require.ErrorIs(t, err, pkgdb.ErrInvalidInput)
				assert.ErrorContains(t, err, "only Agent deployments")
			},
		},
		{
			name: "no ready condition",
			record: func() *types.DeploymentRecord {
				r := readyAgentRecord()
				r.Status = v1alpha1.DeploymentStatus{}
				return r
			},
			wantErr: func(t *testing.T, err error) {
				var notReady *DeploymentNotReadyError
				require.ErrorAs(t, err, &notReady)
				assert.Equal(t, "helloagent-dep", notReady.Name)
			},
		},
		{
			name: "ready condition false",
			record: func() *types.DeploymentRecord {
				r := readyAgentRecord()
				r.Status.SetCondition(v1alpha1.Condition{Type: "Ready", Status: v1alpha1.ConditionFalse, Reason: "Failed"})
				return r
			},
			wantErr: func(t *testing.T, err error) {
				var notReady *DeploymentNotReadyError
				assert.ErrorAs(t, err, &notReady)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := &chatAdapter{Adapter: noop.New(), result: &types.ChatResult{Reply: "hi"}}
			var lookups int
			resolver := NewAdapterResolver(ResolverDependencies{
				Adapters: map[string]types.DeploymentAdapter{noop.RuntimeType: adapter},
				Getter:   runtimeGetter(noop.RuntimeType, &lookups),
			})

			_, err := resolver.Chat(context.Background(), tt.record(), types.ChatInput{Message: "hello"})
			require.Error(t, err)
			tt.wantErr(t, err)
			assert.Zero(t, adapter.calls, "adapter must not be called")
			assert.Zero(t, lookups, "runtime must not even be resolved")
		})
	}
}

func TestAdapterResolver_ChatUnsupportedRuntime(t *testing.T) {
	var lookups int
	resolver := NewAdapterResolver(ResolverDependencies{
		Adapters: map[string]types.DeploymentAdapter{},
		Getter:   runtimeGetter("Mystery", &lookups),
	})

	_, err := resolver.Chat(context.Background(), readyAgentRecord(), types.ChatInput{Message: "hello"})
	require.Error(t, err)
	var unsupported *UnsupportedDeploymentRuntimeError
	require.ErrorAs(t, err, &unsupported)
	assert.Equal(t, "Mystery", unsupported.Type)
}

func TestAdapterResolver_ChatAdapterWithoutChatCapability(t *testing.T) {
	var lookups int
	resolver := NewAdapterResolver(ResolverDependencies{
		// The bare noop adapter does not implement types.DeploymentChatter.
		Adapters: map[string]types.DeploymentAdapter{noop.RuntimeType: noop.New()},
		Getter:   runtimeGetter(noop.RuntimeType, &lookups),
	})

	_, err := resolver.Chat(context.Background(), readyAgentRecord(), types.ChatInput{Message: "hello"})
	require.Error(t, err)
	var unsupported *UnsupportedDeploymentChatError
	require.ErrorAs(t, err, &unsupported)
	assert.Equal(t, noop.RuntimeType, unsupported.Type)
	assert.NotErrorIs(t, err, pkgdb.ErrInvalidInput, "an unsupported capability is not a bad request")
}

func TestAdapterResolver_ChatPropagatesAdapterError(t *testing.T) {
	boom := errors.New("agent exploded")
	adapter := &chatAdapter{Adapter: noop.New(), err: boom}
	var lookups int
	resolver := NewAdapterResolver(ResolverDependencies{
		Adapters: map[string]types.DeploymentAdapter{noop.RuntimeType: adapter},
		Getter:   runtimeGetter(noop.RuntimeType, &lookups),
	})

	_, err := resolver.Chat(context.Background(), readyAgentRecord(), types.ChatInput{Message: "hello"})
	require.ErrorIs(t, err, boom)
}

func TestAdapterResolver_ChatRuntimeLookupFailure(t *testing.T) {
	boom := errors.New("runtime store down")
	resolver := NewAdapterResolver(ResolverDependencies{
		Adapters: map[string]types.DeploymentAdapter{noop.RuntimeType: &chatAdapter{Adapter: noop.New()}},
		Getter: func(context.Context, v1alpha1.ResourceRef) (v1alpha1.Object, error) {
			return nil, boom
		},
	})

	_, err := resolver.Chat(context.Background(), readyAgentRecord(), types.ChatInput{Message: "hello"})
	require.ErrorIs(t, err, boom)
}
