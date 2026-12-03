package complianceapi

// This file tests the compliance report, check, and attestation-approval endpoints.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/compliance"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/v1alpha1store"
)

type memStore struct {
	agent *v1alpha1.Agent
}

// Get returns the in-memory agent as a raw object, or pkgdb.ErrNotFound when
// none is set.
func (m *memStore) Get(context.Context, string, string, string) (*v1alpha1.RawObject, error) {
	if m.agent == nil {
		return nil, pkgdb.ErrNotFound
	}
	spec, err := m.agent.MarshalSpec()
	if err != nil {
		return nil, err
	}
	status, err := m.agent.MarshalStatus()
	if err != nil {
		return nil, err
	}
	return &v1alpha1.RawObject{Metadata: m.agent.Metadata, Spec: spec, Status: status}, nil
}

// ApplyPatch applies the status patch to the in-memory agent.
func (m *memStore) ApplyPatch(_ context.Context, _, _, _ string, patch v1alpha1store.PatchOpts) error {
	current, err := m.agent.MarshalStatus()
	if err != nil {
		return err
	}
	next, err := patch.Status(current)
	if err != nil {
		return err
	}
	return m.agent.UnmarshalStatus(next)
}

// TestGetCompliancePreviewsWhenDisabled checks the report endpoint still
// evaluates the profile when enforcement is off.
func TestGetCompliancePreviewsWhenDisabled(t *testing.T) {
	_, api := humatest.New(t)
	Register(api, Config{
		BasePrefix: "/v0",
		Enabled:    false,
		Store: &memStore{agent: &v1alpha1.Agent{
			Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1"},
		}},
	})
	resp := api.Get("/v0/agents/bot/v1/compliance")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.Code, resp.Body.String())
	}
	var body ReportBody
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Enforced || body.Passed || body.Profile != "agent-standard/v1" {
		t.Fatalf("body = %#v", body)
	}
	if body.Disclaimer == "" {
		t.Fatal("disclaimer is empty")
	}
}

// TestCheckManifestEvaluatesWithoutStoring checks the check endpoint evaluates
// a manifest without touching the store and ignores client-supplied status
// approvals.
func TestCheckManifestEvaluatesWithoutStoring(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	manifest := func(spec map[string]any, status any) map[string]any {
		out := map[string]any{
			"apiVersion": "ar.dev/v1alpha1",
			"kind":       "Agent",
			"metadata":   map[string]any{"name": "bot", "tag": "v1"},
			"spec":       spec,
		}
		if status != nil {
			out["status"] = status
		}
		return out
	}
	complete := map[string]any{
		"standard": map[string]any{
			"owner": "platform-team", "domains": []string{"support"}, "oasfSkills": []string{"nlp/dialogue"},
			"license": "Apache-2.0", "documentationUrl": "https://example.com/bot",
			"intendedUse": "Answer questions.", "riskTier": "low", "dataClassification": "internal",
		},
	}

	tests := []struct {
		name       string
		body       any
		wantStatus int
		wantPassed bool
		wantFailed []string
	}{
		{"complete manifest passes", manifest(complete, nil), http.StatusOK, true, nil},
		{"missing standard fails apply rules", manifest(map[string]any{}, nil), http.StatusOK, false,
			[]string{"metadata-complete", "owner-declared", "risk-tier-set", "data-classification-set"}},
		{"unpinned image fails", manifest(map[string]any{
			"source":   map[string]any{"image": "ghcr.io/acme/bot:latest"},
			"standard": complete["standard"],
		}, nil), http.StatusOK, false, []string{"image-digest-pinned"}},
		{"client status cannot approve evidence", manifest(map[string]any{
			"standard": map[string]any{
				"owner": "platform-team", "domains": []string{"support"}, "oasfSkills": []string{"nlp/dialogue"},
				"license": "Apache-2.0", "documentationUrl": "https://example.com/bot",
				"intendedUse": "Answer questions.", "riskTier": "high", "dataClassification": "internal",
				"humanOversight": "A lead reviews every reply.",
				"attestations": []map[string]any{
					{"type": "eval-report", "digest": digest},
					{"type": "model-card", "digest": digest},
				},
			},
		}, map[string]any{"compliance": map[string]any{"approvals": []map[string]any{
			{"type": "eval-report", "digest": digest}, {"type": "model-card", "digest": digest},
		}}}), http.StatusOK, false, []string{"high-risk-evidence"}},
		{"wrong kind is rejected", map[string]any{
			"apiVersion": "ar.dev/v1alpha1", "kind": "Skill", "metadata": map[string]any{"name": "bot"}, "spec": map[string]any{},
		}, http.StatusBadRequest, false, nil},
		{"invalid risk tier is rejected", manifest(map[string]any{
			"standard": map[string]any{"riskTier": "extreme"},
		}, nil), http.StatusBadRequest, false, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &memStore{}
			_, api := humatest.New(t)
			Register(api, Config{BasePrefix: "/v0", Store: store})
			resp := api.Post("/v0/compliance/check", tt.body)
			if resp.Code != tt.wantStatus {
				t.Fatalf("status = %d body = %s", resp.Code, resp.Body.String())
			}
			if store.agent != nil {
				t.Fatal("check wrote to the store")
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			var body ReportBody
			if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Passed != tt.wantPassed {
				t.Fatalf("passed = %v, want %v: %#v", body.Passed, tt.wantPassed, body.Results)
			}
			failed := map[string]bool{}
			for _, result := range body.Results {
				if result.Status == compliance.StatusFail {
					failed[result.ID] = true
				}
			}
			if len(failed) != len(tt.wantFailed) {
				t.Fatalf("failed = %v, want %v", failed, tt.wantFailed)
			}
			for _, id := range tt.wantFailed {
				if !failed[id] {
					t.Fatalf("failed = %v, want %v", failed, tt.wantFailed)
				}
			}
		})
	}
}

// TestApproveAttestationRequiresAdminAndEnforcement checks approval returns
// 501 when enforcement is off, 403 for non-admins, and records the approval
// and observed generation for admins.
func TestApproveAttestationRequiresAdminAndEnforcement(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	body := map[string]any{"type": "eval-report", "digest": digest, "approved": true}

	t.Run("disabled", func(t *testing.T) {
		_, api := humatest.New(t)
		Register(api, Config{BasePrefix: "/v0", IsAdmin: func(context.Context) bool { return true }, Store: &memStore{}})
		resp := api.Post("/v0/agents/bot/v1/compliance/approvals", body)
		if resp.Code != http.StatusNotImplemented {
			t.Fatalf("status = %d", resp.Code)
		}
	})

	t.Run("forbidden", func(t *testing.T) {
		_, api := humatest.New(t)
		Register(api, Config{BasePrefix: "/v0", Enabled: true, IsAdmin: func(context.Context) bool { return false }, Store: &memStore{}})
		resp := api.Post("/v0/agents/bot/v1/compliance/approvals", body)
		if resp.Code != http.StatusForbidden {
			t.Fatalf("status = %d body = %s", resp.Code, resp.Body.String())
		}
	})

	t.Run("records approval", func(t *testing.T) {
		agent := &v1alpha1.Agent{
			Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1", Generation: 3},
			Spec: v1alpha1.AgentSpec{Standard: &v1alpha1.AgentStandard{
				RiskTier: v1alpha1.RiskTierHigh,
				Attestations: []v1alpha1.Attestation{{
					Type: "eval-report", Digest: digest,
				}},
			}},
		}
		store := &memStore{agent: agent}
		_, api := humatest.New(t)
		Register(api, Config{
			BasePrefix: "/v0",
			Enabled:    true,
			Profile:    compliance.DefaultProfile(),
			IsAdmin:    func(context.Context) bool { return true },
			Store:      store,
		})
		resp := api.Post("/v0/agents/bot/v1/compliance/approvals", body)
		if resp.Code != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d body = %s", resp.Code, b)
		}
		if len(store.agent.Status.Compliance.Approvals) != 1 {
			t.Fatalf("approvals = %#v", store.agent.Status.Compliance)
		}
		if store.agent.Status.ObservedGeneration != 3 {
			t.Fatalf("observedGeneration = %d", store.agent.Status.ObservedGeneration)
		}
	})
}
