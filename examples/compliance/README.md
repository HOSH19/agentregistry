# Compliance sample agents

Each folder is a complete agent project you can drop into **Add agent**. One
passes all five upload checks of `agent-standard/v2`. Each `fail-*` folder
fails exactly one check, so there is one folder per check. The folder names come
from an earlier version of the profile; the table shows which check each one
trips now.

| Folder | Fails | What is wrong |
| --- | --- | --- |
| `pass-all-criteria` | none | Passes all five checks, registers |
| `fail-owner-declared` | 1. `identity` | no owner is named |
| `fail-risk-tier-set` | 2. `classification` | no risk tier is declared |
| `fail-image-digest-pinned` | 3. `pinned-image` | the image uses a tag, not an `@sha256:` digest |
| `fail-refs-pinned` | 4. `pinned-dependencies` | a skill ref has no tag |
| `fail-high-risk-oversight` | 5. `high-risk-safeguards` | high risk, but no human oversight declared |

Every `fail-*` folder is rejected on upload.

`model-ref-present` and `high-risk-evidence` are not covered by a folder. They
are checked when an agent is deployed, not on upload.
In the UI, a rejected folder never reaches the build step: the checks run when
the folder loads, and the dialog offers **Move to Rejected**. The sample
images are already built and digest-pinned, so uncheck **Build and push image**
before registering a passing sample, because the build rejects digest
references.
Start the local stack with enforcement on:

```bash
docker compose -f docker/docker-compose.yml -f docker/docker-compose.compliance.yml up -d --wait --no-build
```