/** Tests the rejected-upload card and detail view, including dismiss and fallback behavior. */

import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { RejectedUploadCard, RejectedUploadDetail } from "../rejected-upload"
import type { RejectedUpload } from "@/lib/rejected-uploads"

const upload: RejectedUpload = {
  id: "default/fail-identity:1.0.0",
  name: "fail-identity",
  namespace: "default",
  tag: "1.0.0",
  description: "Missing an owner.",
  rejectedAt: "2026-12-03T06:00:00Z",
  error: "compliance: [identity] spec.standard.owner is required",
  resource: { apiVersion: "ar.dev/v1alpha1", kind: "Agent", metadata: { name: "fail-identity" } },
  compliance: {
    profile: "agent-standard/v2",
    passed: false,
    results: [
      { id: "identity", description: "A responsible owner is named.", gate: "apply", severity: "error", status: "fail", message: "spec.standard.owner is required" },
      { id: "classification", description: "A risk tier is declared.", gate: "apply", severity: "error", status: "pass" },
    ],
  },
}

describe("RejectedUploadCard", () => {
  it("shows the agent and how many checks failed", () => {
    render(<RejectedUploadCard upload={upload} onClick={vi.fn()} onDismiss={vi.fn()} />)
    expect(screen.getByText("fail-identity")).toBeInTheDocument()
    expect(screen.getByText("Rejected: 1 check failed")).toBeInTheDocument()
  })

  it("shows a plain label for a record saved without its manifest", () => {
    render(<RejectedUploadCard upload={{ ...upload, resource: undefined }} onClick={vi.fn()} onDismiss={vi.fn()} />)
    expect(screen.getByText("Rejected")).toBeInTheDocument()
  })

  it("falls back to a plain label without a report", () => {
    render(<RejectedUploadCard upload={{ ...upload, compliance: undefined }} onClick={vi.fn()} onDismiss={vi.fn()} />)
    expect(screen.getByText("Rejected")).toBeInTheDocument()
  })

  it("dismisses without opening the detail", async () => {
    const onClick = vi.fn()
    const onDismiss = vi.fn()
    render(<RejectedUploadCard upload={upload} onClick={onClick} onDismiss={onDismiss} />)
    await userEvent.click(screen.getByRole("button", { name: "Dismiss fail-identity" }))
    expect(onDismiss).toHaveBeenCalledOnce()
    expect(onClick).not.toHaveBeenCalled()
  })

  it("opens the detail when the card is clicked", async () => {
    const onClick = vi.fn()
    render(<RejectedUploadCard upload={upload} onClick={onClick} onDismiss={vi.fn()} />)
    await userEvent.click(screen.getByText("fail-identity"))
    expect(onClick).toHaveBeenCalledOnce()
  })
})

describe("RejectedUploadDetail", () => {
  it("lists every check with a tick or cross, and opens the failed one", () => {
    render(<RejectedUploadDetail upload={upload} />)
    expect(screen.getByText("Not added to the registry")).toBeInTheDocument()
    expect(screen.getByText("Rejected: does not meet the standard")).toBeInTheDocument()
    expect(screen.getByText("A responsible owner is named.")).toBeInTheDocument()
    expect(screen.getByText("spec.standard.owner is required")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /Classification/ })).toHaveAttribute("aria-expanded", "false")
    expect(screen.getAllByText("Fail").length).toBeGreaterThan(0)
    expect(screen.getByText("Pass")).toBeInTheDocument()
  })

  it("shows a note, not the old report, for a record saved without its manifest", () => {
    render(<RejectedUploadDetail upload={{ ...upload, resource: undefined }} />)
    expect(screen.getByText(upload.error)).toBeInTheDocument()
    expect(screen.getByTestId("rejected-outdated")).toHaveTextContent(/earlier version of the checks/i)
    expect(screen.queryByRole("button", { name: /Identity/ })).not.toBeInTheDocument()
    expect(screen.queryByText("Rejected: does not meet the standard")).not.toBeInTheDocument()
  })

  it("shows the server error when the checks list is unavailable", () => {
    render(<RejectedUploadDetail upload={{ ...upload, compliance: undefined }} />)
    expect(screen.getByText(upload.error)).toBeInTheDocument()
  })
})
