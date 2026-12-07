package config

import (
	"os"
	"strings"

	"voice-agent-system/internal/branding"
)

const DefaultConfigPath = "config/config.yaml"

func DefaultFile() string {
	if path := strings.TrimSpace(os.Getenv(branding.Env("CONFIG_FILE"))); path != "" {
		return path
	}
	return DefaultConfigPath
}
