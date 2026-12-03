package commands

// This file implements `arctl check`, a local compliance preflight for Agent documents.

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/agentregistry-dev/agentregistry/internal/cli/scheme"
	"github.com/agentregistry-dev/agentregistry/pkg/api/v1alpha1"
	"github.com/agentregistry-dev/agentregistry/pkg/compliance"
	"github.com/agentregistry-dev/agentregistry/pkg/printer"
)

// NewCheckCmd returns `arctl check`, a local preflight of Agent documents
// against the embedded agent-standard/v1 profile. It does not call the server.
// Deploy-only rules that need a Deployment are reported as skipped.
func NewCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check -f FILE",
		Short: "Check Agent documents against the compliance profile",
		Long: `Check evaluates Agent documents in a YAML file against agent-standard/v1.

The check runs locally and does not contact the registry. It reports each
rule, including framework mappings. A failed error-severity rule exits
non-zero. Warnings and rules that can only run against a Deployment are
printed and do not fail the command on their own.

The report checks declarations and recorded evidence. It does not prove an
agent is safe or legally compliant.

Examples:
  arctl check -f agent.yaml
  arctl check -f agent.yaml -f stack.yaml`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCheck(cmd)
		},
	}
	cmd.Flags().StringArrayP("filename", "f", nil, "YAML file to check (repeatable; use - for stdin)")
	_ = cmd.MarkFlagRequired("filename")
	return cmd
}

// runCheck reads each -f file, evaluates every Agent document against the
// default profile, and returns an error when any agent is invalid or fails an
// error-severity rule.
func runCheck(cmd *cobra.Command) error {
	paths, err := cmd.Flags().GetStringArray("filename")
	if err != nil {
		return fmt.Errorf("getting filename flag: %w", err)
	}
	out := cmd.OutOrStdout()
	profile := compliance.DefaultProfile()
	fmt.Fprintln(out, profile.Disclaimer)
	fmt.Fprintln(out)

	var sawAgent bool
	var failed bool
	for _, path := range paths {
		data, err := readCheckFile(cmd, path)
		if err != nil {
			return err
		}
		docs, err := scheme.DecodeBytes(data)
		if err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
		for _, doc := range docs {
			agent, ok := doc.(*v1alpha1.Agent)
			if !ok {
				continue
			}
			sawAgent = true
			if agentFailed := reportAgent(out, profile, agent); agentFailed {
				failed = true
			}
		}
	}
	if !sawAgent {
		printer.PrintInfo("no Agent documents to check")
		return nil
	}
	if failed {
		return fmt.Errorf("compliance check failed")
	}
	printer.PrintSuccess("compliance check passed")
	return nil
}

// reportAgent validates one agent, prints its per-rule results, and reports
// whether it failed. An agent that fails validation is not evaluated.
func reportAgent(out io.Writer, profile compliance.Profile, agent *v1alpha1.Agent) bool {
	meta := agent.Metadata
	fmt.Fprintf(out, "%s/%s:%s\n", meta.NamespaceOrDefault(), meta.Name, meta.Tag)
	if err := agent.Validate(); err != nil {
		fmt.Fprintf(out, "  invalid  %s\n", err.Error())
		fmt.Fprintln(out)
		return true
	}
	report := compliance.Evaluate(profile, compliance.Input{Agent: agent})
	for _, result := range report.Results {
		fmt.Fprintf(out, "  %-7s %-24s %s\n", result.Status, result.ID, result.Message)
		if len(result.Frameworks) > 0 {
			fmt.Fprintf(out, "          %s\n", joinFrameworks(result.Frameworks))
		}
	}
	fmt.Fprintln(out)
	return !report.Passed()
}

// joinFrameworks joins framework ids with a comma and space.
func joinFrameworks(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ", "
		}
		out += id
	}
	return out
}

// readCheckFile reads path, or stdin when path is "-".
func readCheckFile(cmd *cobra.Command, path string) ([]byte, error) {
	if path == "-" {
		data, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return nil, fmt.Errorf("reading stdin: %w", err)
		}
		return data, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return data, nil
}
