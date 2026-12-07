package v1alpha1

// This file describes the agent-standard/v2 declarations on an Agent (spec.standard)
// and the compliance report stored on its status, with their validation.

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// RiskTier is the declared governance tier of an agent. The compliance
// profile treats "high" as the tier that requires human oversight and
// approved evidence. The declaration is an assertion by the publisher,
// not a measurement the registry computes.
type RiskTier string

const (
	RiskTierLow    RiskTier = "low"
	RiskTierMedium RiskTier = "medium"
	RiskTierHigh   RiskTier = "high"
)

// AgentStandard is the SDK-agnostic description evaluated by the
// agent-standard compliance profile. The metadata fields follow the
// OASF record shape (owner, domains, skill taxonomy ids, license,
// documentation, intended use). Governance fields are declarations the
// profile can require; they are not a certification against NIST AI RMF,
// ISO/IEC 42001, or the EU AI Act.
type AgentStandard struct {
	Owner            string   `json:"owner,omitempty" yaml:"owner,omitempty"`
	Domains          []string `json:"domains,omitempty" yaml:"domains,omitempty"`
	OASFSkills       []string `json:"oasfSkills,omitempty" yaml:"oasfSkills,omitempty"`
	License          string   `json:"license,omitempty" yaml:"license,omitempty"`
	DocumentationURL string   `json:"documentationUrl,omitempty" yaml:"documentationUrl,omitempty"`
	IntendedUse      string   `json:"intendedUse,omitempty" yaml:"intendedUse,omitempty"`

	RiskTier           RiskTier `json:"riskTier,omitempty" yaml:"riskTier,omitempty" enum:"low,medium,high"`
	DataClassification string   `json:"dataClassification,omitempty" yaml:"dataClassification,omitempty"`
	HumanOversight     string   `json:"humanOversight,omitempty" yaml:"humanOversight,omitempty"`

	Attestations []Attestation `json:"attestations,omitempty" yaml:"attestations,omitempty"`
}

// Attestation is a pointer at evidence for an agent (an eval report, a
// model card, an SBOM, a signature). Approval of that evidence is recorded
// on status by a registry admin; a publisher cannot set it here.
type Attestation struct {
	Type   string `json:"type" yaml:"type"`
	URL    string `json:"url,omitempty" yaml:"url,omitempty"`
	Digest string `json:"digest,omitempty" yaml:"digest,omitempty"`
}

// AgentStatus is the Agent observed-state subresource. It embeds the shared
// condition list and carries the compliance report written by the compliance
// controller and the attestation-approval endpoint.
type AgentStatus struct {
	Status `json:",inline" yaml:",inline"`

	Compliance *AgentCompliance `json:"compliance,omitempty" yaml:"compliance,omitempty"`
}

// AgentCompliance is the last evaluation of an agent against a compliance
// profile, plus admin approvals of attestation digests. Passed reports
// whether any error-severity rule failed. Skipped rules (for example a
// deployment-only check evaluated without a Deployment) do not clear Passed.
type AgentCompliance struct {
	Profile    string                  `json:"profile,omitempty" yaml:"profile,omitempty"`
	Passed     bool                    `json:"passed" yaml:"passed"`
	Disclaimer string                  `json:"disclaimer,omitempty" yaml:"disclaimer,omitempty"`
	Results    []AgentComplianceResult `json:"results,omitempty" yaml:"results,omitempty"`
	Approvals  []AttestationApproval   `json:"approvals,omitempty" yaml:"approvals,omitempty"`
}

// AgentComplianceResult is one profile rule outcome stored on the agent.
type AgentComplianceResult struct {
	ID          string   `json:"id" yaml:"id"`
	Description string   `json:"description,omitempty" yaml:"description,omitempty"`
	Gate        string   `json:"gate" yaml:"gate"`
	Severity    string   `json:"severity" yaml:"severity"`
	Frameworks  []string `json:"frameworks,omitempty" yaml:"frameworks,omitempty"`
	Status      string   `json:"status" yaml:"status"`
	Message     string   `json:"message,omitempty" yaml:"message,omitempty"`
}

// AttestationApproval records that a registry admin accepted one
// attestation digest. A later spec edit clears status, including
// approvals, because apply replaces the row's status.
type AttestationApproval struct {
	Type       string    `json:"type" yaml:"type"`
	Digest     string    `json:"digest" yaml:"digest"`
	ApprovedAt time.Time `json:"approvedAt,omitzero" yaml:"approvedAt,omitempty"`
}

const (
	taxonomyIDPattern  = `^[a-z0-9][a-z0-9._/-]{0,127}$`
	classificationPat  = `^[a-z0-9][a-z0-9_-]{0,63}$`
	attestationTypePat = `^[a-z][a-z0-9-]{0,63}$`
	sha256DigestPat    = `^sha256:[a-f0-9]{64}$`
)

var (
	taxonomyIDRegex      = regexp.MustCompile(taxonomyIDPattern)
	classificationRegex  = regexp.MustCompile(classificationPat)
	attestationTypeRegex = regexp.MustCompile(attestationTypePat)
	sha256DigestRegex    = regexp.MustCompile(sha256DigestPat)
)

// ValidSHA256Digest reports whether s is a sha256 digest reference
// (sha256: and 64 lowercase hex digits).
func ValidSHA256Digest(s string) bool {
	return sha256DigestRegex.MatchString(s)
}

// validateAgentStandard validates the optional spec.standard block field by
// field and returns every problem found. A nil block is valid.
func validateAgentStandard(s *AgentStandard) FieldErrors {
	var errs FieldErrors
	if s == nil {
		return errs
	}
	const prefix = "spec.standard"
	if s.Owner != "" {
		errs.Append(prefix+".owner", validateStandardLine(s.Owner, 253))
	}
	errs = append(errs, validateTaxonomyList(prefix+".domains", s.Domains)...)
	errs = append(errs, validateTaxonomyList(prefix+".oasfSkills", s.OASFSkills)...)
	if s.License != "" {
		errs.Append(prefix+".license", validateStandardLine(s.License, 64))
	}
	errs.Append(prefix+".documentationUrl", validateOptionalHTTPSURL(s.DocumentationURL))
	if s.IntendedUse != "" {
		errs.Append(prefix+".intendedUse", validateStandardParagraph(s.IntendedUse, 4000))
	}
	if s.RiskTier != "" {
		switch s.RiskTier {
		case RiskTierLow, RiskTierMedium, RiskTierHigh:
		default:
			errs.Append(prefix+".riskTier", fmt.Errorf("%w: must be %q, %q, or %q, got %q", ErrInvalidFormat,
				RiskTierLow, RiskTierMedium, RiskTierHigh, s.RiskTier))
		}
	}
	if s.DataClassification != "" && !classificationRegex.MatchString(s.DataClassification) {
		errs.Append(prefix+".dataClassification", fmt.Errorf("%w: must match %s", ErrInvalidFormat, classificationPat))
	}
	if s.HumanOversight != "" {
		errs.Append(prefix+".humanOversight", validateStandardParagraph(s.HumanOversight, 4000))
	}
	if len(s.Attestations) > 32 {
		errs.Append(prefix+".attestations", fmt.Errorf("%w: at most 32 attestations", ErrInvalidFormat))
	}
	for i, att := range s.Attestations {
		path := fmt.Sprintf("%s.attestations[%d]", prefix, i)
		if !attestationTypeRegex.MatchString(att.Type) {
			errs.Append(path+".type", fmt.Errorf("%w: must match %s", ErrInvalidFormat, attestationTypePat))
		}
		errs.Append(path+".url", validateOptionalHTTPSURL(att.URL))
		if att.Digest != "" && !ValidSHA256Digest(att.Digest) {
			errs.Append(path+".digest", fmt.Errorf("%w: must match %s", ErrInvalidFormat, sha256DigestPat))
		}
	}
	return errs
}

// validateTaxonomyList checks a list of taxonomy ids is at most 32 entries and
// that each id matches the taxonomy pattern.
func validateTaxonomyList(path string, ids []string) FieldErrors {
	var errs FieldErrors
	if len(ids) > 32 {
		errs.Append(path, fmt.Errorf("%w: at most 32 entries", ErrInvalidFormat))
	}
	for i, id := range ids {
		if !taxonomyIDRegex.MatchString(id) {
			errs.Append(fmt.Sprintf("%s[%d]", path, i), fmt.Errorf("%w: must match %s", ErrInvalidFormat, taxonomyIDPattern))
		}
	}
	return errs
}

// validateStandardLine validates a single-line text value of at most max
// bytes.
func validateStandardLine(value string, max int) error {
	if err := validateStandardParagraph(value, max); err != nil {
		return err
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%w: must be a single line", ErrInvalidFormat)
	}
	return nil
}

// validateStandardParagraph validates a non-blank, unpadded text value of at
// most max bytes.
func validateStandardParagraph(value string, max int) error {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("%w: must be non-blank and not padded with whitespace", ErrInvalidFormat)
	}
	if len(value) > max {
		return fmt.Errorf("%w: must be at most %d characters", ErrInvalidFormat, max)
	}
	return nil
}

// validateOptionalHTTPSURL accepts an empty value or a valid absolute https://
// URL.
func validateOptionalHTTPSURL(u string) error {
	if u == "" {
		return nil
	}
	if err := validateWebsiteURL(u); err != nil {
		return err
	}
	if !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("%w: must be an absolute https:// URL", ErrInvalidURL)
	}
	return nil
}
