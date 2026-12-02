import { describe, it, expect, vi, beforeEach } from "vitest"
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react"
import { AgentFolderDrop } from "@/components/agent-folder-drop"

const applyBatch = vi.fn()
vi.mock("@/lib/admin-api", () => ({
  applyBatch: (...args: unknown[]) => applyBatch(...args),
}))

const VALID = `apiVersion: ar.dev/v1alpha1
kind: Agent
metadata:
  name: helloagent
spec:
  description: A friendly sample agent
  source:
    image: localhost:5001/helloagent:latest
`

function fileEntry(name: string, content: string) {
  const file = new File([content], name)
  const text = vi.spyOn(file, "text")
  return {
    entry: { isFile: true, isDirectory: false, name, file: (ok: (f: File) => void) => ok(file) },
    text,
  }
}

function folderDrop(children: ReturnType<typeof fileEntry>[]) {
  let done = false
  const dir = {
    isFile: false,
    isDirectory: true,
    name: "helloagent",
    createReader: () => ({
      readEntries: (ok: (e: unknown[]) => void) => {
        const batch = done ? [] : children.map((c) => c.entry)
        done = true
        ok(batch)
      },
    }),
  }
  return { items: [{ kind: "file", webkitGetAsEntry: () => dir }], files: [] }
}

async function openAndDrop(dataTransfer: unknown) {
  fireEvent.click(screen.getByRole("button", { name: /add agent/i }))
  fireEvent.drop(screen.getByTestId("agent-folder-dropzone"), { dataTransfer })
}

beforeEach(() => {
  applyBatch.mockReset()
})

describe("AgentFolderDrop", () => {
  it("opens the dialog with a drop zone and folder chooser", () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    expect(screen.queryByText(/drag and drop your agent folder/i)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: /add agent/i }))
    expect(screen.getByText("Drag and drop your agent folder here")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Choose folder" })).toBeInTheDocument()
    expect(screen.getByTestId("agent-folder-dropzone")).toHaveAttribute("tabindex", "0")
    expect(screen.getByTestId("agent-folder-dropzone")).toHaveAccessibleName(/drop zone/i)
    expect(screen.getByTestId("agent-folder-input")).toHaveAttribute("webkitdirectory")
  })

  it("highlights the drop zone on drag over", () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    fireEvent.click(screen.getByRole("button", { name: /add agent/i }))
    const zone = screen.getByTestId("agent-folder-dropzone")
    fireEvent.dragOver(zone)
    expect(zone).toHaveAttribute("data-dragging", "true")
    fireEvent.dragLeave(zone)
    expect(zone).toHaveAttribute("data-dragging", "false")
  })

  it("shows a preview after a folder drop and never reads other files", async () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    const env = fileEntry(".env", "OPENAI_API_KEY=secret")
    await openAndDrop(folderDrop([env, fileEntry("agent.yaml", VALID)]))

    expect(await screen.findByText("helloagent")).toBeInTheDocument()
    expect(screen.getByText("A friendly sample agent")).toBeInTheDocument()
    expect(screen.getByText("localhost:5001/helloagent:latest")).toBeInTheDocument()
    expect(screen.getByText("default")).toBeInTheDocument()
    expect(screen.getByText(/image must already be built and pushed/i)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Register agent" })).toBeInTheDocument()
    expect(env.text).not.toHaveBeenCalled()
    expect(screen.queryByText(/secret/)).not.toBeInTheDocument()
  })

  it("registers via applyBatch and calls onRegistered", async () => {
    applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "created" }] } })
    const onRegistered = vi.fn()
    render(<AgentFolderDrop onRegistered={onRegistered} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
    fireEvent.click(await screen.findByRole("button", { name: "Register agent" }))

    expect(await screen.findByText("Registered helloagent")).toBeInTheDocument()
    expect(onRegistered).toHaveBeenCalledTimes(1)
    expect(applyBatch).toHaveBeenCalledTimes(1)
    const opts = applyBatch.mock.calls[0][0]
    expect(opts.throwOnError).toBe(true)
    expect(opts.body).toBeInstanceOf(Blob)
    expect(JSON.parse(await opts.body.text())).toEqual({
      apiVersion: "ar.dev/v1alpha1",
      kind: "Agent",
      metadata: { name: "helloagent" },
      spec: { description: "A friendly sample agent", source: { image: "localhost:5001/helloagent:latest" } },
    })
  })

  it("prevents double submit", async () => {
    let resolve!: (v: unknown) => void
    applyBatch.mockReturnValue(new Promise((r) => (resolve = r)))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
    const button = await screen.findByRole("button", { name: "Register agent" })
    fireEvent.click(button)
    fireEvent.click(button)
    expect(applyBatch).toHaveBeenCalledTimes(1)
    expect(screen.getByRole("button", { name: /registering/i })).toBeDisabled()
    await act(async () => resolve({ data: { results: [{ name: "x", status: "created" }] } }))
  })

  it("shows the server error and allows retry", async () => {
    applyBatch.mockRejectedValue({ title: "Conflict", detail: "agent helloagent already exists" })
    const onRegistered = vi.fn()
    render(<AgentFolderDrop onRegistered={onRegistered} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
    fireEvent.click(await screen.findByRole("button", { name: "Register agent" }))

    expect(await screen.findByRole("alert")).toHaveTextContent("agent helloagent already exists")
    expect(onRegistered).not.toHaveBeenCalled()
    expect(screen.getByRole("button", { name: "Register agent" })).toBeEnabled()
  })

  it("shows per-document apply failures", async () => {
    applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "failed", error: "invalid spec" }] } })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
    fireEvent.click(await screen.findByRole("button", { name: "Register agent" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("invalid spec")
  })

  it("shows a manifest error for a folder without agent.yaml", async () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    const env = fileEntry(".env", "KEY=1")
    await openAndDrop(folderDrop([env]))
    expect(await screen.findByRole("alert")).toHaveTextContent(/No agent\.yaml found/)
    expect(env.text).not.toHaveBeenCalled()
    expect(screen.getByText("Drag and drop your agent folder here")).toBeInTheDocument()
  })

  it("notes that only one folder is supported when several are dropped", async () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    const one = folderDrop([fileEntry("agent.yaml", VALID)])
    await openAndDrop({ items: [...one.items, ...one.items], files: [] })
    expect(await screen.findByText(/only one folder is supported/i)).toBeInTheDocument()
  })

  it("reads the manifest from the folder picker input", async () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    fireEvent.click(screen.getByRole("button", { name: /add agent/i }))
    const manifest = new File([VALID], "agent.yaml")
    Object.defineProperty(manifest, "webkitRelativePath", { value: "helloagent/agent.yaml" })
    const env = new File(["SECRET=1"], ".env")
    Object.defineProperty(env, "webkitRelativePath", { value: "helloagent/.env" })
    const envText = vi.spyOn(env, "text")
    fireEvent.change(screen.getByTestId("agent-folder-input"), { target: { files: [manifest, env] } })
    expect(await screen.findByText("helloagent")).toBeInTheDocument()
    expect(envText).not.toHaveBeenCalled()
  })

  it("cancel closes the dialog and resets state", async () => {
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }))
    expect(screen.queryByText("Register agent")).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole("button", { name: /add agent/i }))
    expect(screen.getByText("Drag and drop your agent folder here")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Register agent" })).not.toBeInTheDocument()
    await waitFor(() => expect(applyBatch).not.toHaveBeenCalled())
  })
})
