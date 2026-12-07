# AgentRegistry

This tree is a fork of [agentregistry](https://github.com/agentregistry-dev/agentregistry) (Apache-2.0). The upstream project is a registry for MCP servers, agents, skills, and prompts.

This fork adds a registry-wide agent compliance standard, `agent-standard/v2`. It is independent of the SDK that built the agent. It checks OASF-style description fields (owner, domains, skill ids, license, documentation, intended use) and governance declarations (risk tier, data classification, human oversight, evidence digests). Rules map to NIST AI RMF, ISO/IEC 42001, the EU AI Act, and the OWASP Top 10 for Agentic Applications. The report does not certify that an agent is safe or legal.

Enforcement is off unless `AGENT_REGISTRY_COMPLIANCE_ENABLED=true`. The local override [`docker/docker-compose.compliance.yml`](docker/docker-compose.compliance.yml) turns it on. Apply-gate failures reject the upload. Deploy-gate rules (human oversight, evidence approval, deployment `modelRef`) are evaluated again at deploy. The catalog UI checks the manifest before register and sends any failed criterion to a Rejected tab kept in the browser. `arctl apply` still registers an agent that only fails deploy-time rules.

- [docs/compliance.md](docs/compliance.md)
- [pkg/compliance/profiles/agent-standard-v2.yaml](pkg/compliance/profiles/agent-standard-v2.yaml)
- [examples/compliance/](examples/compliance/)
- `POST /v0/compliance/check`
- `arctl check -f agent.yaml`

Local stack (UI at http://localhost:12121):

```bash
VERSION=local DOCKER_REGISTRY=localhost:5001 docker compose -f docker/docker-compose.yml -f docker/docker-compose.compliance.yml up -d --wait --no-build
```

Install, CLI, and deployment of the original product: [upstream README](https://github.com/agentregistry-dev/agentregistry/blob/main/README.md).
