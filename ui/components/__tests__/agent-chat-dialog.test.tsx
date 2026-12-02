import { render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { AgentChatDialog, errorMessage } from "../agent-chat-dialog"
import type { FlatDeployment } from "@/lib/deployment-flat"

const chatWithDeployment = vi.fn()
vi.mock("@/lib/admin-api", () => ({
  chatWithDeployment: (...args: unknown[]) => chatWithDeployment(...args),
}))

const deployment = {
  id: "default/helloagent-dep",
  namespace: "default",
  name: "helloagent-dep",
  tag: "latest",
  serverName: "helloagent",
  resourceType: "agent",
  runtimeId: "kagent-rt",
  origin: "managed",
  status: "deployed",
} as FlatDeployment

function renderDialog(overrides: Partial<FlatDeployment> = {}, onClose = vi.fn()) {
  render(<AgentChatDialog deployment={{ ...deployment, ...overrides }} onClose={onClose} />)
  return { onClose }
}

async function send(user: ReturnType<typeof userEvent.setup>, text: string) {
  await user.type(screen.getByLabelText("Message"), text)
  await user.click(screen.getByRole("button", { name: /send/i }))
}

describe("AgentChatDialog", () => {
  beforeEach(() => {
    chatWithDeployment.mockReset()
  })

  it("shows the agent and an empty-state prompt", () => {
    renderDialog()
    expect(screen.getByText("Chat with helloagent")).toBeInTheDocument()
    expect(screen.getByText(/send a message to start/i)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /send/i })).toBeDisabled()
  })

  it("sends the message and renders the reply", async () => {
    chatWithDeployment.mockResolvedValue({ data: { reply: "Hello there!", contextId: "ctx-1" } })
    const user = userEvent.setup()
    renderDialog()

    await send(user, "hi")

    expect(await screen.findByText("Hello there!")).toBeInTheDocument()
    expect(screen.getByText("hi")).toBeInTheDocument()
    expect(chatWithDeployment).toHaveBeenCalledWith({
      throwOnError: true,
      path: { name: "helloagent-dep" },
      query: undefined,
      body: { message: "hi", contextId: undefined },
    })
    expect(screen.getByLabelText("Message")).toHaveValue("")
  })

  it("passes a non-default namespace as a query param", async () => {
    chatWithDeployment.mockResolvedValue({ data: { reply: "ok" } })
    const user = userEvent.setup()
    renderDialog({ namespace: "team-a" })

    await send(user, "hi")

    await screen.findByText("ok")
    expect(chatWithDeployment.mock.calls[0][0].query).toEqual({ namespace: "team-a" })
  })

  it("carries the context id into later turns", async () => {
    chatWithDeployment
      .mockResolvedValueOnce({ data: { reply: "first", contextId: "ctx-1" } })
      .mockResolvedValueOnce({ data: { reply: "second", contextId: "ctx-1" } })
    const user = userEvent.setup()
    renderDialog()

    await send(user, "one")
    await screen.findByText("first")
    await send(user, "two")
    await screen.findByText("second")

    expect(chatWithDeployment.mock.calls[1][0].body).toEqual({ message: "two", contextId: "ctx-1" })
  })

  it("sends on Enter but not on Shift+Enter", async () => {
    chatWithDeployment.mockResolvedValue({ data: { reply: "ok" } })
    const user = userEvent.setup()
    renderDialog()

    await user.type(screen.getByLabelText("Message"), "line one{Shift>}{Enter}{/Shift}line two")
    expect(chatWithDeployment).not.toHaveBeenCalled()
    expect(screen.getByLabelText("Message")).toHaveValue("line one\nline two")

    await user.type(screen.getByLabelText("Message"), "{Enter}")
    await screen.findByText("ok")
    expect(chatWithDeployment.mock.calls[0][0].body.message).toBe("line one\nline two")
  })

  it("shows the server's problem detail, rolls the turn back and keeps the draft", async () => {
    chatWithDeployment.mockRejectedValue({ title: "Conflict", status: 409, detail: 'deployment "helloagent-dep" is not ready' })
    const user = userEvent.setup()
    renderDialog()

    await send(user, "ping please")

    expect(await screen.findByRole("alert")).toHaveTextContent('deployment "helloagent-dep" is not ready')
    // The failed turn is removed from the transcript and restored to the input.
    expect(screen.getByTestId("chat-transcript").textContent).not.toContain("ping please")
    expect(screen.getByLabelText("Message")).toHaveValue("ping please")
  })

  it("clears the previous error on the next successful send", async () => {
    chatWithDeployment
      .mockRejectedValueOnce(new Error("boom"))
      .mockResolvedValueOnce({ data: { reply: "recovered" } })
    const user = userEvent.setup()
    renderDialog()

    await send(user, "hi")
    expect(await screen.findByRole("alert")).toHaveTextContent("boom")

    await user.click(screen.getByRole("button", { name: /send/i }))
    await screen.findByText("recovered")
    await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument())
  })

  it("does not send whitespace-only messages", async () => {
    const user = userEvent.setup()
    renderDialog()

    await user.type(screen.getByLabelText("Message"), "   ")

    expect(screen.getByRole("button", { name: /send/i })).toBeDisabled()
    expect(chatWithDeployment).not.toHaveBeenCalled()
  })

  it("calls onClose from the close button", async () => {
    const user = userEvent.setup()
    const { onClose } = renderDialog()

    await user.click(screen.getByRole("button", { name: /close/i }))

    expect(onClose).toHaveBeenCalledTimes(1)
  })
})

describe("errorMessage", () => {
  it.each([
    ["string", "plain failure", "plain failure"],
    ["Error", new Error("an error"), "an error"],
    ["problem detail", { title: "Bad Gateway", detail: "agent unreachable" }, "agent unreachable"],
    ["problem title only", { title: "Bad Gateway" }, "Bad Gateway"],
    ["unknown object", { foo: 1 }, "Failed to reach the agent"],
    ["undefined", undefined, "Failed to reach the agent"],
  ])("handles %s", (_name, input, want) => {
    expect(errorMessage(input)).toBe(want)
  })
})
