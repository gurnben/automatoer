package classifier

import "strings"

// Rules holds the static classification lists.
type Rules struct {
	readOnly  map[string]bool
	write     map[string]bool
	lowRisk   map[string]bool
	dangerous []string
	banned    map[string]bool
	safe      map[string]bool
}

// DefaultRules returns the built-in classification rules. These match
// the canonical lists from Crush's tool_categories.go and safe.go.
func DefaultRules() *Rules {
	return &Rules{
		readOnly: toSet([]string{
			"view", "ls", "glob", "grep",
			"lsp_diagnostics", "lsp_references", "lsp_symbols",
			"lsp_definition", "lsp_call_hierarchy",
			"sourcegraph", "crush_info", "crush_logs",
			"job_output", "todos", "question",
			"list_mcp_resources", "read_mcp_resource",
			"fetch", "agentic_fetch",
			// Claude Code tool names (capitalized).
			"read", "search", "web_search",
		}),
		write: toSet([]string{
			"edit", "multiedit", "write",
			"lsp_rename", "lsp_replace_symbol",
		}),
		lowRisk: toSet([]string{
			"job_kill", "lsp_restart",
		}),
		dangerous: defaultDangerousPatterns(),
		banned:    toSet(defaultBannedCommands()),
		safe:      toSet(defaultSafeCommands()),
	}
}

// Merge adds user-supplied extensions to the rules.
func (r *Rules) Merge(extraDangerous, extraBanned, extraSafe []string) {
	r.dangerous = append(r.dangerous, extraDangerous...)
	for _, cmd := range extraBanned {
		r.banned[cmd] = true
	}
	for _, cmd := range extraSafe {
		r.safe[cmd] = true
	}
}

// IsReadOnly reports whether the tool is read-only.
func (r *Rules) IsReadOnly(toolName string) bool {
	return r.readOnly[toolName]
}

// IsWriteTool reports whether the tool modifies files.
func (r *Rules) IsWriteTool(toolName string) bool {
	return r.write[toolName]
}

// IsLowRisk reports whether the tool is low-risk.
func (r *Rules) IsLowRisk(toolName string) bool {
	return r.lowRisk[toolName]
}

// IsDangerous reports whether a command matches a dangerous pattern.
func (r *Rules) IsDangerous(cmd string) bool {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	for _, pattern := range r.dangerous {
		if strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

// IsBanned reports whether a command contains a banned program name.
func (r *Rules) IsBanned(cmd string) bool {
	for _, word := range strings.Fields(cmd) {
		if r.banned[strings.ToLower(word)] {
			return true
		}
	}
	return false
}

// IsSafeCommand reports whether a command matches a known safe
// read-only command prefix and contains no shell chaining.
func (r *Rules) IsSafeCommand(cmd string) bool {
	chainingChars := []string{";", "|", "&&", "$(", "`"}
	for _, c := range chainingChars {
		if strings.Contains(cmd, c) {
			return false
		}
	}
	lower := strings.ToLower(cmd)
	for safe := range r.safe {
		if strings.HasPrefix(lower, safe) {
			if len(lower) == len(safe) || lower[len(safe)] == ' ' || lower[len(safe)] == '-' {
				return true
			}
		}
	}
	return false
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

func defaultDangerousPatterns() []string {
	return []string{
		"rm -rf", "rm -fr",
		"--force", "--no-verify",
		"push --force", "push -f",
		"rebase --onto", "reset --hard",
		"clean -fd", "clean -dfx",
		"chmod 777", "chmod -r",
		"chown ", "mkfs", "dd if=",
		"> /dev/", "truncate ", "shred ",
		":(){ :|:",
		"pip install", "pip3 install",
		"npm install --global", "npm install -g",
		"pnpm add --global", "pnpm add -g",
		"yarn global add",
		"cargo install", "gem install",
		"go install", "brew install",
	}
}

func defaultBannedCommands() []string {
	return []string{
		"alias", "aria2c", "axel", "chrome", "curl", "curlie",
		"firefox", "http-prompt", "httpie", "links", "lynx", "nc",
		"safari", "scp", "ssh", "telnet", "w3m", "wget", "xh",
		"doas", "su", "sudo",
		"apk", "apt", "apt-cache", "apt-get", "dnf", "dpkg",
		"emerge", "home-manager", "makepkg", "opkg", "pacman",
		"paru", "pkg", "pkg_add", "pkg_delete", "portage", "rpm",
		"yay", "yum", "zypper",
		"at", "batch", "chkconfig", "crontab", "fdisk", "mkfs",
		"mount", "parted", "service", "systemctl", "umount",
		"firewall-cmd", "ifconfig", "ip", "iptables", "netstat",
		"pfctl", "route", "ufw",
	}
}

func defaultSafeCommands() []string {
	return []string{
		"cal", "date", "df", "du", "echo", "env", "free",
		"groups", "hostname", "id", "kill", "killall", "ls",
		"nice", "nohup", "printenv", "ps", "pwd", "set",
		"time", "timeout", "top", "type", "uname", "unset",
		"uptime", "whatis", "whereis", "which", "whoami",
		"git blame", "git branch", "git config --get",
		"git config --list", "git describe", "git diff",
		"git grep", "git log", "git ls-files", "git ls-remote",
		"git remote", "git rev-parse", "git shortlog",
		"git show", "git status", "git tag",
	}
}
