import { describe, expect, it, vi } from "vitest"
import {
  MANIFEST_MAX_BYTES,
  findManifest,
  filesFromEntry,
  filesFromFileList,
  loadManifestFromDataTransfer,
  loadManifestFromFiles,
  parseAgentManifest,
  describeError,
  type FolderFile,
} from "@/lib/agent-folder"

const VALID = `apiVersion: ar.dev/v1alpha1
kind: Agent
metadata:
  name: helloagent
spec:
  description: A friendly sample agent
  source:
    image: localhost:5001/helloagent:latest
`

function folderFile(name: string, content = "", size = content.length) {
  const text = vi.fn(async () => content)
  return { name, size, text } satisfies FolderFile
}

describe("parseAgentManifest", () => {
  const cases: { name: string; text: string; ok: boolean; error?: RegExp }[] = [
    { name: "valid manifest", text: VALID, ok: true },
    { name: "empty", text: "  \n", ok: false, error: /empty/ },
    { name: "wrong kind", text: VALID.replace("kind: Agent", "kind: MCPServer"), ok: false, error: /kind "MCPServer".*only kind "Agent"/ },
    { name: "wrong apiVersion", text: VALID.replace("ar.dev/v1alpha1", "ar.dev/v2"), ok: false, error: /apiVersion "ar\.dev\/v2"/ },
    { name: "missing name", text: VALID.replace("  name: helloagent\n", "  labels: {}\n"), ok: false, error: /metadata\.name is required/ },
    { name: "blank name", text: VALID.replace("name: helloagent", 'name: "  "'), ok: false, error: /metadata\.name is required/ },
    { name: "missing metadata", text: "apiVersion: ar.dev/v1alpha1\nkind: Agent\n", ok: false, error: /metadata/ },
    { name: "not a mapping", text: "- a\n- b\n", ok: false, error: /mapping/ },
    { name: "invalid YAML", text: "apiVersion: [unclosed\nkind: Agent\n", ok: false, error: /not valid YAML \(line \d+\)/ },
    { name: "multiple documents", text: `${VALID}---\n${VALID}`, ok: false, error: /not valid YAML/ },
  ]

  it.each(cases)("$name", ({ text, ok, error }) => {
    const res = parseAgentManifest(text)
    expect(res.ok).toBe(ok)
    if (!res.ok) expect(res.error).toMatch(error!)
  })

  it("summarises a valid manifest and keeps the envelope", () => {
    const res = parseAgentManifest(VALID)
    if (!res.ok) throw new Error(res.error)
    expect(res.summary).toEqual({
      name: "helloagent",
      namespace: undefined,
      tag: undefined,
      description: "A friendly sample agent",
      image: "localhost:5001/helloagent:latest",
      warnings: [],
    })
    expect(res.resource).toEqual({
      apiVersion: "ar.dev/v1alpha1",
      kind: "Agent",
      metadata: { name: "helloagent" },
      spec: { description: "A friendly sample agent", source: { image: "localhost:5001/helloagent:latest" } },
    })
  })

  it("keeps namespace and tag from the manifest", () => {
    const res = parseAgentManifest(VALID.replace("  name: helloagent", "  name: helloagent\n  namespace: team-a\n  tag: v1"))
    if (!res.ok) throw new Error(res.error)
    expect(res.summary.namespace).toBe("team-a")
    expect(res.summary.tag).toBe("v1")
    expect(res.resource.metadata).toMatchObject({ namespace: "team-a", tag: "v1" })
  })

  it("warns but accepts a manifest without an image", () => {
    const res = parseAgentManifest("apiVersion: ar.dev/v1alpha1\nkind: Agent\nmetadata:\n  name: x\nspec:\n  description: d\n")
    if (!res.ok) throw new Error(res.error)
    expect(res.summary.image).toBeUndefined()
    expect(res.summary.warnings[0]).toMatch(/No image specified/)
  })
})

describe("findManifest", () => {
  it.each([
    { names: ["agent.yaml", "main.py"], want: "agent.yaml" },
    { names: ["Dockerfile", "agent.yml"], want: "agent.yml" },
    { names: ["AGENT.YAML"], want: "AGENT.YAML" },
    { names: ["agent.yml", "agent.yaml"], want: "agent.yaml" },
    { names: [".env", "main.py"], want: undefined },
  ])("$names", ({ names, want }) => {
    expect(findManifest(names.map((n) => ({ name: n })))?.name).toBe(want)
  })
})

describe("loadManifestFromFiles", () => {
  it("reads only the manifest, never other files like .env", async () => {
    const env = folderFile(".env", "OPENAI_API_KEY=secret")
    const code = folderFile("agent.py", "print(1)")
    const manifest = folderFile("agent.yaml", VALID)
    const res = await loadManifestFromFiles([env, code, manifest])
    expect(res.ok).toBe(true)
    expect(manifest.text).toHaveBeenCalledTimes(1)
    expect(env.text).not.toHaveBeenCalled()
    expect(code.text).not.toHaveBeenCalled()
  })

  it("accepts agent.yml", async () => {
    const res = await loadManifestFromFiles([folderFile("agent.yml", VALID)])
    expect(res.ok).toBe(true)
  })

  it("errors when the manifest is missing and reads nothing", async () => {
    const env = folderFile(".env", "KEY=1")
    const res = await loadManifestFromFiles([env])
    expect(res).toMatchObject({ ok: false, error: expect.stringMatching(/No agent\.yaml found/) })
    expect(env.text).not.toHaveBeenCalled()
  })

  it("rejects an oversized manifest without reading it", async () => {
    const big = folderFile("agent.yaml", VALID, MANIFEST_MAX_BYTES + 1)
    const res = await loadManifestFromFiles([big])
    expect(res).toMatchObject({ ok: false, error: expect.stringMatching(/too large/) })
    expect(big.text).not.toHaveBeenCalled()
  })

  it("surfaces read failures", async () => {
    const bad: FolderFile = { name: "agent.yaml", size: 1, text: async () => { throw new Error("denied") } }
    expect(await loadManifestFromFiles([bad])).toMatchObject({ ok: false, error: expect.stringMatching(/denied/) })
  })
})

function fakeFile(path: string, content: string) {
  const name = path.split("/").pop()!
  const file = new File([content], name)
  const text = vi.spyOn(file, "text")
  Object.defineProperty(file, "webkitRelativePath", { value: path })
  return { file, text }
}

describe("filesFromFileList", () => {
  it("keeps only top-level manifest files and never touches other files", () => {
    const manifest = fakeFile("helloagent/agent.yaml", VALID)
    const env = fakeFile("helloagent/.env", "SECRET=1")
    const nested = fakeFile("helloagent/node_modules/pkg/agent.yaml", "x")
    const files = filesFromFileList([manifest.file, env.file, nested.file])
    expect(files.map((f) => f.name)).toEqual(["agent.yaml"])
    expect(env.text).not.toHaveBeenCalled()
    expect(nested.text).not.toHaveBeenCalled()
  })
})

// --- drag & drop entries -------------------------------------------------

function fileEntry(name: string, content: string) {
  const file = new File([content], name)
  const text = vi.spyOn(file, "text")
  const fileFn = vi.fn((ok: (f: File) => void) => ok(file))
  return { entry: { isFile: true, isDirectory: false, name, file: fileFn } as unknown as FileSystemEntry, fileFn, text }
}

function dirEntry(name: string, children: FileSystemEntry[]) {
  const createReader = () => {
    let done = false
    return {
      readEntries: (ok: (e: FileSystemEntry[]) => void) => {
        const batch = done ? [] : children
        done = true
        ok(batch)
      },
    }
  }
  return { isFile: false, isDirectory: true, name, createReader } as unknown as FileSystemEntry
}

describe("filesFromEntry / loadManifestFromDataTransfer", () => {
  it("only resolves the manifest entry of a dropped directory", async () => {
    const manifest = fileEntry("agent.yaml", VALID)
    const env = fileEntry(".env", "SECRET=1")
    const dir = dirEntry("helloagent", [env.entry, manifest.entry])
    const files = await filesFromEntry(dir)
    expect(files.map((f) => f.name)).toEqual(["agent.yaml"])
    expect(env.fileFn).not.toHaveBeenCalled()
    expect(env.text).not.toHaveBeenCalled()
  })

  function dt(entries: (FileSystemEntry | null)[]) {
    return {
      items: entries.map((e) => ({ kind: "file", webkitGetAsEntry: () => e })),
      files: [],
    } as unknown as DataTransfer
  }

  it("parses a dropped folder and reports multiple items", async () => {
    const manifest = fileEntry("agent.yaml", VALID)
    const env = fileEntry(".env", "SECRET=1")
    const other = dirEntry("other", [])
    const res = await loadManifestFromDataTransfer(dt([dirEntry("a", [manifest.entry, env.entry]), other]))
    expect(res).toMatchObject({ ok: true, multipleItems: true })
    expect(env.text).not.toHaveBeenCalled()
  })

  it("accepts a single dropped agent.yaml file", async () => {
    const res = await loadManifestFromDataTransfer(dt([fileEntry("agent.yaml", VALID).entry]))
    expect(res).toMatchObject({ ok: true, multipleItems: false })
  })

  it("rejects a dropped file that is not a manifest, without reading it", async () => {
    const env = fileEntry(".env", "SECRET=1")
    const res = await loadManifestFromDataTransfer(dt([env.entry]))
    expect(res).toMatchObject({ ok: false, error: expect.stringMatching(/not named agent\.yaml/) })
    expect(env.text).not.toHaveBeenCalled()
  })

  it("errors for a folder without a manifest", async () => {
    const res = await loadManifestFromDataTransfer(dt([dirEntry("empty", [fileEntry(".env", "x").entry])]))
    expect(res).toMatchObject({ ok: false, error: expect.stringMatching(/No agent\.yaml found/) })
  })

  it("falls back to dataTransfer.files without webkitGetAsEntry", async () => {
    const file = new File([VALID], "agent.yaml")
    const res = await loadManifestFromDataTransfer({ items: [{ kind: "file" }], files: [file] } as unknown as DataTransfer)
    expect(res.ok).toBe(true)
  })

  it("explains when a folder cannot be read without webkitGetAsEntry", async () => {
    const folderAsFile = new File([], "helloagent")
    const res = await loadManifestFromDataTransfer({ items: [{ kind: "file" }], files: [folderAsFile] } as unknown as DataTransfer)
    expect(res).toMatchObject({ ok: false, error: expect.stringMatching(/Choose folder/) })
  })
})

describe("describeError", () => {
  it.each([
    ["string", "boom", "boom"],
    ["Error", new Error("bad"), "bad"],
    ["problem detail", { title: "Conflict", detail: "already exists" }, "already exists"],
    ["problem title", { title: "Conflict" }, "Conflict"],
    ["unknown", {}, "fallback"],
  ])("%s", (_n, err, want) => {
    expect(describeError(err, "fallback")).toBe(want)
  })
})
