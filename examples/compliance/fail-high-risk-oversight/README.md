# fail-high-risk-oversight

Fails check 5, `high-risk-safeguards`: the agent is declared high risk but says nothing about human oversight. Its attestation digests are declared but not yet approved, which is a deploy-time rule and not an upload check.

**Expected result:** Rejected on upload. The preview shows **High-risk safeguards** crossed, and the agent is never built or registered.

The folder holds a working Google ADK support agent (`fail_high_risk_oversight/agent.py`) on the
Kagent ADK base image. It needs `OPENAI_API_KEY` at runtime. The image named
in `agent.yaml` was built from this folder with:

```bash
docker build -t localhost:5001/fail-high-risk-oversight:1.0.0 .
```

Drop this folder into **Add agent** in the registry UI. The image is already
pushed, so leave "Build and push image" off or unavailable.