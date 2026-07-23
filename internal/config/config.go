// Package config handles loading automatoer configuration from
// ~/.config/automatoer/automatoer.json.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	appName    = "automatoer"
	configFile = "automatoer.json"
)

// Config holds the automatoer configuration.
type Config struct {
	Model              ModelConfig `json:"model"`
	ClassifierTimeout  int         `json:"classifier_timeout,omitempty"`
	TrustProjectWrites *bool       `json:"trust_project_writes,omitempty"`
	OutputFormat       string      `json:"output_format,omitempty"`

	// User-supplied extensions to the built-in lists. These are merged
	// with (not replace) the defaults.
	ExtraDangerousPatterns []string `json:"dangerous_patterns,omitempty"`
	ExtraBannedCommands    []string `json:"banned_commands,omitempty"`
	ExtraSafeCommands      []string `json:"safe_commands,omitempty"`
}

// ModelConfig configures the LLM used for classification.
type ModelConfig struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key,omitempty"`
	BaseURL  string `json:"base_url,omitempty"`
}

// Defaults fills in zero-value fields with sensible defaults.
func (c *Config) Defaults() {
	if c.ClassifierTimeout <= 0 {
		c.ClassifierTimeout = 5
	}
	if c.TrustProjectWrites == nil {
		t := true
		c.TrustProjectWrites = &t
	}
	if c.OutputFormat == "" {
		c.OutputFormat = "crush"
	}
}

// ResolveAPIKey resolves the API key, expanding environment variable
// references (e.g., "$ANTHROPIC_API_KEY").
func (c *Config) ResolveAPIKey() string {
	key := c.Model.APIKey
	if strings.HasPrefix(key, "$") {
		return os.Getenv(strings.TrimPrefix(key, "$"))
	}
	return key
}

// Load reads the config from the standard config path. Returns a
// default config if the file does not exist.
func Load() (*Config, error) {
	path := configPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := &Config{}
		cfg.Defaults()
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config %s: %w", path, err)
	}
	cfg.Defaults()
	return &cfg, nil
}

func configPath() string {
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		home, _ := os.UserHomeDir()
		configDir = filepath.Join(home, ".config")
	}
	return filepath.Join(configDir, appName, configFile)
}
