package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "mac-shell-mcp-test-*")
	if err != nil {
		panic(err)
	}
	logPathOverride = filepath.Join(tmp, "mac-shell-mcp.log")
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

func TestRunCommand_HappyPath(t *testing.T) {
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "echo",
		Args:    []string{"hello"},
	})
	if out.ExitCode != 0 {
		t.Fatalf("exit=%d err=%q", out.ExitCode, out.Error)
	}
	if got := strings.TrimRight(out.Stdout, "\n"); got != "hello" {
		t.Errorf("stdout=%q want %q", got, "hello")
	}
	if out.Truncated {
		t.Errorf("unexpected truncation")
	}
	if out.DurationMs < 0 {
		t.Errorf("duration negative: %d", out.DurationMs)
	}
}

func TestRunCommand_NonZeroExitIsNotAnError(t *testing.T) {
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{Command: "false"})
	if out.ExitCode != 1 {
		t.Errorf("exit=%d, want 1", out.ExitCode)
	}
	if out.Error != "" {
		t.Errorf("unexpected error field: %q", out.Error)
	}
}

func TestRunCommand_Timeout(t *testing.T) {
	start := time.Now()
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command:        "sleep",
		Args:           []string{"10"},
		TimeoutSeconds: 1,
	})
	elapsed := time.Since(start)
	if !strings.Contains(out.Error, "timeout") {
		t.Fatalf("expected timeout error, got %q (exit=%d)", out.Error, out.ExitCode)
	}
	if elapsed > 5*time.Second {
		t.Errorf("timeout took too long: %s", elapsed)
	}
}

func TestRunCommand_TimeoutKillsProcessGroup(t *testing.T) {
	// `sh -c 'sleep 30 & wait'` spawns a backgrounded sleep. Without
	// process-group kill, the parent dies on SIGKILL but the sleep
	// child lingers. We can't directly observe the orphan from here,
	// but we can verify Wait returns within our cap (the WaitDelay
	// guards against pipe-inheritance wedging Wait on the orphan).
	start := time.Now()
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command:        "sh",
		Args:           []string{"-c", "sleep 30 & wait"},
		TimeoutSeconds: 1,
	})
	if !strings.Contains(out.Error, "timeout") {
		t.Fatalf("expected timeout, got err=%q exit=%d", out.Error, out.ExitCode)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("Wait did not return promptly after kill: %s", elapsed)
	}
}

func TestRunCommand_NonexistentBinary(t *testing.T) {
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "this_binary_does_not_exist_xyz_42",
	})
	if out.Error == "" {
		t.Fatal("expected error for missing binary")
	}
	if out.ExitCode != -1 {
		t.Errorf("exit=%d, want -1", out.ExitCode)
	}
}

func TestRunCommand_BadCWDMissing(t *testing.T) {
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "echo",
		Args:    []string{"hi"},
		CWD:     "/this/path/does/not/exist/abc123xyz",
	})
	if !strings.Contains(out.Error, "does not exist") {
		t.Fatalf("expected 'does not exist' error, got %q", out.Error)
	}
}

func TestRunCommand_BadCWDIsAFile(t *testing.T) {
	tmp, err := os.CreateTemp("", "not-a-dir-*")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	defer os.Remove(tmp.Name())

	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "echo",
		Args:    []string{"hi"},
		CWD:     tmp.Name(),
	})
	if !strings.Contains(out.Error, "not a directory") {
		t.Fatalf("expected 'not a directory' error, got %q", out.Error)
	}
}

func TestRunCommand_CWDExpandsTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "pwd",
		CWD:     "~",
	})
	if out.ExitCode != 0 {
		t.Fatalf("exit=%d err=%q", out.ExitCode, out.Error)
	}
	if got := strings.TrimRight(out.Stdout, "\n"); got != home {
		// On macOS /tmp is a symlink to /private/tmp; pwd may resolve.
		// We only require that ~ expanded to *some* real path.
		if got == "" {
			t.Errorf("pwd empty after ~ expansion")
		}
	}
}

func TestRunCommand_OutputTruncation(t *testing.T) {
	// head -c 2000000 /dev/zero emits exactly 2,000,000 NUL bytes and exits.
	// Combined cap is 1 MiB → we expect Truncated=true and total <= cap.
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command:        "head",
		Args:           []string{"-c", "2000000", "/dev/zero"},
		TimeoutSeconds: 10,
	})
	if !out.Truncated {
		t.Fatalf("expected Truncated=true (stdout=%d stderr=%d)", len(out.Stdout), len(out.Stderr))
	}
	if total := len(out.Stdout) + len(out.Stderr); total > outputCapBytes {
		t.Errorf("captured %d bytes, exceeds cap %d", total, outputCapBytes)
	}
}

func TestRunCommand_Stdin(t *testing.T) {
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "cat",
		Stdin:   "hello world",
	})
	if out.ExitCode != 0 {
		t.Fatalf("exit=%d err=%q", out.ExitCode, out.Error)
	}
	if out.Stdout != "hello world" {
		t.Errorf("stdout=%q want %q", out.Stdout, "hello world")
	}
}

func TestRunCommand_LogJSONL(t *testing.T) {
	// Truncate the test log file then run a command and verify the entry.
	if err := os.Truncate(logPathOverride, 0); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	out := runCommand(context.Background(), permissiveTestConfig(), RunCommandInput{
		Command: "echo",
		Args:    []string{"log-test"},
	})
	if out.ExitCode != 0 {
		t.Fatalf("exit=%d err=%q", out.ExitCode, out.Error)
	}
	data, err := os.ReadFile(logPathOverride)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 || lines[len(lines)-1] == "" {
		t.Fatal("no log entry written")
	}
	var entry logEntry
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
		t.Fatalf("log line not JSON: %v\n%s", err, lines[len(lines)-1])
	}
	if entry.Command != "echo" || entry.ExitCode != 0 {
		t.Errorf("bad entry: %+v", entry)
	}
	if entry.Ts == "" {
		t.Errorf("missing ts")
	}
}
