# The workshop notebook and bell

- The **database** is a notebook. It remembers which robots should be awake, even if the workshop restarts.
- A **notification** is a bell that says “Check the notebook!” A helper can still read the notebook after missing the bell.
- **Queue** is a line of waiting jobs. The **worker** takes one at a time.

## Infrastructure: Redis, SSE, thread pools, database

Short answers first, with where each lives in the code.

| Question | Answer |
|---|---|
| Redis or any cache or queue service? | **No.** Nothing in the repo references Redis. |
| Message broker? | **No.** Postgres `LISTEN/NOTIFY` plus an events table does that job. |
| SSE or WebSockets? | **Not used by the registry API or the UI.** See below. |
| Thread pools or worker pools? | **No custom pools.** Standard Go goroutines plus one controller queue worker. |
| Database? | **Yes: PostgreSQL** through a `pgxpool` connection pool. |

## Database (PostgreSQL)

- **Access.** `internal/registry/database/postgres.go` opens a `pgxpool` with `MaxConns=30`, `MinConns=5`, idle timeout 30 min and connection lifetime 2 h. Every connection runs `SET search_path` to the `agentregistry` schema.
- **Schema.** One table per kind (agents, mcp_servers, skills, prompts, runtimes, deployments, plugins, models), plus `control_plane_events`. Migrations run at startup unless skipped.
- **Only the database layer queries it.** Everything else goes through `v1alpha1store` and the authz hooks.
- **Triggers do real work.**
  - `record_control_plane_event` appends an event and calls `pg_notify('v1alpha1_control_plane_changed')`. The Deployment controller listens for it.
  - `notify_status_change` sends `<kind>_status` notifications on status changes. Nothing in this repo listens to them. They are a hook for other consumers.
- **`LISTEN` holds a connection.** The controller permanently takes one connection from the pool for `LISTEN`. It reconnects after 5 s on failure.

## Concurrency

There is no thread pool. Go's `net/http` runs one goroutine per request. The long-lived goroutines are:

| Goroutine | Purpose |
|---|---|
| HTTP server (:8080) and MCP server (:31313) | Serve requests. |
| Deployment controller loop | Handles `LISTEN` wakeups and a 1-minute resync ticker. |
| Deployment **queue worker** (one) | Pulls keys from a client-go rate-limiting workqueue and reconciles them one at a time. |
| Discovery loop | Periodically lists workloads on each runtime and syncs them. |
| Retention pruner | Deletes expired `control_plane_events`. |
| Skill and plugin controllers | Same pattern, each with its own `LISTEN` subscription. |

Reconciles are **serial**: a slow runtime call delays other Deployments. The queue deduplicates keys, so many events for one Deployment collapse into one reconcile. Retries back off per key from 2 s to 1 min.

## Streaming: why no SSE

- **Logs.** `GET /v0/deployments/{name}/logs?follow=true` is rejected with `400`. The handler is non-streaming, with a line cap, and a streaming variant is noted as a follow-up.
- **Chat.** One request and one response. It is not streamed.
- **UI.** It polls. The Deployed page refetches every 30 s. The catalog page fetches on load and after an action.
- **Generated client.** `ui/lib/api/core/serverSentEvents.gen.ts` ships with the code generator but nothing calls it.
- **MCP server (:31313).** It uses the MCP SDK's streamable HTTP handler. That is the MCP protocol's own transport and is separate from the REST API.

## Where to add things

- **Live status or logs in the UI.** Add an SSE or chunked handler, or poll faster. Both are new work.
- **Parallel reconciles.** Run more queue workers. The queue already deduplicates keys and rate-limits retries.
- **Multiple server replicas.** Use the controller's `Leadership` option so only one instance reconciles at a time.
