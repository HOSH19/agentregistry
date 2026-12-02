# AgentRegistry architecture

A registry for curating, deploying and talking to agentic infrastructure (agents, MCP servers, skills, prompts). One Go server holds the catalog in Postgres, a controller loop turns `Deployment` records into running workloads on a runtime (today: kagent on Kubernetes), and the UI/CLI drive everything through one REST API.

## System overview

```mermaid
flowchart LR
    subgraph Clients
        UI["Web UI<br/>Next.js 14, Tailwind, shadcn/ui<br/>static export served by the server"]
        CLI["arctl CLI<br/>Cobra"]
        MCPC["MCP clients<br/>IDEs and agents"]
    end

    subgraph Server["agentregistry server (Go 1.26)"]
        direction TB
        API["HTTP API :8080 (Huma / OpenAPI)<br/>POST /v0/apply, per-kind CRUD,<br/>deployments logs and chat, health, version"]
        MCPS["MCP HTTP server :31313"]
        AUTHZ["Authz hooks<br/>per-kind get / list / apply / delete"]
        SVC["Service layer<br/>AdapterResolver: runtime and adapter lookup"]
        STORE["v1alpha1 store<br/>versioned, tagged resources"]
        CTRL["Controllers<br/>deployment, discovery sync,<br/>skill, plugin, retention prune"]
        ADP["Runtime adapters<br/>types.DeploymentAdapter"]
    end

    PG[("PostgreSQL<br/>via pgx")]

    subgraph K8s["Kubernetes (kind locally)"]
        KC["kagent controller :8083<br/>REST + A2A endpoint"]
        POD["Agent pod<br/>BYO agent from your image"]
    end

    IMG[("Image registry<br/>localhost:5001 locally")]
    LLM["LLM provider<br/>OpenAI, Gemini, ..."]

    UI -->|REST| API
    CLI -->|REST| API
    MCPC -->|MCP| MCPS
    API --> AUTHZ --> STORE
    API --> SVC
    MCPS --> STORE
    STORE --> PG
    CTRL --> STORE
    CTRL --> ADP
    SVC --> ADP
    ADP -->|"Kagent adapter: create / delete / logs / chat"| KC
    KC --> POD
    POD -->|pulls image| IMG
    POD -->|inference| LLM
```

## Layers

| Layer | Where | Role |
|---|---|---|
| Entry points | `cmd/cli`, `cmd/server` | Thin `main` packages that delegate to `internal/` and `pkg/`. |
| API | `internal/registry/api` | Transport only: parse requests, call services, map errors. Handlers live in `handlers/v0/`. |
| Service | `internal/registry/service` | Business logic. `AdapterResolver` finds the Runtime and adapter for a Deployment. |
| Store | `pkg/registry/v1alpha1store`, `internal/registry/database` | The only code that touches Postgres (pgx). Authz is checked here by default. |
| Controllers | `internal/registry/controller` | Background loops that reconcile desired state with runtimes. |
| Runtimes | `pkg/runtimes/kagent` | Adapters that own runtime-specific behaviour. Shared contracts are in `pkg/types`. |
| Composition root | `internal/registry/registry_app.go` | Wires stores, authz, adapters and controllers together. |

## Resource model

Everything is a `ar.dev/v1alpha1` resource with `metadata`, `spec` and `status`: `Agent`, `MCPServer`, `Skill`, `Prompt`, `Model`, `Runtime`, `Deployment`. `POST /v0/apply` is the write path used by the UI and `arctl apply`. A `Deployment` points at a target (`targetRef`) and a `Runtime` (`runtimeRef`) and carries env vars. Its `status.conditions` (`Ready`, `Progressing`) are written by the controller.

## Deploy flow

```mermaid
sequenceDiagram
    participant U as UI or arctl
    participant A as API
    participant S as Store (Postgres)
    participant C as Deployment controller
    participant K as Kagent adapter
    participant G as kagent controller
    participant P as Agent pod

    U->>A: PUT /v0/deployments/{name}
    A->>S: authz check, save desired state
    C->>S: pick up new or changed Deployment
    C->>K: Apply(deployment, runtime)
    K->>G: create BYO Agent in namespace kagent
    G->>P: start pod from agent image
    K-->>C: runtime identity (workload name, namespace)
    C->>S: write status Ready and identity
```

The controller, not the API handler, talks to the runtime. The adapter records the workload name and namespace on the Deployment so later calls (logs, chat, delete) target the right workload.

## Chat flow

```mermaid
sequenceDiagram
    participant UI as Chat dialog
    participant A as API handler
    participant R as AdapterResolver
    participant K as Kagent adapter
    participant G as kagent controller
    participant P as Agent pod

    UI->>A: POST /v0/deployments/{name}/chat {message, contextId?}
    A->>A: authz (same gate as logs)
    A->>R: Chat(deployment record, message)
    R->>R: Ready? runtime resolved? adapter supports chat?
    R->>K: Chat(input)
    K->>G: POST /api/a2a/{ns}/{name}/  JSON-RPC message/send
    G->>P: A2A request
    P-->>G: reply (text and artifacts)
    G-->>K: task or message result
    K-->>UI: {reply, contextId}
```

Chat is an optional adapter capability (`types.DeploymentChatter`). Runtimes without it answer `501`. The handler maps failures to `409` (not ready), `504` (timeout) and `502` (runtime unreachable). `contextId` is echoed back so the next turn continues the same conversation.

## Local environment

- **Docker Compose** runs Postgres and the server (UI on `localhost:12121`, MCP on `31313`).
- **kind cluster** runs kagent. The server container joins the `kind` Docker network and reaches kagent through a NodePort (`agentregistry-control-plane:30083`).
- **`kind-registry`** (`localhost:5001`) holds locally built agent images. kind nodes pull from it through a containerd mirror.
- A `Runtime` resource (`type: Kagent`, `kagentUrl`, `namespace`) tells the registry where kagent lives.

## Design rules worth remembering

- Only the database layer touches Postgres.
- Handlers stay transport-only; runtime behaviour belongs in `pkg/runtimes/<runtime>`.
- Authz is enforced in the store. Handlers add their own gate only when no store call happens (for example logs and chat, which call external runtimes).
- List endpoints do not filter per row.
