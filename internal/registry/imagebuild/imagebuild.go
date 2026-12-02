// Package imagebuild builds a container image from an uploaded Docker build
// context and pushes it to the registry named in the image reference.
//
// It is a LOCAL DEVELOPMENT feature: the concrete builder talks to the host
// Docker daemon through a mounted unix socket, which gives the registry server
// root-equivalent control of that host. It is therefore disabled unless
// explicitly enabled, and the HTTP layer restricts it to registry admins.
//
// The package is split by concern:
//   - Builder / dockerBuilder: the Docker Engine API client (docker.go)
//   - Manager: in-memory job tracking, single-build guard, log buffer (manager.go)
//   - SanitizeContext: validates and rewrites the uploaded tar (sanitize.go)
//   - ParseImageRef: strict image reference validation (image.go)
package imagebuild

import (
	"context"
	"errors"
	"io"

	"github.com/agentregistry-dev/agentregistry/pkg/logging"
)

var logger = logging.New("image-build")

// Phase is the stage a build job is currently in.
type Phase string

const (
	PhaseBuilding Phase = "building"
	PhasePushing  Phase = "pushing"
	PhaseDone     Phase = "done"
)

// Status is the overall state of a build job.
type Status string

const (
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

var (
	// ErrInvalidInput marks caller errors (bad image reference, unsafe or
	// malformed tar, missing Dockerfile). Handlers map it to 400.
	ErrInvalidInput = errors.New("invalid input")
	// ErrContextTooLarge means the build context exceeds the configured cap.
	ErrContextTooLarge = errors.New("build context too large")
	// ErrBuildInProgress means another build is already running; only one build
	// may run at a time.
	ErrBuildInProgress = errors.New("an image build is already in progress")
	// ErrJobNotFound means the job id is unknown or has expired.
	ErrJobNotFound = errors.New("image build not found")
)

// Builder builds the image from contextTar (a tar whose root holds the
// Dockerfile) and pushes it. Human-readable progress is written to logw and
// setPhase reports stage changes. A non-nil error means the build or push
// failed.
type Builder interface {
	Build(ctx context.Context, contextTar io.Reader, image string, logw io.Writer, setPhase func(Phase)) error
}
