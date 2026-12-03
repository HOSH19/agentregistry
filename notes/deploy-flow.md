# Waking up a robot

1. Tap **Deploy**. The front desk writes down which robot you want.
2. The workshop reads the request, takes the kit from the shelf, and starts a copy. The copy may take a moment to answer.
3. Tap **Undeploy** to put that copy away. Its picture stays in the catalog, so you can pick it again.

## Deploy flow

How a click on **Deploy** becomes a running agent. The API never talks to the runtime. It only records desired state. A controller notices the change and reconciles it.

## End to end

```mermaid
sequenceDiagram
    participant UI as Deploy dialog
    participant API as API (PUT /v0/deployments/name)
    participant DB as Postgres
    participant L as Controller listener
    participant W as Workqueue worker
    participant AD as Kagent adapter
    participant KG as kagent controller
    participant K8s as Kubernetes

    UI->>API: Deployment {targetRef, runtimeRef, env}
    API->>DB: authz check, upsert deployments row
    DB->>DB: trigger appends control_plane_events row
    DB-->>L: pg_notify v1alpha1_control_plane_changed
    L->>DB: replay events after checkpoint
    L->>W: enqueue namespace/name
    W->>DB: load Deployment, resolve target and Runtime
    W->>AD: DesiredFingerprint then Apply
    AD->>KG: ensure BYO Agent (REST)
    KG->>K8s: create Deployment, Service, pod
    AD-->>W: ApplyResult (workload id, Ready condition)
    W->>DB: add finalizer, patch status, store fingerprint
```

## Step by step

1. **UI request.** `DeployDialog` calls `deployServer` (`ui/lib/ui-shims.ts`). It names the Deployment `<target>-<kind>` (for example `helloagent-agent`), then `PUT`s `{targetRef, runtimeRef, env}`. The runtime is a free-text field, so you type the Runtime's name (`local-kagent`).
2. **Persist desired state.** The handler checks authz and upserts the row through the v1alpha1 store. Nothing external happens yet, so the call returns fast.
3. **Durable event plus wakeup.** A Postgres trigger (`record_control_plane_event`) appends a row to `control_plane_events` and sends `pg_notify('v1alpha1_control_plane_changed')`. Status-only updates are filtered out so the controller doesn't wake on its own writes.
4. **Listener.** The controller holds one pooled connection running `LISTEN`. A notification drops a token into a 1-slot channel, which coalesces bursts. The controller then replays events after its checkpoint (batches of 500).
5. **Enqueue.** A Deployment event enqueues that one key. A change to a Runtime, Agent, MCPServer, Skill, Prompt, Plugin or Model triggers a full scan, because any Deployment may depend on it.
6. **Reconcile one key** (`internal/registry/controller/reconciler.go`):
   - load the row and decide the action (apply or delete)
   - resolve the target (Agent) and the Runtime, and pick the adapter by `runtime.spec.type`
   - compute a **desired fingerprint**. If it matches `LastAppliedFingerprint`, skip as "unchanged"
   - call `adapter.Apply`
7. **Kagent adapter** (`pkg/runtimes/kagent`). It validates the runtime config, translates the Agent into a kagent BYO agent (image, env, protocol), then calls the kagent REST API to create or update it. kagent creates the pod.
8. **Persist the result.** The controller adds the finalizer `agentregistry.dev/deployment-controller`, patches status (`Ready=True`), and stores the fingerprint and runtime identity (`status.runtime.id`, namespace). Later logs, chat and delete calls use that identity.

## Why it works this way

| Choice | Reason |
|---|---|
| Event table plus `NOTIFY` | `NOTIFY` is lossy and has no history. The table lets the controller catch up after a restart or dropped connection. |
| Resync every minute | Bounds the damage from a missed notification or a pruned event gap. |
| In-memory workqueue | Rebuilt on start from a full refresh. Durable truth stays in Postgres. |
| Rate-limited retries | Failures back off per key from 2 s to 1 min, with a global 10/s (burst 100) bucket. Slow providers don't get hammered. |
| Fingerprint gate | Reapplying an unchanged Deployment makes no provider calls. A force annotation overrides it. |
| Finalizer | A delete first removes the workload from the runtime, then releases the row. |

## Delete

`DELETE` marks the row terminating (deletion timestamp). The controller sees the event, calls `adapter.Remove`, then clears its finalizer so the row is purged.

## Things to know

- **`Ready` means kagent accepted the Agent**, not that the pod is serving. `Ready=True` was written within milliseconds of the request in our test. Right after deploying, the pod may still be starting.
- **Failure shows in logs and `Ready=False`.** Adapter errors are logged and retried. Invalid config is reported as a failed apply result instead of a retry loop.
- **Discovered deployments** (workloads found on the runtime by the discovery sync) are provider-observed and skipped by this reconciler.
- **Leadership.** `ControllerConfig.Leadership` lets an embedder run the controller only while it holds a lease. By default one process runs it.
- **UI freshness.** The Deployed page polls every 30 s. The catalog page doesn't poll.
