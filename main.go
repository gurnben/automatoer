// Automatoer is a standalone safety classifier for AI coding agents.
// It reads a tool call from stdin, classifies it through a three-tier
// pipeline (static rules, LLM fast filter, LLM chain-of-thought), and
// writes a decision to stdout in Crush or Claude Code hook format.
//
// Usage:
//
//	echo '{"tool_name":"Bash","tool_input":{"command":"rm -rf /"},"cwd":"/home/user"}' | automatoer
//
// Exit codes:
//
//	0 — allow or escalate (decision in stdout JSON)
//	2 — deny (Claude Code compatible)
//	1 — internal error
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/gurnben/automatoer/internal/classifier"
	"github.com/gurnben/automatoer/internal/config"
	"github.com/gurnben/automatoer/internal/protocol"
	"github.com/gurnben/automatoer/internal/provider"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))

	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "automatoer: %s\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	input, err := protocol.ReadInput(os.Stdin)
	if err != nil {
		return fmt.Errorf("stdin: %w", err)
	}

	rules := classifier.DefaultRules()
	rules.Merge(cfg.ExtraDangerousPatterns, cfg.ExtraBannedCommands, cfg.ExtraSafeCommands)

	var generate provider.GenerateFunc
	if cfg.Model.Model != "" && cfg.Model.Provider != "" {
		apiKey := cfg.ResolveAPIKey()
		if apiKey != "" {
			g, err := provider.New(cfg.Model.Provider, cfg.Model.Model, apiKey, cfg.Model.BaseURL)
			if err != nil {
				slog.Warn("Failed to build classifier model, running rules-only", "error", err)
			} else {
				generate = g
			}
		}
	}

	cl := classifier.New(generate, classifier.Config{
		Timeout:            time.Duration(cfg.ClassifierTimeout) * time.Second,
		TrustProjectWrites: cfg.TrustProjectWrites != nil && *cfg.TrustProjectWrites,
	}, rules)

	result := cl.Classify(
		context.Background(),
		input.NormalizedToolName(),
		input.Command(),
		input.FilePath(),
		input.CWD,
	)

	format := protocol.OutputFormat(cfg.OutputFormat)
	var decision protocol.Decision
	switch result.Verdict {
	case classifier.VerdictAllow:
		decision = protocol.DecisionAllow
	case classifier.VerdictDeny:
		decision = protocol.DecisionDeny
	case classifier.VerdictEscalate:
		decision = protocol.DecisionEscalate
	}

	if err := protocol.WriteOutput(os.Stdout, protocol.Output{
		Decision: decision,
		Reason:   result.Reason,
	}, format); err != nil {
		return fmt.Errorf("output: %w", err)
	}

	// Exit 2 for deny (Claude Code compatible).
	if result.Verdict == classifier.VerdictDeny {
		os.Exit(2)
	}

	return nil
}
