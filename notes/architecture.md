# Inside the robot workshop

Pick a robot helper, wake it up, and ask it a question.

- **Catalog** is the picture book of robots you can choose.
- **Screen (UI)** lets you point and click. **CLI** lets you type what you want.
- **Front desk (API)** takes requests. **Permission checker** checks who may do what.
- **Database** is the notebook that remembers the robots and which ones should be awake.
- **Builder** packs a robot kit. The **image registry** is the shelf that holds the kits.
- **Controller** reads the notebook. An **adapter** translates its request for the workshop.
- **Kagent** asks **Kubernetes** to start a robot. Its **pod** is where that copy works.
- **Agent** is the working robot. A **model** helps it find words. An **MCP server** lends it tools.
- A **prompt** tells the robot what to do. A **skill** is a how-to card it can use again.

[Wake a robot](./deploy-flow.md) / [Talk to it](./chat-flow.md) / [Behind the scenes](./infrastructure.md) / [What the screen remembers](./frontend-state.md)

## AgentRegistry architecture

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

## Deep dives

| Note | Covers |
|---|---|
| [deploy-flow.md](./deploy-flow.md) | How a Deployment becomes a running agent: DB trigger, LISTEN/NOTIFY, workqueue, fingerprint, adapter apply. |
| [chat-flow.md](./chat-flow.md) | The chat API, the A2A relay through kagent, error mapping and conversation state. |
| [infrastructure.md](./infrastructure.md) | Redis, SSE, thread pools and the Postgres setup, with where each lives in code. |
| [frontend-state.md](./frontend-state.md) | How React state, data fetching and dialogs are organised in the UI. |

In short: the API records desired state, a controller reconciles it against the runtime, and chat is a synchronous relay to the agent through the same adapter.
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
