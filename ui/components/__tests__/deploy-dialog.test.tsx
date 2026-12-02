import { beforeEach, describe, expect, it, vi } from "vitest"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { DeployDialog } from "@/components/deploy-dialog"
import type { AgentResponse } from "@/lib/admin-api"

const deployServer = vi.fn()
vi.mock("@/lib/admin-api", () => ({
  deployServer: (...args: unknown[]) => deployServer(...args),
}))

const agent = { agent: { name: "unitbot", tag: "latest" } } as unknown as AgentResponse

function renderDialog() {
  return render(<DeployDialog open onOpenChange={() => {}} agent={agent} />)
}

function type(label: RegExp | string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function lastEnv(): Record<string, string> {
  const call = deployServer.mock.calls.at(-1)?.[0] as { body: { env: Record<string, string> } }
  return call.body.env
}

beforeEach(() => {
  deployServer.mockReset()
  deployServer.mockResolvedValue({})
})

describe("DeployDialog environment variables", () => {
  it("sends variables added with the + button", async () => {
    renderDialog()
    type("Runtime", "local-kagent")
    type("Variable name", "OPENAI_API_KEY")
    type("Variable value", "sk-added")
    fireEvent.click(screen.getByRole("button", { name: /add variable/i }))
    fireEvent.click(screen.getByRole("button", { name: /^deploy agent$/i }))

    await waitFor(() => expect(deployServer).toHaveBeenCalledTimes(1))
    expect(lastEnv()).toEqual({ OPENAI_API_KEY: "sk-added" })
  })

  it("includes a variable that was typed but not added yet", async () => {
    renderDialog()
    type("Runtime", "local-kagent")
    type("Variable name", "OPENAI_API_KEY")
    type("Variable value", "sk-pending")
    fireEvent.click(screen.getByRole("button", { name: /^deploy agent$/i }))

    await waitFor(() => expect(deployServer).toHaveBeenCalledTimes(1))
    expect(lastEnv()).toEqual({ OPENAI_API_KEY: "sk-pending" })
  })

  it("merges an added variable with a pending one", async () => {
    renderDialog()
    type("Runtime", "local-kagent")
    type("Variable name", "A")
    type("Variable value", "1")
    fireEvent.click(screen.getByRole("button", { name: /add variable/i }))
    type("Variable name", "B")
    type("Variable value", "2")
    fireEvent.click(screen.getByRole("button", { name: /^deploy agent$/i }))

    await waitFor(() => expect(deployServer).toHaveBeenCalledTimes(1))
    expect(lastEnv()).toEqual({ A: "1", B: "2" })
  })

  it("refuses to deploy when only half a variable is filled in", async () => {
    renderDialog()
    type("Runtime", "local-kagent")
    type("Variable name", "OPENAI_API_KEY")
    fireEvent.click(screen.getByRole("button", { name: /^deploy agent$/i }))

    expect(await screen.findByRole("alert")).toHaveTextContent(/finish the environment variable/i)
    expect(deployServer).not.toHaveBeenCalled()
  })

  it("sends an empty env when nothing was entered", async () => {
    renderDialog()
    type("Runtime", "local-kagent")
    fireEvent.click(screen.getByRole("button", { name: /^deploy agent$/i }))

    await waitFor(() => expect(deployServer).toHaveBeenCalledTimes(1))
    expect(lastEnv()).toEqual({})
  })
})
