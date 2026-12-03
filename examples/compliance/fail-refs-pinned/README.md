# fail-refs-pinned

Fails `refs-pinned`: the declarations are complete, but spec.skills references a skill without naming a tag.

**Expected result:** Rejected on upload with a compliance error naming `refs-pinned`. The skill must exist first, otherwise the upload fails earlier on the missing reference: apply `prerequisite-skill.yaml` in this folder with `arctl apply -f prerequisite-skill.yaml`.

The folder holds a working Google ADK support agent (`fail_refs_pinned/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-refs-pinned:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.