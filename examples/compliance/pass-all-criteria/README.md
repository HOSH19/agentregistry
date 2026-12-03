# pass-all-criteria

Meets every criterion in agent-standard/v1.

**Expected result:** Registers and shows **Meets standard**. Every criterion is ticked except `model-ref-present`, which is only checked when the agent is deployed.

The folder holds a working Google ADK support agent (`pass_all_criteria/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/pass-all-criteria:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.