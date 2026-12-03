package controller

// This file tests the compliance controller against an in-memory Agent store.

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/compliance"
	pkgdb "github.com/agentregistry-dev/agentregistry/pkg/registry/database"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/v1alpha1store"
)

type fakeAgentStore struct {
	raw *v1alpha1.RawObject
}

// Get returns the stored raw object, or pkgdb.ErrNotFound when none is set.
func (f *fakeAgentStore) Get(context.Context, string, string, string) (*v1alpha1.RawObject, error) {
	if f.raw == nil {
		return nil, pkgdb.ErrNotFound
	}
	return f.raw, nil
}

// List returns the stored raw object as a single page.
func (f *fakeAgentStore) List(context.Context, v1alpha1store.ListOpts) ([]*v1alpha1.RawObject, string, error) {
	if f.raw == nil {
		return nil, "", nil
	}
	return []*v1alpha1.RawObject{f.raw}, "", nil
}

// ApplyPatch applies the status patch to the stored raw object.
func (f *fakeAgentStore) ApplyPatch(_ context.Context, _, _, _ string, patch v1alpha1store.PatchOpts) error {
	next, err := patch.Status(f.raw.Status)
	if err != nil {
		return err
	}
	f.raw.Status = next
	return nil
}

// TestComplianceControllerRecordsCondition checks a reconcile records the
// Compliant condition and observed generation, that a second pass is skipped,
// and that a profile version change requeues the agent.
func TestComplianceControllerRecordsCondition(t *testing.T) {
	agent := &v1alpha1.Agent{Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1", Generation: 1}}
	spec, err := agent.MarshalSpec()
	if err != nil {
		t.Fatal(err)
	}
	status, err := agent.MarshalStatus()
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeAgentStore{raw: &v1alpha1.RawObject{Metadata: agent.Metadata, Spec: spec, Status: status}}
	c := &ComplianceController{Store: store, Profile: compliance.DefaultProfile()}

	outcome, _, err := c.reconcileKey(context.Background(), complianceQueueKey{Namespace: "default", Name: "bot", Tag: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if outcome != "noncompliant" {
		t.Fatalf("outcome = %s", outcome)
	}

	got, err := v1alpha1.EnvelopeFromRaw(func() *v1alpha1.Agent { return &v1alpha1.Agent{} }, store.raw, v1alpha1.KindAgent)
	if err != nil {
		t.Fatal(err)
	}
	cond := got.Status.GetCondition(compliance.ConditionType)
	if cond == nil || cond.Status != v1alpha1.ConditionFalse || cond.Reason != compliance.ReasonNonCompliant {
		t.Fatalf("condition = %#v", cond)
	}
	if got.Status.ObservedGeneration != 1 {
		t.Fatalf("observedGeneration = %d", got.Status.ObservedGeneration)
	}
	if !c.reconciled(got) {
		t.Fatal("agent should be reconciled for this profile and generation")
	}

	again, message, err := c.reconcileKey(context.Background(), complianceQueueKey{Namespace: "default", Name: "bot", Tag: "v1"})
	if err != nil || again != "skipped" {
		t.Fatalf("second pass = %s %s %v", again, message, err)
	}

	c.Profile.Version = "agent-standard/v2"
	if c.reconciled(got) {
		t.Fatal("a profile version change should requeue the agent")
	}
}

// TestComplianceControllerPreservesApprovals checks reconciling keeps
// attestation approvals already stored on status.
func TestComplianceControllerPreservesApprovals(t *testing.T) {
	agent := &v1alpha1.Agent{
		Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1", Generation: 2},
		Status: v1alpha1.AgentStatus{Compliance: &v1alpha1.AgentCompliance{Approvals: []v1alpha1.AttestationApproval{{
			Type: "sbom", Digest: "sha256:" + "abcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcd",
		}}}},
	}
	spec, err := json.Marshal(agent.Spec)
	if err != nil {
		t.Fatal(err)
	}
	status, err := agent.MarshalStatus()
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeAgentStore{raw: &v1alpha1.RawObject{Metadata: agent.Metadata, Spec: spec, Status: status}}
	c := &ComplianceController{Store: store, Profile: compliance.DefaultProfile()}
	if _, _, err := c.reconcileKey(context.Background(), complianceQueueKey{Namespace: "default", Name: "bot", Tag: "v1"}); err != nil {
		t.Fatal(err)
	}
	got, err := v1alpha1.EnvelopeFromRaw(func() *v1alpha1.Agent { return &v1alpha1.Agent{} }, store.raw, v1alpha1.KindAgent)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Status.Compliance.Approvals) != 1 || got.Status.Compliance.Approvals[0].Type != "sbom" {
		t.Fatalf("approvals = %#v", got.Status.Compliance.Approvals)
	}
}
