package compliance

// This file defines compliance profiles, their rule types, and profile loading and validation.

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Gate is the point at which a rule blocks an operation.
type Gate string

const (
	// GateApply blocks POST /v0/apply (and the generic apply pipeline).
	GateApply Gate = "apply"
	// GateDeploy blocks a Deployment reconcile before the runtime adapter runs.
	GateDeploy Gate = "deploy"
)

// Severity decides whether a failed rule blocks its gate.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

const (
	// StatusPass is a rule that held.
	StatusPass = "pass"
	// StatusFail is a rule that did not hold.
	StatusFail = "fail"
	// StatusSkip is a rule that could not be evaluated with the inputs at hand.
	StatusSkip = "skip"

	// ConditionType is the Agent status condition written for the profile.
	ConditionType = "Compliant"
	// ReasonCompliant is set when no error-severity rule failed.
	ReasonCompliant = "Compliant"
	// ReasonNonCompliant is set when an error-severity rule failed.
	ReasonNonCompliant = "NonCompliant"
	// ReadyReasonNonCompliant is the Deployment Ready reason when deploy-gate
	// rules fail. The adapter is not called.
	ReadyReasonNonCompliant = "NonCompliant"
)

// Rule is one check in a profile. The id selects the implementation; the
// rest is data a profile file can change without a code change.
type Rule struct {
	ID          string   `yaml:"id" json:"id"`
	Description string   `yaml:"description" json:"description"`
	Gate        Gate     `yaml:"gate" json:"gate"`
	Severity    Severity `yaml:"severity" json:"severity"`
	Frameworks  []string `yaml:"frameworks,omitempty" json:"frameworks,omitempty"`
}

// Profile is a named, versioned set of rules.
type Profile struct {
	Version    string `yaml:"version" json:"profile"`
	Disclaimer string `yaml:"disclaimer" json:"disclaimer"`
	Rules      []Rule `yaml:"rules" json:"-"`
}

// DefaultProfile returns the embedded agent-standard/v2 profile.
func DefaultProfile() Profile {
	return defaultProfile
}

// Resolve loads a profile from path, or returns the embedded default when
// path is empty.
func Resolve(path string) (Profile, error) {
	if path == "" {
		return defaultProfile, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, fmt.Errorf("read compliance profile: %w", err)
	}
	profile, err := parseProfile(data)
	if err != nil {
		return Profile{}, fmt.Errorf("parse compliance profile %s: %w", path, err)
	}
	return profile, nil
}

// parseProfile decodes YAML into a Profile and validates it: version,
// disclaimer, and rules are required, and each rule needs a unique known id,
// a valid gate, and a valid severity.
func parseProfile(data []byte) (Profile, error) {
	var profile Profile
	if err := yaml.Unmarshal(data, &profile); err != nil {
		return Profile{}, err
	}
	if profile.Version == "" {
		return Profile{}, fmt.Errorf("profile version is required")
	}
	if profile.Disclaimer == "" {
		return Profile{}, fmt.Errorf("profile disclaimer is required")
	}
	if len(profile.Rules) == 0 {
		return Profile{}, fmt.Errorf("profile has no rules")
	}
	seen := map[string]struct{}{}
	for i, rule := range profile.Rules {
		if rule.ID == "" {
			return Profile{}, fmt.Errorf("rules[%d]: id is required", i)
		}
		if _, ok := seen[rule.ID]; ok {
			return Profile{}, fmt.Errorf("rules[%d]: duplicate id %q", i, rule.ID)
		}
		seen[rule.ID] = struct{}{}
		if _, ok := checks[rule.ID]; !ok {
			return Profile{}, fmt.Errorf("rules[%d]: unknown rule %q", i, rule.ID)
		}
		switch rule.Gate {
		case GateApply, GateDeploy:
		default:
			return Profile{}, fmt.Errorf("rules[%d]: gate must be apply or deploy, got %q", i, rule.Gate)
		}
		switch rule.Severity {
		case SeverityError, SeverityWarning:
		default:
			return Profile{}, fmt.Errorf("rules[%d]: severity must be error or warning, got %q", i, rule.Severity)
		}
	}
	return profile, nil
}
