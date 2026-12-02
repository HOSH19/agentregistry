package registry

import (
	"context"
	"testing"

	"github.com/agentregistry-dev/agentregistry/internal/registry/api/router"
	"github.com/agentregistry-dev/agentregistry/internal/registry/config"
	"github.com/agentregistry-dev/agentregistry/pkg/registry/auth"
)

type fakeAuthz struct {
	auth.AuthzProvider
	admin bool
}

func (f fakeAuthz) IsRegistryAdmin(context.Context, auth.Session) bool { return f.admin }

func TestWireImageBuild(t *testing.T) {
	tests := []struct {
		name        string
		enabled     bool
		admin       bool
		wantService bool
	}{
		{"disabled by default builds nothing", false, true, false},
		{"enabled wires the service", true, true, true},
		{"admin gate follows the authz provider", true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routeOpts := &router.RouteOptions{}
			cfg := &config.Config{
				ImageBuildEnabled:      tt.enabled,
				ImageBuildDockerSocket: "/var/run/docker.sock",
				ImageBuildMaxContextMB: 1,
			}
			wireImageBuild(routeOpts, cfg, auth.Authorizer{Authz: fakeAuthz{admin: tt.admin}})

			if got := routeOpts.ImageBuildService != nil; got != tt.wantService {
				t.Fatalf("ImageBuildService set = %v, want %v", got, tt.wantService)
			}
			if routeOpts.IsRegistryAdmin == nil {
				t.Fatal("IsRegistryAdmin must always be wired")
			}
			if got := routeOpts.IsRegistryAdmin(context.Background()); got != tt.admin {
				t.Fatalf("IsRegistryAdmin() = %v, want %v", got, tt.admin)
			}
		})
	}
}
