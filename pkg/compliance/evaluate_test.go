package compliance

// This file tests profile loading, rule evaluation, gating, and status recording.

import (
	"strings"
	"testing"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
)

// uploadChecks are the five checks that run on the agent files at upload, in
// the order a report lists them.
var uploadChecks = []string{
	"identity",
	"classification",
	"pinned-image",
	"pinned-dependencies",
	"high-risk-safeguards",
}

// digest returns a sha256 digest string made of 64 copies of char.
func digest(char string) string {
	return "sha256:" + strings.Repeat(char, 64)
}

// pinnedImage returns an image reference pinned by digest.
func pinnedImage() string {
	return "ghcr.io/acme/agent@" + digest("a")
}

// compliantAgent returns a low-risk agent that passes every default-profile
// rule.
func compliantAgent() *v1alpha1.Agent {
	return &v1alpha1.Agent{
		Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1"},
		Spec: v1alpha1.AgentSpec{
			Source: &v1alpha1.AgentSource{Image: pinnedImage()},
			Skills: []v1alpha1.ResourceRef{{Name: "search", Tag: "1.2.0"}},
			Standard: &v1alpha1.AgentStandard{
				Owner:              "platform-team",
				Domains:            []string{"customer-support"},
				OASFSkills:         []string{"natural-language-processing/dialogue"},
				License:            "Apache-2.0",
				DocumentationURL:   "https://example.com/bot",
				IntendedUse:        "Answer product questions.",
				RiskTier:           v1alpha1.RiskTierLow,
				DataClassification: "internal",
			},
		},
	}
}

// highRiskAgent returns a high-risk agent with oversight declared and both
// evidence attestations listed, but none approved.
func highRiskAgent() *v1alpha1.Agent {
	a := compliantAgent()
	a.Spec.Standard.RiskTier = v1alpha1.RiskTierHigh
	a.Spec.Standard.HumanOversight = "A reviewer approves every outbound action."
	a.Spec.Standard.Attestations = []v1alpha1.Attestation{
		{Type: "eval-report", Digest: digest("a")},
		{Type: "model-card", Digest: digest("b")},
	}
	return a
}

// TestDefaultProfileLoadsKnownRules checks the embedded profile has a version,
// a disclaimer, and exactly one rule per implementation.
func TestDefaultProfileLoadsKnownRules(t *testing.T) {
	profile := DefaultProfile()
	if profile.Version != "agent-standard/v2" {
		t.Fatalf("version = %q", profile.Version)
	}
	if profile.Disclaimer == "" {
		t.Fatal("disclaimer is empty")
	}
	if len(profile.Rules) != len(checks) {
		t.Fatalf("rules = %d, implementations = %d", len(profile.Rules), len(checks))
	}
	for _, rule := range profile.Rules {
		if _, ok := checks[rule.ID]; !ok {
			t.Fatalf("rule %q has no implementation", rule.ID)
		}
		if rule.Description == "" {
			t.Fatalf("rule %q has no description", rule.ID)
		}
	}
}

// TestUploadChecksAreFive pins the upload checks: exactly five apply-gate
// rules, in a fixed order, all blocking.
func TestUploadChecksAreFive(t *testing.T) {
	var got []string
	for _, rule := range DefaultProfile().Rules {
		if rule.Gate != GateApply {
			continue
		}
		got = append(got, rule.ID)
		if rule.Severity != SeverityError {
			t.Errorf("%s severity = %s, want error", rule.ID, rule.Severity)
		}
	}
	if strings.Join(got, ",") != strings.Join(uploadChecks, ",") {
		t.Fatalf("apply-gate checks = %v, want %v", got, uploadChecks)
	}
}

// TestEvaluate checks individual rule outcomes for agents and deployments.
func TestEvaluate(t *testing.T) {
	profile := DefaultProfile()
	tests := []struct {
		name        string
		agent       *v1alpha1.Agent
		deploy      *v1alpha1.Deployment
		rule        string
		status      string
		wantMessage string
	}{
		{name: "empty agent fails identity", agent: &v1alpha1.Agent{}, rule: "identity", status: StatusFail},
		{name: "empty agent fails classification", agent: &v1alpha1.Agent{}, rule: "classification", status: StatusFail},
		{name: "complete agent passes identity", agent: compliantAgent(), rule: "identity", status: StatusPass},
		{name: "complete agent passes classification", agent: compliantAgent(), rule: "classification", status: StatusPass},
		{name: "missing owner fails identity", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Standard.Owner = ""
			return a
		}(), rule: "identity", status: StatusFail, wantMessage: "spec.standard.owner"},
		{name: "missing license fails identity", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Standard.License = ""
			return a
		}(), rule: "identity", status: StatusFail, wantMessage: "spec.standard.license"},
		{name: "missing risk tier fails classification", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Standard.RiskTier = ""
			return a
		}(), rule: "classification", status: StatusFail, wantMessage: "spec.standard.riskTier"},
		{name: "unknown risk tier fails classification", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Standard.RiskTier = "extreme"
			return a
		}(), rule: "classification", status: StatusFail, wantMessage: "not low, medium, or high"},
		{name: "missing data classification fails classification", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Standard.DataClassification = ""
			return a
		}(), rule: "classification", status: StatusFail, wantMessage: "spec.standard.dataClassification"},
		{name: "unpinned image fails", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Source.Image = "ghcr.io/acme/agent:1"
			return a
		}(), rule: "pinned-image", status: StatusFail},
		{name: "no image passes pinned image", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Source = nil
			return a
		}(), rule: "pinned-image", status: StatusPass},
		{name: "pinned dependencies pass", agent: compliantAgent(), rule: "pinned-dependencies", status: StatusPass},
		{name: "empty skill tag fails", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Skills[0].Tag = ""
			return a
		}(), rule: "pinned-dependencies", status: StatusFail, wantMessage: "missing tag on spec.skills[0].tag"},
		{name: "latest tag fails", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Skills[0].Tag = "latest"
			return a
		}(), rule: "pinned-dependencies", status: StatusFail, wantMessage: "latest"},
		{name: "low risk passes safeguards", agent: compliantAgent(), rule: "high-risk-safeguards", status: StatusPass},
		{name: "high risk without oversight fails", agent: func() *v1alpha1.Agent {
			a := highRiskAgent()
			a.Spec.Standard.HumanOversight = ""
			return a
		}(), rule: "high-risk-safeguards", status: StatusFail, wantMessage: "humanOversight"},
		{name: "high risk without evidence fails", agent: func() *v1alpha1.Agent {
			a := highRiskAgent()
			a.Spec.Standard.Attestations = nil
			return a
		}(), rule: "high-risk-safeguards", status: StatusFail, wantMessage: "eval-report is missing"},
		{name: "high risk with bad digest fails", agent: func() *v1alpha1.Agent {
			a := highRiskAgent()
			a.Spec.Standard.Attestations[1].Digest = "not-a-digest"
			return a
		}(), rule: "high-risk-safeguards", status: StatusFail, wantMessage: "model-card needs a sha256 digest"},
		{name: "high risk listed evidence passes safeguards", agent: highRiskAgent(), rule: "high-risk-safeguards", status: StatusPass},
		{name: "model ref skipped without deployment", agent: compliantAgent(), rule: "model-ref-present", status: StatusSkip},
		{name: "model ref required on deploy", agent: compliantAgent(), deploy: &v1alpha1.Deployment{}, rule: "model-ref-present", status: StatusFail},
		{name: "model ref passes when set", agent: compliantAgent(), deploy: &v1alpha1.Deployment{
			Spec: v1alpha1.DeploymentSpec{ModelRef: &v1alpha1.ModelRef{Name: "default"}},
		}, rule: "model-ref-present", status: StatusPass},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := Evaluate(profile, Input{Agent: tt.agent, Deployment: tt.deploy})
			got := findResult(t, report, tt.rule)
			if got.Status != tt.status {
				t.Fatalf("status = %s (%s), want %s", got.Status, got.Message, tt.status)
			}
			if tt.wantMessage != "" && !strings.Contains(got.Message, tt.wantMessage) {
				t.Fatalf("message = %q, want it to contain %q", got.Message, tt.wantMessage)
			}
		})
	}
}

// TestCheckListsEveryProblem checks one check reports all of its problems in
// one message, so an author can fix them together.
func TestCheckListsEveryProblem(t *testing.T) {
	agent := compliantAgent()
	agent.Spec.Standard.Owner = ""
	agent.Spec.Standard.License = ""
	agent.Spec.Standard.IntendedUse = ""
	got := findResult(t, Evaluate(DefaultProfile(), Input{Agent: agent}), "identity")
	for _, want := range []string{"spec.standard.owner", "spec.standard.license", "spec.standard.intendedUse"} {
		if !strings.Contains(got.Message, want) {
			t.Errorf("message %q does not mention %s", got.Message, want)
		}
	}
}

// TestCompliantAgentPassesEveryUploadCheck checks a complete low-risk agent
// passes all five upload checks and the report as a whole.
func TestCompliantAgentPassesEveryUploadCheck(t *testing.T) {
	report := Evaluate(DefaultProfile(), Input{Agent: compliantAgent()})
	for _, id := range uploadChecks {
		if got := findResult(t, report, id); got.Status != StatusPass {
			t.Errorf("%s = %s (%s)", id, got.Status, got.Message)
		}
	}
	if !report.Passed() {
		t.Fatalf("report failed: %s", Summary(report.Blocking("")))
	}
}

// TestHighRiskEvidenceRequiresApproval checks high-risk evidence fails at
// deploy until its digests are approved on agent status.
func TestHighRiskEvidenceRequiresApproval(t *testing.T) {
	agent := highRiskAgent()
	profile := DefaultProfile()
	unapproved := Evaluate(profile, Input{Agent: agent})
	if findResult(t, unapproved, "high-risk-safeguards").Status != StatusPass {
		t.Fatal("listed evidence should pass the upload check")
	}
	if findResult(t, unapproved, "high-risk-evidence").Status != StatusFail {
		t.Fatal("unapproved evidence should fail the deploy rule")
	}
	if len(unapproved.Blocking(GateApply)) != 0 {
		t.Fatalf("apply gate blocked: %s", Summary(unapproved.Blocking(GateApply)))
	}
	agent.Status.Compliance = &v1alpha1.AgentCompliance{Approvals: []v1alpha1.AttestationApproval{
		{Type: "eval-report", Digest: digest("a")},
		{Type: "model-card", Digest: digest("b")},
	}}
	approved := Evaluate(profile, Input{Agent: agent})
	if findResult(t, approved, "high-risk-evidence").Status != StatusPass {
		t.Fatalf("approved evidence: %s", findResult(t, approved, "high-risk-evidence").Message)
	}
}

// TestPassedIgnoresDeploySkips checks a rule skipped because no Deployment
// exists neither fails the report nor blocks the apply gate.
func TestPassedIgnoresDeploySkips(t *testing.T) {
	report := Evaluate(DefaultProfile(), Input{Agent: compliantAgent()})
	if findResult(t, report, "model-ref-present").Status != StatusSkip {
		t.Fatal("model-ref-present should be skipped without a deployment")
	}
	if !report.Passed() {
		t.Fatalf("deploy skips should not fail the report: %s", Summary(report.Blocking("")))
	}
	if len(report.Blocking(GateApply)) != 0 {
		t.Fatalf("apply gate blocked: %s", Summary(report.Blocking(GateApply)))
	}
}

// TestEnforceRejectsApplyFailures checks Enforce returns apply-gate failures
// for agents and ignores other kinds.
func TestEnforceRejectsApplyFailures(t *testing.T) {
	err := Enforce(DefaultProfile(), GateApply, &v1alpha1.Agent{
		Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1"},
	})
	if err == nil || !strings.Contains(err.Error(), "[identity]") {
		t.Fatalf("error = %v", err)
	}
	if err := Enforce(DefaultProfile(), GateApply, &v1alpha1.MCPServer{}); err != nil {
		t.Fatalf("non-agent: %v", err)
	}
}

// TestRecordKeepsApprovals checks Record sets the Compliant condition and
// preserves stored approvals.
func TestRecordKeepsApprovals(t *testing.T) {
	agent := compliantAgent()
	agent.Status.Compliance = &v1alpha1.AgentCompliance{Approvals: []v1alpha1.AttestationApproval{{Type: "sbom", Digest: digest("c")}}}
	report := Evaluate(DefaultProfile(), Input{Agent: agent})
	Record(&agent.Status, report)
	if !agent.Status.IsConditionTrue(ConditionType) {
		t.Fatalf("condition = %#v", agent.Status.GetCondition(ConditionType))
	}
	if len(agent.Status.Compliance.Approvals) != 1 || agent.Status.Compliance.Approvals[0].Type != "sbom" {
		t.Fatalf("approvals = %#v", agent.Status.Compliance.Approvals)
	}
	if agent.Status.Compliance.Profile != "agent-standard/v2" {
		t.Fatalf("profile = %q", agent.Status.Compliance.Profile)
	}
}

// findResult returns the report result with the given rule id, failing the
// test if it is absent.
func findResult(t *testing.T, report Report, id string) Result {
	t.Helper()
	for _, result := range report.Results {
		if result.ID == id {
			return result
		}
	}
	t.Fatalf("rule %s not in report", id)
	return Result{}
}
