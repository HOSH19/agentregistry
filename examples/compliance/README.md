# Compliance sample agents

Each folder is a complete agent project you can drop into **Add agent**. One
passes `agent-standard/v1`. Each `fail-*` folder breaks exactly one
criterion, named in the folder.

| Folder | Fails | Result |
| --- | --- | --- |
| `pass-all-criteria` | none | Registers, meets standard |
| `fail-metadata-complete` | `metadata-complete` | Rejected on upload |
| `fail-owner-declared` | `owner-declared` | Rejected on upload |
| `fail-risk-tier-set` | `risk-tier-set` | Rejected on upload |
| `fail-data-classification-set` | `data-classification-set` | Rejected on upload |
| `fail-image-digest-pinned` | `image-digest-pinned` | Rejected on upload |
| `fail-refs-pinned` | `refs-pinned` | Rejected on upload |
| `fail-high-risk-oversight` | `high-risk-oversight` | Registers, fails standard |
| `fail-high-risk-evidence` | `high-risk-evidence` | Registers, fails standard |

`model-ref-present` is not covered by a folder. It is checked when an agent is
deployed, and fails when the deployment sets no `spec.modelRef`.

Start the local stack with enforcement on:

```bash
docker compose -f docker/docker-compose.yml -f docker/docker-compose.compliance.yml up -d --wait --no-build
```