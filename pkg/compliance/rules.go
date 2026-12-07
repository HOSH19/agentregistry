package compliance

// This file holds the rule implementations that profiles select by id.

import (
	"fmt"
	"strings"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
)

// outcome is what one rule implementation returns before the profile's
// severity and framework mapping are attached.
type outcome struct {
	status  string
	message string
}

type checkFunc func(Input) outcome

// checks is the closed set of rule implementations a profile may name.
// A profile file chooses which of these run, and how they are gated and
// mapped onto frameworks. Adding a new check is a code change; relabeling
// or dropping one is a profile change.
//
// The first five are the upload checks. Each one groups related conditions
// so a report stays short: identity, classification, pinned image, pinned
// dependencies, and high-risk safeguards. The last two only make sense at
// deploy time.
var checks = map[string]checkFunc{
	"identity":             checkIdentity,
	"classification":       checkClassification,
	"pinned-image":         checkImageDigest,
	"pinned-dependencies":  checkPinnedDependencies,
	"high-risk-safeguards": checkHighRiskSafeguards,
	"high-risk-evidence":   checkHighRiskEvidence,
	"model-ref-present":    checkModelRef,
}

// pass returns a passing outcome with message.
func pass(message string) outcome { return outcome{status: StatusPass, message: message} }
// fail returns a failing outcome with message.
func fail(message string) outcome { return outcome{status: StatusFail, message: message} }
// skip returns a skipped outcome with message.
func skip(message string) outcome { return outcome{status: StatusSkip, message: message} }

// combine runs sub-checks in order and returns one outcome. If any sub-check
// fails the result fails and lists every failure, so the author can fix them
// in one pass. Otherwise it passes and lists what held.
func combine(in Input, subs ...checkFunc) outcome {
	var failed, passed []string
	for _, sub := range subs {
		out := sub(in)
		if out.status == StatusFail {
			failed = append(failed, out.message)
			continue
		}
		passed = append(passed, out.message)
	}
	if len(failed) > 0 {
		return fail(strings.Join(failed, "; "))
	}
	return pass(strings.Join(passed, "; "))
}

// checkIdentity requires a named owner and the OASF description fields.
func checkIdentity(in Input) outcome {
	return combine(in, checkOwnerDeclared, checkMetadataComplete)
}

// checkClassification requires a risk tier and a data classification.
func checkClassification(in Input) outcome {
	return combine(in, checkRiskTier, checkDataClassification)
}

// checkPinnedDependencies requires every composition ref to name a tag other
// than latest.
func checkPinnedDependencies(in Input) outcome {
	return combine(in, checkRefsPinned, checkRefsNotFloating)
}

// checkHighRiskSafeguards requires high-risk agents to declare human
// oversight and to list their evidence attestations. Other agents pass.
// Approval of the evidence digests is a separate deploy-time rule.
func checkHighRiskSafeguards(in Input) outcome {
	st := standardOf(in)
	if st == nil || st.RiskTier != v1alpha1.RiskTierHigh {
		return pass("not a high-risk agent")
	}
	return combine(in, checkHighRiskOversight, checkEvidenceListed)
}

// standardOf returns the agent's spec.standard block, or nil when the agent or
// block is absent.
func standardOf(in Input) *v1alpha1.AgentStandard {
	if in.Agent == nil {
		return nil
	}
	return in.Agent.Spec.Standard
}

// checkMetadataComplete fails unless domains, OASF skills, license,
// documentation URL, and intended use are all set.
func checkMetadataComplete(in Input) outcome {
	st := standardOf(in)
	if st == nil {
		return fail("spec.standard is required")
	}
	var missing []string
	if len(st.Domains) == 0 {
		missing = append(missing, "spec.standard.domains")
	}
	if len(st.OASFSkills) == 0 {
		missing = append(missing, "spec.standard.oasfSkills")
	}
	if strings.TrimSpace(st.License) == "" {
		missing = append(missing, "spec.standard.license")
	}
	if strings.TrimSpace(st.DocumentationURL) == "" {
		missing = append(missing, "spec.standard.documentationUrl")
	}
	if strings.TrimSpace(st.IntendedUse) == "" {
		missing = append(missing, "spec.standard.intendedUse")
	}
	if len(missing) > 0 {
		return fail("missing " + strings.Join(missing, ", "))
	}
	return pass("description fields are set")
}

// checkOwnerDeclared fails unless spec.standard.owner is non-empty.
func checkOwnerDeclared(in Input) outcome {
	st := standardOf(in)
	if st == nil || strings.TrimSpace(st.Owner) == "" {
		return fail("spec.standard.owner is required")
	}
	return pass("owner is " + st.Owner)
}

// checkRiskTier fails unless the risk tier is low, medium, or high.
func checkRiskTier(in Input) outcome {
	st := standardOf(in)
	if st == nil || st.RiskTier == "" {
		return fail("spec.standard.riskTier is required")
	}
	switch st.RiskTier {
	case v1alpha1.RiskTierLow, v1alpha1.RiskTierMedium, v1alpha1.RiskTierHigh:
		return pass("risk tier is " + string(st.RiskTier))
	default:
		return fail(fmt.Sprintf("spec.standard.riskTier %q is not low, medium, or high", st.RiskTier))
	}
}

// checkDataClassification fails unless a data classification is declared.
func checkDataClassification(in Input) outcome {
	st := standardOf(in)
	if st == nil || strings.TrimSpace(st.DataClassification) == "" {
		return fail("spec.standard.dataClassification is required")
	}
	return pass("data classification is " + st.DataClassification)
}

// checkImageDigest fails when a declared container image is not pinned by
// sha256 digest; agents without an image pass.
func checkImageDigest(in Input) outcome {
	image := ""
	if in.Agent != nil && in.Agent.Spec.Source != nil {
		image = in.Agent.Spec.Source.Image
	}
	if image == "" {
		return pass("no container image declared")
	}
	if !v1alpha1.ValidSHA256Digest(digestOfImage(image)) {
		return fail("spec.source.image must be pinned with @sha256:<64 hex chars>")
	}
	return pass("image is digest-pinned")
}

// digestOfImage returns the sha256:<hex> digest of an image reference, or an
// empty string when it has none.
func digestOfImage(image string) string {
	const marker = "@sha256:"
	i := strings.LastIndex(image, marker)
	if i < 0 {
		return ""
	}
	return "sha256:" + image[i+len(marker):]
}

// checkRefsPinned fails when any composition ref has an empty tag.
func checkRefsPinned(in Input) outcome {
	missing := unpinnedRefPaths(in.Agent)
	if len(missing) == 0 {
		return pass("composition refs name a tag")
	}
	return fail("missing tag on " + strings.Join(missing, ", "))
}

// checkRefsNotFloating fails when any composition ref uses the latest tag.
func checkRefsNotFloating(in Input) outcome {
	floating := floatingRefPaths(in.Agent)
	if len(floating) == 0 {
		return pass("no ref uses the latest tag")
	}
	return fail("floating tag latest on " + strings.Join(floating, ", "))
}

// unpinnedRefPaths returns the spec paths of composition refs with an empty
// tag.
func unpinnedRefPaths(agent *v1alpha1.Agent) []string {
	if agent == nil {
		return nil
	}
	var paths []string
	paths = append(paths, emptyTagPaths("spec.mcpServers", agent.Spec.MCPServers)...)
	paths = append(paths, emptyTagPaths("spec.plugins", agent.Spec.Plugins)...)
	paths = append(paths, emptyTagPaths("spec.skills", agent.Spec.Skills)...)
	if agent.Spec.Instructions != nil && agent.Spec.Instructions.Tag == "" {
		paths = append(paths, "spec.instructions.tag")
	}
	return paths
}

// floatingRefPaths returns the spec paths of composition refs tagged latest.
func floatingRefPaths(agent *v1alpha1.Agent) []string {
	if agent == nil {
		return nil
	}
	var paths []string
	paths = append(paths, latestTagPaths("spec.mcpServers", agent.Spec.MCPServers)...)
	paths = append(paths, latestTagPaths("spec.plugins", agent.Spec.Plugins)...)
	paths = append(paths, latestTagPaths("spec.skills", agent.Spec.Skills)...)
	if agent.Spec.Instructions != nil && agent.Spec.Instructions.Tag == "latest" {
		paths = append(paths, "spec.instructions.tag")
	}
	return paths
}

// emptyTagPaths returns the indexed paths under prefix of refs with an empty
// tag.
func emptyTagPaths(prefix string, refs []v1alpha1.ResourceRef) []string {
	var paths []string
	for i, ref := range refs {
		if ref.Tag == "" {
			paths = append(paths, fmt.Sprintf("%s[%d].tag", prefix, i))
		}
	}
	return paths
}

// latestTagPaths returns the indexed paths under prefix of refs tagged latest.
func latestTagPaths(prefix string, refs []v1alpha1.ResourceRef) []string {
	var paths []string
	for i, ref := range refs {
		if ref.Tag == "latest" {
			paths = append(paths, fmt.Sprintf("%s[%d].tag", prefix, i))
		}
	}
	return paths
}

// checkHighRiskOversight requires a human oversight statement for high-risk
// agents and passes for all others.
func checkHighRiskOversight(in Input) outcome {
	st := standardOf(in)
	if st == nil || st.RiskTier != v1alpha1.RiskTierHigh {
		return pass("not a high-risk agent")
	}
	if strings.TrimSpace(st.HumanOversight) == "" {
		return fail("spec.standard.humanOversight is required when riskTier is high")
	}
	return pass("human oversight is declared")
}

// checkHighRiskEvidence requires eval-report and model-card attestations with
// sha256 digests approved on agent status for high-risk agents.
func checkHighRiskEvidence(in Input) outcome {
	st := standardOf(in)
	if st == nil || st.RiskTier != v1alpha1.RiskTierHigh {
		return pass("not a high-risk agent")
	}
	if problems := evidenceProblems(in, st, true); len(problems) > 0 {
		return fail(strings.Join(problems, "; "))
	}
	return pass("eval-report and model-card digests are approved")
}

// checkEvidenceListed requires eval-report and model-card attestations with
// sha256 digests on a high-risk agent, without looking at approvals. It is the
// upload-time half of the evidence requirement.
func checkEvidenceListed(in Input) outcome {
	st := standardOf(in)
	if st == nil || st.RiskTier != v1alpha1.RiskTierHigh {
		return pass("not a high-risk agent")
	}
	if problems := evidenceProblems(in, st, false); len(problems) > 0 {
		return fail(strings.Join(problems, "; "))
	}
	return pass("eval-report and model-card digests are listed")
}

// evidenceProblems lists what is wrong with the required attestations. With
// requireApproval it also reports digests no registry admin has approved.
func evidenceProblems(in Input, st *v1alpha1.AgentStandard, requireApproval bool) []string {
	var problems []string
	for _, typ := range []string{"eval-report", "model-card"} {
		att, ok := attestationByType(st.Attestations, typ)
		if !ok {
			problems = append(problems, typ+" is missing")
			continue
		}
		if !v1alpha1.ValidSHA256Digest(att.Digest) {
			problems = append(problems, typ+" needs a sha256 digest")
			continue
		}
		if requireApproval && !attestationApproved(in.Agent, typ, att.Digest) {
			problems = append(problems, typ+" digest is not approved")
		}
	}
	return problems
}

// attestationByType returns the first attestation of the given type.
func attestationByType(atts []v1alpha1.Attestation, typ string) (v1alpha1.Attestation, bool) {
	for _, att := range atts {
		if att.Type == typ {
			return att, true
		}
	}
	return v1alpha1.Attestation{}, false
}

// attestationApproved reports whether agent status holds an approval matching
// the attestation type and digest.
func attestationApproved(agent *v1alpha1.Agent, typ, digest string) bool {
	if agent == nil || agent.Status.Compliance == nil {
		return false
	}
	for _, approval := range agent.Status.Compliance.Approvals {
		if approval.Type == typ && approval.Digest == digest {
			return true
		}
	}
	return false
}

// checkModelRef requires a deployment modelRef and is skipped when no
// deployment is being evaluated.
func checkModelRef(in Input) outcome {
	if in.Deployment == nil {
		return skip("checked when the agent is deployed")
	}
	if in.Deployment.Spec.ModelRef == nil || strings.TrimSpace(in.Deployment.Spec.ModelRef.Name) == "" {
		return fail("spec.modelRef is required")
	}
	return pass("deployment modelRef is " + in.Deployment.Spec.ModelRef.Name)
}
