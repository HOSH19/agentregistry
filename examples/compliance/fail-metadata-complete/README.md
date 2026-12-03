# fail-metadata-complete

Fails `metadata-complete`: spec.standard has an owner, risk tier and data classification, but no domains, skills, license, documentation URL or intended use.

**Expected result:** Rejected on upload with a compliance error naming `metadata-complete`.

The folder holds a working Google ADK support agent (`fail_metadata_complete/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-metadata-complete:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.