package controller

// This file tests the deployment controller's compliance gate.

import (
	"strings"
	"testing"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/compliance"
)

// TestComplianceFailure checks the deploy gate blocks only when a profile is
// configured and the target is an Agent that fails a deploy-gate rule.
func TestComplianceFailure(t *testing.T) {
	profile := compliance.DefaultProfile()
	gated := &DeploymentController{Compliance: &profile}
	open := &DeploymentController{}

	agent := &v1alpha1.Agent{Spec: v1alpha1.AgentSpec{Standard: &v1alpha1.AgentStandard{RiskTier: v1alpha1.RiskTierHigh}}}
	deployment := &v1alpha1.Deployment{}

	message, blocked := gated.complianceFailure(agent, deployment)
	if !blocked || !strings.Contains(message, "[high-risk-oversight]") {
		t.Fatalf("blocked=%v message=%q", blocked, message)
	}
	if _, blocked := open.complianceFailure(agent, deployment); blocked {
		t.Fatal("nil profile must not block")
	}
	if _, blocked := gated.complianceFailure(&v1alpha1.MCPServer{}, deployment); blocked {
		t.Fatal("non-agent targets are not compliance-gated")
	}

	low := &v1alpha1.Agent{Spec: v1alpha1.AgentSpec{Standard: &v1alpha1.AgentStandard{
		Owner: "platform", Domains: []string{"support"}, OASFSkills: []string{"dialogue"},
		License: "Apache-2.0", DocumentationURL: "https://example.com/a", IntendedUse: "Answer questions.",
		RiskTier: v1alpha1.RiskTierLow, DataClassification: "internal",
	}}}
	withModel := &v1alpha1.Deployment{Spec: v1alpha1.DeploymentSpec{ModelRef: &v1alpha1.ModelRef{Name: "default"}}}
	if _, blocked := gated.complianceFailure(low, withModel); blocked {
		t.Fatal("a low-risk agent with a modelRef should pass the deploy gate")
	}
}
