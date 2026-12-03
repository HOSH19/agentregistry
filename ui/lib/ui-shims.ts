// UI compat shims for the v1alpha1 refactor.
//
// The `make gen-client` regen in commit ebdb837 renamed every symbol
// the UI consumes (listServersV0 → listMcpserversAllNamespaces,
// ServerResponse → MCPServer, etc.) and changed the type shape from
// the flat legacy `{server: {...}}` to the K8s-style
// `{apiVersion, kind, metadata, spec}`. Rather than rewrite every
// rendering component to read the new nested envelope, this module
// exposes:
//
//   - Adapter types that reconstruct the old flat `{server: {...}}`
//     shape from the new envelope.
//   - Alias list functions that default the path namespace and map
//     responses through the adapter.
//   - Old symbol names (ServerResponse / SkillResponse / etc.) as
//     exports so imports stay source-compatible.
//
// Longer-term the UI should speak the envelope directly. This shim
// lets the CI pipeline build while that migration happens separately.

import type {
  Agent,
  AgentSpec,
  Deployment,
} from "@/lib/api/types.gen"
import {
  applyDeployment as applyDeploymentRaw,
  listAgents as listAgentsRaw,
} from "@/lib/api/sdk.gen"

// Cross-namespace listing used to be its own endpoint
// (`/v0/{plural}` returning all namespaces). After the route flatten it
// merged into the namespaced list with a `?namespace=all` query
// sentinel; the shim still wants that semantic, so layer it on top of
// any caller-supplied query.
function withAllNamespaces<Q extends Record<string, unknown> | undefined>(query: Q): Q {
  return { namespace: "all", ...(query ?? {}) } as unknown as Q
}

// ----------------------------------------------------------------------------
// Old-shape wire types. Each mirrors the legacy `{server: {...}}` /
// `{skill: {...}}` wrapper the UI consumed before the regen.
// ----------------------------------------------------------------------------

type LegacyInner<Spec, Extras = object> = Spec & {
  name: string
  // namespace is always populated by the adapter from ObjectMeta.namespace,
  // but test/stories mocks construct LegacyInner directly without it.
  namespace?: string
  tag: string
  title?: string
  // $schema is a legacy ServerJson-only field; tolerated on the inner type so
  // fixtures can pin a schema URL without widening McpServerSpec.
  $schema?: string
  _meta?: Record<string, any>
  publishedAt?: string
  updatedAt?: string
  status?: string
} & Extras

// Legacy responses had `_meta` at BOTH the outer level and the nested
// `.server`/`.skill`/etc. level — the outer copy typically held
// MCP registry "official"/"publisher-provided" flags while the inner
// copy held spec-authored metadata. Shim populates both from
// ObjectMeta.annotations.

/** Governance declaration on an Agent spec, defined here so the catalog can render it without a client regen. */
export interface AgentStandard {
  owner?: string
  domains?: string[]
  oasfSkills?: string[]
  license?: string
  documentationUrl?: string
  intendedUse?: string
  riskTier?: "low" | "medium" | "high"
  dataClassification?: string
  humanOversight?: string
}

/** Compliance report stored on agent status; `passed` is false when an error-severity rule failed. */
export interface AgentComplianceView {
  profile?: string
  passed?: boolean
  /** Set by the report endpoint: whether the server enforces the profile. */
  enforced?: boolean
  disclaimer?: string
  results?: Array<{
    id: string
    description?: string
    gate?: string
    severity?: string
    frameworks?: string[]
    status: string
    message?: string
  }>
}

export interface AgentResponse {
  agent: LegacyInner<AgentSpec, { standard?: AgentStandard; compliance?: AgentComplianceView }>
  _meta?: Record<string, any>
}

// ----------------------------------------------------------------------------
// Envelope → legacy-shape adapters.
// ----------------------------------------------------------------------------

// namespace is now optional in the regen'd ObjectMeta because the wire
// strips "default" — fall back to "default" so legacy renderers keep
// composing display IDs the same way.
function inner<Spec extends object>(
  meta: { name: string; namespace?: string; tag?: string; annotations?: Record<string, string>; createdAt?: string },
  spec: Spec,
): LegacyInner<Spec> {
  return {
    ...spec,
    name: meta.name,
    namespace: meta.namespace ?? "default",
    tag: meta.tag ?? "",
    publishedAt: meta.createdAt,
    _meta: meta.annotations ?? {},
  } as LegacyInner<Spec>
}

export function toAgentResponse(a: Agent): AgentResponse {
  const raw = a as Agent & {
    spec: AgentSpec & { standard?: AgentStandard }
    status?: { compliance?: AgentComplianceView }
  }
  const agent = inner(raw.metadata, raw.spec) as AgentResponse["agent"]
  agent.standard = raw.spec.standard
  agent.compliance = raw.status?.compliance
  return { agent, _meta: a.metadata.annotations ?? {} }
}

// ----------------------------------------------------------------------------
// List-function aliases. Each wraps the regen'd *AllNamespaces endpoint and
// maps items through the adapter.
//
// Legacy callers expect `{ query: { cursor, limit } }` + a response with a
// `metadata: { nextCursor }` field. The shim threads those through the new
// cursor-based list surface.
// ----------------------------------------------------------------------------

interface LegacyListOpts {
  throwOnError?: true
  query?: { cursor?: string; limit?: number }
}

interface LegacyListMetadata {
  nextCursor?: string
}

export async function listAgentsV0(opts?: LegacyListOpts): Promise<{
  data: { agents: AgentResponse[]; metadata: LegacyListMetadata }
}> {
  const { data } = await listAgentsRaw({
    throwOnError: true,
    query: withAllNamespaces(opts?.query),
  })
  return {
    data: {
      agents: (data?.items ?? []).map(toAgentResponse),
      metadata: { nextCursor: data?.nextCursor },
    },
  }
}

// ----------------------------------------------------------------------------
// Agent create payload type (flat `{name, tag, ...spec}` JSON).
// ----------------------------------------------------------------------------

export interface AgentJson extends AgentSpec {
  name: string
  tag: string
}

// ----------------------------------------------------------------------------
// deployServer: legacy imperative deploy endpoint replaced by declarative
// Deployment upsert. Legacy body fields: {serverName, tag, env,
// runtimeId, resourceType}. Translate to a Deployment envelope.
// ----------------------------------------------------------------------------

export interface DeployServerBody {
  serverName: string
  tag: string
  env?: Record<string, string>
  runtimeId: string
  resourceType?: "agent" | "mcp" | string
}

function resourceTypeToKind(rt?: string): string {
  switch (rt) {
    case "agent":
      return "Agent"
    case "mcp":
    case undefined:
    case "":
      return "MCPServer"
    default:
      return rt.charAt(0).toUpperCase() + rt.slice(1)
  }
}

export async function deployServer(opts: { throwOnError?: true; body: DeployServerBody }): Promise<{
  data: Deployment
}> {
  // serverName is a DNS-1123 subdomain; no slash to split.
  const namespace = "default"
  const name = opts.body.serverName
  const kind = resourceTypeToKind(opts.body.resourceType)
  // Deployment name is derived from the (kind, target name) pair so that
  // multiple deployments of different resource types can coexist in a
  // namespace. Keep this stable so the legacy UI can find/update it.
  const deploymentName = `${name}-${kind.toLowerCase()}`
  const { data } = await applyDeploymentRaw({
    throwOnError: true,
    path: { name: deploymentName }, query: namespace !== "default" ? { namespace } : undefined,
    body: {
      apiVersion: "ar.dev/v1alpha1",
      kind: "Deployment",
      metadata: { namespace, name: deploymentName },
      spec: {
        targetRef: { kind, name, namespace, tag: opts.body.tag },
        runtimeRef: { kind: "Runtime", name: opts.body.runtimeId, namespace },
        env: opts.body.env,
      },
    },
  })
  return { data: data as Deployment }
}
