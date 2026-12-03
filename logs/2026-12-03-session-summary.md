# Session log: 3 December 2026

Summary of the work done in this session on the AgentRegistry repo
(`C:\Users\UserAdmin\Info\agentregistry`, Windows host).

## Branch pushed to the fork (`HOSH19/agentregistry`)

| Branch | Base | Contents |
|---|---|---|
| `feature/agent-standard-v1` | `feature/folder-drop-image-build` | agent-standard/v1 compliance profile, apply and deploy gates, catalog UI with Agents and Rejected tabs, examples, docs |

Commit `06da776` (`feat(compliance): gate agents on agent-standard/v1`) holds the feature. The branch was pushed to `fork` and tracks `fork/feature/agent-standard-v1`. The PR link is https://github.com/HOSH19/agentregistry/pull/new/feature/agent-standard-v1. Nothing was pushed to `origin`.

## What was built

### Compliance profile
- `pkg/compliance` embeds `agent-standard/v1` and evaluates an Agent against it. Rules map to NIST AI RMF, ISO/IEC 42001, the EU AI Act and the OWASP Top 10 for Agentic Applications.
- Apply-gate rules reject an upload with `compliance: [rule-id] message`. Deploy-gate rules (`high-risk-oversight`, `high-risk-evidence`, `model-ref-present`) do not block apply. The deployment controller evaluates them at deploy time and sets `Ready=False` with reason `NonCompliant`.
- `model-ref-present` is always skipped at upload because no Deployment exists yet. The UI labels it "Checked at deploy" (blue dash) instead of a grey "Skipped".
- Enforcement is off unless `AGENT_REGISTRY_COMPLIANCE_ENABLED=true`. `docker/docker-compose.compliance.yml` turns it on for local use.
- Attestation approval is admin-only. Re-applying an agent clears its approvals.

### API
- `GET /v0/agents/{name}/{tag}/compliance` returns the live report whether or not enforcement is on. `enforced` says which mode the server is in.
- `POST /v0/compliance/check` evaluates a posted manifest and stores nothing. A status in the body is ignored. It has no authz, which is recorded in `docs/auth/authz-matrix.md`.
- `arctl check -f agent.yaml` runs the same profile locally.

### Catalog UI
- Each agent card shows "Meets standard" or "Fails standard".
- The detail panel shows one tick, cross or "Checked at deploy" per criterion, with the criterion name only. The header counts passed, failed and not-yet-checked rules. Declared facts (owner, risk tier, data, license, domains, skills, intended use, human oversight) appear above the checklist.
- If the stored report is missing, the detail panel evaluates the manifest live so the checklist still renders.
- The upload dialog calls `POST /v0/compliance/check` before registering. If any criterion fails, the agent is not registered. The dialog closes, a warning toast appears, and the upload is stored on the **Rejected** tab with its checklist. If the check endpoint cannot be reached, the upload goes ahead and the server decides.
- The Rejected tab is kept in the browser's `localStorage`. It is per-browser, and `arctl apply` uploads do not appear in it. Dismiss an entry with its X, or upload a passing version of the same agent and tag to clear it.

### Examples
- `examples/compliance/` has 9 folders: `pass-all-criteria` plus 8 variants, each failing one named criterion (`fail-owner-declared`, `fail-risk-tier-set`, `fail-data-classification-set`, `fail-metadata-complete`, `fail-image-digest-pinned`, `fail-refs-pinned`, `fail-high-risk-oversight`, `fail-high-risk-evidence`).
- Each folder has real ADK agent code, a Dockerfile, `agent.yaml` and a README. Images are pushed to `localhost:5001`.
- `fail-refs-pinned` depends on `compliance-demo-skill`, which is in `prerequisite-skill.yaml`. The Add agent dialog reads only `agent.yaml`, so that skill must be applied first.

### Docs
- `docs/compliance.md` covers the rules, enforcement, the API, the UI and the profile file.
- `README.md` was rewritten as a short fork note. It acknowledges [agentregistry-dev/agentregistry](https://github.com/agentregistry-dev/agentregistry) as upstream and describes the compliance use case. Install and CLI details stay in the upstream README.
- Comment cleanup: Go and TypeScript files in the compliance feature now use file-level comments and a doc comment on each function. Single-line narration comments were removed.

## Environment changes
- The server image `agentregistry-server:local` was rebuilt from `docker/server.Dockerfile` and runs with `docker-compose.yml` plus `docker-compose.compliance.yml`, `VERSION=local`, `DOCKER_REGISTRY=localhost:5001`.
- Catalog state at the end of the session: `pass-all-criteria` only. The stored `fail-high-risk-oversight` was deleted through `DELETE /v0/agents/{name}/{tag}`. A prerequisite skill, `compliance-demo-skill`, was registered during a dry run and remains in the registry.
- At the end of the session, all four containers were stopped with `docker stop`: `agentregistry-server`, `agent-registry-postgres`, `kind-registry` and `agentregistry-control-plane`. None were removed, so Postgres data and the kind cluster are kept. `kind-registry` exited with code 2 and `agentregistry-control-plane` with code 137, so the kind cluster may need a restart.

## Tests and checks
- UI: the compliance, rejected-upload, drop-dialog and card tests pass (39 tests across the four files) as of the last run before the comment cleanup. The comment cleanup changed comments only. The UI tests were run again after it, and 213 tests passed across `components` and `lib`.
- Go: the packages touched by the compliance feature passed (`pkg/api/v1alpha1`, `pkg/compliance`, `pkg/registry/resource`, `internal/registry/controller`, `internal/registry/api/...`, `internal/registry/config`) when run in a `golang:1.26-alpine` container. Host Application Control blocks unsigned Go test executables, so Go tests run in Docker.
- The Go comment cleanup was not compiled or tested. The subagent reported that `go` was not installed in its environment, and it checked comments by script only. The next Go test run should cover it.
- One existing Go test fails with or without these changes: `TestInitAgent_ModelFlagsRemainScaffoldOnly/agentgateway`. It compares text against this checkout's CRLF line endings.

## Problems hit and how they were resolved
- The missing criteria checklist for accepted agents was not reproduced on the server. The detail panel now evaluates live when no report is stored, and the list refetches a few seconds after an upload.
- `fail-refs-pinned` failed with `refs: spec.skills[0]: referenced resource not found` because its skill did not exist. The refs stage runs before the compliance stage. The skill was applied, and the agent then failed `refs-pinned` as intended.
- `fail-high-risk-oversight` was accepted and stored because deploy-gate rules do not block apply. It appeared on the Agents tab with "Fails standard". The upload dialog now refuses any manifest with a failed criterion. The stored sample was deleted.
- The rebuilt image did not show the change until the image was rebuilt and the container recreated.
- The server's `arctl apply` path still registers agents that fail only deploy-time rules. The upload-time refusal is UI-only.
- `git commit` failed because no global identity was set. The commit used the author already on this repo's history (`HOSH19`) through environment variables, without changing git config.

## Security notes
- No change this session. The compliance endpoints follow the existing authz model. `POST /v0/compliance/check` has no authz by design, is stateless and ignores a status in the body. Approval is admin-only.

## Open items
- Decide whether `high-risk-evidence` should block registration. Approval needs a registered agent, and re-applying clears approvals. If the UI refuses high-risk agents with unapproved evidence, `fail-high-risk-evidence` can never be approved through the UI.
- Decide whether upload refusal should move to the server (apply gate covering deploy rules) instead of the UI only. `arctl apply` still registers such agents.
- Show deploy-time results on the agent panel, or on the deployment page only. The agent panel can never show a tick for `model-ref-present`.
- Run the Go tests in Docker after the comment cleanup in `06da776`.
- Open a pull request from `feature/agent-standard-v1` when ready.
- `TestInitAgent_ModelFlagsRemainScaffoldOnly` needs a line-ending fix before the Go suite is green on Windows.
- Untracked and not committed: `Agent registries by company.pptx`, `Agent registry practices.pptx`, `Agent registry views and standards.pptx`, `notes/agent-registry-comparison.pptx` and `examples/helloagent/helloagent/__pycache__/`.
