package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	modeAllowlist = "allowlist"
	modeDenylist  = "denylist"
	modeOpen      = "open"
)

type Config struct {
	Mode              string   `toml:"mode"`
	AllowedCommands   []string `toml:"allowed_commands"`
	DeniedCommands    []string `toml:"denied_commands"`
	MaxTimeoutSeconds int      `toml:"max_timeout_seconds"`
	MaxOutputBytes    int      `toml:"max_output_bytes"`
	DefaultCWD        string   `toml:"default_cwd"`
	AllowedCWDRoots   []string `toml:"allowed_cwd_roots"`
}

const defaultConfigTOML = `# mac-shell-mcp configuration.
# Reloaded only on server restart.

# Policy mode for the run_command tool.
#   "allowlist" — only commands in allowed_commands may run (recommended)
#   "denylist"  — anything except commands in denied_commands may run
#   "open"      — anything may run (logs a warning on startup; unsafe)
mode = "allowlist"

# Match is by basename, so "git" matches "git", "/usr/bin/git", and "./git".
allowed_commands = [
  "git", "ls", "cat", "grep", "rg", "fd",
  "brew", "npm", "node", "go", "python3", "make",
]

denied_commands = ["rm", "dd", "mkfs", "shutdown", "reboot"]

# Hard cap on the timeout_seconds tool argument.
max_timeout_seconds = 300

# Cap on combined stdout+stderr captured per invocation, in bytes.
max_output_bytes = 1048576

# Default working directory when the tool's cwd argument is omitted.
# ~ is expanded.
default_cwd = "~"

# Optional. If non-empty, the cwd argument must resolve to a subtree of
# one of these roots. Symlinks are resolved on both sides before checking.
allowed_cwd_roots = []
`

// loadConfig reads the config from path. If the file does not exist, it
// writes the default and returns the parsed default. The parent directory
// is created if missing.
func loadConfig(path string) (*Config, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("config dir: %w", err)
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(path, []byte(defaultConfigTOML), 0o600); err != nil {
			return nil, fmt.Errorf("write default config: %w", err)
		}
		log.Printf("mac-shell-mcp: wrote default config to %s", path)
	}
	var cfg Config
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Mode == "" {
		c.Mode = modeAllowlist
	}
	if c.MaxTimeoutSeconds <= 0 {
		c.MaxTimeoutSeconds = maxTimeoutSec
	}
	if c.MaxOutputBytes <= 0 {
		c.MaxOutputBytes = outputCapBytes
	}
	if c.DefaultCWD == "" {
		c.DefaultCWD = "~"
	}
}

func (c *Config) validate() error {
	switch c.Mode {
	case modeAllowlist, modeDenylist, modeOpen:
	default:
		return fmt.Errorf("invalid mode %q (want allowlist|denylist|open)", c.Mode)
	}
	return nil
}

func defaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "mac-shell-mcp", "config.toml")
}

// CheckCommand returns "" if the command is allowed by policy, or a
// human-readable reason if blocked. Match is by basename so absolute and
// relative paths resolve to the same allow/deny entry.
func (c *Config) CheckCommand(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	switch c.Mode {
	case modeOpen:
		return ""
	case modeDenylist:
		if contains(c.DeniedCommands, base) {
			return fmt.Sprintf("policy(denylist): command %q is denied by config", base)
		}
		return ""
	default: // modeAllowlist
		if contains(c.AllowedCommands, base) {
			return ""
		}
		return fmt.Sprintf("policy(allowlist): command %q is not in allowed_commands", base)
	}
}

// CheckCWD returns "" if cwd is allowed (or no roots configured), or a
// reason string if it lies outside every allowed root. Both sides are
// symlink-resolved so a symlinked cwd that lands in an allowed real
// path is permitted.
func (c *Config) CheckCWD(cwd string) string {
	if len(c.AllowedCWDRoots) == 0 {
		return ""
	}
	resolvedCWD, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return fmt.Sprintf("policy(cwd): could not resolve %q: %v", cwd, err)
	}
	for _, root := range c.AllowedCWDRoots {
		expanded := expandTilde(root)
		resolvedRoot, err := filepath.EvalSymlinks(expanded)
		if err != nil {
			// Skip roots that don't exist — config drift shouldn't crash us.
			continue
		}
		if isWithin(resolvedCWD, resolvedRoot) {
			return ""
		}
	}
	return fmt.Sprintf("policy(cwd): %q is not under any allowed_cwd_roots", cwd)
}

func expandTilde(p string) string {
	if p == "" {
		return p
	}
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}

func isWithin(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, "..")
}

func contains(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
