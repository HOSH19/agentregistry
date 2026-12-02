// Package deploymentchat owns the Deployment chat subresource:
// `POST /v0/deployments/{name}/chat`. It relays one user message to a deployed
// Agent through a narrow resolver and returns the agent's reply as JSON. Like
// deploymentlogs, it is bound to one kind (Deployment) and is transport only;
// runtime behavior lives behind the resolver.
package deploymentchat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	deploymentsvc "github.com/agentregistry-dev/agentregistry/internal/registry/service/deployment"
	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/logging"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/resource"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

var logger = logging.New("deployment-chat")

// maxMessageLength caps one user message so a single request cannot push an
// unbounded prompt through to the agent's model.
const maxMessageLength = 16000

// ChatResolver is the only Deployment runtime capability this handler needs.
type ChatResolver interface {
	Chat(ctx context.Context, record *types.DeploymentRecord, in types.ChatInput) (*types.ChatResult, error)
}

// DeploymentReader loads the stored Deployment row. *v1alpha1store.Store
// satisfies it.
type DeploymentReader interface {
	GetLatest(ctx context.Context, namespace, name string) (*v1alpha1.RawObject, error)
}

// Config bundles the inputs for Register.
type Config struct {
	BasePrefix string
	Store      DeploymentReader
	// ChatResolver relays messages to the deployed agent. nil keeps the route
	// documented in the OpenAPI spec but answers 501, so a server wired without
	// adapters fails clearly instead of 404ing.
	ChatResolver ChatResolver
	// Authorize gates the request the same way the regular Deployment GET
	// handler does. nil means no gate. Wire from
	// PerKindHooks.Authorizers[KindDeployment] at router boot.
	//
	// Chat uses verb "get", matching the logs subresource: the AuthzProvider
	// vocabulary has no "invoke" verb, so anyone allowed to read a Deployment
	// can talk to its agent. Deployments that need a tighter gate must enforce
	// it in their Authorize hook.
	Authorize func(ctx context.Context, in resource.AuthorizeInput) error
}

type chatInput struct {
	Namespace string `query:"namespace" doc:"Namespace (internal; defaults to 'default')."`
	Name      string `path:"name"`
	Body      struct {
		Message   string `json:"message" minLength:"1" maxLength:"16000" doc:"The user's message to the agent."`
		ContextID string `json:"contextId,omitempty" maxLength:"128" doc:"Conversation id returned by a previous reply; omit to start a new conversation."`
	}
}

type chatOutput struct {
	Body struct {
		Reply     string `json:"reply" doc:"The agent's text reply."`
		ContextID string `json:"contextId,omitempty" doc:"Conversation id; send it back to continue the conversation."`
	}
}

// Register wires POST {basePrefix}/deployments/{name}/chat?namespace=default.
func Register(api huma.API, cfg Config) {
	path := cfg.BasePrefix + "/deployments/{name}/chat"

	huma.Register(api, huma.Operation{
		OperationID: "chat-with-deployment",
		Method:      http.MethodPost,
		Path:        path,
		Summary:     "Send a message to the agent behind a deployment",
		Description: "Relays one user message to the Agent a Deployment is running and returns its reply. " +
			"Only Ready Agent deployments on runtimes that support chat can be messaged.",
	}, func(ctx context.Context, in *chatInput) (*chatOutput, error) {
		ns := in.Namespace
		if ns == "" {
			ns = v1alpha1.DefaultNamespace
		}
		// Names allow `/` so callers must `%2F`-escape them on the wire;
		// Huma keeps the captures raw, so unescape before consulting the Store.
		name, err := url.PathUnescape(in.Name)
		if err != nil {
			return nil, huma.Error400BadRequest(fmt.Sprintf("invalid name path segment: %v", err))
		}
		if cfg.Authorize != nil {
			if err := cfg.Authorize(ctx, resource.AuthorizeInput{
				Verb: "get", Kind: v1alpha1.KindDeployment,
				Namespace: ns, Name: name,
			}); err != nil {
				return nil, err
			}
		}
		if cfg.ChatResolver == nil || cfg.Store == nil {
			return nil, huma.Error501NotImplemented("chat is not configured on this server")
		}
		if strings.TrimSpace(in.Body.Message) == "" {
			return nil, huma.Error400BadRequest("message must not be blank")
		}

		row, err := cfg.Store.GetLatest(ctx, ns, name)
		if err != nil {
			if errors.Is(err, pkgdb.ErrNotFound) {
				return nil, huma.Error404NotFound(fmt.Sprintf("Deployment %q/%q not found", ns, name))
			}
			return nil, huma.Error500InternalServerError("fetch Deployment", err)
		}
		record, err := types.DeploymentRecordFromRaw(row)
		if err != nil {
			return nil, huma.Error500InternalServerError("decode Deployment", err)
		}

		result, err := cfg.ChatResolver.Chat(ctx, record, types.ChatInput{
			Message:   in.Body.Message,
			ContextID: in.Body.ContextID,
		})
		if err != nil {
			return nil, mapChatError(err, ns, name)
		}
		out := &chatOutput{}
		out.Body.Reply = result.Reply
		out.Body.ContextID = result.ContextID
		return out, nil
	})
}

// mapChatError turns a resolver error into the HTTP status that best tells the
// caller what to do next. Order matters: UnsupportedDeploymentRuntimeError
// unwraps to ErrInvalidInput, so it must be matched before the generic
// invalid-input case.
func mapChatError(err error, ns, name string) error {
	var (
		notReady        *deploymentsvc.DeploymentNotReadyError
		unsupportedChat *deploymentsvc.UnsupportedDeploymentChatError
	)
	switch {
	case errors.As(err, &notReady):
		return huma.Error409Conflict(err.Error())
	case errors.As(err, &unsupportedChat), deploymentsvc.IsUnsupportedDeploymentRuntimeError(err):
		return huma.Error501NotImplemented(err.Error())
	case errors.Is(err, pkgdb.ErrInvalidInput):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return huma.Error504GatewayTimeout("the agent did not reply in time")
	default:
		logger.Warn("agent chat failed", "namespace", ns, "deployment", name, "error", err)
		return huma.Error502BadGateway("agent chat failed: " + err.Error())
	}
}
