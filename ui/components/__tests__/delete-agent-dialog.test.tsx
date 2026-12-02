import { beforeEach, describe, expect, it, vi } from "vitest"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { DeleteAgentDialog, type DeletableAgent } from "@/components/delete-agent-dialog"
import type { AgentResponse } from "@/lib/admin-api"

const deleteAgent = vi.fn()
vi.mock("@/lib/admin-api", () => ({
  deleteAgent: (...args: unknown[]) => deleteAgent(...args),
}))

function agentTag(tag: string, namespace?: string): AgentResponse {
  return { agent: { name: "unitbot", tag, namespace } } as unknown as AgentResponse
}

function grouped(tags: string[], namespace?: string): DeletableAgent {
  const all = tags.map((t) => agentTag(t, namespace))
  return { ...all[0], allTags: all }
}

function renderDialog(agent: DeletableAgent | null) {
  const onOpenChange = vi.fn()
  const onDeleted = vi.fn()
  render(<DeleteAgentDialog agent={agent} onOpenChange={onOpenChange} onDeleted={onDeleted} />)
  return { onOpenChange, onDeleted }
}

const confirmButton = () => screen.getByRole("button", { name: /^delete$/i })

beforeEach(() => {
  deleteAgent.mockReset()
  deleteAgent.mockResolvedValue({})
})

describe("DeleteAgentDialog", () => {
  it("renders nothing when no agent is selected", () => {
    renderDialog(null)
    expect(screen.queryByText(/delete agent/i)).not.toBeInTheDocument()
  })

  it("names the agent and the number of versions", () => {
    renderDialog(grouped(["1.0.0", "1.1.0"]))
    expect(screen.getByText("unitbot")).toBeInTheDocument()
    expect(screen.getByText(/2 versions/)).toBeInTheDocument()
    expect(screen.getByText(/deployments of this agent keep running/i)).toBeInTheDocument()
  })

  it("deletes every tag, then reports and closes", async () => {
    const { onDeleted, onOpenChange } = renderDialog(grouped(["1.0.0", "latest"]))
    fireEvent.click(confirmButton())

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(deleteAgent).toHaveBeenCalledTimes(2)
    expect(deleteAgent.mock.calls.map((c) => (c[0] as { path: { tag: string } }).path.tag)).toEqual([
      "1.0.0",
      "latest",
    ])
    expect(deleteAgent.mock.calls[0][0]).toMatchObject({ path: { name: "unitbot" }, throwOnError: true })
    expect(onDeleted).toHaveBeenCalledTimes(1)
  })

  it("deletes just the shown tag when no tag list is given", async () => {
    const { onOpenChange } = renderDialog(agentTag("only"))
    fireEvent.click(confirmButton())
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(deleteAgent).toHaveBeenCalledTimes(1)
  })

  it("passes a non-default namespace and omits the default one", async () => {
    const custom = renderDialog(grouped(["1"], "team-a"))
    fireEvent.click(confirmButton())
    await waitFor(() => expect(custom.onOpenChange).toHaveBeenCalled())
    expect(deleteAgent.mock.calls[0][0]).toMatchObject({ query: { namespace: "team-a" } })
  })

  it("shows the server error and stays open when everything fails", async () => {
    deleteAgent.mockRejectedValue({ title: "Forbidden", detail: "not allowed to delete agents" })
    const { onDeleted, onOpenChange } = renderDialog(grouped(["1.0.0"]))
    fireEvent.click(confirmButton())

    expect(await screen.findByRole("alert")).toHaveTextContent(/could not delete the agent: not allowed to delete agents/i)
    expect(onDeleted).not.toHaveBeenCalled()
    expect(onOpenChange).not.toHaveBeenCalled()
  })

  it("refreshes after a partial failure and names the tag that failed", async () => {
    deleteAgent.mockResolvedValueOnce({}).mockRejectedValueOnce({ detail: "boom" })
    const { onDeleted, onOpenChange } = renderDialog(grouped(["1.0.0", "2.0.0"]))
    fireEvent.click(confirmButton())

    expect(await screen.findByRole("alert")).toHaveTextContent(/could not delete tag 2\.0\.0: boom/i)
    expect(onDeleted).toHaveBeenCalledTimes(1)
    expect(onOpenChange).not.toHaveBeenCalled()
  })

  it("cancel closes without deleting", () => {
    const { onOpenChange } = renderDialog(grouped(["1.0.0"]))
    fireEvent.click(screen.getByRole("button", { name: /cancel/i }))
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(deleteAgent).not.toHaveBeenCalled()
  })
})
