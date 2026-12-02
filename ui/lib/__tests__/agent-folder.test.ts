import { describe, expect, it, vi } from "vitest"
import {
  BUILD_EXCLUDES,
  BUILD_MAX_BYTES,
  BUILD_MAX_FILES,
  MANIFEST_MAX_BYTES,
  buildContextFromEntries,
  buildContextFromFileList,
  isBuildExcluded,
  loadManifestFromFileList,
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

// --- build context ---------------------------------------------------------

function stub(name: string, content = "", size = content.length) {
  const file = new File([content], name)
  if (size !== content.length) Object.defineProperty(file, "size", { value: size })
  const text = vi.spyOn(file, "text")
  const arrayBuffer = vi.spyOn(file, "arrayBuffer")
  const fileFn = vi.fn((ok: (f: File) => void) => ok(file))
  return {
    entry: { isFile: true, isDirectory: false, name, file: fileFn } as unknown as FileSystemEntry,
    file,
    fileFn,
    text,
    arrayBuffer,
  }
}

/** A directory whose readEntries returns `children` in batches of `batchSize`, then []. */
function batchedDir(name: string, children: FileSystemEntry[], batchSize = 2) {
  const createReader = vi.fn(() => {
    let i = 0
    return {
      readEntries: (ok: (e: FileSystemEntry[]) => void) => {
        const batch = children.slice(i, i + batchSize)
        i += batchSize
        ok(batch)
      },
    }
  })
  return { entry: { isFile: false, isDirectory: true, name, createReader } as unknown as FileSystemEntry, createReader }
}

function deniedDir(name: string) {
  const createReader = vi.fn(() => ({
    readEntries: (_ok: unknown, fail: (e: unknown) => void) => fail(new Error("denied")),
  }))
  return { entry: { isFile: false, isDirectory: true, name, createReader } as unknown as FileSystemEntry, createReader }
}

function deniedFile(name: string) {
  const file = vi.fn((_ok: unknown, fail: (e: unknown) => void) => fail(new Error("gone")))
  return { entry: { isFile: true, isDirectory: false, name, file } as unknown as FileSystemEntry, file }
}

function dropOf(root: FileSystemEntry) {
  return { items: [{ kind: "file", webkitGetAsEntry: () => root }], files: [] } as unknown as DataTransfer
}

describe("isBuildExcluded", () => {
  it.each([
    [".env", true],
    [".env.local", true],
    [".env.production", true],
    [".ENV", true],
    [".git", true],
    ["node_modules", true],
    ["__pycache__", true],
    [".venv", true],
    ["venv", true],
    [".DS_Store", true],
    [".envrc", false],
    ["env", false],
    ["environment.py", false],
    ["Dockerfile", false],
    [".gitignore", false],
    ["main.py", false],
  ])("%s -> %s", (name, want) => {
    expect(isBuildExcluded(name)).toBe(want)
  })

  it("is defined by one exported constant", () => {
    expect(BUILD_EXCLUDES.names).toEqual([".env", ".git", "node_modules", "__pycache__", ".venv", "venv", ".DS_Store"])
    expect(BUILD_EXCLUDES.prefixes).toEqual([".env."])
  })
})

describe("buildContextFromEntries", () => {
  it("lists files recursively and never descends into or resolves excluded entries", async () => {
    const dockerfile = stub("Dockerfile", "FROM scratch")
    const manifest = stub("agent.yaml", VALID)
    const main = stub("main.py", "print(1)")
    const util = stub("util.py", "x = 1")
    const env = stub(".env", "SECRET=1")
    const envLocal = stub(".env.local", "SECRET=2")
    const dsStore = stub(".DS_Store", "x")
    const pkg = stub("index.js", "x")
    const nodeModules = batchedDir("node_modules", [pkg.entry])
    const gitDir = batchedDir(".git", [stub("HEAD", "ref").entry])
    const pycache = batchedDir("__pycache__", [stub("a.pyc", "x").entry])
    const nestedEnv = stub(".env", "NESTED=1")
    const srcDir = batchedDir("src", [main.entry, util.entry, nestedEnv.entry, batchedDir("node_modules", [stub("x.js", "x").entry]).entry])

    const ctx = await buildContextFromEntries([
      dockerfile.entry,
      env.entry,
      envLocal.entry,
      nodeModules.entry,
      gitDir.entry,
      pycache.entry,
      dsStore.entry,
      manifest.entry,
      srcDir.entry,
    ])

    expect(ctx.files.map((f) => f.path)).toEqual(["Dockerfile", "agent.yaml", "src/main.py", "src/util.py"])
    expect(ctx.files.map((f) => f.size)).toEqual([12, VALID.length, 8, 5])
    expect(ctx.fileCount).toBe(4)
    expect(ctx.totalBytes).toBe(12 + VALID.length + 8 + 5)
    expect(ctx.hasDockerfile).toBe(true)
    expect(ctx.excluded).toEqual([".DS_Store", ".env", ".env.local", ".git", "__pycache__", "node_modules"])
    expect(ctx.error).toBeUndefined()
    expect(ctx.unreadable).toBe(0)

    // Excluded entries are never resolved, listed or descended into.
    for (const e of [env, envLocal, dsStore, nestedEnv]) expect(e.fileFn).not.toHaveBeenCalled()
    for (const d of [nodeModules, gitDir, pycache]) expect(d.createReader).not.toHaveBeenCalled()
    expect(pkg.fileFn).not.toHaveBeenCalled()
  })

  it("never reads file contents while listing", async () => {
    const a = stub("Dockerfile", "FROM scratch")
    const b = stub("lib/x.py", "x")
    const lib = batchedDir("lib", [b.entry])
    await buildContextFromEntries([a.entry, lib.entry])
    for (const s of [a, b]) {
      expect(s.text).not.toHaveBeenCalled()
      expect(s.arrayBuffer).not.toHaveBeenCalled()
    }
  })

  it("read() lazily reads exactly that file", async () => {
    const a = stub("Dockerfile", "FROM scratch")
    const b = stub("main.py", "print(1)")
    const ctx = await buildContextFromEntries([a.entry, b.entry])
    const buf = await ctx.files[0].read()
    expect(new TextDecoder().decode(buf)).toBe("FROM scratch")
    expect(a.arrayBuffer).toHaveBeenCalledTimes(1)
    expect(b.arrayBuffer).not.toHaveBeenCalled()
  })

  it("loops over readEntries batches until empty", async () => {
    const children = Array.from({ length: 7 }, (_, i) => stub(`f${i}.txt`, "x").entry)
    const dir = batchedDir("deep", children, 3)
    const ctx = await buildContextFromEntries([stub("Dockerfile", "x").entry, dir.entry])
    expect(ctx.fileCount).toBe(8)
    expect(ctx.files.map((f) => f.path)).toContain("deep/f6.txt")
  })

  it("detects hasDockerfile only for a top-level file named Dockerfile", async () => {
    const nested = batchedDir("sub", [stub("Dockerfile", "x").entry])
    expect((await buildContextFromEntries([nested.entry, stub("main.py", "x").entry])).hasDockerfile).toBe(false)
    expect((await buildContextFromEntries([stub("dockerfile", "x").entry])).hasDockerfile).toBe(false)
    expect((await buildContextFromEntries([stub("Dockerfile", "x").entry])).hasDockerfile).toBe(true)
  })

  it("skips entries that were removed or denied and counts them", async () => {
    const ok = stub("Dockerfile", "x")
    const gone = deniedFile("gone.txt")
    const denied = deniedDir("private")
    const ctx = await buildContextFromEntries([ok.entry, gone.entry, denied.entry])
    expect(ctx.files.map((f) => f.path)).toEqual(["Dockerfile"])
    expect(ctx.unreadable).toBe(2)
    expect(ctx.error).toBeUndefined()
  })

  it(`reports an error above ${BUILD_MAX_FILES} files and drops the listing`, async () => {
    const entries = Array.from({ length: BUILD_MAX_FILES + 1 }, (_, i) => stub(`f${i}`, "").entry)
    const ctx = await buildContextFromEntries(entries)
    expect(ctx.error).toMatch(/more than 5000 files/)
    expect(ctx.files).toEqual([])
  })

  it(`accepts exactly ${BUILD_MAX_FILES} files`, async () => {
    const entries = Array.from({ length: BUILD_MAX_FILES }, (_, i) => stub(`f${i}`, "").entry)
    const ctx = await buildContextFromEntries(entries)
    expect(ctx.error).toBeUndefined()
    expect(ctx.fileCount).toBe(BUILD_MAX_FILES)
  })

  it("reports an error above 100 MiB in total", async () => {
    const half = BUILD_MAX_BYTES / 2
    const ctx = await buildContextFromEntries([
      stub("Dockerfile", "x").entry,
      stub("a.bin", "", half).entry,
      stub("b.bin", "", half).entry,
    ])
    expect(ctx.error).toMatch(/larger than 100\.0 MB/)
    expect(ctx.files).toEqual([])
  })

  it("accepts exactly 100 MiB", async () => {
    const ctx = await buildContextFromEntries([stub("a.bin", "", BUILD_MAX_BYTES / 2).entry, stub("b.bin", "", BUILD_MAX_BYTES / 2).entry])
    expect(ctx.error).toBeUndefined()
    expect(ctx.totalBytes).toBe(BUILD_MAX_BYTES)
  })
})

describe("buildContextFromFileList", () => {
  function picked(path: string, content = "x") {
    const f = fakeFile(path, content)
    return { ...f, arrayBuffer: vi.spyOn(f.file, "arrayBuffer") }
  }

  it("strips the folder name, applies exclusions and never reads content", () => {
    const files = [
      picked("proj/Dockerfile", "FROM scratch"),
      picked("proj/agent.yaml", VALID),
      picked("proj/src/main.py"),
      picked("proj/.env", "SECRET=1"),
      picked("proj/.env.local", "SECRET=2"),
      picked("proj/node_modules/pkg/index.js"),
      picked("proj/src/__pycache__/a.pyc"),
      picked("proj/.git/HEAD"),
    ]
    const ctx = buildContextFromFileList(files.map((f) => f.file))!
    expect(ctx.files.map((f) => f.path)).toEqual(["Dockerfile", "agent.yaml", "src/main.py"])
    expect(ctx.hasDockerfile).toBe(true)
    expect(ctx.excluded).toEqual([".env", ".env.local", ".git", "node_modules"])
    for (const f of files) {
      expect(f.text).not.toHaveBeenCalled()
      expect(f.arrayBuffer).not.toHaveBeenCalled()
    }
  })

  it("applies the file count cap", () => {
    const files = Array.from({ length: BUILD_MAX_FILES + 1 }, (_, i) => fakeFile(`proj/f${i}`, "").file)
    expect(buildContextFromFileList(files)?.error).toMatch(/more than 5000 files/)
  })

  it("returns undefined without relative paths", () => {
    expect(buildContextFromFileList([new File(["x"], "agent.yaml")])).toBeUndefined()
  })

  it("loadManifestFromFileList returns manifest and context, reading only the manifest", async () => {
    const manifest = picked("proj/agent.yaml", VALID)
    const env = picked("proj/.env", "SECRET=1")
    const docker = picked("proj/Dockerfile", "FROM scratch")
    const res = await loadManifestFromFileList([manifest.file, env.file, docker.file])
    expect(res.ok).toBe(true)
    expect(res.buildContext?.hasDockerfile).toBe(true)
    expect(manifest.text).toHaveBeenCalledTimes(1)
    expect(env.text).not.toHaveBeenCalled()
    expect(env.arrayBuffer).not.toHaveBeenCalled()
    expect(docker.text).not.toHaveBeenCalled()
    expect(docker.arrayBuffer).not.toHaveBeenCalled()
  })
})

describe("loadManifestFromDataTransfer build context", () => {
  it("adds a stat-only build context for a dropped folder", async () => {
    const manifest = stub("agent.yaml", VALID)
    const docker = stub("Dockerfile", "FROM scratch")
    const env = stub(".env", "OPENAI_API_KEY=secret")
    const main = stub("main.py", "print(1)")
    const root = batchedDir("helloagent", [env.entry, docker.entry, manifest.entry, batchedDir("src", [main.entry]).entry])

    const res = await loadManifestFromDataTransfer(dropOf(root.entry))
    expect(res.ok).toBe(true)
    expect(res.buildContext).toMatchObject({ fileCount: 3, hasDockerfile: true, excluded: [".env"] })
    expect(res.buildContext?.files.map((f) => f.path)).toEqual(["Dockerfile", "agent.yaml", "src/main.py"])
    // The top-level directory is listed once and reused.
    expect(root.createReader).toHaveBeenCalledTimes(1)

    // Preview time: only the manifest was read; nothing else was even read lazily.
    expect(manifest.text).toHaveBeenCalledTimes(1)
    for (const s of [docker, env, main]) {
      expect(s.text).not.toHaveBeenCalled()
      expect(s.arrayBuffer).not.toHaveBeenCalled()
    }
    expect(env.fileFn).not.toHaveBeenCalled()

    // Even packing every listed file never touches .env.
    for (const f of res.buildContext!.files) await f.read()
    expect(env.arrayBuffer).not.toHaveBeenCalled()
    expect(env.text).not.toHaveBeenCalled()
    expect(docker.arrayBuffer).toHaveBeenCalledTimes(1)
    expect(main.arrayBuffer).toHaveBeenCalledTimes(1)
  })

  it("has no build context for a lone dropped agent.yaml", async () => {
    const res = await loadManifestFromDataTransfer(dropOf(stub("agent.yaml", VALID).entry))
    expect(res.ok).toBe(true)
    expect(res.buildContext).toBeUndefined()
  })

  it("has no build context when the manifest is missing or invalid", async () => {
    const missing = await loadManifestFromDataTransfer(dropOf(batchedDir("p", [stub("Dockerfile", "x").entry]).entry))
    expect(missing.ok).toBe(false)
    expect(missing.buildContext).toBeUndefined()
    const invalid = await loadManifestFromDataTransfer(dropOf(batchedDir("p", [stub("agent.yaml", "kind: [").entry]).entry))
    expect(invalid.ok).toBe(false)
    expect(invalid.buildContext).toBeUndefined()
  })

  it("still registers when the folder is too big to build", async () => {
    const entries = [stub("agent.yaml", VALID).entry, ...Array.from({ length: BUILD_MAX_FILES + 1 }, (_, i) => stub(`f${i}`, "").entry)]
    const res = await loadManifestFromDataTransfer(dropOf(batchedDir("p", entries, 1000).entry))
    expect(res.ok).toBe(true)
    expect(res.buildContext?.error).toMatch(/too many/)
  })
})
