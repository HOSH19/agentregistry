// Package compliance evaluates agents against a profile of rules and records the resulting report.
package compliance

import (
	"fmt"
	"strings"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
)

// Input is everything a rule may look at. Agent is required. Deployment is
// set only for deploy-time evaluation. The engine does not read the database;
// approvals already stored on the agent status are part of Agent.
type Input struct {
	Agent      *v1alpha1.Agent
	Deployment *v1alpha1.Deployment
}

// Result is one rule after evaluation.
type Result struct {
	ID          string   `json:"id"`
	Description string   `json:"description,omitempty"`
	Gate        Gate     `json:"gate"`
	Severity    Severity `json:"severity"`
	Frameworks  []string `json:"frameworks,omitempty"`
	Status      string   `json:"status"`
	Message     string   `json:"message,omitempty"`
}

// Report is a full pass of a profile over one input.
type Report struct {
	Profile    string   `json:"profile"`
	Disclaimer string   `json:"disclaimer"`
	Results    []Result `json:"results"`
}

// Evaluate runs every rule in profile order. A nil agent fails every rule
// that reads the spec and skips nothing by itself; callers should pass an agent.
func Evaluate(profile Profile, in Input) Report {
	results := make([]Result, 0, len(profile.Rules))
	for _, rule := range profile.Rules {
		out := checks[rule.ID](in)
		results = append(results, Result{
			ID:          rule.ID,
			Description: rule.Description,
			Gate:        rule.Gate,
			Severity:    rule.Severity,
			Frameworks:  rule.Frameworks,
			Status:      out.status,
			Message:     out.message,
		})
	}
	return Report{
		Profile:    profile.Version,
		Disclaimer: profile.Disclaimer,
		Results:    results,
	}
}

// Blocking returns error-severity failures. An empty gate returns every
// gate. Skipped rules and warnings are not included.
func (r Report) Blocking(gate Gate) []Result {
	var out []Result
	for _, result := range r.Results {
		if result.Status != StatusFail || result.Severity != SeverityError {
			continue
		}
		if gate != "" && result.Gate != gate {
			continue
		}
		out = append(out, result)
	}
	return out
}

// Passed reports whether any error-severity rule failed. Warnings and
// skipped rules do not fail the report.
func (r Report) Passed() bool {
	return len(r.Blocking("")) == 0
}

// Summary joins failure messages for a status condition or API error.
func Summary(failures []Result) string {
	if len(failures) == 0 {
		return ""
	}
	parts := make([]string, 0, len(failures))
	for _, failure := range failures {
		parts = append(parts, fmt.Sprintf("[%s] %s", failure.ID, failure.Message))
	}
	message := strings.Join(parts, "; ")
	const max = 1024
	if len(message) > max {
		return message[:max-3] + "..."
	}
	return message
}

// GateError is the apply-pipeline error for blocked rules.
type GateError struct {
	Failures []Result
}

// Error returns the summarized failure messages of the blocked rules.
func (e *GateError) Error() string {
	return Summary(e.Failures)
}

// Enforce runs gate rules for an Agent. Other kinds are ignored so the
// same hook can sit on the shared apply pipeline.
func Enforce(profile Profile, gate Gate, obj v1alpha1.Object) error {
	agent, ok := obj.(*v1alpha1.Agent)
	if !ok || agent == nil {
		return nil
	}
	report := Evaluate(profile, Input{Agent: agent})
	failures := report.Blocking(gate)
	if len(failures) == 0 {
		return nil
	}
	return &GateError{Failures: failures}
}

// Record writes the report onto agent status and sets the Compliant
// condition. Existing attestation approvals are kept.
func Record(st *v1alpha1.AgentStatus, report Report) {
	if st == nil {
		return
	}
	var approvals []v1alpha1.AttestationApproval
	if st.Compliance != nil {
		approvals = st.Compliance.Approvals
	}
	st.Compliance = snapshot(report, approvals)
	status := v1alpha1.ConditionTrue
	reason := ReasonCompliant
	message := "agent-standard checks passed"
	if !report.Passed() {
		status = v1alpha1.ConditionFalse
		reason = ReasonNonCompliant
		message = Summary(report.Blocking(""))
	}
	st.SetCondition(v1alpha1.Condition{
		Type:    ConditionType,
		Status:  status,
		Reason:  reason,
		Message: message,
	})
}

// snapshot converts a report into the AgentCompliance status block, carrying
// over the given approvals unchanged.
func snapshot(report Report, approvals []v1alpha1.AttestationApproval) *v1alpha1.AgentCompliance {
	results := make([]v1alpha1.AgentComplianceResult, len(report.Results))
	for i, result := range report.Results {
		results[i] = v1alpha1.AgentComplianceResult{
			ID:          result.ID,
			Description: result.Description,
			Gate:        string(result.Gate),
			Severity:    string(result.Severity),
			Frameworks:  result.Frameworks,
			Status:      result.Status,
			Message:     result.Message,
		}
	}
	return &v1alpha1.AgentCompliance{
		Profile:    report.Profile,
		Passed:     report.Passed(),
		Disclaimer: report.Disclaimer,
		Results:    results,
		Approvals:  approvals,
	}
}
