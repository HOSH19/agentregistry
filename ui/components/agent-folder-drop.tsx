"use client"

// AgentFolderDrop: a header button that opens a dialog where the user drops an
// agent project folder (e.g. examples/helloagent/). The browser reads ONLY the
// folder's top-level agent.yaml manifest, shows a preview, and on confirmation
// registers the Agent via POST /v0/apply (SDK `applyBatch`). Images are not
// built here: spec.source.image must already be pushed.
//
// Props:
//   onRegistered: () => void  - called once the Agent was registered, so the
//                               page can refetch its list.
//   className?:   string      - layout classes for the trigger button.
//
// Usage: <AgentFolderDrop onRegistered={refetch} className="ml-auto" />

import { useCallback, useEffect, useRef, useState } from "react"
import { CheckCircle, FolderUp, Loader2, Upload } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { applyBatch } from "@/lib/admin-api"
import {
  describeError,
  filesFromFileList,
  loadManifestFromDataTransfer,
  loadManifestFromFiles,
  type LoadResult,
  type ManifestSummary,
} from "@/lib/agent-folder"
import type { Agent } from "@/lib/api/types.gen"
import { cn } from "@/lib/utils"

export interface AgentFolderDropProps {
  onRegistered: () => void
  className?: string
}

type Step =
  | { kind: "idle" }
  | { kind: "reading" }
  | { kind: "preview"; resource: Agent; summary: ManifestSummary }
  | { kind: "submitting"; resource: Agent; summary: ManifestSummary }
  | { kind: "success"; summary: ManifestSummary; status: string }

const CLOSE_DELAY_MS = 1500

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

export function AgentFolderDrop({ onRegistered, className }: AgentFolderDropProps) {
  const [open, setOpen] = useState(false)
  const [step, setStep] = useState<Step>({ kind: "idle" })
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [dragging, setDragging] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const closeTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  // Incremented on reset so late async results from a closed dialog are ignored.
  const generation = useRef(0)

  useEffect(() => () => clearTimeout(closeTimer.current), [])

  const reset = useCallback(() => {
    generation.current++
    clearTimeout(closeTimer.current)
    setStep({ kind: "idle" })
    setError(null)
    setNotice(null)
    setDragging(false)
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
      setStep({ kind: "preview", resource: result.resource, summary: result.summary })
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
    const files = filesFromFileList(list)
    loadManifestFromFiles(files).then((r) => applyLoad(gen, r))
    // Allow choosing the same folder again.
    e.target.value = ""
  }

  const handleRegister = async () => {
    if (step.kind !== "preview") return // prevents double submit
    const { resource, summary } = step
    const gen = generation.current
    setStep({ kind: "submitting", resource, summary })
    setError(null)
    try {
      const status = await registerAgent(resource)
      if (gen !== generation.current) return
      setStep({ kind: "success", summary, status })
      onRegistered()
      closeTimer.current = setTimeout(close, CLOSE_DELAY_MS)
    } catch (err) {
      if (gen !== generation.current) return
      setError(describeError(err, "Failed to register the agent"))
      setStep({ kind: "preview", resource, summary })
    }
  }

  const openPicker = () => inputRef.current?.click()

  const summary = step.kind === "preview" || step.kind === "submitting" || step.kind === "success" ? step.summary : null
  const submitting = step.kind === "submitting"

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
              Register an agent from its project folder. Only <span className="font-mono">agent.yaml</span> is read.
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

              <p className="text-xs text-muted-foreground">
                Only agent.yaml is read. The image must already be built and pushed.
              </p>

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
                <Button type="button" onClick={handleRegister} disabled={submitting}>
                  {submitting ? (
                    <>
                      <Loader2 className="h-4 w-4 mr-2 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                      Registering&hellip;
                    </>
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
                Only agent.yaml is read. The image must already be built and pushed.
              </p>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
