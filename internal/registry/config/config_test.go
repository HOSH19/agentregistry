package config

import (
	"os"
	"testing"
	"time"
)

func TestNewConfig_ControllerEnv(t *testing.T) {
	t.Setenv("AGENT_REGISTRY_CONTROLLER_EVENT_RETENTION", "2h")
	t.Setenv("AGENT_REGISTRY_CONTROLLER_EVENT_KEEP_AFTER_REVISION", "42")
	t.Setenv("AGENT_REGISTRY_CONTROLLER_RETENTION_PRUNE_BATCH_LIMIT", "17")
	t.Setenv("AGENT_REGISTRY_CONTROLLER_DISCOVERY_INTERVAL", "15s")
	t.Setenv("AGENT_REGISTRY_CONTROLLER_DISCOVERY_STALE_AFTER_MISSES", "2")
	t.Setenv("AGENT_REGISTRY_CONTROLLER_DISCOVERY_DELETE_AFTER_MISSES", "4")

	cfg := NewConfig()

	if cfg.ControllerEventRetention != 2*time.Hour {
		t.Fatalf("event retention = %s, want 2h", cfg.ControllerEventRetention)
	}
	if cfg.ControllerEventKeepAfterRevision != 42 {
		t.Fatalf("keep-after revision = %d, want 42", cfg.ControllerEventKeepAfterRevision)
	}
	if cfg.ControllerRetentionPruneBatchLimit != 17 {
		t.Fatalf("prune batch limit = %d, want 17", cfg.ControllerRetentionPruneBatchLimit)
	}
	if cfg.ControllerDiscoveryInterval != 15*time.Second {
		t.Fatalf("discovery interval = %s, want 15s", cfg.ControllerDiscoveryInterval)
	}
	if cfg.ControllerDiscoveryStaleAfterMisses != 2 {
		t.Fatalf("discovery stale misses = %d, want 2", cfg.ControllerDiscoveryStaleAfterMisses)
	}
	if cfg.ControllerDiscoveryDeleteAfterMisses != 4 {
		t.Fatalf("discovery delete misses = %d, want 4", cfg.ControllerDiscoveryDeleteAfterMisses)
	}
}

func TestNewConfig_SecretStoreEnv(t *testing.T) {
	t.Setenv("AGENT_REGISTRY_SECRET_STORE", "Kubernetes")
	t.Setenv("AGENT_REGISTRY_SECRET_STORE_KUBERNETES_NAMESPACE", "custom-system")

	cfg := NewConfig()

	if cfg.SecretStore != "Kubernetes" {
		t.Fatalf("SecretStore = %q, want Kubernetes", cfg.SecretStore)
	}
	if cfg.SecretStoreNamespace != "custom-system" {
		t.Fatalf("SecretStoreNamespace = %q, want custom-system", cfg.SecretStoreNamespace)
	}
}

func TestNewConfig_SecretStoreNamespaceDefault(t *testing.T) {
	if got := NewConfig().SecretStoreNamespace; got != "agentregistry-system" {
		t.Fatalf("SecretStoreNamespace = %q, want agentregistry-system", got)
	}
}

func TestNewConfig_SkipMigrationsEnv(t *testing.T) {
	cases := []struct {
		name string
		bare string // value of SKIP_MIGRATIONS; "" means unset
		want bool
	}{
		{"unset", "", false},
		{"true", "true", true},
		{"false explicit", "false", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The prefixed form is no longer supported; setting it must
			// have no effect on the gate.
			t.Setenv("AGENT_REGISTRY_SKIP_MIGRATIONS", "true")
			os.Unsetenv("SKIP_MIGRATIONS")
			if tc.bare != "" {
				t.Setenv("SKIP_MIGRATIONS", tc.bare)
			}
			cfg := NewConfig()
			if cfg.SkipMigrations != tc.want {
				t.Fatalf("SkipMigrations = %v; want %v (bare=%q)", cfg.SkipMigrations, tc.want, tc.bare)
			}
		})
	}
}

func TestNewConfig_ImageBuildDefaults(t *testing.T) {
	cfg := NewConfig()

	if cfg.ImageBuildEnabled {
		t.Fatal("ImageBuildEnabled = true, want false by default")
	}
	if cfg.ComplianceEnabled {
		t.Fatal("ComplianceEnabled = true, want false by default")
	}
	if cfg.ImageBuildDockerSocket != "/var/run/docker.sock" {
		t.Fatalf("ImageBuildDockerSocket = %q, want /var/run/docker.sock", cfg.ImageBuildDockerSocket)
	}
	if cfg.ImageBuildMaxContextMB != 100 {
		t.Fatalf("ImageBuildMaxContextMB = %d, want 100", cfg.ImageBuildMaxContextMB)
	}
	if cfg.ImageBuildTimeout != 20*time.Minute {
		t.Fatalf("ImageBuildTimeout = %s, want 20m", cfg.ImageBuildTimeout)
	}
}

func TestNewConfig_ImageBuildEnv(t *testing.T) {
	t.Setenv("AGENT_REGISTRY_COMPLIANCE_ENABLED", "true")
	t.Setenv("AGENT_REGISTRY_COMPLIANCE_PROFILE", "profile.yaml")
	t.Setenv("AGENT_REGISTRY_IMAGE_BUILD_ENABLED", "true")
	t.Setenv("AGENT_REGISTRY_IMAGE_BUILD_DOCKER_SOCKET", "/tmp/docker.sock")
	t.Setenv("AGENT_REGISTRY_IMAGE_BUILD_MAX_CONTEXT_MB", "7")
	t.Setenv("AGENT_REGISTRY_IMAGE_BUILD_TIMEOUT", "90s")

	cfg := NewConfig()

	if !cfg.ImageBuildEnabled {
		t.Fatal("ImageBuildEnabled = false, want true")
	}
	if !cfg.ComplianceEnabled {
		t.Fatal("ComplianceEnabled = false, want true")
	}
	if cfg.ComplianceProfile != "profile.yaml" {
		t.Fatalf("ComplianceProfile = %q, want profile.yaml", cfg.ComplianceProfile)
	}
	if cfg.ImageBuildDockerSocket != "/tmp/docker.sock" {
		t.Fatalf("ImageBuildDockerSocket = %q, want /tmp/docker.sock", cfg.ImageBuildDockerSocket)
	}
	if cfg.ImageBuildMaxContextMB != 7 {
		t.Fatalf("ImageBuildMaxContextMB = %d, want 7", cfg.ImageBuildMaxContextMB)
	}
	if cfg.ImageBuildTimeout != 90*time.Second {
		t.Fatalf("ImageBuildTimeout = %s, want 90s", cfg.ImageBuildTimeout)
	}
}

func TestValidate_ImageBuild(t *testing.T) {
	valid := func() *Config {
		return &Config{
			ImageBuildEnabled:      true,
			ImageBuildDockerSocket: "/var/run/docker.sock",
			ImageBuildMaxContextMB: 100,
			ImageBuildTimeout:      time.Minute,
		}
	}
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{"valid", func(*Config) {}, false},
		{"disabled ignores bad values", func(c *Config) { c.ImageBuildEnabled = false; c.ImageBuildMaxContextMB = 0 }, false},
		{"zero max size", func(c *Config) { c.ImageBuildMaxContextMB = 0 }, true},
		{"zero timeout", func(c *Config) { c.ImageBuildTimeout = 0 }, true},
		{"empty socket", func(c *Config) { c.ImageBuildDockerSocket = "" }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid()
			tt.mutate(cfg)
			if err := Validate(cfg); (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
