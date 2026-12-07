"use client"

// AgentFolderDrop: a header button that opens a dialog where the user drops an
// agent project folder (e.g. examples/helloagent/). Only the folder's top-level
// agent.yaml manifest is read to show a preview. The rest of the folder is only
// listed (path + size, never read) as an optional image build context.
//
// On confirmation:
//   - If the server can build images (GET /v0/image-builds/config), the folder
//     has a top-level Dockerfile and the "Build and push image" checkbox is on:
//     the folder (minus .env*, .git, node_modules, ...) is packed into a tar,
//     uploaded with POST /v0/image-builds?image=<spec.source.image>, and the
//     build is polled (GET /v0/image-builds/{id}?since=) every second while its
//     log is shown. Only when it succeeds is the Agent registered.
//   - Otherwise the Agent is registered directly via POST /v0/apply (SDK
//     `applyBatch`); spec.source.image must then already be built and pushed.
// As soon as the folder is loaded, the manifest is checked with
// POST /v0/compliance/check and the upload checks are listed in the preview,
// each with a small dropdown that explains it. This happens before anything is
// built or registered. A failed upload check blocks the build and the
// registration: the confirm button becomes "Move to Rejected", which closes the
// dialog, shows a warning toast, and records the upload on the page's Rejected
// tab (lib/rejected-uploads.ts). A "compliance: ..." error from the apply
// endpoint is handled the same way. Deploy-time checks do not reject an upload.
// If the check endpoint cannot be reached, the upload may continue and the
// server decides.
// Nothing besides agent.yaml is read or uploaded before the user confirms.
//
// Props:
//   onRegistered: () => void  - called once the Agent was registered, so the
//                               page can refetch its list.
//   className?:   string      - layout classes for the trigger button.
//
// Usage: <AgentFolderDrop onRegistered={refetch} className="ml-auto" />

import { useCallback, useEffect, useRef, useState } from "react"
import { CheckCircle, FolderUp, Loader2, Upload } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { applyBatch } from "@/lib/admin-api"
import {
  describeError,
  formatBytes,
  loadManifestFromDataTransfer,
  loadManifestFromFileList,
  type BuildContext,
  type LoadResult,
  type ManifestSummary,
} from "@/lib/agent-folder"
import type { Agent } from "@/lib/api/types.gen"
import { checkAgentManifest, isComplianceRejection } from "@/lib/compliance-api"
import { ChecksList } from "@/components/check-list"
import { groupChecks, rejectionMessage, uploadFailures } from "@/lib/upload-checks"
import type { AgentComplianceView } from "@/lib/ui-shims"
import {
  recordRejectedUpload,
  rejectedId,
  removeRejectedUpload,
  type RejectedUpload,
} from "@/lib/rejected-uploads"
import type { AgentStandard } from "@/lib/ui-shims"
import {
  describeImageBuildError,
  getImageBuild,
  getImageBuildConfig,
  ImageBuildError,
  startImageBuild,
  type ImageBuildState,
} from "@/lib/image-build"
import { createTar } from "@/lib/tar"
import { cn } from "@/lib/utils"

export interface AgentFolderDropProps {
  onRegistered: () => void
  /** Called after a compliance rejection was recorded, so the page can refresh its Rejected tab. */
  onRejected?: () => void
  className?: string
}

interface Loaded {
  resource: Agent
  summary: ManifestSummary
  /** Stat-only listing of the folder; undefined for a lone dropped agent.yaml. */
  buildContext?: BuildContext
}

type BuildStage = "packing" | "building" | "pushing"

/** State of the upload checks that run as soon as a folder is loaded. */
type Precheck =
  | { status: "idle" }
  | { status: "checking" }
  | { status: "done"; report: AgentComplianceView }
  | { status: "unavailable" }

type Step =
  | { kind: "idle" }
  | { kind: "reading" }
  | ({ kind: "preview" } & Loaded)
  | ({ kind: "building"; stage: BuildStage } & Loaded)
  | ({ kind: "build-failed" } & Loaded)
  | ({ kind: "submitting" } & Loaded)
  | { kind: "success"; summary: ManifestSummary; status: string }

const CLOSE_DELAY_MS = 1500
const BUILD_POLL_MS = 1000
/** Consecutive failed polls tolerated before the build view gives up. */
const MAX_POLL_FAILURES = 3
/** The log panel keeps at most this many trailing characters. */
const MAX_LOG_CHARS = 256 * 1024

const STAGE_LABEL: Record<BuildStage, string> = {
  packing: "Packing files\u2026",
  building: "Building image\u2026",
  pushing: "Pushing image\u2026",
}

// Registers the Agent through the generated SDK. `applyBatch` takes the
// document as a Blob; the server decodes JSON as YAML, so JSON is sent.
async function registerAgent(resource: Agent): Promise<string> {
  const body = new Blob([JSON.stringify(resource)], { type: "application/yaml" })
  const { data } = await applyBatch({ throwOnError: true, body })
  const result = data?.results?.[0]
  if (!result || result.status === "failed") {
    throw new Error(result?.error ?? "The registry returned no result")
  }
  return result.status
}

/** Resolves after `ms`, or rejects as soon as `signal` aborts (clearing the timer). */
function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const onAbort = () => {
      clearTimeout(timer)
      reject(new Error("aborted"))
    }
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", onAbort)
      resolve()
    }, ms)
    if (signal.aborted) return onAbort()
    signal.addEventListener("abort", onAbort, { once: true })
  })
}

function appendLog(log: string, chunk: string): string {
  const next = log + chunk
  return next.length > MAX_LOG_CHARS ? next.slice(next.length - MAX_LOG_CHARS) : next
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`
}

export function AgentFolderDrop({ onRegistered, onRejected, className }: AgentFolderDropProps) {
  const [open, setOpen] = useState(false)
  const [step, setStep] = useState<Step>({ kind: "idle" })
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [dragging, setDragging] = useState(false)
  const [buildEnabled, setBuildEnabled] = useState(false)
  const [buildChecked, setBuildChecked] = useState(true)
  const [buildLog, setBuildLog] = useState("")
  const [precheck, setPrecheck] = useState<Precheck>({ status: "idle" })
  const inputRef = useRef<HTMLInputElement>(null)
  const logRef = useRef<HTMLPreElement>(null)
  const closeTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const buildAbort = useRef<AbortController | null>(null)
  // True from the confirm click until the flow ends or fails (guards double submit).
  const inFlight = useRef(false)
  // Incremented on reset so late async results from a closed dialog are ignored.
  const generation = useRef(0)

  // Stop timers and in-flight requests when the component unmounts.
  useEffect(
    () => () => {
      clearTimeout(closeTimer.current)
      buildAbort.current?.abort()
    },
    []
  )

  // Ask once per dialog opening whether the server can build images.
  useEffect(() => {
    if (!open) return
    let cancelled = false
    ;(async () => {
      let enabled = false
      try {
        enabled = (await getImageBuildConfig())?.enabled === true
      } catch {
        enabled = false
      }
      // State is already false on open (see reset), so only a positive answer changes it.
      if (!cancelled && enabled) setBuildEnabled(true)
    })()
    return () => {
      cancelled = true
    }
  }, [open])

  // Keep the newest log output in view.
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [buildLog, step.kind])

  // Run the upload checks as soon as a folder is loaded, before anything is built or registered.
  // If the check cannot run, the upload may continue and the server decides.
  const previewResource = step.kind === "preview" ? step.resource : null
  useEffect(() => {
    if (!previewResource) return
    let cancelled = false
    setPrecheck({ status: "checking" })
    checkAgentManifest(previewResource)
      .then((report) => {
        if (!cancelled) setPrecheck({ status: "done", report })
      })
      .catch(() => {
        if (!cancelled) setPrecheck({ status: "unavailable" })
      })
    return () => {
      cancelled = true
    }
  }, [previewResource])

  const reset = useCallback(() => {
    generation.current++
    clearTimeout(closeTimer.current)
    buildAbort.current?.abort()
    buildAbort.current = null
    inFlight.current = false
    setStep({ kind: "idle" })
    setError(null)
    setNotice(null)
    setDragging(false)
    setBuildEnabled(false)
    setBuildChecked(true)
    setBuildLog("")
    setPrecheck({ status: "idle" })
    if (inputRef.current) inputRef.current.value = ""
  }, [])

  const close = useCallback(() => {
    setOpen(false)
    reset()
  }, [reset])

  const handleClose = () => {
    if (step.kind !== "submitting") close()
  }

  const applyLoad = (gen: number, result: LoadResult) => {
    if (gen !== generation.current) return
    setNotice(result.multipleItems ? "Only one folder is supported; using the first one you dropped." : null)
    if (result.ok) {
      setError(null)
      setBuildChecked(Boolean(result.summary.image))
      setStep({ kind: "preview", resource: result.resource, summary: result.summary, buildContext: result.buildContext })
    } else {
      setError(result.error)
      setStep({ kind: "idle" })
    }
  }

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    setDragging(false)
    if (step.kind !== "idle") return
    setError(null)
    setStep({ kind: "reading" })
    const gen = generation.current
    // Must be invoked synchronously: DataTransfer is cleared after the handler.
    loadManifestFromDataTransfer(e.dataTransfer).then((r) => applyLoad(gen, r))
  }

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const list = e.target.files
    if (!list || list.length === 0) return
    setError(null)
    setStep({ kind: "reading" })
    const gen = generation.current
    loadManifestFromFileList(Array.from(list)).then((r) => applyLoad(gen, r))
    // Allow choosing the same folder again.
    e.target.value = ""
  }

  /**
   * Records a compliance rejection on the Rejected tab, warns, and closes the dialog.
   * A rejection is not an error the user can fix in the dialog.
   */
  const recordRejection = async (
    loaded: Loaded,
    message: string,
    gen: number,
    known?: RejectedUpload["compliance"],
  ) => {
    let compliance: RejectedUpload["compliance"] = known
    if (compliance === undefined) {
      try {
        compliance = await checkAgentManifest(loaded.resource)
      } catch {
        compliance = undefined
      }
    }
    if (gen !== generation.current) return
    const { name, namespace, tag, description, image } = loaded.summary
    const spec = (loaded.resource as { spec?: { standard?: AgentStandard } }).spec
    recordRejectedUpload({
      id: rejectedId(namespace, name, tag),
      name,
      namespace: namespace ?? "default",
      tag: tag ?? "latest",
      description,
      image,
      rejectedAt: new Date().toISOString(),
      error: message,
      compliance,
      standard: spec?.standard,
      resource: loaded.resource,
    })
    const failed = compliance ? uploadFailures(compliance).length : undefined
    toast.warning(`${name} was not added`, {
      description:
        failed === undefined || failed === 0
          ? `It does not meet the standard. See the Rejected tab.`
          : `It failed ${failed} ${failed === 1 ? "check" : "checks"}. See the Rejected tab.`,
    })
    onRejected?.()
    close()
  }

  /**
   * Pre-checks the manifest for compliance, then registers it. If the pre-check itself cannot run,
   * the upload proceeds and the server decides.
   */
  const register = async (loaded: Loaded, gen: number) => {
    setStep({ kind: "submitting", ...loaded })
    setError(null)
    let precheck: RejectedUpload["compliance"]
    try {
      precheck = await checkAgentManifest(loaded.resource)
    } catch {
      precheck = undefined
    }
    if (gen !== generation.current) return
    const failures = uploadFailures(precheck)
    if (precheck && failures.length > 0) {
      await recordRejection(loaded, rejectionMessage(failures), gen, precheck)
      return
    }
    try {
      const status = await registerAgent(loaded.resource)
      if (gen !== generation.current) return
      removeRejectedUpload(rejectedId(loaded.summary.namespace, loaded.summary.name, loaded.summary.tag))
      setStep({ kind: "success", summary: loaded.summary, status })
      onRegistered()
      closeTimer.current = setTimeout(close, CLOSE_DELAY_MS)
    } catch (err) {
      if (gen !== generation.current) return
      if (err instanceof Error && isComplianceRejection(err.message)) {
        await recordRejection(loaded, err.message, gen)
        return
      }
      inFlight.current = false
      setError(describeError(err, "Failed to register the agent"))
      setStep({ kind: "preview", ...loaded })
    }
  }

  // Packs the folder, uploads it, follows the build to completion and then
  // registers the Agent. This is the first (and only) point where file
  // contents are read.
  const runBuild = async (loaded: Loaded & { buildContext: BuildContext }, image: string) => {
    const gen = generation.current
    const controller = new AbortController()
    buildAbort.current = controller
    const { signal } = controller
    const stale = () => gen !== generation.current || signal.aborted
    const setStage = (stage: BuildStage) =>
      setStep((s) => (s.kind === "building" && s.stage !== stage ? { ...s, stage } : s))
    const failBuild = (message: string) => {
      inFlight.current = false
      setError(message)
      setStep({ kind: "build-failed", ...loaded })
    }

    setError(null)
    setBuildLog("")
    setStep({ kind: "building", stage: "packing", ...loaded })
    try {
      const tar = await createTar(loaded.buildContext.files)
      if (stale()) return
      const started = await startImageBuild(image, tar, { signal })
      if (stale()) return
      setStage("building")

      let since = 0
      let failures = 0
      for (;;) {
        await sleep(BUILD_POLL_MS, signal)
        if (stale()) return
        let state: ImageBuildState
        try {
          state = await getImageBuild(started.id, since, { signal })
        } catch (err) {
          if (stale()) return
          // Tolerate brief network blips, but an unknown build id is final.
          const gone = err instanceof ImageBuildError && err.status === 404
          if (gone || ++failures >= MAX_POLL_FAILURES) throw err
          continue
        }
        if (stale()) return
        failures = 0
        if (typeof state.nextOffset === "number") since = state.nextOffset
        if (state.log) setBuildLog((log) => appendLog(log, state.log))
        if (state.status === "failed") return failBuild(state.error || "The image build failed.")
        if (state.status === "succeeded") break
        setStage(state.phase === "pushing" ? "pushing" : "building")
      }
    } catch (err) {
      if (stale()) return
      return failBuild(describeImageBuildError(err, "The image build failed"))
    }
    if (stale()) return
    await register(loaded, gen)
  }

  const canBuild = (ctx?: BuildContext): ctx is BuildContext => buildEnabled && !!ctx && ctx.hasDockerfile && !ctx.error

  const handleConfirm = () => {
    if (step.kind !== "preview" || inFlight.current) return // prevents double submit
    if (precheck.status === "checking" || precheck.status === "idle") return // wait for the upload checks
    inFlight.current = true
    const { resource, summary, buildContext } = step
    // A failed upload check ends the flow here: nothing is built or registered.
    const failures = precheck.status === "done" ? uploadFailures(precheck.report) : []
    if (precheck.status === "done" && failures.length > 0) {
      void recordRejection({ resource, summary, buildContext }, rejectionMessage(failures), generation.current, precheck.report)
      return
    }
    const image = summary.image
    if (buildChecked && image && canBuild(buildContext)) {
      void runBuild({ resource, summary, buildContext }, image)
    } else {
      void register({ resource, summary, buildContext }, generation.current)
    }
  }

  const handleRetryBuild = () => {
    if (step.kind !== "build-failed" || inFlight.current) return
    const { resource, summary, buildContext } = step
    if (!summary.image || !buildContext) return
    inFlight.current = true
    void runBuild({ resource, summary, buildContext }, summary.image)
  }

  const handleBackToPreview = () => {
    if (step.kind !== "build-failed") return
    const { resource, summary, buildContext } = step
    setError(null)
    setBuildLog("")
    setStep({ kind: "preview", resource, summary, buildContext })
  }

  const openPicker = () => inputRef.current?.click()

  const summary =
    step.kind === "preview" || step.kind === "submitting" || step.kind === "success" ? step.summary : null
  const submitting = step.kind === "submitting"
  const buildContext = step.kind === "preview" || step.kind === "submitting" ? step.buildContext : undefined
  const buildImage = summary?.image
  const buildOffered = canBuild(buildContext)
  const buildOn = buildOffered && buildChecked && Boolean(buildImage)
  const buildStep = step.kind === "building" || step.kind === "build-failed" ? step : null
  // The upload checks run on load. A failure blocks the build and the registration.
  const previewFailures = step.kind === "preview" && precheck.status === "done" ? uploadFailures(precheck.report) : []
  const blocked = previewFailures.length > 0
  // "idle" is the moment between loading a folder and the checks starting.
  const checking = step.kind === "preview" && (precheck.status === "checking" || precheck.status === "idle")

  return (
    <>
      <Button variant="outline" className={className} onClick={() => setOpen(true)}>
        <Upload className="h-4 w-4 mr-2" aria-hidden="true" />
        Add agent
      </Button>

      <Dialog open={open} onOpenChange={(o) => !o && handleClose()}>
        <DialogContent onClose={handleClose} className="max-w-lg">
          <DialogHeader>
            <DialogTitle className="text-lg">Add agent</DialogTitle>
            <DialogDescription>
              {buildEnabled ? (
                <>
                  Register an agent from its project folder. <span className="font-mono">agent.yaml</span> is read for the
                  preview; the rest of the folder is only uploaded if you choose to build the image.
                </>
              ) : (
                <>
                  Register an agent from its project folder. Only <span className="font-mono">agent.yaml</span> is read.
                </>
              )}
            </DialogDescription>
          </DialogHeader>

          {step.kind === "success" && summary ? (
            <div className="py-6 text-center" role="status" aria-live="polite">
              <CheckCircle className="h-10 w-10 mx-auto mb-3 text-green-600 dark:text-green-400" aria-hidden="true" />
              <p className="text-sm font-medium">
                {step.status === "unchanged" ? `${summary.name} is already up to date` : `Registered ${summary.name}`}
              </p>
              <p className="text-xs text-muted-foreground mt-1">The agent now appears in the catalog</p>
            </div>
          ) : buildStep ? (
            <div className="space-y-4">
              {buildStep.kind === "building" ? (
                <div className="flex items-center gap-2 text-sm" role="status" aria-live="polite">
                  <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                  {STAGE_LABEL[buildStep.stage]}
                </div>
              ) : (
                error && (
                  <div className="p-3 bg-destructive/10 border border-destructive/20 rounded-md" role="alert">
                    <p className="text-sm text-destructive">{error}</p>
                  </div>
                )
              )}

              {(buildLog || buildStep.kind === "build-failed") && (
                <pre
                  ref={logRef}
                  role="log"
                  aria-label="Build log"
                  data-testid="build-log"
                  className="max-h-64 overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap break-all"
                >
                  {buildLog || "No build output."}
                </pre>
              )}

              <div className="flex justify-end gap-2 pt-1">
                {buildStep.kind === "building" ? (
                  <Button type="button" variant="ghost" onClick={handleClose}>
                    Cancel
                  </Button>
                ) : (
                  <>
                    <Button type="button" variant="ghost" onClick={handleBackToPreview}>
                      Back
                    </Button>
                    <Button type="button" onClick={handleRetryBuild}>
                      Retry build
                    </Button>
                  </>
                )}
              </div>
            </div>
          ) : summary ? (
            <div className="space-y-4">
              <dl className="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-2 text-sm rounded-md border bg-muted/30 p-3">
                <dt className="text-muted-foreground">Name</dt>
                <dd className="font-mono break-all">{summary.name}</dd>
                <dt className="text-muted-foreground">Namespace</dt>
                <dd className="font-mono break-all">{summary.namespace ?? "default"}</dd>
                {summary.tag && (
                  <>
                    <dt className="text-muted-foreground">Tag</dt>
                    <dd className="font-mono break-all">{summary.tag}</dd>
                  </>
                )}
                {summary.description && (
                  <>
                    <dt className="text-muted-foreground">Description</dt>
                    <dd>{summary.description}</dd>
                  </>
                )}
                <dt className="text-muted-foreground">Image</dt>
                <dd className={cn("break-all", summary.image ? "font-mono" : "text-muted-foreground")}>
                  {summary.image ?? "No image specified"}
                </dd>
              </dl>

              {summary.warnings.length > 0 && (
                <ul className="text-xs text-amber-700 dark:text-amber-400 space-y-1" aria-label="Warnings">
                  {summary.warnings.map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              )}

              <section className="space-y-2" aria-label="Upload checks" data-testid="upload-checks">
                <div className="flex items-baseline justify-between gap-2">
                  <h3 className="text-sm font-medium">Upload checks</h3>
                  <span className="text-xs text-muted-foreground" role="status">
                    {precheck.status === "checking" && "Running checks\u2026"}
                    {precheck.status === "done" &&
                      (() => {
                        const { checks } = groupChecks(precheck.report.results ?? [])
                        const passed = checks.filter((c) => c.result.status === "pass").length
                        return `${passed} of ${checks.length} passed`
                      })()}
                  </span>
                </div>
                {precheck.status === "unavailable" && (
                  <p className="text-xs text-muted-foreground" data-testid="checks-unavailable">
                    The checks could not run here. The server checks the agent when you register it.
                  </p>
                )}
                {precheck.status === "done" && <ChecksList results={precheck.report.results ?? []} />}
                {blocked && (
                  <p className="text-xs text-red-600 dark:text-red-400" data-testid="checks-blocked">
                    {plural(previewFailures.length, "check")} failed, so this agent will not be built or registered. Move
                    it to Rejected, or fix agent.yaml and drop the folder again.
                  </p>
                )}
              </section>

              {buildEnabled && buildContext?.error && (
                <p className="text-xs text-muted-foreground" data-testid="build-unavailable">
                  The image cannot be built from this folder: {buildContext.error} The agent can still be registered.
                </p>
              )}
              {buildEnabled && buildContext && !buildContext.error && !buildContext.hasDockerfile && (
                <p className="text-xs text-muted-foreground" data-testid="build-no-dockerfile">
                  No Dockerfile was found at the top level of this folder, so the agent will only be registered.
                </p>
              )}
              {buildOffered && buildContext && !blocked && (
                <div className="space-y-2 rounded-md border p-3" data-testid="build-option">
                  <div className="flex items-start gap-2">
                    <Checkbox
                      id="agent-folder-build"
                      className="mt-0.5"
                      checked={buildOn}
                      disabled={!buildImage || submitting}
                      onCheckedChange={(c) => setBuildChecked(c === true)}
                    />
                    <Label htmlFor="agent-folder-build" className="leading-snug">
                      {buildImage ? (
                        <>
                          Build and push image <span className="font-mono break-all">{buildImage}</span> before registering
                        </>
                      ) : (
                        "Build and push image before registering"
                      )}
                    </Label>
                  </div>
                  {!buildImage && (
                    <p className="text-xs text-muted-foreground">Set spec.source.image in agent.yaml to enable building.</p>
                  )}
                  <p className="text-xs text-muted-foreground">
                    Will upload {plural(buildContext.fileCount, "file")} ({formatBytes(buildContext.totalBytes)}).
                    {buildContext.excluded.length > 0 && <> Not uploaded: {buildContext.excluded.join(", ")}.</>}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    <span className="font-mono">.env</span> files and other secrets are never sent.
                  </p>
                  {buildContext.unreadable > 0 && (
                    <p className="text-xs text-amber-700 dark:text-amber-400">
                      {plural(buildContext.unreadable, "entry")} could not be read and will be skipped.
                    </p>
                  )}
                </div>
              )}

              {!buildOn && !blocked && (
                <p className="text-xs text-muted-foreground">
                  Only agent.yaml is read. The image must already be built and pushed.
                </p>
              )}

              {notice && <p className="text-xs text-muted-foreground">{notice}</p>}

              {error && (
                <div className="p-3 bg-destructive/10 border border-destructive/20 rounded-md" role="alert">
                  <p className="text-sm text-destructive">{error}</p>
                </div>
              )}

              <div className="flex justify-end gap-2 pt-1">
                <Button type="button" variant="ghost" onClick={handleClose} disabled={submitting}>
                  Cancel
                </Button>
                <Button type="button" onClick={handleConfirm} disabled={submitting || checking}>
                  {submitting ? (
                    <>
                      <Loader2 className="h-4 w-4 mr-2 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                      Registering&hellip;
                    </>
                  ) : blocked ? (
                    "Move to Rejected"
                  ) : buildOn ? (
                    "Build and register agent"
                  ) : (
                    "Register agent"
                  )}
                </Button>
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              <div
                role="group"
                tabIndex={0}
                aria-label="Agent folder drop zone: drag and drop your agent folder, or press Enter to choose one"
                data-testid="agent-folder-dropzone"
                data-dragging={dragging}
                onKeyDown={(e) => {
                  if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
                    e.preventDefault()
                    openPicker()
                  }
                }}
                onDragEnter={(e) => {
                  e.preventDefault()
                  setDragging(true)
                }}
                onDragOver={(e) => {
                  e.preventDefault()
                  setDragging(true)
                }}
                onDragLeave={(e) => {
                  if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragging(false)
                }}
                onDrop={handleDrop}
                className={cn(
                  "flex flex-col items-center justify-center gap-3 rounded-lg border-2 border-dashed p-10 text-center transition-colors",
                  "focus:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2",
                  dragging ? "border-primary bg-primary/5" : "border-muted-foreground/30 hover:border-muted-foreground/50"
                )}
              >
                {step.kind === "reading" ? (
                  <>
                    <Loader2 className="h-8 w-8 animate-spin motion-reduce:animate-none text-muted-foreground" aria-hidden="true" />
                    <p className="text-sm" role="status">Reading agent.yaml&hellip;</p>
                  </>
                ) : (
                  <>
                    <FolderUp className="h-8 w-8 text-muted-foreground" aria-hidden="true" />
                    <p className="text-sm font-medium">Drag and drop your agent folder here</p>
                    <p className="text-xs text-muted-foreground">or</p>
                    <Button type="button" variant="outline" size="sm" onClick={openPicker}>
                      Choose folder
                    </Button>
                  </>
                )}
              </div>

              <input
                ref={inputRef}
                type="file"
                className="hidden"
                data-testid="agent-folder-input"
                aria-label="Choose agent folder"
                tabIndex={-1}
                onChange={handleInputChange}
                {...({ webkitdirectory: "" } as Record<string, string>)}
              />

              {error && (
                <div className="p-3 bg-destructive/10 border border-destructive/20 rounded-md" role="alert">
                  <p className="text-sm text-destructive">{error}</p>
                </div>
              )}
              {notice && !error && <p className="text-xs text-muted-foreground">{notice}</p>}

              <p className="text-xs text-muted-foreground">
                {buildEnabled
                  ? "Only agent.yaml is read until you confirm. Nothing is uploaded before that."
                  : "Only agent.yaml is read. The image must already be built and pushed."}
              </p>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
