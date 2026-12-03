package v1alpha1

// This file tests agent-standard validation and compliance status serialization.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestValidateAgentStandard checks Agent validation of the spec.standard
// block, including the field path reported for each error.
func TestValidateAgentStandard(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	tests := []struct {
		name    string
		spec    AgentSpec
		wantErr string
	}{
		{name: "absent standard", spec: AgentSpec{}},
		{
			name: "well formed",
			spec: AgentSpec{Standard: &AgentStandard{
				Owner: "platform-team", RiskTier: RiskTierHigh,
				DataClassification: "confidential",
				DocumentationURL:   "https://example.com/agent",
				Attestations:       []Attestation{{Type: "eval-report", URL: "https://example.com/r", Digest: digest}},
			}},
		},
		{
			name:    "bad risk tier",
			spec:    AgentSpec{Standard: &AgentStandard{RiskTier: "extreme"}},
			wantErr: "spec.standard.riskTier",
		},
		{
			name:    "http documentation",
			spec:    AgentSpec{Standard: &AgentStandard{DocumentationURL: "http://example.com/a"}},
			wantErr: "spec.standard.documentationUrl",
		},
		{
			name:    "bad digest",
			spec:    AgentSpec{Standard: &AgentStandard{Attestations: []Attestation{{Type: "eval-report", Digest: "sha256:abcd"}}}},
			wantErr: "spec.standard.attestations[0].digest",
		},
		{
			name:    "bad skill id",
			spec:    AgentSpec{Standard: &AgentStandard{OASFSkills: []string{"Not A Skill"}}},
			wantErr: "spec.standard.oasfSkills[0]",
		},
		{
			name:    "blank owner",
			spec:    AgentSpec{Standard: &AgentStandard{Owner: "  "}},
			wantErr: "spec.standard.owner",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := &Agent{Metadata: ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1"}, Spec: tt.spec}
			err := agent.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

// TestAgentComplianceStatusRoundTrip checks the compliance block and Compliant
// condition survive status marshal and unmarshal, and that nil status clears
// them.
func TestAgentComplianceStatusRoundTrip(t *testing.T) {
	in := &Agent{}
	in.Status.SetCondition(Condition{Type: "Compliant", Status: ConditionFalse, Reason: "NonCompliant", Message: "missing owner"})
	in.Status.Compliance = &AgentCompliance{
		Profile: "agent-standard/v1",
		Passed:  false,
		Results: []AgentComplianceResult{{ID: "owner-declared", Gate: "apply", Severity: "error", Status: "fail"}},
		Approvals: []AttestationApproval{{
			Type:   "eval-report",
			Digest: "sha256:" + strings.Repeat("cd", 32),
		}},
	}
	raw, err := in.MarshalStatus()
	require.NoError(t, err)

	out := &Agent{}
	require.NoError(t, out.UnmarshalStatus(raw))
	require.True(t, out.Status.IsConditionTrue("Compliant") == false)
	require.NotNil(t, out.Status.GetCondition("Compliant"))
	require.Equal(t, "NonCompliant", out.Status.GetCondition("Compliant").Reason)
	require.Equal(t, in.Status.Compliance.Approvals, out.Status.Compliance.Approvals)
	require.Equal(t, "owner-declared", out.Status.Compliance.Results[0].ID)

	cleared := &Agent{}
	require.NoError(t, cleared.UnmarshalStatus(nil))
	require.Nil(t, cleared.Status.Compliance)
}
