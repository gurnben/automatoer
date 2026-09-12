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
	"github.com/gurnben/automatoer/internal/state"
)

func main() {
	level := slog.LevelWarn
	if os.Getenv("AUTOMATOER_DEBUG") != "" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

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
			g, err := provider.New(cfg.Model.Provider, cfg.Model.Model, apiKey, cfg.Model.BaseURL, cfg.Model.MaxTokens)
			if err != nil {
				slog.Warn("Failed to build classifier model, running rules-only", "error", err)
			} else {
				generate = g
			}
		}
	}

	prompts := classifier.LoadPromptSet(cfg.PromptStage1File, cfg.PromptStage2File)
	if cfg.PromptStage1File != "" && prompts.Stage1 == "" {
		slog.Warn("Failed to read stage 1 prompt file, using built-in template", "path", cfg.PromptStage1File)
	}
	if cfg.PromptStage2File != "" && prompts.Stage2 == "" {
		slog.Warn("Failed to read stage 2 prompt file, using built-in template", "path", cfg.PromptStage2File)
	}

	cl := classifier.New(generate, classifier.Config{
		Timeout:            time.Duration(cfg.ClassifierTimeout) * time.Second,
		TrustProjectWrites: cfg.TrustProjectWrites != nil && *cfg.TrustProjectWrites,
		FailOpen:           cfg.FailOpen,
		Prompts:            prompts,
		Environment:        cfg.Environment,
		TranscriptMaxChars: cfg.TranscriptMaxChars,
	}, rules)

	result := cl.Classify(
		context.Background(),
		input.NormalizedToolName(),
		input.Command(),
		input.FilePath(),
		input.CWD,
		input.Transcript,
	)

	quotas := state.NewManager(cfg.StateDir)
	q := quotas.Load(input.SessionID)

	format := protocol.OutputFormat(cfg.OutputFormat)
	var decision protocol.Decision
	var reason string
	switch result.Verdict {
	case classifier.VerdictAllow:
		decision = protocol.DecisionAllow
		quotas.RecordAllow(input.SessionID)
	case classifier.VerdictDeny:
		quotas.RecordDenial(input.SessionID)
		q = quotas.Load(input.SessionID)
		if (cfg.MaxConsecutiveDenials > 0 && q.ConsecutiveDenials >= cfg.MaxConsecutiveDenials) ||
			(cfg.MaxTotalDenials > 0 && q.TotalDenials >= cfg.MaxTotalDenials) {
			decision = protocol.DecisionEscalate
			reason = fmt.Sprintf("[auto-mode] PAUSED after %d consecutive / %d total denials: %s",
				q.ConsecutiveDenials, q.TotalDenials, result.Reason)
		} else {
			decision = protocol.DecisionDeny
			reason = fmt.Sprintf("[classifier] Blocked (%d/%d consecutive, %d/%d total): %s",
				q.ConsecutiveDenials, cfg.MaxConsecutiveDenials,
				q.TotalDenials, cfg.MaxTotalDenials, result.Reason)
		}
	case classifier.VerdictEscalate:
		decision = protocol.DecisionEscalate
		reason = result.Reason
	}

	if err := protocol.WriteOutput(os.Stdout, protocol.Output{
		Decision: decision,
		Reason:   reason,
	}, format); err != nil {
		return fmt.Errorf("output: %w", err)
	}

	// Exit 2 for deny (Claude Code compatible). Key off the final
	// decision, not the raw classifier verdict: a quota-paused denial is
	// downgraded to escalate and must exit 0 so the host prompts the user
	// instead of force-blocking.
	if decision == protocol.DecisionDeny {
		os.Exit(2)
	}

	return nil
}
