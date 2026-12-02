// Client for the registry's image-build API (plain fetch: the generated SDK does
// not cover these endpoints).
//
//   GET  /v0/image-builds/config                -> { enabled }
//   POST /v0/image-builds?image=<ref>           body: tar, application/x-tar -> 202 { id, image, status, phase }
//   GET  /v0/image-builds/{id}?since=<offset>   -> { id, image, status, phase, log, nextOffset, error? }
//
// Errors are problem+json ({ title, status, detail }) and surface as ImageBuildError.

/**
 * Same base URL resolution as lib/admin-api.ts (which feeds the generated
 * client): NEXT_PUBLIC_API_URL in dev, the page origin when embedded.
 */
function apiBaseUrl(): string {
  const base = process.env.NEXT_PUBLIC_API_URL || (typeof window !== "undefined" && window.location.origin) || ""
  return base.replace(/\/+$/, "")
}

export interface ImageBuildConfig {
  enabled: boolean
}

export type ImageBuildStatus = "running" | "succeeded" | "failed"
export type ImageBuildPhase = "building" | "pushing" | "done"

export interface ImageBuildStarted {
  id: string
  image: string
  status: "running"
  phase: "building"
}

export interface ImageBuildState {
  id: string
  image: string
  status: ImageBuildStatus
  phase: ImageBuildPhase
  /** Log output from the requested byte offset onwards. */
  log: string
  /** Offset to pass as `since` on the next poll. */
  nextOffset: number
  error?: string
}

export interface RequestOptions {
  signal?: AbortSignal
}

/** A non-2xx response from the image-build API. */
export class ImageBuildError extends Error {
  readonly status: number
  readonly title?: string
  readonly detail?: string

  constructor(status: number, title?: string, detail?: string) {
    super(detail || title || `Request failed with status ${status}`)
    this.name = "ImageBuildError"
    this.status = status
    this.title = title
    this.detail = detail
  }
}

async function errorFromResponse(res: Response): Promise<ImageBuildError> {
  let title: string | undefined
  let detail: string | undefined
  try {
    const body: unknown = await res.json()
    if (typeof body === "object" && body !== null) {
      const rec = body as Record<string, unknown>
      if (typeof rec.title === "string") title = rec.title
      if (typeof rec.detail === "string") detail = rec.detail
    }
  } catch {
    // Not JSON: fall back to the status text.
    title = res.statusText || undefined
  }
  return new ImageBuildError(res.status, title, detail)
}

async function requestJson<T>(url: string, init: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) throw await errorFromResponse(res)
  return (await res.json()) as T
}

/** Whether the server can build images. Throws if the endpoint is unavailable. */
export async function getImageBuildConfig(options: RequestOptions = {}): Promise<ImageBuildConfig> {
  const data = await requestJson<Partial<ImageBuildConfig>>(`${apiBaseUrl()}/v0/image-builds/config`, {
    method: "GET",
    headers: { Accept: "application/json" },
    signal: options.signal,
  })
  return { enabled: data.enabled === true }
}

/** Uploads the tar and starts building + pushing `image`. */
export function startImageBuild(image: string, tar: Blob, options: RequestOptions = {}): Promise<ImageBuildStarted> {
  return requestJson<ImageBuildStarted>(`${apiBaseUrl()}/v0/image-builds?image=${encodeURIComponent(image)}`, {
    method: "POST",
    headers: { "Content-Type": "application/x-tar", Accept: "application/json" },
    body: tar,
    signal: options.signal,
  })
}

/** Polls a build; `since` is the log offset returned as `nextOffset` by the previous poll (0 at first). */
export function getImageBuild(id: string, since: number, options: RequestOptions = {}): Promise<ImageBuildState> {
  return requestJson<ImageBuildState>(`${apiBaseUrl()}/v0/image-builds/${encodeURIComponent(id)}?since=${since}`, {
    method: "GET",
    headers: { Accept: "application/json" },
    signal: options.signal,
  })
}

/** Extracts a readable message from an ImageBuildError, problem body, Error or string. */
export function describeImageBuildError(err: unknown, fallback: string): string {
  if (err instanceof ImageBuildError) {
    if (err.status === 409) return "Another image build is already running. Wait for it to finish, then retry."
    return err.detail || err.title || fallback
  }
  if (typeof err === "string" && err) return err
  if (err instanceof Error && err.message) return err.message
  if (typeof err === "object" && err !== null) {
    const rec = err as Record<string, unknown>
    for (const candidate of [rec.detail, rec.message, rec.title]) {
      if (typeof candidate === "string" && candidate) return candidate
    }
  }
  return fallback
}
