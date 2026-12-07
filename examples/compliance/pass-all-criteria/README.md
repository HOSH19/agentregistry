# pass-all-criteria

Passes all five upload checks in `agent-standard/v2`.

**Expected result:** Registers. All five checks are ticked. `model-ref-present` is listed under **Checked at deploy**, because it is only checked when the agent is deployed.

The folder holds a working Google ADK support agent (`pass_all_criteria/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/pass-all-criteria:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.