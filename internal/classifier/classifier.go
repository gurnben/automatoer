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
func (c *Classifier) Classify(ctx context.Context, toolName, command, filePath, cwd string) Result {
	toolName = strings.ToLower(toolName)

	// Tier 1: Static rules.
	if c.rules.IsReadOnly(toolName) {
		return Result{Verdict: VerdictAllow}
	}

	if c.config.TrustProjectWrites && c.rules.IsWriteTool(toolName) {
		if filePath != "" && isInProject(filePath, cwd) {
			return Result{Verdict: VerdictAllow}
		}
	}

	if c.rules.IsLowRisk(toolName) {
		return Result{Verdict: VerdictAllow}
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

	return c.runLLM(ctx, cwd, toolName, paramsJSON)
}

func (c *Classifier) runLLM(ctx context.Context, cwd, toolName, paramsJSON string) Result {
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()

	stage1Output, err := c.generate(ctx, Stage1Prompt(cwd, toolName, paramsJSON))
	if err != nil {
		slog.Warn("Classifier Stage 1 failed", "error", err, "tool", toolName)
		return Result{Verdict: VerdictEscalate, Reason: fmt.Sprintf("classifier unavailable: %s", err)}
	}

	if ParseStage1(stage1Output) == VerdictAllow {
		return Result{Verdict: VerdictAllow}
	}

	stage2Output, err := c.generate(ctx, Stage2Prompt(cwd, toolName, paramsJSON))
	if err != nil {
		slog.Warn("Classifier Stage 2 failed", "error", err, "tool", toolName)
		return Result{Verdict: VerdictEscalate, Reason: fmt.Sprintf("classifier Stage 2 unavailable: %s", err)}
	}

	s2 := ParseStage2(stage2Output)
	return Result{Verdict: s2.Verdict, Reason: s2.Reason}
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
