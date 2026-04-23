package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// permissiveTestConfig is shared by run_command_test.go — a config that
// imposes no policy so existing behavioral tests aren't gated by allowlist.
func permissiveTestConfig() *Config {
	return &Config{
		Mode:              modeOpen,
		MaxTimeoutSeconds: maxTimeoutSec,
		MaxOutputBytes:    outputCapBytes,
		DefaultCWD:        "~",
	}
}

func TestLoadConfig_WritesDefaultIfMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.toml")

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("default config not written: %v", err)
	}
	if cfg.Mode != modeAllowlist {
		t.Errorf("default mode = %q, want %q", cfg.Mode, modeAllowlist)
	}
	if !contains(cfg.AllowedCommands, "git") {
		t.Errorf("default allowed_commands missing 'git': %v", cfg.AllowedCommands)
	}
	if cfg.MaxOutputBytes != 1048576 {
		t.Errorf("default max_output_bytes = %d, want 1048576", cfg.MaxOutputBytes)
	}
	if cfg.MaxTimeoutSeconds != 300 {
		t.Errorf("default max_timeout_seconds = %d, want 300", cfg.MaxTimeoutSeconds)
	}
}

func TestLoadConfig_ParsesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	contents := `mode = "denylist"
denied_commands = ["foo", "bar"]
max_timeout_seconds = 42
max_output_bytes = 2048
default_cwd = "/tmp"
`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Mode != modeDenylist {
		t.Errorf("mode = %q", cfg.Mode)
	}
	if !contains(cfg.DeniedCommands, "foo") {
		t.Errorf("denied_commands = %v", cfg.DeniedCommands)
	}
	if cfg.MaxTimeoutSeconds != 42 {
		t.Errorf("max_timeout_seconds = %d", cfg.MaxTimeoutSeconds)
	}
	if cfg.MaxOutputBytes != 2048 {
		t.Errorf("max_output_bytes = %d", cfg.MaxOutputBytes)
	}
	if cfg.DefaultCWD != "/tmp" {
		t.Errorf("default_cwd = %q", cfg.DefaultCWD)
	}
}

func TestLoadConfig_RejectsInvalidMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(`mode = "yolo"`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := loadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "invalid mode") {
		t.Fatalf("expected invalid-mode error, got %v", err)
	}
}

func TestCheckCommand_Allowlist(t *testing.T) {
	cfg := &Config{Mode: modeAllowlist, AllowedCommands: []string{"git", "ls"}}
	if r := cfg.CheckCommand("git"); r != "" {
		t.Errorf("git should be allowed, got %q", r)
	}
	if r := cfg.CheckCommand("rm"); r == "" {
		t.Errorf("rm should be blocked")
	}
}

func TestCheckCommand_Denylist(t *testing.T) {
	cfg := &Config{Mode: modeDenylist, DeniedCommands: []string{"rm", "dd"}}
	if r := cfg.CheckCommand("rm"); r == "" {
		t.Errorf("rm should be blocked")
	}
	if r := cfg.CheckCommand("git"); r != "" {
		t.Errorf("git should be allowed, got %q", r)
	}
}

func TestCheckCommand_Open(t *testing.T) {
	cfg := &Config{Mode: modeOpen, DeniedCommands: []string{"rm"}}
	if r := cfg.CheckCommand("rm"); r != "" {
		t.Errorf("open mode should allow rm, got %q", r)
	}
}

func TestCheckCommand_BasenameMatch(t *testing.T) {
	cfg := &Config{Mode: modeAllowlist, AllowedCommands: []string{"git"}}
	for _, c := range []string{"git", "/usr/bin/git", "./git", "../bin/git"} {
		if r := cfg.CheckCommand(c); r != "" {
			t.Errorf("basename of %q should match allowlist, got %q", c, r)
		}
	}
	if r := cfg.CheckCommand("/usr/bin/evil"); r == "" {
		t.Errorf("basename 'evil' should be blocked")
	}
}

func TestCheckCWD_NoRootsMeansAllowAll(t *testing.T) {
	cfg := &Config{}
	if r := cfg.CheckCWD("/tmp"); r != "" {
		t.Errorf("empty roots should allow all, got %q", r)
	}
}

func TestCheckCWD_InsideRoot(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "sub")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{AllowedCWDRoots: []string{root}}
	if r := cfg.CheckCWD(child); r != "" {
		t.Errorf("child of root should be allowed, got %q", r)
	}
	if r := cfg.CheckCWD(root); r != "" {
		t.Errorf("root itself should be allowed, got %q", r)
	}
}

func TestCheckCWD_OutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir() // independent tmpdir
	cfg := &Config{AllowedCWDRoots: []string{root}}
	if r := cfg.CheckCWD(outside); r == "" {
		t.Errorf("outside dir should be blocked")
	}
}

func TestCheckCWD_SiblingPrefixCollision(t *testing.T) {
	// Guard against the classic `/foo` vs `/foobar` mistake — string prefix
	// would say foobar is inside foo, but isWithin must say no.
	root := t.TempDir()
	parent := filepath.Dir(root)
	sibling := filepath.Join(parent, filepath.Base(root)+"-sibling")
	if err := os.Mkdir(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(sibling)
	cfg := &Config{AllowedCWDRoots: []string{root}}
	if r := cfg.CheckCWD(sibling); r == "" {
		t.Errorf("sibling with shared prefix should not be considered inside root")
	}
}

func TestCheckCWD_SymlinkResolution(t *testing.T) {
	// Real dir + a symlink that points into it. cwd via the symlink path
	// should be allowed even though the root is configured as the real path.
	realRoot := t.TempDir()
	realChild := filepath.Join(realRoot, "child")
	if err := os.Mkdir(realChild, 0o755); err != nil {
		t.Fatal(err)
	}
	linkParent := t.TempDir()
	linkPath := filepath.Join(linkParent, "link-to-child")
	if err := os.Symlink(realChild, linkPath); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{AllowedCWDRoots: []string{realRoot}}
	if r := cfg.CheckCWD(linkPath); r != "" {
		t.Errorf("symlink into allowed root should be permitted, got %q", r)
	}
}

func TestCheckCWD_TildeInRoots(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	cfg := &Config{AllowedCWDRoots: []string{"~"}}
	if r := cfg.CheckCWD(home); r != "" {
		t.Errorf("home should be allowed when root is ~, got %q", r)
	}
	if r := cfg.CheckCWD("/"); r == "" {
		t.Errorf("/ should not be allowed under ~")
	}
}

func TestRunCommand_PolicyRejection(t *testing.T) {
	cfg := &Config{
		Mode:              modeAllowlist,
		AllowedCommands:   []string{"echo"},
		MaxTimeoutSeconds: maxTimeoutSec,
		MaxOutputBytes:    outputCapBytes,
		DefaultCWD:        "~",
	}
	out := runCommand(t.Context(), cfg, RunCommandInput{
		Command: "rm",
		Args:    []string{"-rf", "/"},
	})
	if out.ExitCode != -1 {
		t.Errorf("exit_code = %d, want -1", out.ExitCode)
	}
	if !strings.Contains(out.Stderr, "policy") {
		t.Errorf("stderr should mention policy, got %q", out.Stderr)
	}
	if out.Stdout != "" {
		t.Errorf("stdout should be empty on rejection, got %q", out.Stdout)
	}
}

func TestRunCommand_CWDPolicyRejection(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	cfg := &Config{
		Mode:              modeOpen,
		AllowedCWDRoots:   []string{root},
		MaxTimeoutSeconds: maxTimeoutSec,
		MaxOutputBytes:    outputCapBytes,
		DefaultCWD:        root, // so omitted cwd doesn't fall outside
	}
	out := runCommand(t.Context(), cfg, RunCommandInput{
		Command: "echo",
		Args:    []string{"hi"},
		CWD:     outside,
	})
	if out.ExitCode != -1 {
		t.Errorf("exit_code = %d, want -1", out.ExitCode)
	}
	if !strings.Contains(out.Stderr, "allowed_cwd_roots") {
		t.Errorf("stderr should mention allowed_cwd_roots, got %q", out.Stderr)
	}
}

func TestRunCommand_TimeoutClampedByConfig(t *testing.T) {
	cfg := &Config{
		Mode:              modeOpen,
		MaxTimeoutSeconds: 1, // user can't exceed 1s no matter what they ask for
		MaxOutputBytes:    outputCapBytes,
		DefaultCWD:        "~",
	}
	out := runCommand(t.Context(), cfg, RunCommandInput{
		Command:        "sleep",
		Args:           []string{"10"},
		TimeoutSeconds: 60, // ignored — clamped to 1
	})
	if !strings.Contains(out.Error, "timeout after 1s") {
		t.Errorf("expected clamp to 1s, got error=%q", out.Error)
	}
}

func TestRunCommand_OutputCapFromConfig(t *testing.T) {
	cfg := &Config{
		Mode:              modeOpen,
		MaxTimeoutSeconds: maxTimeoutSec,
		MaxOutputBytes:    100, // tiny cap
		DefaultCWD:        "~",
	}
	out := runCommand(t.Context(), cfg, RunCommandInput{
		Command: "head",
		Args:    []string{"-c", "5000", "/dev/zero"},
	})
	if !out.Truncated {
		t.Errorf("expected truncation with 100-byte cap, got stdout len=%d", len(out.Stdout))
	}
	if len(out.Stdout) > 100 {
		t.Errorf("captured %d bytes, exceeds cap 100", len(out.Stdout))
	}
}
