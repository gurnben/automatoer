package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadInputTranscript(t *testing.T) {
	t.Parallel()

	t.Run("transcript parsed from payload", func(t *testing.T) {
		t.Parallel()
		payload := `{"tool_name":"bash","tool_input":{"command":"ls"},"cwd":"/tmp","transcript":"User: hello"}`
		input, err := ReadInput(strings.NewReader(payload))
		require.NoError(t, err)
		assert.Equal(t, "User: hello", input.Transcript)
	})

	t.Run("missing transcript is empty", func(t *testing.T) {
		t.Parallel()
		payload := `{"tool_name":"bash","tool_input":{},"cwd":"/tmp"}`
		input, err := ReadInput(strings.NewReader(payload))
		require.NoError(t, err)
		assert.Empty(t, input.Transcript)
	})
}

func TestWriteOutputClaudeCodeEscalateMapsToAsk(t *testing.T) {
	t.Parallel()

	var buf strings.Builder
	err := WriteOutput(&buf, Output{Decision: DecisionEscalate, Reason: "ambiguous"}, FormatClaudeCode)
	require.NoError(t, err)

	var out claudeCodeOutput
	require.NoError(t, json.Unmarshal([]byte(buf.String()), &out))
	assert.Equal(t, "ask", out.HookSpecificOutput.PermissionDecision,
		"escalate must map to 'ask' for Claude Code compatibility")
	assert.Equal(t, "ambiguous", out.HookSpecificOutput.PermissionDecisionReason)
}

func TestWriteOutputCrushEscalatePreserved(t *testing.T) {
	t.Parallel()

	var buf strings.Builder
	err := WriteOutput(&buf, Output{Decision: DecisionEscalate, Reason: "no model"}, FormatCrush)
	require.NoError(t, err)

	var out crushOutput
	require.NoError(t, json.Unmarshal([]byte(buf.String()), &out))
	assert.Equal(t, "escalate", out.Decision)
}

func TestWriteOutputAllowDeny(t *testing.T) {
	t.Parallel()

	for _, format := range []OutputFormat{FormatCrush, FormatClaudeCode} {
		t.Run(string(format), func(t *testing.T) {
			t.Parallel()
			var buf strings.Builder
			require.NoError(t, WriteOutput(&buf, Output{Decision: DecisionAllow}, format))
			require.NotEmpty(t, buf.String())

			buf.Reset()
			require.NoError(t, WriteOutput(&buf, Output{Decision: DecisionDeny, Reason: "blocked"}, format))
			require.Contains(t, buf.String(), "blocked")
		})
	}
}
