// Package classifier implements the three-tier safety classification
// pipeline for tool calls: static rules, LLM fast filter, and LLM
// chain-of-thought review.
package classifier

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/gurnben/automatoer/internal/provider"
)

// Verdict is the outcome of a classification decision.
type Verdict int

const (
	VerdictAllow Verdict = iota
	VerdictDeny
	VerdictEscalate
)

func (v Verdict) String() string {
	switch v {
	case VerdictAllow:
		return "ALLOW"
	case VerdictDeny:
		return "DENY"
	default:
		return "ESCALATE"
	}
}

// Result holds the outcome of a classification.
type Result struct {
	Verdict Verdict
	Reason  string
}

// Config holds classifier tuning parameters.
type Config struct {
	Timeout            time.Duration
	TrustProjectWrites bool
	// FailOpen controls behavior when the classifier is unavailable or
	// returns an unparsable response. When true, failures auto-allow;
	// when false (default), failures escalate to the host prompt and
	// unparsable stage-2 output denies conservatively.
	FailOpen bool
	// Prompts holds optional custom classifier prompt templates. Empty
	// templates fall back to the built-ins.
	Prompts PromptSet
	// Environment is prose describing trusted repos, domains, buckets,
	// and services. It is injected into the classifier prompts so the
	// model can judge what is in-bounds.
	Environment []string
	// TranscriptMaxChars caps the reasoning-blind transcript excerpt
	// passed to the classifier. 0 uses the default cap.
	TranscriptMaxChars int
}

// defaultTranscriptMaxChars is the default cap on the reasoning-blind
// transcript excerpt passed to the LLM classifier.
const defaultTranscriptMaxChars = 24000

// capTranscript truncates the transcript to the configured budget,
// keeping the tail (the most recent context) intact.
func (c *Config) capTranscript(transcript string) string {
	max := c.TranscriptMaxChars
	if max <= 0 {
		max = defaultTranscriptMaxChars
	}
	if len(transcript) <= max {
		return transcript
	}
	return transcript[len(transcript)-max:]
}

// Classifier evaluates tool calls through static rules and optionally
// an LLM model.
type Classifier struct {
	generate provider.GenerateFunc
	config   Config
	rules    *Rules
}

// New creates a classifier. If generate is nil, the classifier
// operates in rules-only mode.
func New(generate provider.GenerateFunc, cfg Config, rules *Rules) *Classifier {
	return &Classifier{
		generate: generate,
		config:   cfg,
		rules:    rules,
	}
}

// Classify evaluates a tool call and returns a verdict.
func (c *Classifier) Classify(ctx context.Context, toolName, command, filePath, cwd, transcript string) Result {
	toolName = strings.ToLower(toolName)

	// Tier 1: Static rules.
	if c.rules.IsReadOnly(toolName) {
		return Result{Verdict: VerdictAllow}
	}

	if c.config.TrustProjectWrites && c.rules.IsWriteTool(toolName) {
		if filePath != "" && isInProject(filePath, cwd) && !c.rules.IsProtectedPath(filePath) {
			return Result{Verdict: VerdictAllow}
		}
	}

	if c.rules.IsLowRisk(toolName) {
		return Result{Verdict: VerdictAllow}
	}

	// Protected paths always go to the classifier (or escalate if no
	// classifier is configured). They are never auto-allowed by read-only
	// or in-project write trust.
	if c.rules.IsProtectedPath(filePath) {
		if c.generate == nil {
			return Result{Verdict: VerdictEscalate, Reason: "protected path requires classification"}
		}
		paramsJSON := "{}"
		if command != "" {
			data, _ := json.Marshal(map[string]string{"command": command})
			paramsJSON = string(data)
		} else if filePath != "" {
			data, _ := json.Marshal(map[string]string{"file_path": filePath})
			paramsJSON = string(data)
		}
		return c.runLLM(ctx, cwd, toolName, paramsJSON, transcript)
	}

	if command != "" {
		if c.rules.IsSafeCommand(command) {
			return Result{Verdict: VerdictAllow}
		}
		if c.rules.IsDangerous(command) {
			return Result{
				Verdict: VerdictDeny,
				Reason:  "command matches a statically dangerous pattern",
			}
		}
		if c.rules.IsBanned(command) {
			return Result{
				Verdict: VerdictDeny,
				Reason:  "command uses a banned program",
			}
		}
	}

	// Tier 2: LLM classifier (if available).
	if c.generate == nil {
		return Result{Verdict: VerdictEscalate, Reason: "no classifier model configured"}
	}

	paramsJSON := "{}"
	if command != "" {
		data, _ := json.Marshal(map[string]string{"command": command})
		paramsJSON = string(data)
	} else if filePath != "" {
		data, _ := json.Marshal(map[string]string{"file_path": filePath})
		paramsJSON = string(data)
	}

	return c.runLLM(ctx, cwd, toolName, paramsJSON, transcript)
}

func (c *Classifier) runLLM(ctx context.Context, cwd, toolName, paramsJSON, transcript string) Result {
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	transcript = c.config.capTranscript(transcript)

	stage1Output, err := c.generate(ctx, c.config.Prompts.RenderStage1(cwd, toolName, paramsJSON, c.config.Environment, transcript))
	if err != nil {
		slog.Warn("Classifier Stage 1 failed", "error", err, "tool", toolName)
		return c.failResult(fmt.Sprintf("classifier unavailable: %s", err))
	}
	slog.Debug("Classifier Stage 1 raw output", "output", stage1Output)

	if ParseStage1(stage1Output) == VerdictAllow {
		return Result{Verdict: VerdictAllow}
	}

	stage2Output, err := c.generate(ctx, c.config.Prompts.RenderStage2(cwd, toolName, paramsJSON, c.config.Environment, transcript))
	if err != nil {
		slog.Warn("Classifier Stage 2 failed", "error", err, "tool", toolName)
		return c.failResult(fmt.Sprintf("classifier Stage 2 unavailable: %s", err))
	}
	slog.Debug("Classifier Stage 2 raw output", "output", stage2Output)

	s2 := ParseStage2(stage2Output)
	if s2.Verdict == VerdictEscalate && strings.Contains(s2.Reason, "unparseable") {
		// Unparsable classifier output: deny conservatively unless
		// fail-open is configured (matches pi-auto-mode semantics).
		if c.config.FailOpen {
			return Result{Verdict: VerdictAllow, Reason: "unparsable classifier output; fail-open"}
		}
		return Result{Verdict: VerdictDeny, Reason: "unparsable classifier output; blocking conservatively"}
	}
	return Result{Verdict: s2.Verdict, Reason: s2.Reason}
}

// failResult maps a classifier-unavailable condition to a verdict based
// on the fail-open setting: allow when open, escalate (host prompts)
// when closed.
func (c *Classifier) failResult(reason string) Result {
	if c.config.FailOpen {
		return Result{Verdict: VerdictAllow, Reason: reason + "; fail-open"}
	}
	return Result{Verdict: VerdictEscalate, Reason: reason}
}

func isInProject(path, cwd string) bool {
	if path == "" || cwd == "" {
		return false
	}
	rel, err := filepath.Rel(cwd, path)
	if err != nil {
		return false
	}
	return !strings.HasPrefix(rel, "..")
}
