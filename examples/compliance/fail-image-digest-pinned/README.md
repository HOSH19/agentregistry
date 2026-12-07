# fail-image-digest-pinned

Fails check 3, `pinned-image`: the declarations are complete, but spec.source.image uses a tag instead of an @sha256 digest.

**Expected result:** Rejected on upload. The preview shows **Pinned image** crossed, and the agent is never built or registered.

The folder holds a working Google ADK support agent (`fail_image_digest_pinned/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-image-digest-pinned:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.