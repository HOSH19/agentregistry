# fail-risk-tier-set

Fails check 2, `classification`: every other declaration is present, but no risk tier is set.

**Expected result:** Rejected on upload. The preview shows **Classification** crossed, and the agent is never built or registered.

The folder holds a working Google ADK support agent (`fail_risk_tier_set/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-risk-tier-set:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.