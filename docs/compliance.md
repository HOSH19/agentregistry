# Agent compliance profile

`agent-standard/v2` is a registry policy for agents, independent of the SDK that built them. It works like the checks in a CI/CD pipeline: every upload runs the same **five checks** before anything is built or stored, and an agent that fails any of them is rejected. Each check carries framework ids — NIST AI RMF, ISO/IEC 42001, the EU AI Act, and the OWASP Top 10 for Agentic Applications — that name the control it maps to.

The report does not prove an agent is safe, correct, or legally compliant. A passing check means the declaration or pin the check looks for was present.

## The five upload checks

| # | Check | Gate | Severity | What it looks at |
| --- | --- | --- | --- | --- |
| 1 | `identity` | apply | error | an owner is named; domains, OASF skill ids, license, documentation URL, and intended use are set |
| 2 | `classification` | apply | error | `riskTier` is `low`, `medium`, or `high`, and `dataClassification` is set |
| 3 | `pinned-image` | apply | error | a container image, when set, uses `@sha256:` |
| 4 | `pinned-dependencies` | apply | error | skill, plugin, prompt, and MCP server refs name a tag, and none uses `latest` |
| 5 | `high-risk-safeguards` | apply | error | high-risk agents declare `humanOversight` and list `eval-report` and `model-card` digests |

A check lists every problem it finds in one message, for example `missing spec.standard.domains, spec.standard.license`, so a fix needs one pass, not one pass per problem.

### Checked at deploy

Two more rules need something a manifest cannot prove, so they run when the agent is deployed. They are not upload checks and never reject an upload. The UI lists them in the dropdown of the last check.

| Rule | Gate | Severity | What it checks |
| --- | --- | --- | --- |
| `high-risk-evidence` | deploy | error | high-risk agents have an approved `eval-report` and `model-card` digest |
| `model-ref-present` | deploy | error | the Deployment sets `spec.modelRef` |

A deploy-only rule that cannot be evaluated yet (no Deployment) is skipped and does not fail the agent-level report. The deploy gate evaluates it again.

## Enforcement

The feature is off unless `AGENT_REGISTRY_COMPLIANCE_ENABLED=true`.

- **Apply.** `POST /v0/apply` rejects an Agent that fails an apply-gate error. `?dryRun=true` returns the same failure without writing. Agents already stored are left alone until the next apply.
- **Status.** The compliance controller writes a `Compliant` condition and the rule results onto the agent. A profile version change re-evaluates stored agents.
- **Deploy.** The deployment controller sets `Ready=False` with reason `NonCompliant` and does not call the runtime adapter. A workload that was already running is not deleted.
- **Approval.** `POST /v0/agents/{name}/{tag}/compliance/approvals` records acceptance of an attestation digest. It is registry-admin only, and it returns 501 while enforcement is off. Re-applying an agent clears status, including approvals, because apply replaces the row's status.

`GET /v0/agents/{name}/{tag}/compliance` evaluates the stored agent and returns the report whether or not enforcement is on. `enforced` says which mode the server is in.

`POST /v0/compliance/check` evaluates a posted Agent manifest and stores nothing. A status in the body is ignored, so a caller cannot supply approvals.

`arctl check -f agent.yaml` runs the same profile locally, with no server, so it can run as a step in a CI pipeline. Rules that need a Deployment are skipped.

## UI

The catalog has two tabs. **Agents** lists what the registry accepted. **Rejected** lists uploads that failed an upload check.

**Add agent** runs the five checks as soon as a folder or `agent.yaml` loads, and shows them in the preview before anything is built. Each check is one row with a pass or fail mark and a small dropdown that explains what the check does and what it found. A failed check starts open. If any check fails, the dialog says so, hides the image build option, and offers **Move to Rejected** instead of **Register agent**. The agent is never built or registered; the dialog closes and shows a warning. If the check endpoint cannot be reached, the dialog says so and still lets the upload continue, because the server runs the same checks. When the server itself refuses an upload, the agent is recorded on the Rejected tab in the same way.

Each agent's detail panel shows the same five rows. `arctl apply` and the API reject a failing upload at the apply gate. An agent that only has deploy-time rules open registers, and its panel says "Upload checks passed; deploy checks are still open".

The registry stores nothing for a rejected upload, so the Rejected tab is kept in the browser's local storage. It is a per-browser history: it is not shared between browsers, and uploads made with `arctl` do not appear in it. Dismiss an entry with its X, or upload a passing version of the same agent and tag to clear it.
## Profile file

`AGENT_REGISTRY_COMPLIANCE_PROFILE` is a path to a YAML file with the same shape as [pkg/compliance/profiles/agent-standard-v2.yaml](../pkg/compliance/profiles/agent-standard-v2.yaml). A file may drop rules, change descriptions, and change framework ids. The description is the text shown in each check's dropdown. Rule ids must match an implementation in `pkg/compliance`. An unknown id fails server startup when enforcement is on.

## Declaring an agent

```yaml
apiVersion: ar.dev/v1alpha1
kind: Agent
metadata:
  name: support-bot
  tag: "1.0.0"
spec:
  source:
    image: ghcr.io/acme/support-bot@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
  skills:
    - name: search
      tag: "1.2.0"
  standard:
    owner: platform-team
    domains: [customer-support]
    oasfSkills: [natural-language-processing/dialogue]
    license: Apache-2.0
    documentationUrl: https://example.com/support-bot
    intendedUse: Answer product questions from the public docs.
    riskTier: low
    dataClassification: internal
```

High-risk agents also set `humanOversight` and list `eval-report` and `model-card` attestations with sha256 digests (check 5). A registry admin approves each digest before a deployment of that agent can proceed.
