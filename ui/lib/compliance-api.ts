/**
 * Client for the registry's compliance endpoints (plain fetch, since the generated SDK does
 * not cover them): a stored agent's report and a check of a manifest that is not stored.
 */

import type { AgentComplianceView } from "@/lib/ui-shims"

/** Returns the API base URL without a trailing slash. */
function apiBaseUrl(): string {
  const base = process.env.NEXT_PUBLIC_API_URL || (typeof window !== "undefined" && window.location.origin) || ""
  return base.replace(/\/+$/, "")
}

/** Error text the apply endpoint returns for a profile failure. */
export const COMPLIANCE_ERROR_PREFIX = "compliance:"

/** Tells whether an apply error message is a compliance rejection. */
export function isComplianceRejection(message: string): boolean {
  return message.startsWith(COMPLIANCE_ERROR_PREFIX)
}

/** Parses a compliance response, throwing on a non-OK status. */
async function readReport(res: Response): Promise<AgentComplianceView> {
  if (!res.ok) throw new Error(`Compliance request failed with status ${res.status}`)
  return (await res.json()) as AgentComplianceView
}

/** Live report for a stored agent. Works whether or not enforcement is on. */
export async function getAgentCompliance(
  name: string,
  tag: string,
  namespace?: string,
  signal?: AbortSignal,
): Promise<AgentComplianceView> {
  const query = namespace && namespace !== "default" ? `?namespace=${encodeURIComponent(namespace)}` : ""
  const url = `${apiBaseUrl()}/v0/agents/${encodeURIComponent(name)}/${encodeURIComponent(tag)}/compliance${query}`
  return readReport(await fetch(url, { signal, headers: { Accept: "application/json" } }))
}

/** Report for an Agent manifest that was never stored, for example a rejected upload. */
export async function checkAgentManifest(resource: unknown, signal?: AbortSignal): Promise<AgentComplianceView> {
  const res = await fetch(`${apiBaseUrl()}/v0/compliance/check`, {
    method: "POST",
    signal,
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify(resource),
  })
  return readReport(res)
}
