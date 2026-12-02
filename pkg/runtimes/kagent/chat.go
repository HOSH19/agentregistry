package kagent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/logging"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

const (
	// maxA2AResponseBytes caps how much of an agent reply is buffered.
	maxA2AResponseBytes = 4 << 20
	// maxErrorBodyChars caps how much of an upstream error body is surfaced.
	maxErrorBodyChars = 300
)

// a2aChatTimeout bounds one chat turn. LLM-backed agents routinely take longer
// than the 30s budget used for kagent control-plane calls. A var so tests can
// shorten it.
var a2aChatTimeout = 2 * time.Minute

var logger = logging.New("kagent-runtime")

var _ types.DeploymentChatter = (*adapter)(nil)

// a2aClient is an optional kagentClient capability: relaying one message to a
// deployed agent over the A2A protocol through the kagent controller.
type a2aClient interface {
	sendA2AMessage(ctx context.Context, namespace, name, message, contextID string) (a2aReply, error)
}

// a2aReply is the text an agent answered with and the conversation it belongs to.
type a2aReply struct {
	Text      string
	ContextID string
}

// Chat relays one user message to a deployed Agent through the kagent
// controller's A2A endpoint and returns the agent's reply.
func (a *adapter) Chat(ctx context.Context, in types.ChatInput) (*types.ChatResult, error) {
	if in.Deployment == nil || in.Deployment.Deployment == nil {
		return nil, errors.New("kagent chat: deployment is required")
	}
	if in.Runtime == nil {
		return nil, errors.New("kagent chat: runtime is required")
	}
	if kind := in.Deployment.Spec.TargetRef.Kind; kind != v1alpha1.KindAgent {
		return nil, fmt.Errorf("kagent chat: unsupported target kind %q", kind)
	}
	if strings.TrimSpace(in.Message) == "" {
		return nil, errors.New("kagent chat: message is required")
	}

	config, err := decodeRuntimeConnectionConfig(in.Runtime.Spec.Config)
	if err != nil {
		return nil, fmt.Errorf("kagent chat: %w", err)
	}
	client, err := a.clientFor(ctx, in.Runtime, config)
	if err != nil {
		return nil, fmt.Errorf("build kagent client: %w", err)
	}
	chatClient, ok := client.(a2aClient)
	if !ok {
		return nil, errors.New("kagent chat: client does not support A2A messaging")
	}

	name := DeploymentWorkloadName(in.Deployment)
	namespace := deploymentRuntimeNamespace(in.Deployment)
	if namespace == "" {
		namespace = targetNamespace(config)
	}

	reply, err := chatClient.sendA2AMessage(ctx, namespace, name, in.Message, in.ContextID)
	if err != nil {
		return nil, err
	}
	return &types.ChatResult{Reply: reply.Text, ContextID: reply.ContextID}, nil
}

// A2A JSON-RPC wire types. Only the fields chat needs are modelled.

type a2aRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      string        `json:"id"`
	Method  string        `json:"method"`
	Params  a2aSendParams `json:"params"`
}

type a2aSendParams struct {
	Message a2aMessage `json:"message"`
}

type a2aMessage struct {
	Kind      string    `json:"kind"`
	Role      string    `json:"role"`
	MessageID string    `json:"messageId"`
	ContextID string    `json:"contextId,omitempty"`
	Parts     []a2aPart `json:"parts"`
}

type a2aPart struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
}

type a2aResponse struct {
	Result *a2aResult `json:"result"`
	Error  *a2aError  `json:"error"`
}

type a2aError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// a2aResult covers both shapes message/send may return: a direct Message
// (Parts) or a Task (Artifacts and Status).
type a2aResult struct {
	Kind      string        `json:"kind"`
	ContextID string        `json:"contextId"`
	Parts     []a2aPart     `json:"parts"`
	Artifacts []a2aArtifact `json:"artifacts"`
	Status    *a2aStatus    `json:"status"`
}

type a2aArtifact struct {
	Parts []a2aPart `json:"parts"`
}

type a2aStatus struct {
	State   string      `json:"state"`
	Message *a2aMessage `json:"message"`
}

func (c *restClient) sendA2AMessage(
	ctx context.Context,
	namespace, name, message, contextID string,
) (a2aReply, error) {
	ctx, cancel := context.WithTimeout(ctx, a2aChatTimeout)
	defer cancel()

	messageID, err := newA2AMessageID()
	if err != nil {
		return a2aReply{}, err
	}
	body, err := json.Marshal(a2aRequest{
		JSONRPC: "2.0",
		ID:      messageID,
		Method:  "message/send",
		Params: a2aSendParams{Message: a2aMessage{
			Kind:      "message",
			Role:      "user",
			MessageID: messageID,
			ContextID: contextID,
			Parts:     []a2aPart{{Kind: "text", Text: message}},
		}},
	})
	if err != nil {
		return a2aReply{}, fmt.Errorf("marshal a2a request: %w", err)
	}

	endpoint := fmt.Sprintf(
		"%s/api/a2a/%s/%s/",
		c.baseURL,
		url.PathEscape(namespace),
		url.PathEscape(name),
	)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return a2aReply{}, fmt.Errorf("build a2a request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if err := c.authorize(ctx, request); err != nil {
		return a2aReply{}, err
	}

	// The shared client carries a 30s overall timeout meant for control-plane
	// calls; a chat turn is bounded by the context deadline instead.
	httpClient := &http.Client{Transport: c.httpClient.Transport}
	response, err := httpClient.Do(request)
	if err != nil {
		// Timeouts and cancellations stay distinguishable for callers. Any other
		// transport failure is logged in full but returned generically, so the
		// controller's address is not echoed back to API callers.
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return a2aReply{}, fmt.Errorf("a2a request to agent %s/%s: %w", namespace, name, context.DeadlineExceeded)
		case errors.Is(err, context.Canceled):
			return a2aReply{}, fmt.Errorf("a2a request to agent %s/%s: %w", namespace, name, context.Canceled)
		}
		logger.Warn("a2a request failed", "namespace", namespace, "agent", name, "error", err)
		return a2aReply{}, fmt.Errorf("a2a request to agent %s/%s failed: kagent controller unreachable", namespace, name)
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, maxA2AResponseBytes))
	if err != nil {
		return a2aReply{}, fmt.Errorf("read a2a response: %w", err)
	}
	switch {
	case response.StatusCode == http.StatusUnauthorized:
		return a2aReply{}, fmt.Errorf("a2a request to agent %s/%s: %w", namespace, name, ErrAuthExpired)
	case response.StatusCode == http.StatusNotFound:
		return a2aReply{}, fmt.Errorf("agent %s/%s is not registered with kagent: %w", namespace, name, errNotFound)
	case response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices:
		return a2aReply{}, fmt.Errorf(
			"a2a request to agent %s/%s returned %d: %s",
			namespace, name, response.StatusCode, truncate(strings.TrimSpace(string(data)), maxErrorBodyChars),
		)
	}

	var decoded a2aResponse
	if err := json.Unmarshal(data, &decoded); err != nil {
		return a2aReply{}, fmt.Errorf("decode a2a response: %w", err)
	}
	if decoded.Error != nil {
		return a2aReply{}, fmt.Errorf(
			"agent %s/%s returned a2a error %d: %s",
			namespace, name, decoded.Error.Code, truncate(decoded.Error.Message, maxErrorBodyChars),
		)
	}
	if decoded.Result == nil {
		return a2aReply{}, fmt.Errorf("agent %s/%s returned an empty a2a result", namespace, name)
	}
	text, err := decoded.Result.reply()
	if err != nil {
		return a2aReply{}, fmt.Errorf("agent %s/%s: %w", namespace, name, err)
	}
	replyContext := decoded.Result.ContextID
	if replyContext == "" {
		replyContext = contextID
	}
	return a2aReply{Text: text, ContextID: replyContext}, nil
}

// reply extracts the agent's text from a Message or Task result. A Task that
// ended in failure, rejection, or cancellation is reported as an error.
func (r *a2aResult) reply() (string, error) {
	text := joinA2AText(r.Parts)
	if text == "" {
		chunks := make([]string, 0, len(r.Artifacts))
		for _, artifact := range r.Artifacts {
			if chunk := joinA2AText(artifact.Parts); chunk != "" {
				chunks = append(chunks, chunk)
			}
		}
		text = strings.Join(chunks, "\n\n")
	}

	var statusText, state string
	if r.Status != nil {
		state = r.Status.State
		if r.Status.Message != nil {
			statusText = joinA2AText(r.Status.Message.Parts)
		}
	}
	switch state {
	case "failed", "rejected", "canceled":
		detail := statusText
		if detail == "" {
			detail = text
		}
		if detail == "" {
			detail = "no details provided"
		}
		return "", fmt.Errorf("task %s: %s", state, truncate(detail, maxErrorBodyChars))
	}

	if text == "" {
		text = statusText
	}
	if text == "" {
		return "", errors.New("returned no text")
	}
	return text, nil
}

func joinA2AText(parts []a2aPart) string {
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if (part.Kind == "text" || part.Kind == "") && part.Text != "" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func newA2AMessageID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate a2a message id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "..."
}
