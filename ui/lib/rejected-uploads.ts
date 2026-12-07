/**
 * Per-browser history of uploads the registry refused on a compliance failure. The registry
 * stores nothing for a rejected apply, so the record lives in localStorage and is not registry state.
 */

import type { AgentComplianceView, AgentStandard } from "@/lib/ui-shims"
import { uploadFailures } from "@/lib/upload-checks"

export const REJECTED_STORAGE_KEY = "agentregistry.rejectedUploads"
const MAX_ENTRIES = 50

export interface RejectedUpload {
  /** namespace/name:tag. A later rejection of the same agent replaces the earlier one. */
  id: string
  name: string
  namespace: string
  tag: string
  description?: string
  image?: string
  rejectedAt: string
  /** The server's error text, always present. */
  error: string
  /** Full criteria list, when the check endpoint could be reached. */
  compliance?: AgentComplianceView
  standard?: AgentStandard
}

/** Builds the entry id as namespace/name:tag, defaulting to "default" and "latest". */
export function rejectedId(namespace: string | undefined, name: string, tag: string | undefined): string {
  return `${namespace || "default"}/${name}:${tag || "latest"}`
}

/** Returns localStorage, or null when unavailable or blocked. */
function storage(): Storage | null {
  try {
    return typeof window !== "undefined" ? window.localStorage : null
  } catch {
    return null
  }
}

/** Type guard checking the required fields of a stored entry. */
function isRejectedUpload(value: unknown): value is RejectedUpload {
  if (typeof value !== "object" || value === null) return false
  const rec = value as Record<string, unknown>
  return typeof rec.id === "string" && typeof rec.name === "string" && typeof rec.error === "string"
}

/** Reads stored entries, returning an empty list when storage is missing or corrupt. */
export function loadRejectedUploads(): RejectedUpload[] {
  const store = storage()
  if (!store) return []
  try {
    const parsed: unknown = JSON.parse(store.getItem(REJECTED_STORAGE_KEY) ?? "[]")
    return Array.isArray(parsed) ? parsed.filter(isRejectedUpload) : []
  } catch {
    return []
  }
}

/** Persists the list and returns it; a write failure is ignored so the caller's in-memory list still works. */
function save(entries: RejectedUpload[]): RejectedUpload[] {
  try {
    storage()?.setItem(REJECTED_STORAGE_KEY, JSON.stringify(entries))
  } catch {
  }
  return entries
}

/** Adds or replaces an entry, newest first. Returns the new list. */
export function recordRejectedUpload(entry: RejectedUpload): RejectedUpload[] {
  const rest = loadRejectedUploads().filter((e) => e.id !== entry.id)
  return save([entry, ...rest].slice(0, MAX_ENTRIES))
}

/** Removes the entry with the given id and returns the new list. */
export function removeRejectedUpload(id: string): RejectedUpload[] {
  return save(loadRejectedUploads().filter((e) => e.id !== id))
}

/** Number of upload checks the entry failed, or undefined when only the error text is known. */
export function failedCriteria(entry: RejectedUpload): number | undefined {
  if (!entry.compliance?.results) return undefined
  return uploadFailures(entry.compliance).length
}
