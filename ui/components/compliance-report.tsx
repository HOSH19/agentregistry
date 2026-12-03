"use client"

/**
 * Renders an agent compliance report: overall verdict, declared standard facts,
 * and a per-criterion pass/fail list. Used for stored agents and rejected uploads.
 */

import { Check, Minus, X } from "lucide-react"
import type { AgentComplianceView, AgentStandard } from "@/lib/ui-shims"

/** Returns the criterion description, falling back to its id with dashes replaced by spaces. */
function criterionTitle(id: string, description?: string): string {
  if (description) return description
  return id.replace(/-/g, " ")
}

type Mark = {
  label: "Pass" | "Fail" | "Skipped" | "Checked at deploy"
  Icon: typeof Check
  className: string
}

/**
 * Tells whether a not-yet-evaluated result is a deploy-only rule. Those are skipped at upload
 * because no Deployment exists yet, and the skip message says so.
 */
function isDeployTime(status: string, message?: string): boolean {
  return status !== "pass" && status !== "fail" && /deploy/i.test(message ?? "")
}

/** Maps a result status to its label, icon, and colour classes. */
function markFor(status: string, deployTime: boolean): Mark {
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
  if (deployTime) {
    return {
      label: "Checked at deploy",
      Icon: Minus,
      className: "bg-sky-500/15 text-sky-600 dark:text-sky-400",
    }
  }
  return {
    label: "Skipped",
    Icon: Minus,
    className: "bg-muted text-muted-foreground",
  }
}

/** Round icon badge for a result status, with a screen-reader label. */
function StatusMark({
  status,
  size = "sm",
  deployTime = false,
}: {
  status: string
  size?: "sm" | "md"
  deployTime?: boolean
}) {
  const mark = markFor(status, deployTime)
  const box = size === "md" ? "h-8 w-8" : "h-5 w-5"
  const icon = size === "md" ? "h-4 w-4" : "h-3.5 w-3.5"
  return (
    <span className={`inline-flex ${box} shrink-0 items-center justify-center rounded-full ${mark.className}`}>
      <mark.Icon className={icon} aria-hidden="true" />
      <span className="sr-only">{mark.label}</span>
    </span>
  )
}

/** Lists the label/value pairs of the standard fields the agent declared, skipping empty ones. */
function declaredFacts(standard: AgentStandard): Array<{ label: string; value: string }> {
  const facts: Array<{ label: string; value: string }> = []
  if (standard.owner) facts.push({ label: "Owner", value: standard.owner })
  if (standard.riskTier) facts.push({ label: "Risk tier", value: standard.riskTier })
  if (standard.dataClassification) facts.push({ label: "Data", value: standard.dataClassification })
  if (standard.license) facts.push({ label: "License", value: standard.license })
  if (standard.domains?.length) facts.push({ label: "Domains", value: standard.domains.join(", ") })
  if (standard.oasfSkills?.length) facts.push({ label: "Skills", value: standard.oasfSkills.join(", ") })
  return facts
}

/** Shows the verdict, declared facts, and criteria results for an agent compliance report. */
export function ComplianceReport({
  compliance,
  standard,
  rejected = false,
  note,
}: {
  compliance: AgentComplianceView
  standard?: AgentStandard
  /** The agent was refused at upload and is not in the registry. */
  rejected?: boolean
  note?: string
}) {
  const results = compliance.results ?? []
  const passed = results.filter((result) => result.status === "pass").length
  const failed = results.filter((result) => result.status === "fail").length
  const notChecked = results.filter((result) => result.status !== "pass" && result.status !== "fail")
  const deferred = notChecked.filter((result) => isDeployTime(result.status, result.message)).length
  const skipped = notChecked.length - deferred
  const meets = compliance.passed === true
  const facts = standard ? declaredFacts(standard) : []
  const summary = [
    `${passed} passed`,
    failed > 0 ? `${failed} failed` : "",
    skipped > 0 ? `${skipped} not checked yet` : "",
    deferred > 0 ? `${deferred} checked at deploy` : "",
  ].filter(Boolean).join(" · ")

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-3">
        <StatusMark status={meets ? "pass" : "fail"} size="md" />
        <div className="min-w-0">
          <p className="text-sm font-medium">
            {rejected ? "Rejected: does not meet the standard" : meets ? "Meets the standard" : "Does not meet the standard"}
          </p>
          <p className="text-xs text-muted-foreground">
            {[compliance.profile, summary].filter(Boolean).join(" · ")}
          </p>
        </div>
      </div>

      {note && <p className="text-xs text-muted-foreground">{note}</p>}

      {(facts.length > 0 || standard?.intendedUse || standard?.humanOversight) && (
        <dl className="grid grid-cols-1 gap-x-6 gap-y-2 rounded-lg border bg-muted/40 px-3 py-3 sm:grid-cols-2">
          {facts.map((fact) => (
            <div key={fact.label} className="min-w-0">
              <dt className="text-[11px] uppercase tracking-wide text-muted-foreground">{fact.label}</dt>
              <dd className="text-sm break-words">{fact.value}</dd>
            </div>
          ))}
          {standard?.intendedUse && (
            <div className="min-w-0 sm:col-span-2">
              <dt className="text-[11px] uppercase tracking-wide text-muted-foreground">Intended use</dt>
              <dd className="text-sm">{standard.intendedUse}</dd>
            </div>
          )}
          {standard?.humanOversight && (
            <div className="min-w-0 sm:col-span-2">
              <dt className="text-[11px] uppercase tracking-wide text-muted-foreground">Human oversight</dt>
              <dd className="text-sm">{standard.humanOversight}</dd>
            </div>
          )}
        </dl>
      )}

      {results.length > 0 && (
        <ul className="divide-y rounded-lg border">
          {results.map((result) => (
            <li key={result.id} className="flex items-center gap-3 px-3 py-2.5">
              <StatusMark
                status={result.status}
                deployTime={isDeployTime(result.status, result.message)}
              />
              <p className="min-w-0 flex-1 text-sm leading-snug">{criterionTitle(result.id, result.description)}</p>
            </li>
          ))}
        </ul>
      )}

      {compliance.disclaimer && (
        <p className="text-xs leading-relaxed text-muted-foreground">{compliance.disclaimer}</p>
      )}
    </div>
  )
}
