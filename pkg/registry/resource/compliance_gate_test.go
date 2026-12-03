package resource

// This file tests the compliance hook in the apply pipeline.

import (
	"context"
	"errors"
	"testing"

	arv0 "github.com/agentregistry-dev/agentregistry/pkg/api/v0"
	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/types"
)

// TestApplyCoreComplianceGate checks a compliance hook failure stops applyCore
// at the compliance stage, and a pass proceeds to admission.
func TestApplyCoreComplianceGate(t *testing.T) {
	agent := &v1alpha1.Agent{Metadata: v1alpha1.ObjectMeta{Namespace: "default", Name: "bot", Tag: "v1"}}

	t.Run("failure", func(t *testing.T) {
		_, ae := applyCore(context.Background(), nil, agent, applyOpts{
			Compliance: func(context.Context, v1alpha1.Object) error {
				return errors.New("[metadata-complete] spec.standard is required")
			},
		}, true)
		if ae == nil || ae.Stage != stageCompliance {
			t.Fatalf("error = %#v", ae)
		}
		got := failResult(arv0.ApplyResult{Name: "bot"}, ae)
		if got.Status != arv0.ApplyStatusFailed || got.Error == "" {
			t.Fatalf("result = %#v", got)
		}
	})

	t.Run("pass reaches admission", func(t *testing.T) {
		var admitted bool
		_, ae := applyCore(context.Background(), nil, agent, applyOpts{
			Compliance: func(context.Context, v1alpha1.Object) error { return nil },
			Admission: func(context.Context, types.AdmissionInput) (types.AdmissionResult, error) {
				admitted = true
				return types.AdmissionResult{Status: arv0.ApplyStatusDryRun, Tag: "v1"}, nil
			},
		}, true)
		if ae != nil {
			t.Fatalf("apply: %v", ae)
		}
		if !admitted {
			t.Fatal("admission was not called")
		}
	})
}
