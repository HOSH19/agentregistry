"use client"

/**
 * Renders an agent compliance report: overall verdict, declared standard facts, and the upload
 * checks with a small dropdown per check. Used for stored agents, rejected uploads, and the
 * Add agent preview.
 *
 * Props:
 *   compliance: the report to show.
 *   standard?:  the agent's declared spec.standard, shown as facts above the checks.
 *   rejected?:  the agent was refused at upload and is not in the registry.
 *   note?:      extra text under the verdict.
 *   scope?:     "full" (default) judges the whole report as the server does. "upload" judges only
 *               the upload checks, so an agent that waits on deploy-time checks still passes.
 */

import type { AgentComplianceView, AgentStandard } from "@/lib/ui-shims"
import { ChecksList, StatusMark } from "@/components/check-list"
import { groupChecks, uploadFailures } from "@/lib/upload-checks"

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

type Verdict = { status: "pass" | "fail" | "skip"; text: string }

/** Picks the headline for a report. */
function verdictFor(opts: { rejected: boolean; scope: "full" | "upload"; meets: boolean; failedChecks: number }): Verdict {
  const { rejected, scope, meets, failedChecks } = opts
  if (rejected) return { status: "fail", text: "Rejected: does not meet the standard" }
  if (scope === "upload") {
    return meets
      ? { status: "pass", text: "Passes the upload checks" }
      : { status: "fail", text: "Does not pass the upload checks" }
  }
  if (meets) return { status: "pass", text: "Meets the standard" }
  if (failedChecks === 0) return { status: "skip", text: "Upload checks passed; deploy checks are still open" }
  return { status: "fail", text: "Does not meet the standard" }
}

/** Shows the verdict, declared facts, and check list for an agent compliance report. */
export function ComplianceReport({
  compliance,
  standard,
  rejected = false,
  note,
  scope = "full",
}: {
  compliance: AgentComplianceView
  standard?: AgentStandard
  rejected?: boolean
  note?: string
  scope?: "full" | "upload"
}) {
  const results = compliance.results ?? []
  const { checks, unattached } = groupChecks(results)
  const passed = checks.filter((c) => c.result.status === "pass").length
  const failedChecks = checks.filter((c) => c.result.status === "fail").length
  const atDeploy = checks.reduce((n, c) => n + c.atDeploy.length, 0) + unattached.length
  const meets = scope === "upload" ? uploadFailures(compliance).length === 0 : compliance.passed === true
  const verdict = verdictFor({ rejected, scope, meets, failedChecks })
  const facts = standard ? declaredFacts(standard) : []
  const summary = [
    `${passed} of ${checks.length} checks passed`,
    atDeploy > 0 ? `${atDeploy} checked at deploy` : "",
  ].filter(Boolean).join(" · ")

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-3">
        <StatusMark status={verdict.status} size="md" />
        <div className="min-w-0">
          <p className="text-sm font-medium">{verdict.text}</p>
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

      {results.length > 0 && <ChecksList results={results} />}

      {compliance.disclaimer && (
        <p className="text-xs leading-relaxed text-muted-foreground">{compliance.disclaimer}</p>
      )}
    </div>
  )
}
