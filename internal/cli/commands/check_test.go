package commands

// This file tests `arctl check`.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckRejectsUndeclaredAgent checks an agent without spec.standard fails
// the check and the output names the failing rule and the disclaimer.
func TestCheckRejectsUndeclaredAgent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.yaml")
	body := []byte(`apiVersion: ar.dev/v1alpha1
kind: Agent
metadata:
  name: bot
  namespace: default
spec:
  description: hello
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := NewCheckCmd()
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetArgs([]string{"-f", path})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "compliance check failed") {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(stdout.String(), "metadata-complete") || !strings.Contains(stdout.String(), "fail") {
		t.Fatalf("stdout = %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "does not prove") {
		t.Fatalf("disclaimer missing: %s", stdout.String())
	}
}

// TestCheckPassesDeclaredAgent checks a fully declared, digest-pinned low-risk
// agent passes the check.
func TestCheckPassesDeclaredAgent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.yaml")
	digest := strings.Repeat("a", 64)
	body := []byte(`apiVersion: ar.dev/v1alpha1
kind: Agent
metadata:
  name: bot
  namespace: default
  tag: v1
spec:
  source:
    image: ghcr.io/acme/agent@sha256:` + digest + `
  standard:
    owner: platform-team
    domains: [support]
    oasfSkills: [dialogue]
    license: Apache-2.0
    documentationUrl: https://example.com/bot
    intendedUse: Answer product questions.
    riskTier: low
    dataClassification: internal
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := NewCheckCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"-f", path})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

// TestCheckHelpMentionsProfile checks the command help names the agent-
// standard/v1 profile.
func TestCheckHelpMentionsProfile(t *testing.T) {
	cmd := NewCheckCmd()
	if !strings.Contains(cmd.Long, "agent-standard/v1") {
		t.Fatal(cmd.Long)
	}
}
