/** Tests the localStorage-backed rejected-upload history: ordering, replacement, cap, and corrupt data. */

import { beforeEach, describe, expect, it, vi } from "vitest"
import {
  REJECTED_STORAGE_KEY,
  canRecheck,
  failedCriteria,
  loadRejectedUploads,
  recordRejectedUpload,
  refreshRejectedUploads,
  rejectedId,
  removeRejectedUpload,
  type RejectedUpload,
} from "../rejected-uploads"

/** A stand-in for the manifest that was refused. */
const MANIFEST = { apiVersion: "ar.dev/v1alpha1", kind: "Agent", metadata: { name: "bot" } }

/** Builds a RejectedUpload fixture for the given agent name, with optional overrides. */
function upload(name: string, overrides: Partial<RejectedUpload> = {}): RejectedUpload {
  return {
    id: rejectedId("default", name, "1.0.0"),
    name,
    namespace: "default",
    tag: "1.0.0",
    rejectedAt: "2026-12-03T06:00:00Z",
    error: "compliance: [owner-declared] spec.standard.owner is required",
    ...overrides,
  }
}

beforeEach(() => window.localStorage.clear())

describe("rejected uploads", () => {
  it("builds ids with defaults for a missing namespace or tag", () => {
    expect(rejectedId(undefined, "bot", undefined)).toBe("default/bot:latest")
    expect(rejectedId("team-a", "bot", "2")).toBe("team-a/bot:2")
  })

  it("keeps newest first and survives a reload", () => {
    recordRejectedUpload(upload("first"))
    recordRejectedUpload(upload("second"))
    expect(loadRejectedUploads().map((e) => e.name)).toEqual(["second", "first"])
  })

  it("replaces an earlier rejection of the same agent", () => {
    recordRejectedUpload(upload("bot", { error: "compliance: old" }))
    recordRejectedUpload(upload("other"))
    recordRejectedUpload(upload("bot", { error: "compliance: new" }))
    const list = loadRejectedUploads()
    expect(list.map((e) => e.name)).toEqual(["bot", "other"])
    expect(list[0].error).toBe("compliance: new")
  })

  it("removes one entry", () => {
    recordRejectedUpload(upload("a"))
    recordRejectedUpload(upload("b"))
    expect(removeRejectedUpload(rejectedId("default", "a", "1.0.0")).map((e) => e.name)).toEqual(["b"])
    expect(loadRejectedUploads().map((e) => e.name)).toEqual(["b"])
  })

  it("caps the list", () => {
    for (let i = 0; i < 60; i++) recordRejectedUpload(upload(`bot-${i}`))
    const list = loadRejectedUploads()
    expect(list).toHaveLength(50)
    expect(list[0].name).toBe("bot-59")
  })

  it.each([
    ["not json", "{"],
    ["not an array", `{"a":1}`],
  ])("ignores corrupt storage (%s)", (_name, raw) => {
    window.localStorage.setItem(REJECTED_STORAGE_KEY, raw)
    expect(loadRejectedUploads()).toEqual([])
  })

  it("drops malformed entries but keeps valid ones", () => {
    window.localStorage.setItem(REJECTED_STORAGE_KEY, JSON.stringify([{ nope: true }, upload("ok")]))
    expect(loadRejectedUploads().map((e) => e.name)).toEqual(["ok"])
  })

  it("counts failed upload checks only when the report is known, ignoring deploy checks", () => {
    expect(failedCriteria(upload("a"))).toBeUndefined()
    expect(
      failedCriteria(upload("a", {
        resource: MANIFEST,
        compliance: { results: [{ id: "x", status: "fail" }, { id: "y", status: "pass" }, { id: "z", status: "fail" }, { id: "d", gate: "deploy", status: "fail" }] },
      })),
    ).toBe(2)
  })

  it("does not count the checks of an entry saved without its manifest", () => {
    expect(failedCriteria(upload("a", { compliance: { results: [{ id: "x", status: "fail" }] } }))).toBeUndefined()
  })

  it("can re-check only entries that kept their manifest", () => {
    expect(canRecheck(upload("a"))).toBe(false)
    expect(canRecheck(upload("a", { resource: MANIFEST }))).toBe(true)
  })
})

describe("refreshRejectedUploads", () => {
  const fresh = {
    profile: "agent-standard/v2",
    passed: false,
    results: [{ id: "identity", gate: "apply", severity: "error", status: "fail", message: "spec.standard.owner is required" }],
  }

  it("replaces an old report and error with the current ones", async () => {
    recordRejectedUpload(upload("bot", {
      resource: MANIFEST,
      error: "compliance: [owner-declared] old",
      compliance: { profile: "agent-standard/v1", results: [{ id: "owner-declared", status: "fail" }] },
    }))
    const check = vi.fn().mockResolvedValue(fresh)

    const list = await refreshRejectedUploads(check)

    expect(check).toHaveBeenCalledWith(MANIFEST)
    expect(list[0].compliance).toEqual(fresh)
    expect(list[0].error).toBe("compliance: [identity] spec.standard.owner is required")
    expect(loadRejectedUploads()[0].compliance).toEqual(fresh)
  })

  it("leaves entries without a manifest alone and never calls the check for them", async () => {
    recordRejectedUpload(upload("old", { compliance: { profile: "agent-standard/v1", results: [] } }))
    const check = vi.fn()

    const list = await refreshRejectedUploads(check)

    expect(check).not.toHaveBeenCalled()
    expect(list[0].compliance?.profile).toBe("agent-standard/v1")
  })

  it("keeps an entry as it was when its check fails", async () => {
    recordRejectedUpload(upload("bot", { resource: MANIFEST, error: "compliance: kept" }))

    const list = await refreshRejectedUploads(vi.fn().mockRejectedValue(new Error("down")))

    expect(list[0].error).toBe("compliance: kept")
    expect(list[0].compliance).toBeUndefined()
  })

  it("keeps the previous error when the agent no longer fails an upload check", async () => {
    recordRejectedUpload(upload("bot", { resource: MANIFEST, error: "compliance: kept" }))
    const passing = { profile: "agent-standard/v2", passed: true, results: [{ id: "identity", gate: "apply", status: "pass" }] }

    const list = await refreshRejectedUploads(vi.fn().mockResolvedValue(passing))

    expect(list[0].error).toBe("compliance: kept")
    expect(list[0].compliance).toEqual(passing)
  })

  it("does not undo an entry dismissed while the checks ran", async () => {
    recordRejectedUpload(upload("gone", { resource: MANIFEST }))
    recordRejectedUpload(upload("stays", { resource: MANIFEST }))
    const check = vi.fn().mockImplementation(async () => {
      removeRejectedUpload(rejectedId("default", "gone", "1.0.0"))
      return fresh
    })

    const list = await refreshRejectedUploads(check)

    expect(list.map((e) => e.name)).toEqual(["stays"])
    expect(loadRejectedUploads().map((e) => e.name)).toEqual(["stays"])
  })
})
