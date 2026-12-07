/**
 * Helpers for the upload checks shown in the catalog and in the Add agent dialog.
 *
 * The server profile has a few checks that run on the agent files at upload and a few that only
 * run at deploy. This module turns a flat report into what the UI shows: one row per upload
 * check, with the deploy-time checks listed inside the last row's dropdown.
 */

import type { AgentComplianceView } from "@/lib/ui-shims"

/** One rule result from a compliance report. */
export type CheckResult = NonNullable<AgentComplianceView["results"]>[number]

/** Short names for the checks in the default profile. */
const CHECK_TITLES: Record<string, string> = {
  identity: "Identity",
  classification: "Classification",
  "pinned-image": "Pinned image",
  "pinned-dependencies": "Pinned dependencies",
  "high-risk-safeguards": "High-risk safeguards",
  "high-risk-evidence": "Approved evidence",
  "model-ref-present": "Model reference",
}

/**
 * What a check looks at. "declared" checks that the author has stated a fact (an owner, a risk
 * tier, human oversight) and that it is filled in. "structure" checks the form of what the files
 * say: whether an image is a digest and whether each reference names a tag.
 */
export type CheckKind = "declared" | "structure"

const CHECK_KINDS: Record<string, CheckKind> = {
  identity: "declared",
  classification: "declared",
  "pinned-image": "structure",
  "pinned-dependencies": "structure",
  "high-risk-safeguards": "declared",
}

/** Returns whether a check reads declarations or file structure. Unknown checks count as declarations. */
export function checkKind(id: string): CheckKind {
  return CHECK_KINDS[id] ?? "declared"
}

/** Returns a short display name for a check, falling back to its id in sentence case. */
export function checkTitle(id: string): string {
  const known = CHECK_TITLES[id]
  if (known) return known
  const words = id.replace(/-/g, " ")
  return words.charAt(0).toUpperCase() + words.slice(1)
}

/**
 * Tells whether a result belongs to the deploy gate. Reports from older profiles may lack the
 * gate, so a skipped result whose message mentions deploy counts as a deploy check too.
 */
export function isDeployCheck(result: CheckResult): boolean {
  if (result.gate) return result.gate === "deploy"
  return result.status !== "pass" && result.status !== "fail" && /deploy/i.test(result.message ?? "")
}

/** An upload check with the deploy-time checks that belong in its dropdown. */
export interface UploadCheck {
  result: CheckResult
  atDeploy: CheckResult[]
}

/** The rows to show, plus any deploy checks that had no row to attach to. */
export interface GroupedChecks {
  checks: UploadCheck[]
  unattached: CheckResult[]
}

/** Splits results into upload checks and deploy checks, attaching the latter to the last upload check. */
export function groupChecks(results: CheckResult[]): GroupedChecks {
  const checks: UploadCheck[] = results.filter((r) => !isDeployCheck(r)).map((result) => ({ result, atDeploy: [] }))
  const deploy = results.filter(isDeployCheck)
  const host = checks[checks.length - 1]
  if (!host) return { checks, unattached: deploy }
  host.atDeploy = deploy
  return { checks, unattached: [] }
}

/** Returns the blocking upload failures in a report; deploy checks and warnings do not count. */
export function uploadFailures(report: AgentComplianceView | undefined): CheckResult[] {
  return (report?.results ?? []).filter(
    (r) => !isDeployCheck(r) && r.status === "fail" && r.severity !== "warning",
  )
}

/** Builds the "compliance: [id] ..." message the server uses for a refused upload. */
export function rejectionMessage(failures: CheckResult[]): string {
  if (failures.length === 0) return "compliance: does not meet the standard"
  return "compliance: " + failures.map((r) => `[${r.id}] ${r.message ?? checkTitle(r.id)}`).join("; ")
}
