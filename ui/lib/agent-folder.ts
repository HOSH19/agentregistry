// Pure logic for the "drop your agent folder" control: locating and parsing an
// agent project's agent.yaml manifest in the browser. No React in here.
//
// SECURITY: only the manifest file is ever read. Everything else in the folder
// (notably `.env`, which holds API keys) is never opened: for dropped
// directories only manifest-named entries are even resolved to a File, and for
// folder-picker FileLists the other files are filtered out by name before any
// `text()` call can happen.

import { parseDocument } from "yaml"
import type { Agent } from "@/lib/api/types.gen"

export const AGENT_API_VERSION = "ar.dev/v1alpha1"
export const AGENT_KIND = "Agent"
/** Manifests larger than this are rejected without being read. */
export const MANIFEST_MAX_BYTES = 256 * 1024
/** Accepted manifest file names (compared case-insensitively). */
export const MANIFEST_NAMES = ["agent.yaml", "agent.yml"] as const
/** Upper bound on directory entries inspected, so huge trees can't hang the tab. */
const MAX_DIR_ENTRIES = 10_000

/** Minimal file abstraction so the logic is testable without real File objects. */
export interface FolderFile {
  name: string
  size: number
  text(): Promise<string>
}

export interface ManifestSummary {
  name: string
  namespace?: string
  tag?: string
  description?: string
  /** `spec.source.image`, undefined when the manifest has none. */
  image?: string
  warnings: string[]
}

export type ParseResult =
  | { ok: true; resource: Agent; summary: ManifestSummary }
  | { ok: false; error: string }

export type LoadResult = ParseResult & {
  /** True when more than one folder/item was dropped and only the first was used. */
  multipleItems?: boolean
}

function isManifestName(name: string): boolean {
  return (MANIFEST_NAMES as readonly string[]).includes(name.toLowerCase())
}

/**
 * Finds the manifest among top-level files (case-insensitive; `agent.yaml` is
 * preferred over `agent.yml` when both exist).
 */
export function findManifest<T extends { name: string }>(files: readonly T[]): T | undefined {
  for (const wanted of MANIFEST_NAMES) {
    const hit = files.find((f) => f.name.toLowerCase() === wanted)
    if (hit) return hit
  }
  return undefined
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v)
}

/** Parses and validates the text of an agent.yaml manifest. */
export function parseAgentManifest(text: string): ParseResult {
  if (!text.trim()) return { ok: false, error: "agent.yaml is empty." }

  const doc = parseDocument(text)
  if (doc.errors.length > 0) {
    const err = doc.errors[0]
    const line = err.linePos?.[0]?.line
    const reason = err.message.split("\n")[0]
    return {
      ok: false,
      error: `agent.yaml is not valid YAML${line ? ` (line ${line})` : ""}: ${reason}`,
    }
  }

  let data: unknown
  try {
    data = doc.toJS()
  } catch (e) {
    return { ok: false, error: `agent.yaml is not valid YAML: ${e instanceof Error ? e.message : String(e)}` }
  }
  if (!isRecord(data)) {
    return { ok: false, error: "agent.yaml must be a YAML mapping with apiVersion, kind, metadata and spec." }
  }

  if (data.apiVersion !== AGENT_API_VERSION) {
    return {
      ok: false,
      error: `Unsupported apiVersion ${JSON.stringify(data.apiVersion ?? null)}; expected "${AGENT_API_VERSION}".`,
    }
  }
  if (data.kind !== AGENT_KIND) {
    return {
      ok: false,
      error: `This manifest has kind ${JSON.stringify(data.kind ?? null)}; only kind "${AGENT_KIND}" can be added here.`,
    }
  }
  if (!isRecord(data.metadata)) {
    return { ok: false, error: "agent.yaml is missing metadata (metadata.name is required)." }
  }
  const metadata = data.metadata
  if (typeof metadata.name !== "string" || !metadata.name.trim()) {
    return { ok: false, error: "metadata.name is required and must be a non-empty string." }
  }
  for (const key of ["namespace", "tag"] as const) {
    if (metadata[key] !== undefined && metadata[key] !== null && typeof metadata[key] !== "string") {
      return { ok: false, error: `metadata.${key} must be a string.` }
    }
  }
  if (data.spec !== undefined && data.spec !== null && !isRecord(data.spec)) {
    return { ok: false, error: "spec must be a mapping." }
  }
  const spec: Record<string, unknown> = isRecord(data.spec) ? data.spec : {}

  const source = isRecord(spec.source) ? spec.source : undefined
  const image = typeof source?.image === "string" && source.image.trim() ? source.image.trim() : undefined
  const warnings: string[] = []
  if (!image) warnings.push("No image specified (spec.source.image). The agent can be registered but not run until it has one.")

  const namespace = typeof metadata.namespace === "string" && metadata.namespace ? metadata.namespace : undefined
  const tag = typeof metadata.tag === "string" && metadata.tag ? metadata.tag : undefined
  const description = typeof spec.description === "string" && spec.description ? spec.description : undefined

  const resource = { ...data, metadata: { ...metadata, name: metadata.name.trim() }, spec } as unknown as Agent
  return {
    ok: true,
    resource,
    summary: { name: metadata.name.trim(), namespace, tag, description, image, warnings },
  }
}

/** Reads and parses the manifest from a set of top-level files. */
export async function loadManifestFromFiles(files: readonly FolderFile[]): Promise<ParseResult> {
  const manifest = findManifest(files)
  if (!manifest) {
    return {
      ok: false,
      error: "No agent.yaml found at the top level of that folder. Drop the folder that directly contains agent.yaml.",
    }
  }
  if (manifest.size > MANIFEST_MAX_BYTES) {
    return {
      ok: false,
      error: `${manifest.name} is too large (${Math.ceil(manifest.size / 1024)} KB); the limit is ${MANIFEST_MAX_BYTES / 1024} KB.`,
    }
  }
  let text: string
  try {
    text = await manifest.text()
  } catch (e) {
    return { ok: false, error: `Could not read ${manifest.name}: ${e instanceof Error ? e.message : String(e)}` }
  }
  // File.size can lie for special files; re-check the real length.
  if (text.length > MANIFEST_MAX_BYTES) {
    return { ok: false, error: `${manifest.name} is too large; the limit is ${MANIFEST_MAX_BYTES / 1024} KB.` }
  }
  return parseAgentManifest(text)
}

function wrapFile(file: File): FolderFile {
  return { name: file.name, size: file.size, text: () => file.text() }
}

/**
 * Converts the FileList from `<input type="file" webkitdirectory>` into
 * top-level files only. The browser lists every file of the tree recursively;
 * we keep just the direct children of the chosen folder, and then only the
 * manifest-named ones, so nothing else can be read downstream.
 */
export function filesFromFileList(list: FileList | File[]): FolderFile[] {
  const out: FolderFile[] = []
  for (const file of Array.from(list)) {
    const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath
    const depth = rel ? rel.split("/").length : 1
    // "folder/agent.yaml" has depth 2; a plain file has no relative path.
    if (depth > 2) continue
    if (!isManifestName(file.name)) continue
    out.push(wrapFile(file))
  }
  return out
}

function readAllEntries(dir: FileSystemDirectoryEntry): Promise<FileSystemEntry[]> {
  const reader = dir.createReader()
  const all: FileSystemEntry[] = []
  return new Promise((resolve, reject) => {
    const next = () => {
      reader.readEntries((batch) => {
        if (batch.length === 0 || all.length >= MAX_DIR_ENTRIES) return resolve(all)
        all.push(...batch)
        next()
      }, reject)
    }
    next()
  })
}

function entryToFile(entry: FileSystemFileEntry): Promise<File> {
  return new Promise((resolve, reject) => entry.file(resolve, reject))
}

/**
 * Turns a dropped FileSystemEntry into top-level files. Only the folder's
 * direct children are listed (no recursion), and only manifest-named files are
 * resolved to a File at all.
 */
export async function filesFromEntry(entry: FileSystemEntry): Promise<FolderFile[]> {
  if (entry.isFile) {
    const file = await entryToFile(entry as FileSystemFileEntry)
    return isManifestName(file.name) ? [wrapFile(file)] : []
  }
  if (entry.isDirectory) {
    const children = await readAllEntries(entry as FileSystemDirectoryEntry)
    const manifests = children.filter((c) => c.isFile && isManifestName(c.name))
    return Promise.all(manifests.map(async (c) => wrapFile(await entryToFile(c as FileSystemFileEntry))))
  }
  return []
}

/**
 * Reads the manifest from a drop event's DataTransfer. Uses the first dropped
 * item only (reported via `multipleItems`). Must be called synchronously from
 * the drop handler: DataTransfer items are invalidated after the first await.
 */
export function loadManifestFromDataTransfer(dt: DataTransfer): Promise<LoadResult> {
  const items = Array.from(dt.items ?? []).filter((i) => i.kind === "file")
  const multipleItems = items.length > 1 || (items.length === 0 && dt.files.length > 1)

  // Capture everything synchronously before any await.
  const entry = items.length > 0 && typeof items[0].webkitGetAsEntry === "function" ? items[0].webkitGetAsEntry() : null
  const fallbackFiles = Array.from(dt.files ?? [])

  return (async (): Promise<LoadResult> => {
    let files: FolderFile[]
    try {
      if (entry) {
        files = await filesFromEntry(entry)
      } else if (fallbackFiles.length > 0) {
        // Browsers without webkitGetAsEntry: a dropped folder shows up as an
        // unreadable File, so only a directly dropped agent.yaml can work.
        files = filesFromFileList(fallbackFiles.slice(0, 1))
        if (files.length === 0) {
          return {
            ok: false,
            error: "This browser cannot read dropped folders. Use \"Choose folder\" instead, or drop agent.yaml itself.",
            multipleItems,
          }
        }
      } else {
        return { ok: false, error: "Nothing was dropped. Drop a folder that contains agent.yaml.", multipleItems }
      }
    } catch (e) {
      return { ok: false, error: `Could not read the dropped folder: ${e instanceof Error ? e.message : String(e)}`, multipleItems }
    }
    if (entry?.isFile && files.length === 0) {
      return { ok: false, error: "The dropped file is not named agent.yaml (or agent.yml).", multipleItems }
    }
    return { ...(await loadManifestFromFiles(files)), multipleItems }
  })()
}

/** Extracts a readable message from a thrown SDK problem body, Error or string. */
export function describeError(err: unknown, fallback: string): string {
  if (typeof err === "string" && err) return err
  if (err instanceof Error && err.message) return err.message
  if (isRecord(err)) {
    for (const candidate of [err.detail, err.message, err.title]) {
      if (typeof candidate === "string" && candidate) return candidate
    }
  }
  return fallback
}
