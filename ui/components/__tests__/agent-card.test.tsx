import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, it, expect, vi } from "vitest"
import { AgentCard } from "../agent-card"
import type { AgentResponse } from "@/lib/admin-api"

const mockAgent: AgentResponse = {
  agent: {
    name: "test-agent",
    description: "A test agent for unit testing",
    tag: "1.0.0",
    source: {
      image: "registry.example.com/test-agent:latest",
    },
  },
  _meta: {
    "io.modelcontextprotocol.registry/official": {
      publishedAt: "2025-01-15T00:00:00Z",
      updatedAt: "2025-01-15T00:00:00Z",
      status: "active",
      isLatest: true,
    },
  },
}

describe("AgentCard", () => {
  it("renders agent name and description", () => {
    render(<AgentCard agent={mockAgent} />)
    expect(screen.getByText("test-agent")).toBeInTheDocument()
    expect(screen.getByText("A test agent for unit testing")).toBeInTheDocument()
  })

  it("shows a compliance badge when the agent has been evaluated", () => {
    render(<AgentCard agent={{
      ...mockAgent,
      agent: {
        ...mockAgent.agent,
        compliance: { passed: false, profile: "agent-standard/v1", results: [{ id: "owner-declared", status: "fail", message: "spec.standard.owner is required" }] },
      },
    }} />)
    expect(screen.getByText("Fails standard")).toBeInTheDocument()
  })

  it("renders tag", () => {
    render(<AgentCard agent={mockAgent} />)
    expect(screen.getByText("1.0.0")).toBeInTheDocument()
  })

  it("calls onClick when card is clicked", async () => {
    const onClick = vi.fn()
    render(<AgentCard agent={mockAgent} onClick={onClick} />)
    await userEvent.click(screen.getByText("test-agent"))
    expect(onClick).toHaveBeenCalledOnce()
  })

  it("does not render a delete button by default", () => {
    render(<AgentCard agent={mockAgent} onDelete={vi.fn()} />)
    expect(screen.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument()
  })

  it("calls onDelete without triggering onClick", async () => {
    const onDelete = vi.fn()
    const onClick = vi.fn()
    render(<AgentCard agent={mockAgent} showDelete onDelete={onDelete} onClick={onClick} />)
    await userEvent.click(screen.getByRole("button", { name: "Delete test-agent" }))
    expect(onDelete).toHaveBeenCalledWith(mockAgent)
    expect(onClick).not.toHaveBeenCalled()
  })

  it("renders without optional fields", () => {
    const minimalAgent: AgentResponse = {
      agent: {
        name: "minimal-agent",
        description: "",
        tag: "0.1.0",
      },
      _meta: {},
    }
    render(<AgentCard agent={minimalAgent} />)
    expect(screen.getByText("minimal-agent")).toBeInTheDocument()
  })
})
