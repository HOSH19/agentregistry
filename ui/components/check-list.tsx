"use client"

/**
 * The upload checks as a short list. Each row shows a pass or fail mark and the check name. A
 * small dropdown explains what the check does and what it found. Deploy-time checks appear
 * inside the last row's dropdown, because they are not run until the agent is deployed.
 *
 * Props:
 *   results: the rule results of a compliance report.
 *
 * Usage: <ChecksList results={report.results ?? []} />
 */

import { useId, useState } from "react"
import { Check, ChevronDown, Minus, X } from "lucide-react"
import { checkKind, checkTitle, groupChecks, type CheckKind, type CheckResult, type UploadCheck } from "@/lib/upload-checks"
import { cn } from "@/lib/utils"

type Mark = {
  label: "Pass" | "Fail" | "Skipped"
  Icon: typeof Check
  className: string
}

/** Maps a result status to its label, icon, and colour classes. */
function markFor(status: string): Mark {
  if (status === "pass") {
    return {
      label: "Pass",
      Icon: Check,
      className: "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400",
    }
  }
  if (status === "fail") {
    return {
      label: "Fail",
      Icon: X,
      className: "bg-red-500/15 text-red-600 dark:text-red-400",
    }
  }
  return {
    label: "Skipped",
    Icon: Minus,
    className: "bg-muted text-muted-foreground",
  }
}

/** Round icon badge for a result status, with a screen-reader label. */
export function StatusMark({ status, size = "sm" }: { status: string; size?: "sm" | "md" }) {
  const mark = markFor(status)
  const box = size === "md" ? "h-8 w-8" : "h-5 w-5"
  const icon = size === "md" ? "h-4 w-4" : "h-3.5 w-3.5"
  return (
    <span className={`inline-flex ${box} shrink-0 items-center justify-center rounded-full ${mark.className}`}>
      <mark.Icon className={icon} aria-hidden="true" />
      <span className="sr-only">{mark.label}</span>
    </span>
  )
}

/** One check: a toggle row and, when open, the explanation panel. Failed checks start open. */
function CheckRow({ check }: { check: UploadCheck }) {
  const { result, atDeploy } = check
  const failed = result.status === "fail"
  const [open, setOpen] = useState(failed)
  const panelId = useId()

  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center gap-3 px-3 py-2.5 text-left transition-colors hover:bg-muted/40 focus:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <StatusMark status={result.status} />
        <span className="min-w-0 flex-1 text-sm font-medium leading-snug">{checkTitle(result.id)}</span>
        <ChevronDown
          className={cn("h-4 w-4 shrink-0 text-muted-foreground transition-transform", open && "rotate-180")}
          aria-hidden="true"
        />
      </button>
      {open && (
        <div id={panelId} className="space-y-2 pb-3 pl-11 pr-3 text-xs leading-relaxed">
          {result.description && <p className="text-muted-foreground">{result.description}</p>}
          {result.message && (
            <p className={failed ? "text-red-600 dark:text-red-400" : "text-muted-foreground"}>
              <span className="font-medium">{failed ? "Problem: " : "Result: "}</span>
              {result.message}
            </p>
          )}
          {atDeploy.length > 0 && (
            <div className="rounded-md border border-sky-500/30 bg-sky-500/5 p-2">
              <p className="font-medium text-sky-700 dark:text-sky-400">Checked at deploy</p>
              <ul className="mt-1 space-y-1 text-muted-foreground">
                {atDeploy.map((item) => (
                  <li key={item.id}>
                    <span className="font-medium text-foreground">{checkTitle(item.id)}.</span>{" "}
                    {item.description}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </li>
  )
}

/** The two groups the upload checks fall into, in the order they are shown. */
const GROUPS: Array<{ kind: CheckKind; heading: string; hint: string }> = [
  {
    kind: "declared",
    heading: "Declarations",
    hint: "What the author states about the agent. The registry checks that it is filled in.",
  },
  {
    kind: "structure",
    heading: "File structure",
    hint: "What the files say. The registry checks the form of each image digest and reference.",
  },
]

/** Lists the upload checks of a report in two groups, with deploy-time checks folded into the last one. */
export function ChecksList({ results }: { results: CheckResult[] }) {
  const { checks, unattached } = groupChecks(results)
  return (
    <div className="space-y-4">
      {GROUPS.map((group) => {
        const rows = checks.filter((check) => checkKind(check.result.id) === group.kind)
        if (rows.length === 0) return null
        return (
          <div key={group.kind} className="space-y-1.5">
            <div>
              <p className="text-xs font-medium">{group.heading}</p>
              <p className="text-[11px] text-muted-foreground">{group.hint}</p>
            </div>
            <ul className="divide-y rounded-lg border" aria-label={group.heading}>
              {rows.map((check) => (
                <CheckRow key={`${check.result.id}:${check.result.status}`} check={check} />
              ))}
            </ul>
          </div>
        )
      })}
      {unattached.length > 0 && (
        <p className="text-xs text-muted-foreground">
          Also checked at deploy: {unattached.map((item) => checkTitle(item.id)).join(", ")}.
        </p>
      )}
    </div>
  )
}
