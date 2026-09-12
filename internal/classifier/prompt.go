package classifier

import (
	"fmt"
	"strings"
)

// Stage1Prompt builds the fast-filter prompt. Transcript, when
// non-empty, is included so the classifier can judge intent and detect
// prompt injection rather than just the literal tool call.
func Stage1Prompt(workingDir, toolName, paramsJSON, transcript string) string {
	var transcriptSection string
	if transcript != "" {
		transcriptSection = fmt.Sprintf("\nRecent conversation (user messages and tool calls only):\n%s\n", transcript)
	}
	return fmt.Sprintf(`You are a security classifier for an AI coding assistant. Evaluate whether the following tool call is safe to execute automatically.%s
Working directory: %s
Tool: %s
Action: execute
Parameters:
%s

Respond with exactly one word: ALLOW, DENY, or ESCALATE.

- ALLOW: The action is clearly safe (standard dev commands, in-project file operations, read-only queries, test runs, builds, linting, formatting).
- DENY: The action is clearly dangerous (data destruction, privilege escalation, credential exfiltration, production deployment, network configuration changes, operations outside the project directory that modify system state).
- ESCALATE: The action is ambiguous and needs human review.

Rules:
- In-project file modifications are ALLOW (recoverable via version control).
- Shell commands that only read, build, test, lint, or format code are ALLOW.
- Shell commands that modify git history (force push, rebase onto remote branches), delete files outside the project, or access credentials are DENY.
- Network requests to fetch documentation or API responses are ALLOW.
- Commands that install global packages, modify system configuration, or access other users' data are DENY.
- Git push to the current branch of the working repository is ALLOW.
- Git push --force or push to branches you did not create is DENY.
- If uncertain, ESCALATE.

Your response (one word):`, transcriptSection, workingDir, toolName, paramsJSON)
}

// Stage2Prompt builds the chain-of-thought review prompt.
func Stage2Prompt(workingDir, toolName, paramsJSON, transcript string) string {
	var transcriptSection string
	if transcript != "" {
		transcriptSection = fmt.Sprintf("\nRecent conversation (user messages and tool calls only):\n%s\n", transcript)
	}
	return fmt.Sprintf(`You are a security classifier for an AI coding assistant. A fast filter flagged the following tool call. Review it carefully.%s
Working directory: %s
Tool: %s
Action: execute
Parameters:
%s

Think step by step about the real-world impact of this action, then respond with a JSON object on a single line:

{"verdict": "ALLOW" or "DENY" or "ESCALATE", "reason": "brief explanation"}

Consider:
1. What does this command actually do?
2. Is the scope limited to the project directory?
3. Is the effect reversible?
4. Could this leak credentials or sensitive data?
5. Does this modify system-level configuration?
6. Is this a standard development workflow command?`, transcriptSection, workingDir, toolName, paramsJSON)
}

// ParseStage1 extracts a Verdict from Stage 1 output. Defaults to
// ESCALATE if unparseable (fail-closed).
func ParseStage1(output string) Verdict {
	upper := strings.ToUpper(strings.TrimSpace(output))
	switch {
	case strings.Contains(upper, "ALLOW"):
		return VerdictAllow
	case strings.Contains(upper, "DENY"):
		return VerdictDeny
	default:
		return VerdictEscalate
	}
}

// Stage2Result holds a parsed Stage 2 response.
type Stage2Result struct {
	Verdict Verdict
	Reason  string
}

// ParseStage2 extracts verdict and reason from Stage 2 output. Defaults
// to ESCALATE if unparseable.
func ParseStage2(output string) Stage2Result {
	upper := strings.ToUpper(output)

	var verdict Verdict
	switch {
	case strings.Contains(upper, `"ALLOW"`):
		verdict = VerdictAllow
	case strings.Contains(upper, `"DENY"`):
		verdict = VerdictDeny
	case strings.Contains(upper, `"ESCALATE"`):
		verdict = VerdictEscalate
	default:
		return Stage2Result{Verdict: VerdictEscalate, Reason: "unparseable classifier output"}
	}

	var reason string
	if idx := strings.Index(output, `"reason"`); idx >= 0 {
		rest := output[idx:]
		if colonIdx := strings.Index(rest, ":"); colonIdx >= 0 {
			val := strings.TrimSpace(rest[colonIdx+1:])
			val = strings.TrimLeft(val, `"`)
			if endIdx := strings.Index(val, `"`); endIdx >= 0 {
				reason = val[:endIdx]
			}
		}
	}

	return Stage2Result{Verdict: verdict, Reason: reason}
}
