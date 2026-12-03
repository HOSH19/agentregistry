# Talking to a robot

Ask “Can you roll a die?” The **chat window** hands your question to a messenger. The messenger finds the right robot and brings back its whole answer.

A **chat ID** is like a bookmark. It helps the robot find the same conversation when you ask “Can you roll again?”

## Chat flow

How a message typed in the **Chat** dialog reaches the deployed agent and comes back. Chat is a synchronous request/response relay. The registry stores nothing about the conversation.

## Contract

`POST /v0/deployments/{name}/chat?namespace=<ns>` (namespace defaults to `default`)

```json
// request
{ "message": "Roll a die", "contextId": "optional, from the previous reply" }
// response
{ "reply": "You rolled a 14!", "contextId": "d28352e6-..." }
```

`message` is required (1 to 16000 chars). `contextId` is at most 128 chars.

| Status | Meaning |
|---|---|
| 200 | Reply returned |
| 400 / 422 | Blank message, wrong target kind, or invalid input |
| 403 | Authz denied (checked before the Deployment is read) |
| 404 | No such Deployment |
| 409 | Deployment is not `Ready` |
| 501 | Runtime has no chat support, or no resolver wired |
| 502 | Runtime unreachable or returned an error |
| 504 | Timed out (2 minute limit) |

## End to end

```mermaid
sequenceDiagram
    participant UI as Chat dialog
    participant H as Handler (deploymentchat)
    participant DB as Store
    participant R as AdapterResolver
    participant AD as Kagent adapter
    participant KG as kagent controller
    participant P as Agent pod
    participant LLM as LLM provider

    UI->>H: POST chat {message, contextId?}
    H->>H: authz (verb get on Deployment)
    H->>DB: GetLatest(namespace, name)
    H->>R: Chat(record, input)
    R->>R: must be an Agent target and Ready
    R->>R: load Runtime, pick adapter, needs DeploymentChatter
    R->>AD: Chat(input with record and runtime)
    AD->>AD: derive workload name and namespace
    AD->>KG: POST /api/a2a/ns/name/ JSON-RPC message/send
    KG->>P: A2A request
    P->>LLM: inference
    LLM-->>P: completion
    P-->>KG: task or message result
    KG-->>AD: JSON-RPC result
    AD-->>H: {reply, contextId}
    H-->>UI: 200 {reply, contextId}
```

## Layers

| Layer | File | Responsibility |
|---|---|---|
| Handler | `internal/registry/api/handlers/v0/deploymentchat` | Transport only: validate, authz, load row, map errors to HTTP. |
| Service | `internal/registry/service/deployment/adapter_resolver.go` | Business rules: Agent target, Ready, runtime lookup, capability check. |
| Contract | `pkg/types/adapter.go` | Optional `DeploymentChatter` interface, `ChatInput`, `ChatResult`. |
| Adapter | `pkg/runtimes/kagent/chat.go` | A2A request, reply parsing, error sanitising. |
| UI | `ui/components/agent-chat-dialog.tsx` | Transcript, input and `contextId` handling. |

The route is registered unconditionally so it is always in the OpenAPI spec and generated client. With no resolver wired it answers `501`.

## Kagent adapter details

- **Workload identity.** Name and namespace come from the identity recorded at deploy time, otherwise a deterministic name derived from the Deployment. This is how a chat reaches the right pod.
- **Request.** JSON-RPC 2.0 `message/send` with one user text part, a random `messageId`, and the `contextId` if present.
- **Reply extraction.** Joins text parts from a message result. For a task result it uses artifacts, then the status message. A `failed`, `rejected` or `canceled` task becomes an error. No text at all is also an error.
- **Timeout.** A separate HTTP client with no fixed timeout, bounded by a 2-minute context. If the caller disconnects, the call is cancelled.
- **Auth.** Sends `X-User-Id`. It adds a bearer token only if the Runtime configures `auth.secretRef`.
- **No leaks.** Transport errors are logged server-side and returned as a generic "kagent controller unreachable". Upstream error bodies are truncated to 300 characters.

## Conversation state

- The server keeps no history. Continuity comes from `contextId`, which kagent and the agent use to find the session.
- The dialog keeps the transcript in React state and `contextId` in a ref. Closing the dialog starts a fresh conversation.
- On failure the dialog removes the unsent message from the transcript and puts the text back in the input.

## Authz

Chat reuses the `get` verb on Deployment, the same gate as logs, and runs it before reading the row. There is no separate "invoke" permission, so anyone who can read a Deployment can message its agent. This is documented in `docs/auth/authz-matrix.md`.

## Limits

- **No streaming.** One HTTP request held open until the full reply arrives, up to 2 minutes. There is no token streaming and no SSE.
- **Cold start.** `Ready` only means kagent accepted the Agent. Chatting seconds after deploying may fail with `502` until the pod is up.
- **Kagent only.** Another runtime needs to implement `DeploymentChatter` to support chat.
