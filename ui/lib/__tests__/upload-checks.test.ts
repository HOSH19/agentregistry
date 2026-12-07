/** Tests the upload-check helpers: titles, grouping of deploy checks, failures, and the refusal text. */

import { describe, expect, it } from "vitest"
import {
  checkKind,
  checkTitle,
  groupChecks,
  isDeployCheck,
  rejectionMessage,
  uploadFailures,
  type CheckResult,
} from "../upload-checks"

const pass = (id: string, extra: Partial<CheckResult> = {}): CheckResult =>
  ({ id, gate: "apply", severity: "error", status: "pass", ...extra }) as CheckResult

describe("checkTitle", () => {
  it.each([
    ["identity", "Identity"],
    ["classification", "Classification"],
    ["pinned-image", "Pinned image"],
    ["pinned-dependencies", "Pinned dependencies"],
    ["high-risk-safeguards", "High-risk safeguards"],
    ["some-new-rule", "Some new rule"],
  ])("names %s as %s", (id, title) => {
    expect(checkTitle(id)).toBe(title)
  })
})

describe("checkKind", () => {
  it.each([
    ["identity", "declared"],
    ["classification", "declared"],
    ["high-risk-safeguards", "declared"],
    ["pinned-image", "structure"],
    ["pinned-dependencies", "structure"],
    ["some-new-rule", "declared"],
  ])("puts %s under %s", (id, kind) => {
    expect(checkKind(id)).toBe(kind)
  })
})

describe("isDeployCheck", () => {
  it("recognises the deploy gate and the legacy skip message", () => {
    expect(isDeployCheck(pass("x", { gate: "deploy" }))).toBe(true)
    expect(isDeployCheck({ id: "x", status: "skip", message: "checked when the agent is deployed" } as CheckResult)).toBe(true)
    expect(isDeployCheck(pass("x"))).toBe(false)
  })
})

describe("groupChecks", () => {
  it("attaches deploy checks to the last upload check", () => {
    const { checks, unattached } = groupChecks([
      pass("identity"),
      pass("classification"),
      pass("model-ref-present", { gate: "deploy", status: "skip" }),
    ])
    expect(checks.map((c) => c.result.id)).toEqual(["identity", "classification"])
    expect(checks[0].atDeploy).toEqual([])
    expect(checks[1].atDeploy.map((d) => d.id)).toEqual(["model-ref-present"])
    expect(unattached).toEqual([])
  })

  it("keeps deploy checks aside when there is no upload check", () => {
    const { checks, unattached } = groupChecks([pass("model-ref-present", { gate: "deploy", status: "skip" })])
    expect(checks).toEqual([])
    expect(unattached.map((d) => d.id)).toEqual(["model-ref-present"])
  })
})

describe("uploadFailures", () => {
  it("returns failed upload checks and ignores deploy failures and warnings", () => {
    const failures = uploadFailures({
      passed: false,
      results: [
        pass("identity", { status: "fail", message: "owner is required" }),
        pass("classification"),
        pass("high-risk-evidence", { gate: "deploy", status: "fail" }),
        pass("soft", { status: "fail", severity: "warning" }),
      ],
    })
    expect(failures.map((f) => f.id)).toEqual(["identity"])
  })

  it("returns nothing without a report", () => {
    expect(uploadFailures(undefined)).toEqual([])
  })
})

describe("rejectionMessage", () => {
  it("joins each failure as [id] message", () => {
    expect(
      rejectionMessage([
        pass("identity", { status: "fail", message: "owner is required" }),
        pass("pinned-image", { status: "fail", message: "image has no digest" }),
      ]),
    ).toBe("compliance: [identity] owner is required; [pinned-image] image has no digest")
  })

  it("has a generic message with no failures", () => {
    expect(rejectionMessage([])).toBe("compliance: does not meet the standard")
  })
})
