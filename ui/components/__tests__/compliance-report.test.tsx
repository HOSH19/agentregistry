/** Tests that ComplianceReport shows the upload checks with dropdowns, plus deploy-time items. */

import { fireEvent, render, screen, within } from "@testing-library/react"
import { describe, it, expect } from "vitest"
import { ComplianceReport } from "../compliance-report"

const disclaimer = "This report checks declared metadata. It does not prove the agent is safe."

describe("ComplianceReport", () => {
  it("shows a tick and a dropdown with the explanation when a check passes", () => {
    render(<ComplianceReport compliance={{
      passed: true,
      profile: "agent-standard/v2",
      disclaimer,
      results: [{
        id: "identity",
        description: "Someone is accountable for the agent.",
        gate: "apply",
        severity: "error",
        status: "pass",
        message: "owner is platform-team",
      }],
    }} standard={{ owner: "platform-team", riskTier: "low", intendedUse: "Answer product questions." }} />)

    expect(screen.getByText("Meets the standard")).toBeInTheDocument()
    expect(screen.getByText("agent-standard/v2 · 1 of 1 checks passed")).toBeInTheDocument()
    const toggle = screen.getByRole("button", { name: /Identity/ })
    expect(toggle).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByText("Someone is accountable for the agent.")).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByText("Someone is accountable for the agent.")).toBeInTheDocument()
    expect(screen.getByText("owner is platform-team")).toBeInTheDocument()
    expect(screen.getByText("platform-team")).toBeInTheDocument()
    expect(screen.getByText("Answer product questions.")).toBeInTheDocument()
    expect(screen.getAllByText("Pass").length).toBeGreaterThan(0)
    expect(screen.queryByText("Fail")).not.toBeInTheDocument()
  })

  it("opens a failed check and shows the problem", () => {
    render(<ComplianceReport compliance={{
      passed: false,
      profile: "agent-standard/v2",
      results: [
        { id: "identity", description: "Someone is accountable for the agent.", gate: "apply", severity: "error", status: "fail", message: "spec.standard.owner is required" },
        { id: "model-ref-present", description: "A model is named.", gate: "deploy", severity: "error", status: "skip", message: "checked when the agent is deployed" },
      ],
    }} />)

    expect(screen.getByText("Does not meet the standard")).toBeInTheDocument()
    expect(screen.getByText("agent-standard/v2 · 0 of 1 checks passed · 1 checked at deploy")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /Identity/ })).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByText("Problem:")).toBeInTheDocument()
    expect(screen.getByText("spec.standard.owner is required")).toBeInTheDocument()
    expect(screen.getAllByText("Fail").length).toBeGreaterThan(0)
    // Deploy-time items are listed inside the check's dropdown, not as a check of their own.
    expect(screen.getByText("Checked at deploy")).toBeInTheDocument()
    expect(screen.getByText("Model reference.")).toBeInTheDocument()
  })

  it("says the upload checks passed when only deploy checks are open", () => {
    render(<ComplianceReport compliance={{
      passed: false,
      profile: "agent-standard/v2",
      results: [
        { id: "identity", description: "Someone is accountable.", gate: "apply", severity: "error", status: "pass" },
        { id: "high-risk-evidence", description: "Evidence is approved.", gate: "deploy", severity: "error", status: "fail", message: "not approved" },
      ],
    }} />)
    expect(screen.getByText("Upload checks passed; deploy checks are still open")).toBeInTheDocument()
  })

  it("judges only the upload checks in the upload scope", () => {
    render(<ComplianceReport scope="upload" compliance={{
      passed: false,
      profile: "agent-standard/v2",
      results: [
        { id: "identity", description: "Someone is accountable.", gate: "apply", severity: "error", status: "pass" },
        { id: "high-risk-evidence", description: "Evidence is approved.", gate: "deploy", severity: "error", status: "fail", message: "not approved" },
      ],
    }} />)
    expect(screen.getByText("Passes the upload checks")).toBeInTheDocument()
  })

  it("splits the checks into declarations and file structure", () => {
    render(<ComplianceReport compliance={{
      passed: false,
      profile: "agent-standard/v2",
      results: [
        { id: "identity", description: "Someone is accountable.", gate: "apply", severity: "error", status: "pass" },
        { id: "classification", description: "Risk is declared.", gate: "apply", severity: "error", status: "pass" },
        { id: "pinned-image", description: "The image is pinned.", gate: "apply", severity: "error", status: "fail", message: "no digest" },
        { id: "pinned-dependencies", description: "Refs name a tag.", gate: "apply", severity: "error", status: "pass" },
        { id: "high-risk-safeguards", description: "Oversight is declared.", gate: "apply", severity: "error", status: "pass" },
      ],
    }} />)

    const declared = screen.getByRole("list", { name: "Declarations" })
    const structure = screen.getByRole("list", { name: "File structure" })
    expect(within(declared).getByRole("button", { name: /Identity/ })).toBeInTheDocument()
    expect(within(declared).getByRole("button", { name: /Classification/ })).toBeInTheDocument()
    expect(within(declared).getByRole("button", { name: /High-risk safeguards/ })).toBeInTheDocument()
    expect(within(declared).queryByRole("button", { name: /Pinned/ })).not.toBeInTheDocument()
    expect(within(structure).getByRole("button", { name: /Pinned image/ })).toBeInTheDocument()
    expect(within(structure).getByRole("button", { name: /Pinned dependencies/ })).toBeInTheDocument()
    expect(screen.getByText("agent-standard/v2 · 4 of 5 checks passed")).toBeInTheDocument()
  })

  it("omits a group that has no checks", () => {
    render(<ComplianceReport compliance={{
      passed: true,
      profile: "agent-standard/v2",
      results: [{ id: "identity", description: "Someone is accountable.", gate: "apply", severity: "error", status: "pass" }],
    }} />)
    expect(screen.getByRole("list", { name: "Declarations" })).toBeInTheDocument()
    expect(screen.queryByRole("list", { name: "File structure" })).not.toBeInTheDocument()
  })

  it("labels a refused upload as rejected", () => {
    render(<ComplianceReport rejected compliance={{
      passed: false,
      results: [{ id: "identity", description: "Someone is accountable.", gate: "apply", severity: "error", status: "fail", message: "owner is required" }],
    }} />)
    expect(screen.getByText("Rejected: does not meet the standard")).toBeInTheDocument()
  })
})
