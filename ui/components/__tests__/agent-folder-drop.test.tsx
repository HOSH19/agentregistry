import { afterEach, describe, it, expect, vi, beforeEach } from "vitest"
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react"
import { AgentFolderDrop } from "@/components/agent-folder-drop"
import { ImageBuildError } from "@/lib/image-build"

const applyBatch = vi.fn()
vi.mock("@/lib/admin-api", () => ({
  applyBatch: (...args: unknown[]) => applyBatch(...args),
}))

const getImageBuildConfig = vi.fn()
const startImageBuild = vi.fn()
const getImageBuild = vi.fn()
vi.mock("@/lib/image-build", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/image-build")>()),
  getImageBuildConfig: (...args: unknown[]) => getImageBuildConfig(...args),
  startImageBuild: (...args: unknown[]) => startImageBuild(...args),
  getImageBuild: (...args: unknown[]) => getImageBuild(...args),
}))

const checkAgentManifest = vi.fn()
vi.mock("@/lib/compliance-api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/compliance-api")>()),
  checkAgentManifest: (...args: unknown[]) => checkAgentManifest(...args),
}))

const toastWarning = vi.fn()
vi.mock("sonner", () => ({
  toast: { warning: (...args: unknown[]) => toastWarning(...args) },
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
  const arrayBuffer = vi.spyOn(file, "arrayBuffer")
  return {
    entry: { isFile: true, isDirectory: false, name, file: (ok: (f: File) => void) => ok(file) },
    text,
    arrayBuffer,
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
  // Let the (mocked) image-build config request settle inside act.
  await act(async () => {})
  fireEvent.drop(screen.getByTestId("agent-folder-dropzone"), { dataTransfer })
}

beforeEach(() => {
  window.localStorage.clear()
  checkAgentManifest.mockReset()
  toastWarning.mockReset()
  applyBatch.mockReset()
  startImageBuild.mockReset()
  getImageBuild.mockReset()
  getImageBuildConfig.mockReset()
  getImageBuildConfig.mockResolvedValue({ enabled: false })
})

afterEach(() => {
  vi.useRealTimers()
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
    await waitFor(() => expect(applyBatch).toHaveBeenCalledTimes(1))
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

  describe("compliance rejection", () => {
    const rejection = {
      data: {
        results: [{
          name: "helloagent",
          status: "failed",
          error: "compliance: [owner-declared] spec.standard.owner is required",
        }],
      },
    }
    const report = {
      profile: "agent-standard/v1",
      passed: false,
      results: [
        { id: "owner-declared", description: "A responsible owner is named.", status: "fail" },
        { id: "refs-pinned", description: "Refs name a tag.", status: "pass" },
      ],
    }

    it("closes the dialog, warns, and records the upload on the Rejected tab", async () => {
      applyBatch.mockResolvedValue(rejection)
      checkAgentManifest.mockResolvedValue(report)
      const onRegistered = vi.fn()
      const onRejected = vi.fn()
      render(<AgentFolderDrop onRegistered={onRegistered} onRejected={onRejected} />)
      await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
      fireEvent.click(await screen.findByRole("button", { name: "Register agent" }))

      await waitFor(() => expect(onRejected).toHaveBeenCalledTimes(1))
      expect(applyBatch).not.toHaveBeenCalled()
      expect(onRegistered).not.toHaveBeenCalled()
      expect(screen.queryByText("Add agent", { selector: "h2" })).not.toBeInTheDocument()
      expect(toastWarning).toHaveBeenCalledWith(
        "helloagent was not added",
        expect.objectContaining({ description: "It failed 1 criterion. See the Rejected tab." }),
      )
      const stored = JSON.parse(window.localStorage.getItem("agentregistry.rejectedUploads") ?? "[]")
      expect(stored).toHaveLength(1)
      expect(stored[0]).toMatchObject({
        id: "default/helloagent:latest",
        name: "helloagent",
        error: "compliance: [owner-declared] A responsible owner is named.",
        compliance: report,
      })
    })

    it("still records the upload when the check endpoint is unreachable", async () => {
      applyBatch.mockResolvedValue(rejection)
      checkAgentManifest.mockRejectedValue(new Error("down"))
      const onRejected = vi.fn()
      render(<AgentFolderDrop onRegistered={vi.fn()} onRejected={onRejected} />)
      await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
      fireEvent.click(await screen.findByRole("button", { name: "Register agent" }))

      await waitFor(() => expect(onRejected).toHaveBeenCalledTimes(1))
      expect(toastWarning).toHaveBeenCalledWith(
        "helloagent was not added",
        expect.objectContaining({ description: "It does not meet the standard. See the Rejected tab." }),
      )
      const stored = JSON.parse(window.localStorage.getItem("agentregistry.rejectedUploads") ?? "[]")
      expect(stored[0].compliance).toBeUndefined()
    })

    it("clears an earlier rejection once the same agent registers", async () => {
      window.localStorage.setItem(
        "agentregistry.rejectedUploads",
        JSON.stringify([{ id: "default/helloagent:latest", name: "helloagent", error: "compliance: x", rejectedAt: "2026-12-03T00:00:00Z" }]),
      )
      applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "created" }] } })
      render(<AgentFolderDrop onRegistered={vi.fn()} />)
      await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID)]))
      fireEvent.click(await screen.findByRole("button", { name: "Register agent" }))

      expect(await screen.findByText("Registered helloagent")).toBeInTheDocument()
      expect(JSON.parse(window.localStorage.getItem("agentregistry.rejectedUploads") ?? "[]")).toEqual([])
    })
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

describe("AgentFolderDrop image build", () => {
  const NO_IMAGE = "apiVersion: ar.dev/v1alpha1\nkind: Agent\nmetadata:\n  name: helloagent\nspec:\n  description: d\n"
  const IMAGE = "localhost:5001/helloagent:latest"

  const started = { id: "build-1", image: IMAGE, status: "running", phase: "building" }
  const poll = (over: Record<string, unknown>) => ({
    id: "build-1",
    image: IMAGE,
    status: "running",
    phase: "building",
    log: "",
    nextOffset: 0,
    ...over,
  })

  function project(manifest = VALID) {
    return {
      manifest: fileEntry("agent.yaml", manifest),
      dockerfile: fileEntry("Dockerfile", "FROM scratch\n"),
      main: fileEntry("main.py", "print(1)\n"),
      env: fileEntry(".env", "OPENAI_API_KEY=sk-secret"),
      envLocal: fileEntry(".env.local", "OPENAI_API_KEY=sk-local"),
    }
  }
  const drop = (p: ReturnType<typeof project>) =>
    folderDrop([p.env, p.manifest, p.dockerfile, p.main, p.envLocal])

  /** Lets queued promise continuations (tar packing, mocked requests) run under fake timers. */
  async function flush() {
    await act(async () => {
      for (let i = 0; i < 25; i++) await Promise.resolve()
    })
  }
  async function tick(ms = 1000) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms)
    })
  }
  /** Click the confirm button, then switch to fake timers for the polling phase. */
  async function confirm(name: string | RegExp) {
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name }))
    })
    await flush()
  }

  it("keeps the old behaviour when building is disabled", async () => {
    applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "created" }] } })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    const p = project()
    await openAndDrop(drop(p))
    expect(await screen.findByText("helloagent")).toBeInTheDocument()
    await waitFor(() => expect(getImageBuildConfig).toHaveBeenCalledTimes(1))

    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument()
    expect(screen.queryByText(/will upload/i)).not.toBeInTheDocument()
    expect(screen.getByText(/image must already be built and pushed/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Register agent" }))
    expect(await screen.findByText("Registered helloagent")).toBeInTheDocument()
    expect(startImageBuild).not.toHaveBeenCalled()
  })

  it("treats a failing config request as disabled", async () => {
    getImageBuildConfig.mockRejectedValue(new Error("501"))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    expect(await screen.findByText("helloagent")).toBeInTheDocument()
    await waitFor(() => expect(getImageBuildConfig).toHaveBeenCalled())
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Register agent" })).toBeInTheDocument()
  })

  it("offers a checked build option with upload stats and uploads nothing before confirming", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    const p = project()
    await openAndDrop(drop(p))

    const checkbox = await screen.findByRole("checkbox", { name: /Build and push image localhost:5001\/helloagent:latest before registering/ })
    expect(checkbox).toBeChecked()
    expect(screen.getByText(/Will upload 3 files/)).toBeInTheDocument()
    expect(screen.getByText(/Not uploaded: \.env, \.env\.local\./)).toBeInTheDocument()
    expect(screen.getByText(/files and other secrets are never sent/)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Build and register agent" })).toBeInTheDocument()
    expect(screen.queryByText(/image must already be built and pushed/i)).not.toBeInTheDocument()

    expect(startImageBuild).not.toHaveBeenCalled()
    for (const f of [p.dockerfile, p.main, p.env, p.envLocal]) {
      expect(f.text).not.toHaveBeenCalled()
      expect(f.arrayBuffer).not.toHaveBeenCalled()
    }
  })

  it("builds, shows the log while polling, then registers and reports success", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockResolvedValue(started)
    getImageBuild
      .mockResolvedValueOnce(poll({ log: "Step 1/2 : FROM scratch\n", nextOffset: 24 }))
      .mockResolvedValueOnce(poll({ phase: "pushing", log: "pushing layers\n", nextOffset: 39 }))
      .mockResolvedValueOnce(poll({ status: "succeeded", phase: "done", log: "done\n", nextOffset: 44 }))
    applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "created" }] } })
    const onRegistered = vi.fn()

    render(<AgentFolderDrop onRegistered={onRegistered} />)
    const p = project()
    await openAndDrop(drop(p))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")

    expect(screen.getByText("Building image\u2026")).toBeInTheDocument()
    expect(startImageBuild).toHaveBeenCalledTimes(1)
    const [image, tar] = startImageBuild.mock.calls[0]
    expect(image).toBe(IMAGE)
    expect(tar).toBeInstanceOf(Blob)
    expect((tar as Blob).type).toBe("application/x-tar")
    expect(getImageBuild).not.toHaveBeenCalled()
    expect(applyBatch).not.toHaveBeenCalled()
    // Only now are contents read, and never the .env files.
    expect(p.dockerfile.arrayBuffer).toHaveBeenCalledTimes(1)
    expect(p.main.arrayBuffer).toHaveBeenCalledTimes(1)
    expect(p.manifest.arrayBuffer).toHaveBeenCalledTimes(1)
    for (const e of [p.env, p.envLocal]) {
      expect(e.arrayBuffer).not.toHaveBeenCalled()
      expect(e.text).not.toHaveBeenCalled()
    }

    await tick(1000)
    expect(getImageBuild).toHaveBeenNthCalledWith(1, "build-1", 0, expect.anything())
    expect(screen.getByTestId("build-log")).toHaveTextContent("Step 1/2 : FROM scratch")

    await tick(1000)
    expect(getImageBuild).toHaveBeenNthCalledWith(2, "build-1", 24, expect.anything())
    expect(screen.getByText("Pushing image\u2026")).toBeInTheDocument()
    expect(screen.getByTestId("build-log")).toHaveTextContent(/Step 1\/2 : FROM scratch\s+pushing layers/)
    expect(applyBatch).not.toHaveBeenCalled()

    await tick(1000)
    expect(getImageBuild).toHaveBeenNthCalledWith(3, "build-1", 39, expect.anything())
    expect(screen.getByText("Registered helloagent")).toBeInTheDocument()
    expect(applyBatch).toHaveBeenCalledTimes(1)
    expect(onRegistered).toHaveBeenCalledTimes(1)
    expect(JSON.parse(await applyBatch.mock.calls[0][0].body.text())).toMatchObject({
      kind: "Agent",
      metadata: { name: "helloagent" },
      spec: { source: { image: IMAGE } },
    })

    // The dialog closes by itself.
    await tick(1500)
    expect(screen.queryByText("Registered helloagent")).not.toBeInTheDocument()
    expect(getImageBuild).toHaveBeenCalledTimes(3)

    // The uploaded tar holds the project but none of the secrets.
    vi.useRealTimers()
    const text = new TextDecoder().decode(await (tar as Blob).arrayBuffer())
    expect(text).toContain("FROM scratch")
    expect(text).toContain("print(1)")
    expect(text).not.toContain("sk-secret")
    expect(text).not.toContain("sk-local")
  })

  it("shows the error and log of a failed build, offers Back / Retry build, and does not register", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockResolvedValue(started)
    getImageBuild.mockResolvedValue(
      poll({ status: "failed", phase: "done", log: "step 3 failed: no such file\n", nextOffset: 28, error: "docker build exited with status 1" })
    )
    const onRegistered = vi.fn()
    render(<AgentFolderDrop onRegistered={onRegistered} />)
    await openAndDrop(drop(project()))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")
    await tick(1000)

    expect(screen.getByRole("alert")).toHaveTextContent("docker build exited with status 1")
    expect(screen.getByTestId("build-log")).toHaveTextContent("step 3 failed: no such file")
    expect(screen.getByRole("button", { name: "Back" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Retry build" })).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: /register anyway/i })).not.toBeInTheDocument()
    expect(applyBatch).not.toHaveBeenCalled()
    expect(onRegistered).not.toHaveBeenCalled()

    // Retry starts a fresh build with a cleared log.
    startImageBuild.mockResolvedValue({ ...started, id: "build-2" })
    getImageBuild.mockResolvedValue(poll({ id: "build-2", log: "retrying\n", nextOffset: 9 }))
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Retry build" }))
    })
    await flush()
    expect(startImageBuild).toHaveBeenCalledTimes(2)
    await tick(1000)
    expect(getImageBuild).toHaveBeenLastCalledWith("build-2", 0, expect.anything())
    expect(screen.getByTestId("build-log")).toHaveTextContent("retrying")
    expect(screen.getByTestId("build-log")).not.toHaveTextContent("step 3 failed")

    // Cancel while building closes the dialog and stops polling.
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    })
    const calls = getImageBuild.mock.calls.length
    await tick(5000)
    expect(getImageBuild).toHaveBeenCalledTimes(calls)
    expect(applyBatch).not.toHaveBeenCalled()
    expect(screen.queryByTestId("build-log")).not.toBeInTheDocument()
  })

  it("Back returns to the preview", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockResolvedValue(started)
    getImageBuild.mockResolvedValue(poll({ status: "failed", phase: "done", error: "boom" }))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")
    await tick(1000)
    fireEvent.click(screen.getByRole("button", { name: "Back" }))
    expect(screen.getByRole("checkbox")).toBeChecked()
    expect(screen.getByRole("button", { name: "Build and register agent" })).toBeEnabled()
    expect(screen.queryByRole("alert")).not.toBeInTheDocument()
  })

  it("explains a 409 (another build running) and allows retrying", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockRejectedValue(new ImageBuildError(409, "Conflict", "build abc is already running"))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")

    expect(screen.getByRole("alert")).toHaveTextContent(/another image build is already running/i)
    expect(screen.getByRole("button", { name: "Retry build" })).toBeInTheDocument()
    expect(getImageBuild).not.toHaveBeenCalled()
    expect(applyBatch).not.toHaveBeenCalled()
  })

  it("surfaces other upload errors from the server", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockRejectedValue(new ImageBuildError(403, "Forbidden", "admin role required"))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")
    expect(screen.getByRole("alert")).toHaveTextContent("admin role required")
  })

  it("registers only when the build checkbox is unchecked", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "created" }] } })
    const onRegistered = vi.fn()
    render(<AgentFolderDrop onRegistered={onRegistered} />)
    const p = project()
    await openAndDrop(drop(p))
    fireEvent.click(await screen.findByRole("checkbox"))
    expect(screen.getByRole("checkbox")).not.toBeChecked()
    expect(screen.getByText(/image must already be built and pushed/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Register agent" }))

    expect(await screen.findByText("Registered helloagent")).toBeInTheDocument()
    expect(startImageBuild).not.toHaveBeenCalled()
    expect(getImageBuild).not.toHaveBeenCalled()
    expect(onRegistered).toHaveBeenCalledTimes(1)
    expect(p.dockerfile.arrayBuffer).not.toHaveBeenCalled()
  })

  it("keeps the dialog usable when registering fails after a successful build", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockResolvedValue(started)
    getImageBuild.mockResolvedValue(poll({ status: "succeeded", phase: "done" }))
    applyBatch.mockRejectedValue({ title: "Conflict", detail: "agent helloagent already exists" })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")
    await tick(1000)
    expect(screen.getByRole("alert")).toHaveTextContent("agent helloagent already exists")
    expect(screen.getByRole("button", { name: "Build and register agent" })).toBeEnabled()
  })

  it("prevents a double submit of the build", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockReturnValue(new Promise(() => {}))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    const button = await (async () => {
      await screen.findByRole("checkbox")
      return screen.getByRole("button", { name: "Build and register agent" })
    })()
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(button)
      fireEvent.click(button)
    })
    await flush()
    expect(startImageBuild).toHaveBeenCalledTimes(1)
  })

  it("disables the checkbox when the manifest has no image", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    applyBatch.mockResolvedValue({ data: { results: [{ name: "helloagent", status: "created" }] } })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project(NO_IMAGE)))
    const checkbox = await screen.findByRole("checkbox")
    expect(checkbox).toBeDisabled()
    expect(checkbox).not.toBeChecked()
    expect(screen.getByText(/set spec\.source\.image/i)).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Register agent" }))
    expect(await screen.findByText("Registered helloagent")).toBeInTheDocument()
    expect(startImageBuild).not.toHaveBeenCalled()
  })

  it("says so when there is no Dockerfile and only registers", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID), fileEntry("main.py", "x")]))
    expect(await screen.findByTestId("build-no-dockerfile")).toHaveTextContent(/no dockerfile was found/i)
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Register agent" })).toBeInTheDocument()
  })

  it("explains when the folder is too large to build and still allows registering", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    const many = Array.from({ length: 5001 }, (_, i) => fileEntry(`f${i}.txt`, ""))
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(folderDrop([fileEntry("agent.yaml", VALID), fileEntry("Dockerfile", "x"), ...many]))
    expect(await screen.findByTestId("build-unavailable")).toHaveTextContent(/more than 5000 files/)
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Register agent" })).toBeEnabled()
  })

  it("offers a build for a folder chosen with the folder picker", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    fireEvent.click(screen.getByRole("button", { name: /add agent/i }))
    const mk = (path: string, content: string) => {
      const f = new File([content], path.split("/").pop()!)
      Object.defineProperty(f, "webkitRelativePath", { value: path })
      return f
    }
    const env = mk("helloagent/.env", "SECRET=1")
    const envRead = vi.spyOn(env, "arrayBuffer")
    fireEvent.change(screen.getByTestId("agent-folder-input"), {
      target: { files: [mk("helloagent/agent.yaml", VALID), mk("helloagent/Dockerfile", "FROM scratch"), env] },
    })
    expect(await screen.findByRole("checkbox")).toBeChecked()
    expect(screen.getByText(/Will upload 2 files/)).toBeInTheDocument()
    expect(screen.getByText(/Not uploaded: \.env\./)).toBeInTheDocument()
    expect(envRead).not.toHaveBeenCalled()
  })

  it("does not offer a build for a lone dropped agent.yaml", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop({ items: [{ kind: "file", webkitGetAsEntry: () => fileEntry("agent.yaml", VALID).entry }], files: [] })
    expect(await screen.findByText("helloagent")).toBeInTheDocument()
    await waitFor(() => expect(getImageBuildConfig).toHaveBeenCalled())
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Register agent" })).toBeInTheDocument()
  })

  it("stops polling when the component unmounts", async () => {
    getImageBuildConfig.mockResolvedValue({ enabled: true })
    startImageBuild.mockResolvedValue(started)
    getImageBuild.mockResolvedValue(poll({ log: "x", nextOffset: 1 }))
    const { unmount } = render(<AgentFolderDrop onRegistered={vi.fn()} />)
    await openAndDrop(drop(project()))
    await screen.findByRole("checkbox")
    await confirm("Build and register agent")
    await tick(1000)
    expect(getImageBuild).toHaveBeenCalledTimes(1)
    unmount()
    await tick(5000)
    expect(getImageBuild).toHaveBeenCalledTimes(1)
  })
})
