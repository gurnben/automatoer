// Package protocol handles reading hook payloads from stdin and
// writing classification decisions to stdout, supporting both the
// Crush and Claude Code hook formats.
package protocol

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Input is the parsed hook payload from stdin. Fields are normalized
// from both Crush and Claude Code formats.
type Input struct {
	ToolName   string         `json:"tool_name"`
	ToolInput  map[string]any `json:"tool_input"`
	CWD        string         `json:"cwd"`
	SessionID  string         `json:"session_id"`
	Event      string         `json:"event"`
	Transcript string         `json:"transcript,omitempty"`
}

// Command extracts the shell command from the tool input, if present.
func (i Input) Command() string {
	if cmd, ok := i.ToolInput["command"].(string); ok {
		return cmd
	}
	return ""
}

// FilePath extracts the file path from the tool input, if present.
func (i Input) FilePath() string {
	if fp, ok := i.ToolInput["file_path"].(string); ok {
		return fp
	}
	return ""
}

// NormalizedToolName returns the tool name lowercased for consistent
// matching. Claude Code uses "Bash", Crush uses "bash".
func (i Input) NormalizedToolName() string {
	return strings.ToLower(i.ToolName)
}

// ReadInput parses a hook payload from the given reader. Accepts both
// Crush format (tool_name, tool_input) and Claude Code format (the
// same fields, but with capitalized tool names).
func ReadInput(r io.Reader) (Input, error) {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return Input{}, fmt.Errorf("failed to parse stdin: %w", err)
	}

	var input Input

	if v, ok := raw["tool_name"]; ok {
		_ = json.Unmarshal(v, &input.ToolName)
	}
	if v, ok := raw["tool_input"]; ok {
		_ = json.Unmarshal(v, &input.ToolInput)
	}
	if v, ok := raw["cwd"]; ok {
		_ = json.Unmarshal(v, &input.CWD)
	}
	if v, ok := raw["session_id"]; ok {
		_ = json.Unmarshal(v, &input.SessionID)
	}
	if v, ok := raw["event"]; ok {
		_ = json.Unmarshal(v, &input.Event)
	}
	if v, ok := raw["hook_event_name"]; ok {
		_ = json.Unmarshal(v, &input.Event)
	}
	if v, ok := raw["transcript"]; ok {
		_ = json.Unmarshal(v, &input.Transcript)
	}

	if input.ToolInput == nil {
		input.ToolInput = make(map[string]any)
	}

	return input, nil
}
