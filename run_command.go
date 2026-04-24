package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

const (
	defaultTimeoutSec = 30
	maxTimeoutSec     = 300
	outputCapBytes    = 1 << 20 // 1 MiB combined across stdout+stderr
)

type RunCommandInput struct {
	Command        string   `json:"command"`
	Args           []string `json:"args,omitempty"`
	CWD            string   `json:"cwd,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	Stdin          string   `json:"stdin,omitempty"`
}

// runCommandInputSchema is declared explicitly rather than inferred from
// RunCommandInput because jsonschema-go emits `type: ["null", "array"]` for
// any Go slice, and several MCP clients/tool-use adapters only handle a
// single-string `type` — they silently drop the declaration and then
// string-coerce the value, which breaks validation on the server side.
func runCommandInputSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"command": {
				Type:        "string",
				Description: `the binary to run, e.g. "git", "ls", "brew"`,
			},
			"args": {
				Type:        "array",
				Items:       &jsonschema.Schema{Type: "string"},
				Description: "arguments passed to the binary",
			},
			"cwd": {
				Type:        "string",
				Description: "working directory; defaults to $HOME. Supports ~ expansion.",
			},
			"timeout_seconds": {
				Type:        "integer",
				Description: "hard timeout for the process. Default 30, max 300.",
			},
			"stdin": {
				Type:        "string",
				Description: "data piped to the process's stdin",
			},
		},
		Required:             []string{"command"},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
	}
}

type RunCommandOutput struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	Truncated  bool   `json:"truncated"`
	// Error is populated for invocation-level failures (binary not found,
	// bad cwd, timeout, etc). A non-zero exit_code from a process that ran
	// to completion is NOT an error — it lives only in exit_code.
	Error string `json:"error,omitempty"`
}

// logPathOverride is set by tests to avoid touching ~/Library/Logs.
var logPathOverride string

func runCommand(ctx context.Context, cfg *Config, in RunCommandInput) (out RunCommandOutput) {
	start := time.Now()
	out.ExitCode = -1

	// Named return so the deferred update to DurationMs is observed by the
	// caller (a non-named `return out` would copy before defer ran).
	defer func() {
		out.DurationMs = time.Since(start).Milliseconds()
		logInvocation(in, out)
	}()

	if strings.TrimSpace(in.Command) == "" {
		out.Stderr = "command is required"
		out.Error = "command is required"
		return out
	}

	// Policy: command allow/denylist. Per spec, rejections surface as a
	// successful tool result with exit_code=-1 and the reason in stderr.
	if reason := cfg.CheckCommand(in.Command); reason != "" {
		out.Stderr = reason
		out.Error = reason
		return out
	}

	timeout := in.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeoutSec
	}
	if timeout > cfg.MaxTimeoutSeconds {
		timeout = cfg.MaxTimeoutSeconds
	}

	cwd, err := resolveCWD(in.CWD, cfg.DefaultCWD)
	if err != nil {
		out.Stderr = err.Error()
		out.Error = err.Error()
		return out
	}
	if reason := cfg.CheckCWD(cwd); reason != "" {
		out.Stderr = reason
		out.Error = reason
		return out
	}

	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, in.Command, in.Args...)
	cmd.Dir = cwd
	// Setpgid puts the child in its own process group with pgid == pid,
	// so a single negative-PID kill reaches the whole tree, not just the
	// leader. Without this, child processes survive a timeout.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// Force pipe close if the process group ignores SIGKILL or holds
	// open inherited fds in a way that wedges Wait.
	cmd.WaitDelay = 2 * time.Second

	if in.Stdin != "" {
		cmd.Stdin = strings.NewReader(in.Stdin)
	}

	budget := &writeBudget{cap: cfg.MaxOutputBytes}
	stdoutBuf := &cappedBuffer{budget: budget}
	stderrBuf := &cappedBuffer{budget: budget}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	runErr := cmd.Run()
	out.Stdout = stdoutBuf.String()
	out.Stderr = stderrBuf.String()
	out.Truncated = budget.tripped()

	switch {
	case runCtx.Err() == context.DeadlineExceeded:
		out.Error = fmt.Sprintf("timeout after %ds", timeout)
		out.ExitCode = -1
	case runErr == nil:
		out.ExitCode = 0
	default:
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			out.ExitCode = ee.ExitCode()
		} else {
			out.ExitCode = -1
			out.Error = runErr.Error()
		}
	}

	return out
}

func resolveCWD(raw, def string) (string, error) {
	if raw == "" {
		raw = def
	}
	if raw == "" {
		raw = "~"
	}
	expanded := expandTilde(raw)
	info, statErr := os.Stat(expanded)
	if statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return "", fmt.Errorf("cwd does not exist: %s", expanded)
		}
		return "", fmt.Errorf("cwd unreadable: %w", statErr)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("cwd is not a directory: %s", expanded)
	}
	return expanded, nil
}

// writeBudget is the shared output-size accounting for one invocation's
// stdout and stderr writers.
type writeBudget struct {
	mu        sync.Mutex
	used      int
	cap       int
	truncated bool
}

func (b *writeBudget) tripped() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// cappedBuffer is an io.Writer that captures bytes until the shared
// budget is exhausted, then silently drops the rest. We lie to the
// caller (always return len(p), nil) to keep the OS pipe draining;
// stopping reads would block the child on its next write.
type cappedBuffer struct {
	budget *writeBudget
	buf    bytes.Buffer
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.budget.mu.Lock()
	defer c.budget.mu.Unlock()
	remaining := c.budget.cap - c.budget.used
	if remaining <= 0 {
		c.budget.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		c.buf.Write(p[:remaining])
		c.budget.used += remaining
		c.budget.truncated = true
		return len(p), nil
	}
	c.buf.Write(p)
	c.budget.used += len(p)
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.budget.mu.Lock()
	defer c.budget.mu.Unlock()
	return c.buf.String()
}

var logMu sync.Mutex

type logEntry struct {
	Ts         string   `json:"ts"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	CWD        string   `json:"cwd,omitempty"`
	ExitCode   int      `json:"exit_code"`
	DurationMs int64    `json:"duration_ms"`
}

func logInvocation(in RunCommandInput, out RunCommandOutput) {
	path := defaultLogPath()
	if path == "" {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	entry := logEntry{
		Ts:         time.Now().UTC().Format(time.RFC3339Nano),
		Command:    in.Command,
		Args:       in.Args,
		CWD:        in.CWD,
		ExitCode:   out.ExitCode,
		DurationMs: out.DurationMs,
	}
	_ = json.NewEncoder(f).Encode(entry)
}

func defaultLogPath() string {
	if logPathOverride != "" {
		return logPathOverride
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Logs", "mac-shell-mcp.log")
}
