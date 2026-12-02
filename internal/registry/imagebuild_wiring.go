package registry

import (
	"log/slog"

	"github.com/agentregistry-dev/agentregistry/internal/registry/api/router"
	"github.com/agentregistry-dev/agentregistry/internal/registry/config"
	"github.com/agentregistry-dev/agentregistry/internal/registry/imagebuild"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/auth"
)

// wireImageBuild connects the /v0/image-builds endpoints. The admin gate is
// always wired; the build service (and its Docker socket client) is only
// constructed when the feature is explicitly enabled.
//
// LOCAL DEVELOPMENT ONLY: the builder drives the host Docker daemon through
// the configured socket, which is root-equivalent control of the host.
func wireImageBuild(routeOpts *router.RouteOptions, cfg *config.Config, authz auth.Authorizer) {
	routeOpts.IsRegistryAdmin = authz.IsRegistryAdmin
	if !cfg.ImageBuildEnabled {
		return
	}
	slog.Warn("image build is enabled: the server can control the host Docker daemon via the mounted socket; use for local development only",
		"docker_socket", cfg.ImageBuildDockerSocket)
	routeOpts.ImageBuildService = imagebuild.NewManager(
		imagebuild.NewDockerBuilder(cfg.ImageBuildDockerSocket),
		imagebuild.Options{
			MaxContextBytes: int64(cfg.ImageBuildMaxContextMB) << 20,
			Timeout:         cfg.ImageBuildTimeout,
		},
	)
}
