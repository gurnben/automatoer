package classifier

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderPromptPlaceholders(t *testing.T) {
	t.Parallel()
	got := RenderPrompt(
		"Tool {{tool}} in {{cwd}} with {{params}}{{environment}}{{transcript}}",
		"/proj", "bash", `{"command":"ls"}`,
		"\n\nTrusted environment:\n- Trusted repo: example",
		"\n\nRecent conversation:\nUser: hello",
	)
	assert.Equal(t,
		`Tool bash in /proj with {"command":"ls"}

Trusted environment:
- Trusted repo: example

Recent conversation:
User: hello`,
		got)
}

func TestRenderPromptEmptySections(t *testing.T) {
	t.Parallel()
	got := RenderPrompt("Tool {{tool}} {{environment}}{{transcript}}", "", "view", "{}", "", "")
	assert.Equal(t, "Tool view ", got)
}

func TestRenderPromptUnknownPlaceholdersPreserved(t *testing.T) {
	t.Parallel()
	got := RenderPrompt("{{tool}} {{custom}}", "/p", "bash", "{}", "", "")
	assert.Equal(t, "bash {{custom}}", got)
}

func TestPromptSetDefaults(t *testing.T) {
	t.Parallel()
	var p PromptSet
	s1 := p.RenderStage1("/p", "bash", "{}", nil, "")
	assert.Contains(t, s1, "Respond with exactly one word", "empty set falls back to built-in stage 1")
	assert.NotContains(t, s1, "Trusted environment")

	s2 := p.RenderStage2("/p", "bash", "{}", nil, "")
	assert.Contains(t, s2, "Think step by step", "empty set falls back to built-in stage 2")
}

func TestPromptSetEnvironment(t *testing.T) {
	t.Parallel()
	var p PromptSet
	s1 := p.RenderStage1("/p", "bash", "{}", []string{"Trusted repo: example"}, "")
	assert.Contains(t, s1, "Trusted environment:")
	assert.Contains(t, s1, "- Trusted repo: example")
}

func TestPromptSetTranscript(t *testing.T) {
	t.Parallel()
	var p PromptSet
	s1 := p.RenderStage1("/p", "bash", "{}", nil, "User: fix the tests")
	assert.Contains(t, s1, "Recent conversation")
	assert.Contains(t, s1, "User: fix the tests")
}

func TestPromptSetCustomTemplate(t *testing.T) {
	t.Parallel()
	p := PromptSet{
		Stage1: "Custom filter for {{tool}} ({{params}})",
		Stage2: "Custom review {{cwd}}",
	}
	s1 := p.RenderStage1("/p", "bash", `{"command":"x"}`, nil, "")
	assert.Equal(t, `Custom filter for bash ({"command":"x"})`, s1)
	assert.NotContains(t, s1, "Respond with exactly one word", "custom template replaces built-in")

	s2 := p.RenderStage2("/p", "bash", "{}", nil, "")
	assert.Equal(t, "Custom review /p", s2)
}

func TestLoadPromptSetFromFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s1Path := filepath.Join(dir, "stage1.tmpl")
	s2Path := filepath.Join(dir, "stage2.tmpl")
	require.NoError(t, os.WriteFile(s1Path, []byte("S1 {{tool}}"), 0o600))
	require.NoError(t, os.WriteFile(s2Path, []byte("S2 {{params}}"), 0o600))

	p := LoadPromptSet(s1Path, s2Path)
	require.Equal(t, "S1 {{tool}}", p.Stage1)
	require.Equal(t, "S2 {{params}}", p.Stage2)

	got := p.RenderStage1("/p", "bash", "{}", nil, "")
	assert.Equal(t, "S1 bash", got)
}

func TestLoadPromptSetMissingFilesFallBack(t *testing.T) {
	t.Parallel()
	p := LoadPromptSet("/nonexistent/s1.tmpl", "")
	assert.Empty(t, p.Stage1, "unreadable file falls back to built-in")
	assert.Empty(t, p.Stage2)

	// Rendering still produces the built-in template.
	got := p.RenderStage1("/p", "bash", "{}", nil, "")
	assert.True(t, strings.Contains(got, "Respond with exactly one word"))
}

func TestCapTranscript(t *testing.T) {
	t.Parallel()

	t.Run("default cap applies when unset", func(t *testing.T) {
		t.Parallel()
		cfg := Config{}
		big := strings.Repeat("x", defaultTranscriptMaxChars+100)
		got := cfg.capTranscript(big)
		assert.Len(t, got, defaultTranscriptMaxChars)
	})

	t.Run("keeps the tail", func(t *testing.T) {
		t.Parallel()
		cfg := Config{TranscriptMaxChars: 10}
		got := cfg.capTranscript("head-head-tail")
		assert.Equal(t, "-head-tail", got)
		assert.Equal(t, "tail", got[len(got)-4:], "most recent context should survive the cut")
	})

	t.Run("short transcript passes through", func(t *testing.T) {
		t.Parallel()
		cfg := Config{TranscriptMaxChars: 100}
		assert.Equal(t, "hello", cfg.capTranscript("hello"))
	})
}