package compliance

// This file tests profile loading, rule evaluation, gating, and status recording.

import (
	"strings"
	"testing"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
)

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

// TestDefaultProfileLoadsKnownRules checks the embedded profile has a version,
// a disclaimer, and exactly one rule per implementation.
func TestDefaultProfileLoadsKnownRules(t *testing.T) {
	profile := DefaultProfile()
	if profile.Version != "agent-standard/v1" {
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
	}
}

// TestEvaluate checks individual rule outcomes for agents and deployments.
func TestEvaluate(t *testing.T) {
	profile := DefaultProfile()
	tests := []struct {
		name   string
		agent  *v1alpha1.Agent
		deploy *v1alpha1.Deployment
		rule   string
		status string
	}{
		{name: "empty agent fails metadata", agent: &v1alpha1.Agent{}, rule: "metadata-complete", status: StatusFail},
		{name: "complete low risk passes metadata", agent: compliantAgent(), rule: "metadata-complete", status: StatusPass},
		{name: "unpinned image fails", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Source.Image = "ghcr.io/acme/agent:1"
			return a
		}(), rule: "image-digest-pinned", status: StatusFail},
		{name: "no image passes digest rule", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Source = nil
			return a
		}(), rule: "image-digest-pinned", status: StatusPass},
		{name: "empty skill tag fails", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Skills[0].Tag = ""
			return a
		}(), rule: "refs-pinned", status: StatusFail},
		{name: "latest tag warns", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Skills[0].Tag = "latest"
			return a
		}(), rule: "refs-not-floating", status: StatusFail},
		{name: "low risk skips oversight failure", agent: compliantAgent(), rule: "high-risk-oversight", status: StatusPass},
		{name: "high risk without oversight fails", agent: func() *v1alpha1.Agent {
			a := compliantAgent()
			a.Spec.Standard.RiskTier = v1alpha1.RiskTierHigh
			return a
		}(), rule: "high-risk-oversight", status: StatusFail},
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
		})
	}
}

// TestHighRiskEvidenceRequiresApproval checks high-risk evidence fails until
// its digests are approved on agent status.
func TestHighRiskEvidenceRequiresApproval(t *testing.T) {
	agent := compliantAgent()
	agent.Spec.Standard.RiskTier = v1alpha1.RiskTierHigh
	agent.Spec.Standard.HumanOversight = "A reviewer approves every outbound action."
	agent.Spec.Standard.Attestations = []v1alpha1.Attestation{
		{Type: "eval-report", Digest: digest("a")},
		{Type: "model-card", Digest: digest("b")},
	}
	profile := DefaultProfile()
	unapproved := Evaluate(profile, Input{Agent: agent})
	if findResult(t, unapproved, "high-risk-evidence").Status != StatusFail {
		t.Fatal("unapproved evidence should fail")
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

// TestPassedIgnoresWarningsAndSkips checks warnings and skipped rules neither
// fail the report nor block the apply gate.
func TestPassedIgnoresWarningsAndSkips(t *testing.T) {
	agent := compliantAgent()
	agent.Spec.Skills[0].Tag = "latest"
	report := Evaluate(DefaultProfile(), Input{Agent: agent})
	if !report.Passed() {
		t.Fatalf("warnings and deploy skips should not fail the report: %s", Summary(report.Blocking("")))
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
	if err == nil || !strings.Contains(err.Error(), "[metadata-complete]") {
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
	if agent.Status.Compliance.Profile != "agent-standard/v1" {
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
