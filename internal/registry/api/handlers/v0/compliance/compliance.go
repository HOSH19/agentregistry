// Package complianceapi serves the agent compliance report and the admin
// attestation-approval endpoint.
//
// Approval is gated in this handler, not in the store. ApplyPatch does not
// call authz.Check, and the operation is an admin decision about evidence
// rather than a per-resource publish or edit, so the handler calls
// IsRegistryAdmin directly. See docs/auth/authz-matrix.md.
package complianceapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/compliance"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/v1alpha1store"
)

// Store is the Agent status surface this handler needs.
type Store interface {
	Get(ctx context.Context, namespace, name, tag string) (*v1alpha1.RawObject, error)
	ApplyPatch(ctx context.Context, namespace, name, tag string, patch v1alpha1store.PatchOpts) error
}

// Config bundles the inputs for Register.
type Config struct {
	BasePrefix string
	// Enabled reports whether apply and deploy enforcement is on. The report
	// endpoint stays available either way so an author can preview the profile.
	// Approval returns 501 while enforcement is off.
	Enabled bool
	Profile compliance.Profile
	Store   Store
	// IsAdmin reports whether the caller is a registry admin. Nil denies
	// approval, so a misconfigured server fails closed.
	IsAdmin func(ctx context.Context) bool
	// Authorize, when set, gates the read of the agent the same way the
	// native Agent get path does.
	Authorize func(ctx context.Context, namespace, name, tag string) error
}

var attestationTypePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// ReportBody is the compliance report for one agent tag.
type ReportBody struct {
	Enforced   bool                `json:"enforced" doc:"Whether apply and deploy enforcement is on for this server."`
	Profile    string              `json:"profile" doc:"Profile version the report was evaluated against."`
	Disclaimer string              `json:"disclaimer" doc:"What the report does and does not claim."`
	Passed     bool                `json:"passed" doc:"True when no error-severity rule failed. Warnings and skipped rules do not fail the report."`
	Results    []compliance.Result `json:"results" doc:"One entry per profile rule."`
}

type agentInput struct {
	Name      string `path:"name" doc:"Agent name."`
	Tag       string `path:"tag" doc:"Agent tag."`
	Namespace string `query:"namespace" doc:"Namespace. Defaults to default. 'all' is rejected."`
}

type reportOutput struct {
	Body ReportBody
}

// ApprovalBody records or withdraws admin acceptance of one attestation digest.
type ApprovalBody struct {
	Type     string `json:"type" doc:"Attestation type, for example eval-report or model-card." minLength:"1"`
	Digest   string `json:"digest" doc:"sha256 digest the approval applies to." minLength:"1"`
	Approved bool   `json:"approved" doc:"True records approval. False removes a previous approval of this type and digest."`
}

type approvalInput struct {
	Name      string `path:"name" doc:"Agent name."`
	Tag       string `path:"tag" doc:"Agent tag."`
	Namespace string `query:"namespace" doc:"Namespace. Defaults to default. 'all' is rejected."`
	Body      ApprovalBody
}

// checkInput carries an Agent manifest as JSON. It is read raw so the decode
// below can drop the client's status before evaluation.
type checkInput struct {
	RawBody []byte
}

// Register wires:
//
//	GET  {basePrefix}/agents/{name}/{tag}/compliance
//	POST {basePrefix}/agents/{name}/{tag}/compliance/approvals
//	POST {basePrefix}/compliance/check
func Register(api huma.API, cfg Config) {
	base := cfg.BasePrefix + "/agents/{name}/{tag}/compliance"

	huma.Register(api, huma.Operation{
		OperationID: "check-agent-compliance",
		Method:      http.MethodPost,
		Path:        cfg.BasePrefix + "/compliance/check",
		Summary:     "Evaluate an agent manifest without storing it",
		Description: "Stateless. Nothing is read from or written to the store, and any status in the " +
			"body is ignored, so a caller cannot supply attestation approvals.",
		Errors: []int{http.StatusBadRequest},
	}, func(ctx context.Context, in *checkInput) (*reportOutput, error) {
		agent, err := decodeManifest(in.RawBody)
		if err != nil {
			return nil, err
		}
		return &reportOutput{Body: reportBody(cfg, compliance.Evaluate(cfg.profile(), compliance.Input{Agent: agent}))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-agent-compliance",
		Method:      http.MethodGet,
		Path:        base,
		Summary:     "Evaluate an agent against the compliance profile",
		Errors:      []int{http.StatusBadRequest, http.StatusNotFound},
	}, func(ctx context.Context, in *agentInput) (*reportOutput, error) {
		agent, err := loadAgent(ctx, cfg, in.Name, in.Tag, in.Namespace)
		if err != nil {
			return nil, err
		}
		return &reportOutput{Body: reportBody(cfg, compliance.Evaluate(cfg.profile(), compliance.Input{Agent: agent}))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-agent-attestation",
		Method:      http.MethodPost,
		Path:        base + "/approvals",
		Summary:     "Approve or withdraw approval of an attestation digest",
		Errors:      []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusNotImplemented},
	}, func(ctx context.Context, in *approvalInput) (*reportOutput, error) {
		if !cfg.Enabled {
			return nil, huma.Error501NotImplemented("compliance enforcement is not enabled on this server")
		}
		if cfg.IsAdmin == nil || !cfg.IsAdmin(ctx) {
			return nil, huma.Error403Forbidden("attestation approval requires registry admin permission")
		}
		if err := validateApproval(in.Body); err != nil {
			return nil, err
		}
		agent, err := loadAgent(ctx, cfg, in.Name, in.Tag, in.Namespace)
		if err != nil {
			return nil, err
		}
		if agent.Status.Compliance == nil {
			agent.Status.Compliance = &v1alpha1.AgentCompliance{}
		}
		agent.Status.Compliance.Approvals = applyApproval(agent.Status.Compliance.Approvals, in.Body)
		report := compliance.Evaluate(cfg.profile(), compliance.Input{Agent: agent})
		compliance.Record(&agent.Status, report)
		ns, name, tag := agent.Metadata.NamespaceOrDefault(), agent.Metadata.Name, agent.Metadata.Tag
		snapshot := agent.Status
		if err := cfg.Store.ApplyPatch(ctx, ns, name, tag, v1alpha1store.PatchOpts{
			Status: func(current json.RawMessage) (json.RawMessage, error) {
				tmp := &v1alpha1.Agent{}
				if err := tmp.UnmarshalStatus(current); err != nil {
					return nil, err
				}
				tmp.Status.Compliance = snapshot.Compliance
				if cond := snapshot.GetCondition(compliance.ConditionType); cond != nil {
					tmp.Status.SetCondition(*cond)
				}
				if gen := agent.Metadata.Generation; gen > tmp.Status.ObservedGeneration {
					tmp.Status.ObservedGeneration = gen
				}
				return tmp.MarshalStatus()
			},
		}); err != nil {
			if errors.Is(err, pkgdb.ErrNotFound) {
				return nil, huma.Error404NotFound("agent not found")
			}
			return nil, huma.Error500InternalServerError("record attestation approval", err)
		}
		return &reportOutput{Body: reportBody(cfg, report)}, nil
	})
}

// decodeManifest parses and validates an Agent manifest after stamping the
// same namespace and tag defaults that apply uses. Status is cleared:
// approvals live on stored status and only an admin may record them.
func decodeManifest(raw []byte) (*v1alpha1.Agent, error) {
	if len(raw) == 0 {
		return nil, huma.Error400BadRequest("request body is required")
	}
	agent := &v1alpha1.Agent{}
	if err := json.Unmarshal(raw, agent); err != nil {
		return nil, huma.Error400BadRequest("body is not a valid Agent manifest: " + err.Error())
	}
	if agent.Kind != v1alpha1.KindAgent {
		return nil, huma.Error400BadRequest("kind must be Agent")
	}
	agent.Status = v1alpha1.AgentStatus{}
	if agent.Metadata.Namespace == "" {
		agent.Metadata.Namespace = v1alpha1.DefaultNamespace
	}
	if agent.Metadata.Tag == "" {
		agent.Metadata.Tag = v1alpha1store.DefaultTag()
	}
	if err := agent.Validate(); err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}
	return agent, nil
}

// profile returns the configured profile, falling back to the embedded default
// when none is set.
func (c Config) profile() compliance.Profile {
	if c.Profile.Version == "" {
		return compliance.DefaultProfile()
	}
	return c.Profile
}

// reportBody converts an evaluation report into the API response body,
// including whether enforcement is on.
func reportBody(cfg Config, report compliance.Report) ReportBody {
	return ReportBody{
		Enforced:   cfg.Enabled,
		Profile:    report.Profile,
		Disclaimer: report.Disclaimer,
		Passed:     report.Passed(),
		Results:    report.Results,
	}
}

// loadAgent resolves the request's namespace, name, and tag, runs the optional
// Authorize hook, and reads the stored Agent. It maps a missing agent to 404.
func loadAgent(ctx context.Context, cfg Config, rawName, rawTag, rawNamespace string) (*v1alpha1.Agent, error) {
	if cfg.Store == nil {
		return nil, huma.Error500InternalServerError("agent store is not configured")
	}
	ns, err := namespaceOf(rawNamespace)
	if err != nil {
		return nil, err
	}
	name, err := unescape(rawName)
	if err != nil {
		return nil, err
	}
	tag, err := unescape(rawTag)
	if err != nil {
		return nil, err
	}
	if cfg.Authorize != nil {
		if err := cfg.Authorize(ctx, ns, name, tag); err != nil {
			return nil, err
		}
	}
	raw, err := cfg.Store.Get(ctx, ns, name, tag)
	if err != nil {
		if errors.Is(err, pkgdb.ErrNotFound) {
			return nil, huma.Error404NotFound("agent not found")
		}
		return nil, huma.Error500InternalServerError("load agent", err)
	}
	agent, err := v1alpha1.EnvelopeFromRaw(func() *v1alpha1.Agent { return &v1alpha1.Agent{} }, raw, v1alpha1.KindAgent)
	if err != nil {
		return nil, huma.Error500InternalServerError("decode agent", err)
	}
	return agent, nil
}

// namespaceOf returns the namespace, defaulting to the default namespace and
// rejecting "all".
func namespaceOf(ns string) (string, error) {
	if ns == "" {
		return v1alpha1.DefaultNamespace, nil
	}
	if ns == "all" {
		return "", huma.Error400BadRequest("namespace=all is not valid for a single agent")
	}
	return ns, nil
}

// unescape URL-decodes a required path segment.
func unescape(value string) (string, error) {
	if value == "" {
		return "", huma.Error400BadRequest("name and tag are required")
	}
	out, err := url.PathUnescape(value)
	if err != nil {
		return "", huma.Error400BadRequest("invalid path segment")
	}
	return out, nil
}

// validateApproval checks the approval type is a lowercase slug and the digest
// is a valid sha256.
func validateApproval(body ApprovalBody) error {
	if !attestationTypePattern.MatchString(body.Type) {
		return huma.Error400BadRequest("type must be a lowercase slug")
	}
	if !v1alpha1.ValidSHA256Digest(body.Digest) {
		return huma.Error400BadRequest("digest must be sha256:<64 hex chars>")
	}
	return nil
}

// applyApproval returns the approvals with any existing entry for the same
// type and digest removed, then appends a freshly timestamped one when
// body.Approved is true.
func applyApproval(current []v1alpha1.AttestationApproval, body ApprovalBody) []v1alpha1.AttestationApproval {
	next := make([]v1alpha1.AttestationApproval, 0, len(current)+1)
	for _, approval := range current {
		if approval.Type == body.Type && approval.Digest == body.Digest {
			continue
		}
		next = append(next, approval)
	}
	if body.Approved {
		next = append(next, v1alpha1.AttestationApproval{
			Type:       body.Type,
			Digest:     body.Digest,
			ApprovedAt: time.Now().UTC(),
		})
	}
	return next
}
