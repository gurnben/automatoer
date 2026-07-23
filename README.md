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
   commands (`curl`, `sudo`, `ssh`) auto-deny
2. **LLM classifier** — a two-stage pipeline (fast filter + chain-of-thought
   review) evaluates ambiguous commands
3. **Escalate** — if the classifier can't decide, it exits cleanly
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
  "output_format": "crush"
}
```

The model is optional. Without it, automatoer runs in rules-only mode
(static allow/deny, ambiguous commands escalate).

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
