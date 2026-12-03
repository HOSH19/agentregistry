# fail-data-classification-set

Fails `data-classification-set`: every other declaration is present, but no data classification is set.

**Expected result:** Rejected on upload with a compliance error naming `data-classification-set`.

The folder holds a working Google ADK support agent (`fail_data_classification_set/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-data-classification-set:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.