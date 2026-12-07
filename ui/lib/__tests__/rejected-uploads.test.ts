/** Tests the localStorage-backed rejected-upload history: ordering, replacement, cap, and corrupt data. */

import { beforeEach, describe, expect, it } from "vitest"
import {
  REJECTED_STORAGE_KEY,
  failedCriteria,
  loadRejectedUploads,
  recordRejectedUpload,
  rejectedId,
  removeRejectedUpload,
  type RejectedUpload,
} from "../rejected-uploads"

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
        compliance: { results: [{ id: "x", status: "fail" }, { id: "y", status: "pass" }, { id: "z", status: "fail" }, { id: "d", gate: "deploy", status: "fail" }] },
      })),
    ).toBe(2)
  })
})
