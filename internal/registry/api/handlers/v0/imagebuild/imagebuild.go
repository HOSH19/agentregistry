// Package imagebuild owns the `/v0/image-builds` endpoints that let a registry
// admin upload a Docker build context which the server builds and pushes to the
// registry named in the image reference. It is LOCAL DEVELOPMENT only and
// disabled by default; this package is transport only — parsing requests,
// gating access and mapping errors. Build behavior lives behind Service.
package imagebuild

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	ib "github.com/agentregistry-dev/agentregistry/internal/registry/imagebuild"
	"github.com/agentregistry-dev/agentregistry/pkg/logging"
)

var logger = logging.New("image-build-api")

const (
	// bodyOverheadBytes is added to the configured context cap when limiting the
	// request body: a tar carries 512-byte headers and block padding per entry
	// on top of the file content the cap applies to.
	bodyOverheadBytes = 8 << 20
	// uploadReadTimeout bounds reading the uploaded tar (Huma's default is 5s).
	uploadReadTimeout = 5 * time.Minute
	// tarContentType is the request content type of the uploaded context.
	tarContentType = "application/x-tar"
)

// Service is the build capability this handler needs. *imagebuild.Manager
// satisfies it.
type Service interface {
	Start(ctx context.Context, image string, contextTar io.Reader) (ib.Job, error)
	Get(id string, since int64) (ib.Snapshot, error)
}

// Config bundles the inputs for Register.
type Config struct {
	BasePrefix string
	// Enabled reports whether the feature is switched on. When false (or when
	// Service is nil) the config endpoint answers enabled:false and the build
	// endpoints answer 501, but all routes stay in the OpenAPI spec.
	Enabled bool
	Service Service
	// IsAdmin reports whether the caller is a registry admin. A nil func denies
	// everyone, so a misconfigured server fails closed.
	IsAdmin func(ctx context.Context) bool
	// MaxContextBytes is the largest accepted build context.
	MaxContextBytes int64
}

func (c Config) active() bool { return c.Enabled && c.Service != nil }

// ImageBuildConfigBody is the response of GET /image-builds/config.
type ImageBuildConfigBody struct {
	Enabled bool `json:"enabled" doc:"Whether server-side image builds are enabled on this server."`
}

type configOutput struct {
	Body ImageBuildConfigBody
}

type startInput struct {
	Image   string `query:"image" doc:"Image reference to build and push, e.g. localhost:5001/helloagent:latest."`
	RawBody []byte `contentType:"application/x-tar" doc:"Docker build context as a tar with a top-level Dockerfile."`
}

// ImageBuildStartedBody is the 202 response of POST /image-builds.
type ImageBuildStartedBody struct {
	ID     string    `json:"id" doc:"Build id; poll GET /image-builds/{id}."`
	Image  string    `json:"image" doc:"Image reference being built."`
	Status ib.Status `json:"status" enum:"running,succeeded,failed"`
	Phase  ib.Phase  `json:"phase" enum:"building,pushing,done"`
}

type startOutput struct {
	Body ImageBuildStartedBody
}

type getInput struct {
	ID    string `path:"id"`
	Since int64  `query:"since" default:"0" minimum:"0" doc:"Byte offset into the log to start from."`
}

// ImageBuildStatusBody is the response of GET /image-builds/{id}.
type ImageBuildStatusBody struct {
	ID         string    `json:"id"`
	Image      string    `json:"image"`
	Status     ib.Status `json:"status" enum:"running,succeeded,failed"`
	Phase      ib.Phase  `json:"phase" enum:"building,pushing,done"`
	Log        string    `json:"log" doc:"Build/push output from the requested offset."`
	NextOffset int64     `json:"nextOffset" doc:"Offset to pass as 'since' on the next poll."`
	Error      string    `json:"error,omitempty" doc:"Failure reason when status is failed."`
}

type getOutput struct {
	Body ImageBuildStatusBody
}

// Register wires:
//
//	GET  {basePrefix}/image-builds/config
//	POST {basePrefix}/image-builds?image=<ref>
//	GET  {basePrefix}/image-builds/{id}?since=<offset>
func Register(api huma.API, cfg Config) {
	base := cfg.BasePrefix + "/image-builds"

	huma.Register(api, huma.Operation{
		OperationID: "get-image-build-config",
		Method:      http.MethodGet,
		Path:        base + "/config",
		Summary:     "Report whether server-side image builds are enabled",
	}, func(ctx context.Context, _ *struct{}) (*configOutput, error) {
		out := &configOutput{}
		out.Body.Enabled = cfg.active()
		return out, nil
	})

	maxBody := int64(1 << 20) // Huma's default; a disabled feature never needs more.
	if cfg.active() && cfg.MaxContextBytes > 0 {
		maxBody = cfg.MaxContextBytes + bodyOverheadBytes
	}
	huma.Register(api, huma.Operation{
		OperationID:     "start-image-build",
		Method:          http.MethodPost,
		Path:            base,
		Summary:         "Build an image from an uploaded build context and push it",
		Description:     "LOCAL DEVELOPMENT ONLY. Uploads a Docker build context (tar with a top-level Dockerfile); the server builds it with the host Docker daemon and pushes it to the registry in the image reference. Registry admins only. Only one build may run at a time.",
		DefaultStatus:   http.StatusAccepted,
		MaxBodyBytes:    maxBody,
		BodyReadTimeout: uploadReadTimeout,
		Errors:          []int{http.StatusBadRequest, http.StatusForbidden, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusNotImplemented},
	}, func(ctx context.Context, in *startInput) (*startOutput, error) {
		if !cfg.active() {
			return nil, errDisabled()
		}
		if err := requireAdmin(ctx, cfg); err != nil {
			return nil, err
		}
		job, err := cfg.Service.Start(ctx, in.Image, bytes.NewReader(in.RawBody))
		if err != nil {
			return nil, mapStartError(err)
		}
		out := &startOutput{}
		out.Body.ID, out.Body.Image, out.Body.Status, out.Body.Phase = job.ID, job.Image, job.Status, job.Phase
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-image-build",
		Method:      http.MethodGet,
		Path:        base + "/{id}",
		Summary:     "Get the status and log of an image build",
		Errors:      []int{http.StatusForbidden, http.StatusNotFound, http.StatusNotImplemented},
	}, func(ctx context.Context, in *getInput) (*getOutput, error) {
		if !cfg.active() {
			return nil, errDisabled()
		}
		if err := requireAdmin(ctx, cfg); err != nil {
			return nil, err
		}
		snap, err := cfg.Service.Get(in.ID, in.Since)
		if err != nil {
			if errors.Is(err, ib.ErrJobNotFound) {
				return nil, huma.Error404NotFound("image build not found or expired")
			}
			return nil, huma.Error500InternalServerError("get image build", err)
		}
		out := &getOutput{}
		out.Body.ID, out.Body.Image = snap.ID, snap.Image
		out.Body.Status, out.Body.Phase = snap.Status, snap.Phase
		out.Body.Log, out.Body.NextOffset, out.Body.Error = snap.Log, snap.NextOffset, snap.Error
		return out, nil
	})
}

func errDisabled() error {
	return huma.Error501NotImplemented("image builds are not enabled on this server")
}

// requireAdmin gates the build endpoints at the API layer. AGENTS.md says authz
// normally lives in the database layer, but this is an admin-scope handler with
// no per-resource authz: nothing here reaches a DB store that could call
// authz.Check, and the operation grants control of the host Docker daemon, so
// it requires global (registry admin) permission.
func requireAdmin(ctx context.Context, cfg Config) error {
	if cfg.IsAdmin == nil || !cfg.IsAdmin(ctx) {
		return huma.Error403Forbidden("image builds require registry admin permission")
	}
	return nil
}

func mapStartError(err error) error {
	switch {
	case errors.Is(err, ib.ErrContextTooLarge):
		return huma.NewError(http.StatusRequestEntityTooLarge, "build context is too large")
	case errors.Is(err, ib.ErrInvalidInput):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, ib.ErrBuildInProgress):
		return huma.Error409Conflict(err.Error())
	default:
		logger.Error("starting image build failed", "error", err)
		return huma.Error500InternalServerError("start image build", err)
	}
}
