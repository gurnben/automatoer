# automatoer

A standalone safety classifier for AI coding agents. Drop-in
`PreToolUse` hook for [Crush](https://github.com/charmbracelet/crush),
[Claude Code](https://code.claude.com), and other agentic tools that
support the hook protocol.

## What it does

Automatoer reads a tool call from stdin, classifies it through a
three-tier pipeline, and writes a decision to stdout:

1. **Static rules** — read-only tools auto-allow; dangerous patterns
   (`rm -rf`, `--force`, `chmod 777`, package installs) and banned
   commands (`curl`, `sudo`, `ssh`) auto-deny. Protected paths (`.git/`,
   shell profiles, SSH keys, the classifier's own config) always route
   to the LLM classifier. Chained commands (`&&`, `;`, `|`) are split
   and each segment is evaluated independently so `ls && rm -rf /` is
   never marked safe.
2. **LLM classifier** — a two-stage pipeline (fast filter + chain-of-thought
   review) evaluates ambiguous commands. When a transcript is provided
   via `include_transcript`, the classifier sees user messages and tool
   calls (assistant prose and tool outputs stripped) so it can judge
   intent and detect prompt injection.
3. **Quotas** — consecutive (default 3) and total (default 20) denial
   counters pause classification and escalate to the host prompt,
   preventing runaway agents from silently destroying things. Counters
   persist per session in `~/.local/state/automatoer/`.
4. **Escalate** — if the classifier can't decide, it exits cleanly
   and lets the host tool prompt the user

## Install

```bash
go install github.com/gurnben/automatoer@latest
```

## Configure

Create `~/.config/automatoer/automatoer.json`:

```json
{
  "model": {
    "provider": "anthropic",
    "model": "claude-haiku-4-20250414",
    "api_key": "$ANTHROPIC_API_KEY"
  },
  "classifier_timeout": 5,
  "trust_project_writes": true,
  "output_format": "crush",
  "fail_open": false,
  "max_consecutive_denials": 3,
  "max_total_denials": 20,
  "state_dir": "~/.local/state/automatoer"
}
```

The model is optional. Without it, automatoer runs in rules-only mode
(static allow/deny, ambiguous commands escalate). Protected paths always
require a classifier; without one they escalate.

### Quotas and fail behavior

`max_consecutive_denials` (default 3) and `max_total_denials` (default 20)
pause classification when exceeded: the next denial escalates to the host
prompt with a `[auto-mode] PAUSED` reason including the counters. State
persists per session in `state_dir` (default `~/.local/state/automatoer`).

`fail_open` (default false) controls what happens when the classifier is
unavailable or returns an unparsable response. When false, failures
escalate to the host prompt; when true, they auto-allow.

### Supported providers

- `anthropic` — Anthropic Messages API
- `openai` — OpenAI Chat Completions API (and any compatible API)

Set `base_url` to use a custom endpoint (e.g., local Ollama, LiteLLM).

### Extending the rules

Add custom patterns to your config:

```json
{
  "dangerous_patterns": ["terraform destroy", "kubectl delete"],
  "banned_commands": ["docker"],
  "safe_commands": ["make"]
}
```

These merge with (not replace) the built-in lists.

## Usage with Crush

Add to `crush.json`:

```json
{
  "hooks": {
    "PreToolUse": [
      { "command": "automatoer" }
    ]
  }
}
```

## Usage with Claude Code

Add to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": ".*",
        "hooks": [
          { "type": "command", "command": "automatoer" }
        ]
      }
    ]
  }
}
```

For Claude Code output format, set `"output_format": "claude_code"` in
the automatoer config.

## Protocol

### stdin

JSON object with at minimum:

```json
{
  "tool_name": "Bash",
  "tool_input": { "command": "npm test" },
  "cwd": "/home/user/project"
}
```

Accepts both Crush format and Claude Code format (capitalized tool
names, `hook_event_name`, etc.).

### stdout

**Crush format** (default):
```json
{"decision": "allow"}
{"decision": "deny", "reason": "command matches a statically dangerous pattern"}
{"decision": "escalate", "reason": "no classifier model configured"}
```

**Claude Code format** (`output_format: "claude_code"`):
```json
{
  "hookSpecificOutput": {
    "hookEventName": "PreToolUse",
    "permissionDecision": "deny",
    "permissionDecisionReason": "command uses a banned program"
  }
}
```

### Exit codes

| Code | Meaning |
|------|---------|
| 0    | Allow or escalate (decision in stdout) |
| 2    | Deny (Claude Code compatible) |
| 1    | Internal error |

## License

MIT
