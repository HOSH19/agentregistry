"use client"

/**
 * List card and detail view for uploads the registry rejected on a compliance failure,
 * shown in the Rejected tab.
 */

import { Bot, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { ComplianceReport } from "@/components/compliance-report"
import { canRecheck, failedCriteria, type RejectedUpload } from "@/lib/rejected-uploads"

/** Formats an ISO timestamp for display, returning the input unchanged when it is not a valid date. */
function formatWhen(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
}

/** Clickable list row for a rejected upload, with a dismiss button. */
export function RejectedUploadCard({
  upload,
  onClick,
  onDismiss,
}: {
  upload: RejectedUpload
  onClick: () => void
  onDismiss: () => void
}) {
  const failed = failedCriteria(upload)
  return (
    <div
      className="group flex items-start gap-3.5 py-4 px-2 -mx-2 rounded-md cursor-pointer transition-colors hover:bg-muted/50"
      onClick={onClick}
    >
      <div className="w-10 h-10 rounded bg-primary/8 flex items-center justify-center flex-shrink-0 mt-0.5">
        <Bot className="h-4 w-4 text-primary" aria-hidden="true" />
      </div>

      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2 mb-0.5">
          <h3 className="text-lg font-semibold truncate">{upload.name}</h3>
          <span className="inline-flex items-center gap-1 text-xs font-medium text-red-600 dark:text-red-400">
            <X className="h-3.5 w-3.5" aria-hidden="true" />
            {failed === undefined || failed === 0 ? "Rejected" : `Rejected: ${failed} ${failed === 1 ? "check" : "checks"} failed`}
          </span>
        </div>

        {upload.description && (
          <p className="text-[15px] text-muted-foreground line-clamp-1 mb-2">{upload.description}</p>
        )}

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
          <span className="font-mono">{upload.tag}</span>
          <span>{formatWhen(upload.rejectedAt)}</span>
        </div>
      </div>

      <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity shrink-0">
        <Button
          variant="ghost"
          size="icon"
          className="h-7 w-7 text-muted-foreground hover:text-destructive"
          onClick={(e) => {
            e.stopPropagation()
            onDismiss()
          }}
          aria-label={`Dismiss ${upload.name}`}
          title="Dismiss"
        >
          <X className="h-3.5 w-3.5" aria-hidden="true" />
        </Button>
      </div>
    </div>
  )
}

/** Detail view for a rejected upload, showing its compliance report or the server error. */
export function RejectedUploadDetail({ upload }: { upload: RejectedUpload }) {
  return (
    <div className="space-y-6">
      <div className="flex items-start gap-4">
        <div className="w-12 h-12 rounded bg-primary/8 flex items-center justify-center flex-shrink-0">
          <Bot className="h-6 w-6 text-primary" />
        </div>
        <div className="flex-1 min-w-0">
          <h1 className="text-2xl font-bold truncate mb-1">{upload.name}</h1>
          {upload.description && <p className="text-[15px] text-muted-foreground">{upload.description}</p>}
        </div>
      </div>

      <div className="flex flex-wrap gap-2">
        <span className="px-2.5 py-1 bg-muted rounded text-sm font-mono">{upload.tag}</span>
        <span className="px-2.5 py-1 bg-muted rounded text-sm">Not added to the registry</span>
        <span className="px-2.5 py-1 bg-muted rounded text-sm">{formatWhen(upload.rejectedAt)}</span>
      </div>

      <section>
        <h3 className="text-sm font-semibold uppercase tracking-wider text-muted-foreground mb-2">Standard</h3>
        {upload.compliance && canRecheck(upload) ? (
          <ComplianceReport compliance={upload.compliance} standard={upload.standard} rejected />
        ) : (
          <div className="space-y-2">
            <p className="text-sm text-muted-foreground">{upload.error}</p>
            {upload.compliance && (
              <p className="text-xs text-muted-foreground" data-testid="rejected-outdated">
                This record was saved by an earlier version of the checks and cannot be checked again.
                Drop the folder again to see it against the current checks, or dismiss this record.
              </p>
            )}
          </div>
        )}
      </section>
    </div>
  )
}
