package config

import "fmt"

// Validate performs runtime validations on the loaded configuration.
func Validate(cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}
	if cfg.ControllerEventRetention < 0 {
		return fmt.Errorf("controller event retention must be non-negative")
	}
	if cfg.ControllerEventKeepAfterRevision < 0 {
		return fmt.Errorf("controller event keep-after revision must be non-negative")
	}
	if cfg.ControllerRetentionPruneBatchLimit < 0 {
		return fmt.Errorf("controller retention prune batch limit must be non-negative")
	}
	if cfg.ImageBuildEnabled {
		if cfg.ImageBuildMaxContextMB <= 0 {
			return fmt.Errorf("image build max context size must be positive")
		}
		if cfg.ImageBuildTimeout <= 0 {
			return fmt.Errorf("image build timeout must be positive")
		}
		if cfg.ImageBuildDockerSocket == "" {
			return fmt.Errorf("image build docker socket must not be empty")
		}
	}
	return nil
}
