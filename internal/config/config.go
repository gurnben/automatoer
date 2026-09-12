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

	// FailOpen controls behavior when the classifier is unavailable or
	// returns an unparsable response. When false (default), failures
	// escalate to the host prompt; when true, they auto-allow.
	FailOpen bool `json:"fail_open,omitempty"`

	// MaxConsecutiveDenials pauses classification after this many
	// consecutive denials (0 = no limit). Default 3.
	MaxConsecutiveDenials int `json:"max_consecutive_denials,omitempty"`

	// MaxTotalDenials pauses classification after this many total denials
	// in a session (0 = no limit). Default 20.
	MaxTotalDenials int `json:"max_total_denials,omitempty"`

	// StateDir is where quota state files are stored per session.
	// Defaults to ~/.local/state/automatoer.
	StateDir string `json:"state_dir,omitempty"`

	// Environment is prose describing trusted repos, domains, buckets,
	// and services. Entries are injected as bullets into the classifier
	// prompts so the model can judge what is in-bounds (e.g. "Trusted
	// repo: the working repository and its git remotes").
	Environment []string `json:"environment,omitempty"`

	// PromptStage1File overrides the built-in fast-filter prompt with a
	// template file. Supported placeholders: {{cwd}}, {{tool}},
	// {{params}}, {{environment}}, {{transcript}}. Omitted placeholders
	// render as nothing; an unreadable file falls back to the built-in.
	PromptStage1File string `json:"prompt_stage1_file,omitempty"`

	// PromptStage2File overrides the built-in chain-of-thought review
	// prompt. Same placeholders as prompt_stage1_file.
	PromptStage2File string `json:"prompt_stage2_file,omitempty"`

	// TranscriptMaxChars caps the reasoning-blind transcript excerpt
	// passed to the classifier. Default 24000.
	TranscriptMaxChars int `json:"transcript_max_chars,omitempty"`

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
	// MaxTokens caps the completion length. Reasoning models need a
	// generous budget so they can finish thinking and still emit the
	// final answer; too low and the completion is truncated with empty
	// content. Default 1024.
	MaxTokens int `json:"max_tokens,omitempty"`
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
	if c.MaxConsecutiveDenials <= 0 {
		c.MaxConsecutiveDenials = 3
	}
	if c.MaxTotalDenials <= 0 {
		c.MaxTotalDenials = 20
	}
	if c.StateDir == "" {
		home, _ := os.UserHomeDir()
		c.StateDir = filepath.Join(home, ".local", "state", appName)
	}
	if c.Model.MaxTokens <= 0 {
		c.Model.MaxTokens = 1024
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
