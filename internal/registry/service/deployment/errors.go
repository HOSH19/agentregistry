package deployment

import (
	"errors"
	"fmt"
	"strings"

	"github.com/agentregistry-dev/agentregistry/pkg/registry/database"
)

// UnsupportedDeploymentRuntimeError reports that no deployment adapter
// exists for a runtime type. AdapterResolver returns this when the runtime's
// Spec.Type string has no registered adapter so callers (MCP tool
// surface, HTTP handler) can distinguish "no adapter" from transient
// plumbing failures.
type UnsupportedDeploymentRuntimeError struct {
	Type string
}

func (e *UnsupportedDeploymentRuntimeError) Error() string {
	runtimeType := strings.TrimSpace(e.Type)
	if runtimeType == "" {
		runtimeType = "unknown"
	}
	return fmt.Sprintf("unsupported deployment runtime: %s", runtimeType)
}

func (e *UnsupportedDeploymentRuntimeError) Unwrap() error {
	return database.ErrInvalidInput
}

// IsUnsupportedDeploymentRuntimeError reports whether err wraps an
// UnsupportedDeploymentRuntimeError.
func IsUnsupportedDeploymentRuntimeError(err error) bool {
	var target *UnsupportedDeploymentRuntimeError
	return errors.As(err, &target)
}

// UnsupportedDeploymentChatError reports that a runtime's adapter exists but
// cannot relay chat messages to deployed agents.
type UnsupportedDeploymentChatError struct {
	Type string
}

func (e *UnsupportedDeploymentChatError) Error() string {
	runtimeType := strings.TrimSpace(e.Type)
	if runtimeType == "" {
		runtimeType = "unknown"
	}
	return fmt.Sprintf("chat is not supported by the %s runtime", runtimeType)
}

// DeploymentNotReadyError reports that a deployment is not yet serving, so
// there is no running workload to talk to.
type DeploymentNotReadyError struct {
	Name string
}

func (e *DeploymentNotReadyError) Error() string {
	return fmt.Sprintf("deployment %q is not ready", e.Name)
}
