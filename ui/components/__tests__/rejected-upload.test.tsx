/** Tests the rejected-upload card and detail view, including dismiss and fallback behavior. */

import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { RejectedUploadCard, RejectedUploadDetail } from "../rejected-upload"
import type { RejectedUpload } from "@/lib/rejected-uploads"

const upload: RejectedUpload = {
  id: "default/fail-owner-declared:1.0.0",
  name: "fail-owner-declared",
  namespace: "default",
  tag: "1.0.0",
  description: "Missing an owner.",
  rejectedAt: "2026-12-03T06:00:00Z",
  error: "compliance: [owner-declared] spec.standard.owner is required",
  compliance: {
    profile: "agent-standard/v1",
    passed: false,
    results: [
      { id: "owner-declared", description: "A responsible owner is named.", status: "fail" },
      { id: "risk-tier-set", description: "A risk tier is declared.", status: "pass" },
    ],
  },
}

describe("RejectedUploadCard", () => {
  it("shows the agent and how many criteria failed", () => {
    render(<RejectedUploadCard upload={upload} onClick={vi.fn()} onDismiss={vi.fn()} />)
    expect(screen.getByText("fail-owner-declared")).toBeInTheDocument()
    expect(screen.getByText("Rejected: 1 criterion failed")).toBeInTheDocument()
  })

  it("falls back to a plain label without a report", () => {
    render(<RejectedUploadCard upload={{ ...upload, compliance: undefined }} onClick={vi.fn()} onDismiss={vi.fn()} />)
    expect(screen.getByText("Rejected")).toBeInTheDocument()
  })

  it("dismisses without opening the detail", async () => {
    const onClick = vi.fn()
    const onDismiss = vi.fn()
    render(<RejectedUploadCard upload={upload} onClick={onClick} onDismiss={onDismiss} />)
    await userEvent.click(screen.getByRole("button", { name: "Dismiss fail-owner-declared" }))
    expect(onDismiss).toHaveBeenCalledOnce()
    expect(onClick).not.toHaveBeenCalled()
  })

  it("opens the detail when the card is clicked", async () => {
    const onClick = vi.fn()
    render(<RejectedUploadCard upload={upload} onClick={onClick} onDismiss={vi.fn()} />)
    await userEvent.click(screen.getByText("fail-owner-declared"))
    expect(onClick).toHaveBeenCalledOnce()
  })
})

describe("RejectedUploadDetail", () => {
  it("lists every criterion with a tick or cross", () => {
    render(<RejectedUploadDetail upload={upload} />)
    expect(screen.getByText("Not added to the registry")).toBeInTheDocument()
    expect(screen.getByText("Rejected: does not meet the standard")).toBeInTheDocument()
    expect(screen.getByText("A responsible owner is named.")).toBeInTheDocument()
    expect(screen.getByText("A risk tier is declared.")).toBeInTheDocument()
    expect(screen.getAllByText("Fail").length).toBeGreaterThan(0)
    expect(screen.getByText("Pass")).toBeInTheDocument()
  })

  it("shows the server error when the criteria list is unavailable", () => {
    render(<RejectedUploadDetail upload={{ ...upload, compliance: undefined }} />)
    expect(screen.getByText(upload.error)).toBeInTheDocument()
  })
})
