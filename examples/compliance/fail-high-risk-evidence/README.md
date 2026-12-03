# fail-high-risk-evidence

Fails `high-risk-evidence`: the agent is high risk and declares human oversight, and names an eval-report and a model-card digest, but a registry admin has not approved either digest.

**Expected result:** Registers, because this check runs at deploy time, but shows **Fails standard** with `high-risk-evidence` crossed. Deploying it is blocked until an admin approves both digests.

The folder holds a working Google ADK support agent (`fail_high_risk_evidence/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-high-risk-evidence:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.