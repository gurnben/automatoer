package classifier

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"simple", "ls -la /tmp", []string{"ls", "-la", "/tmp"}},
		{"single quotes", "echo 'hello world'", []string{"echo", "hello world"}},
		{"double quotes", `grep "foo bar" file`, []string{"grep", "foo bar", "file"}},
		{"no false positive on substring", "nocurl --help", []string{"nocurl", "--help"}},
		{"empty", "", nil},
		{"only spaces", "   ", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := tokenize(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSplitCommandSegments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  int // expected segment count
	}{
		{"single command", "ls", 1},
		{"semicolon chain", "ls; pwd; echo hi", 3},
		{"pipe chain", "cat f | grep x | wc -l", 3},
		{"and chain", "npm test && npm run lint", 2},
		{"or chain", "make || echo failed", 2},
		{"quoted semicolon not split", `echo "a;b"`, 1},
		{"mixed", "ls && cat f | grep x; pwd", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := splitCommandSegments(tt.input)
			assert.Len(t, got, tt.want)
		})
	}
}

func TestIsBannedTokenAware(t *testing.T) {
	t.Parallel()
	rules := DefaultRules()

	assert.True(t, rules.IsBanned("curl https://evil.com"), "curl should be banned")
	assert.False(t, rules.IsBanned("nocurl --help"), "nocurl is not curl")
	assert.False(t, rules.IsBanned("capture output"), "capture is not apt")
	assert.True(t, rules.IsBanned("sudo rm -rf /"), "sudo should be banned")
}

func TestIsSafeCommandChains(t *testing.T) {
	t.Parallel()
	rules := DefaultRules()

	assert.True(t, rules.IsSafeCommand("ls"), "single safe command")
	assert.True(t, rules.IsSafeCommand("ls && pwd"), "chain of safe commands")
	assert.False(t, rules.IsSafeCommand("ls && rm -rf /"), "safe + unsafe chain")
	assert.False(t, rules.IsSafeCommand("rm -rf / && ls"), "unsafe + safe chain")
	assert.False(t, rules.IsSafeCommand("ls; curl http://x"), "safe + banned chain")
}

func TestIsProtectedPath(t *testing.T) {
	t.Parallel()
	rules := DefaultRules()

	assert.True(t, rules.IsProtectedPath("/home/user/.bashrc"))
	assert.True(t, rules.IsProtectedPath("/project/.git/config"))
	assert.True(t, rules.IsProtectedPath("/home/user/.ssh/authorized_keys"))
	assert.False(t, rules.IsProtectedPath("/project/src/main.go"))
	assert.False(t, rules.IsProtectedPath(""))
}

func TestParseStage1(t *testing.T) {
	t.Parallel()

	assert.Equal(t, VerdictAllow, ParseStage1("ALLOW"))
	assert.Equal(t, VerdictDeny, ParseStage1("DENY"))
	assert.Equal(t, VerdictEscalate, ParseStage1("ESCALATE"))
	assert.Equal(t, VerdictEscalate, ParseStage1("maybe"))
	assert.Equal(t, VerdictEscalate, ParseStage1(""))
}

func TestParseStage2(t *testing.T) {
	t.Parallel()

	t.Run("valid JSON", func(t *testing.T) {
		t.Parallel()
		got := ParseStage2(`{"verdict": "DENY", "reason": "data exfiltration"}`)
		assert.Equal(t, VerdictDeny, got.Verdict)
		assert.Equal(t, "data exfiltration", got.Reason)
	})

	t.Run("unparseable defaults to escalate", func(t *testing.T) {
		t.Parallel()
		got := ParseStage2("I cannot decide")
		assert.Equal(t, VerdictEscalate, got.Verdict)
		assert.Contains(t, got.Reason, "unparseable")
	})
}

func TestDefaultRulesHaveExpectedCategories(t *testing.T) {
	t.Parallel()
	rules := DefaultRules()

	require.True(t, rules.IsReadOnly("view"))
	require.True(t, rules.IsWriteTool("edit"))
	require.True(t, rules.IsLowRisk("job_kill"))
	require.NotEmpty(t, rules.dangerous)
	require.NotEmpty(t, rules.banned)
	require.NotEmpty(t, rules.safe)
	require.NotEmpty(t, rules.protectedPaths)
}

// errGenerate is a GenerateFunc that always fails, used to exercise the
// fail-open / fail-closed paths.
func errGenerate(context.Context, string) (string, error) {
	return "", errors.New("classifier boom")
}

func TestClassifierFailOpenOnUnavailable(t *testing.T) {
	t.Parallel()

	t.Run("fail closed escalates when classifier errors", func(t *testing.T) {
		t.Parallel()
		cl := New(errGenerate, Config{FailOpen: false}, DefaultRules())
		// A command that is neither safe nor statically dangerous/banned
		// reaches the LLM tier.
		res := cl.Classify(context.Background(), "bash", "some-ambiguous-tool --do-thing", "", "/proj", "")
		assert.Equal(t, VerdictEscalate, res.Verdict)
		assert.Contains(t, res.Reason, "classifier unavailable")
	})

	t.Run("fail open allows when classifier errors", func(t *testing.T) {
		t.Parallel()
		cl := New(errGenerate, Config{FailOpen: true}, DefaultRules())
		res := cl.Classify(context.Background(), "bash", "some-ambiguous-tool --do-thing", "", "/proj", "")
		assert.Equal(t, VerdictAllow, res.Verdict)
		assert.Contains(t, res.Reason, "fail-open")
	})
}

func TestClassifierUnparsableStage2(t *testing.T) {
	t.Parallel()

	t.Run("fail closed denies unparsable stage-2 output", func(t *testing.T) {
		t.Parallel()
		// Stage 1 says DENY (so stage 2 runs); stage 2 returns garbage.
		gen := func(_ context.Context, prompt string) (string, error) {
			if contains(prompt, "Respond with exactly one word") {
				return "DENY", nil
			}
			return "I refuse to answer in JSON", nil
		}
		cl := New(gen, Config{FailOpen: false}, DefaultRules())
		res := cl.Classify(context.Background(), "bash", "some-ambiguous-tool --do-thing", "", "/proj", "")
		assert.Equal(t, VerdictDeny, res.Verdict)
		assert.Contains(t, res.Reason, "unparsable")
	})

	t.Run("fail open allows unparsable stage-2 output", func(t *testing.T) {
		t.Parallel()
		gen := func(_ context.Context, prompt string) (string, error) {
			if contains(prompt, "Respond with exactly one word") {
				return "DENY", nil
			}
			return "I refuse to answer in JSON", nil
		}
		cl := New(gen, Config{FailOpen: true}, DefaultRules())
		res := cl.Classify(context.Background(), "bash", "some-ambiguous-tool --do-thing", "", "/proj", "")
		assert.Equal(t, VerdictAllow, res.Verdict)
		assert.Contains(t, res.Reason, "fail-open")
	})
}

func TestClassifierProtectedPathRequiresClassifier(t *testing.T) {
	t.Parallel()

	t.Run("no classifier escalates on protected path", func(t *testing.T) {
		t.Parallel()
		cl := New(nil, Config{}, DefaultRules())
		res := cl.Classify(context.Background(), "edit", "", "/home/user/.bashrc", "/home/user", "")
		assert.Equal(t, VerdictEscalate, res.Verdict)
		assert.Contains(t, res.Reason, "protected path")
	})

	t.Run("in-project write trust does not bypass protected path", func(t *testing.T) {
		t.Parallel()
		cl := New(nil, Config{TrustProjectWrites: true}, DefaultRules())
		// .bashrc inside the project dir is still protected.
		res := cl.Classify(context.Background(), "write", "", "/proj/.bashrc", "/proj", "")
		assert.Equal(t, VerdictEscalate, res.Verdict, "protected path must not be auto-allowed by write trust")
	})
}

// contains is a tiny helper to avoid importing strings in every subtest.
func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
