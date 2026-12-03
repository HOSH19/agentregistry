# Agent compliance profile

`agent-standard/v1` is a registry policy for agents, independent of the SDK that built them. It checks an OASF-aligned description (owner, domains, skill ids, license, documentation, intended use) and a small set of governance declarations (risk tier, data classification, human oversight, evidence). Framework ids on each rule — NIST AI RMF, ISO/IEC 42001, the EU AI Act, and the OWASP Top 10 for Agentic Applications — name the control the check maps to.

The report does not prove an agent is safe, correct, or legally compliant. A passing rule means the declaration or pin the rule looks for was present.

## Rules

| Rule | Gate | Severity | What it checks |
| --- | --- | --- | --- |
| `metadata-complete` | apply | error | domains, OASF skill ids, license, documentation URL, intended use |
| `owner-declared` | apply | error | `spec.standard.owner` |
| `risk-tier-set` | apply | error | `low`, `medium`, or `high` |
| `data-classification-set` | apply | error | `spec.standard.dataClassification` |
| `image-digest-pinned` | apply | error | a container image, when set, uses `@sha256:` |
| `refs-pinned` | apply | error | skill, plugin, prompt, and MCP server refs name a tag |
| `refs-not-floating` | apply | warning | refs do not use the `latest` tag |
| `high-risk-oversight` | deploy | error | high-risk agents declare `humanOversight` |
| `high-risk-evidence` | deploy | error | high-risk agents have an approved `eval-report` and `model-card` digest |
| `model-ref-present` | deploy | error | the Deployment sets `spec.modelRef` |

Warnings are reported and do not block. A deploy-only rule that cannot be evaluated yet (no Deployment) is skipped and does not fail the agent-level report. The deploy gate evaluates it again.

## Enforcement

The feature is off unless `AGENT_REGISTRY_COMPLIANCE_ENABLED=true`.

- **Apply.** `POST /v0/apply` rejects an Agent that fails an apply-gate error. `?dryRun=true` returns the same failure without writing. Agents already stored are left alone until the next apply.
- **Status.** The compliance controller writes a `Compliant` condition and the rule results onto the agent. A profile version change re-evaluates stored agents.
- **Deploy.** The deployment controller sets `Ready=False` with reason `NonCompliant` and does not call the runtime adapter. A workload that was already running is not deleted.
- **Approval.** `POST /v0/agents/{name}/{tag}/compliance/approvals` records acceptance of an attestation digest. It is registry-admin only, and it returns 501 while enforcement is off. Re-applying an agent clears status, including approvals, because apply replaces the row's status.

`GET /v0/agents/{name}/{tag}/compliance` evaluates the stored agent and returns the report whether or not enforcement is on. `enforced` says which mode the server is in.

`POST /v0/compliance/check` evaluates a posted Agent manifest and stores nothing. A status in the body is ignored, so a caller cannot supply approvals.

`arctl check -f agent.yaml` runs the same profile locally, with no server. Rules that need a Deployment are skipped.

## UI

The catalog has two tabs. **Agents** lists what the registry accepted; each agent's detail panel shows one tick or cross per criterion. **Rejected** lists uploads that fail any criterion, including deploy-time rules such as human oversight and evidence. The upload dialog checks the manifest first and does not register it when a criterion fails; the dialog closes and shows a warning. The same thing happens when the server itself refuses the upload. `arctl apply` still registers an agent that only fails deploy-time rules.

The registry stores nothing for a rejected upload, so the Rejected tab is kept in the browser's local storage. It is a per-browser history: it is not shared between browsers, and uploads made with `arctl` do not appear in it. Dismiss an entry with its X, or upload a passing version of the same agent and tag to clear it.

## Profile file

`AGENT_REGISTRY_COMPLIANCE_PROFILE` is a path to a YAML file with the same shape as [pkg/compliance/profiles/agent-standard-v1.yaml](../pkg/compliance/profiles/agent-standard-v1.yaml). A file may drop rules, change descriptions, and change framework ids. Rule ids must match an implementation in `pkg/compliance`. An unknown id fails server startup when enforcement is on.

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

High-risk agents also set `humanOversight` and list `eval-report` and `model-card` attestations with sha256 digests. A registry admin approves each digest before a deployment of that agent can proceed.
