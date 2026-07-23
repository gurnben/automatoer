package protocol

import (
	"encoding/json"
	"fmt"
	"io"
)

// OutputFormat controls the JSON structure written to stdout.
type OutputFormat string

const (
	// FormatCrush uses the Crush hook output format.
	FormatCrush OutputFormat = "crush"
	// FormatClaudeCode uses the Claude Code hookSpecificOutput format.
	FormatClaudeCode OutputFormat = "claude_code"
)

// Decision represents the classifier's verdict.
type Decision string

const (
	DecisionAllow    Decision = "allow"
	DecisionDeny     Decision = "deny"
	DecisionEscalate Decision = "escalate"
)

// Output is the classification result written to stdout.
type Output struct {
	Decision Decision
	Reason   string
}

// WriteOutput writes the classification decision to the given writer
// in the specified format.
func WriteOutput(w io.Writer, out Output, format OutputFormat) error {
	var data []byte
	var err error

	switch format {
	case FormatClaudeCode:
		data, err = json.Marshal(claudeCodeOutput{
			HookSpecificOutput: claudeCodeHSO{
				HookEventName:            "PreToolUse",
				PermissionDecision:       string(out.Decision),
				PermissionDecisionReason: out.Reason,
			},
		})
	default:
		data, err = json.Marshal(crushOutput{
			Decision: string(out.Decision),
			Reason:   out.Reason,
		})
	}

	if err != nil {
		return fmt.Errorf("failed to marshal output: %w", err)
	}

	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

type crushOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

type claudeCodeOutput struct {
	HookSpecificOutput claudeCodeHSO `json:"hookSpecificOutput"`
}

type claudeCodeHSO struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}
