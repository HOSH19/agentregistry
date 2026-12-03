/** Tests that ComplianceReport shows pass, fail, and deploy-time criteria in plain language. */

import { render, screen } from "@testing-library/react"
import { describe, it, expect } from "vitest"
import { ComplianceReport } from "../compliance-report"

const disclaimer = "This report checks declared metadata. It does not prove the agent is safe."

describe("ComplianceReport", () => {
  it("shows a tick and the criterion in plain language when a rule passes", () => {
    render(<ComplianceReport compliance={{
      passed: true,
      profile: "agent-standard/v1",
      disclaimer,
      results: [{
        id: "owner-declared",
        description: "A responsible owner is named.",
        status: "pass",
        message: "owner is platform-team",
        frameworks: ["NIST-AI-RMF:GOVERN-1.1"],
      }],
    }} standard={{ owner: "platform-team", riskTier: "low", intendedUse: "Answer product questions." }} />)

    expect(screen.getByText("Meets the standard")).toBeInTheDocument()
    expect(screen.getByText("A responsible owner is named.")).toBeInTheDocument()
    expect(screen.queryByText("owner is platform-team")).not.toBeInTheDocument()
    expect(screen.queryByText("NIST AI RMF GOVERN-1.1")).not.toBeInTheDocument()
    expect(screen.getByText("platform-team")).toBeInTheDocument()
    expect(screen.getByText("Answer product questions.")).toBeInTheDocument()
    expect(screen.getAllByText("Pass").length).toBeGreaterThan(0)
    expect(screen.queryByText("Fail")).not.toBeInTheDocument()
  })

  it("shows a cross for each failed criterion", () => {
    render(<ComplianceReport compliance={{
      passed: false,
      profile: "agent-standard/v1",
      results: [
        { id: "metadata-complete", description: "Description fields are present.", status: "fail", message: "spec.standard is required" },
        { id: "model-ref-present", description: "A model is named before deploy.", status: "skip", message: "checked when the agent is deployed" },
      ],
    }} />)

    expect(screen.getByText("Does not meet the standard")).toBeInTheDocument()
    expect(screen.getByText("agent-standard/v1 · 0 passed · 1 failed · 1 checked at deploy")).toBeInTheDocument()
    expect(screen.getByText("Description fields are present.")).toBeInTheDocument()
    expect(screen.queryByText("spec.standard is required")).not.toBeInTheDocument()
    expect(screen.queryByText("checked when the agent is deployed")).not.toBeInTheDocument()
    expect(screen.getAllByText("Fail").length).toBeGreaterThan(0)
    expect(screen.getByText("Checked at deploy")).toBeInTheDocument()
  })
})
