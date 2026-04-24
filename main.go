// mac-shell-mcp is a local MCP server that exposes shell command execution
// to Claude Desktop on macOS over stdio.
//
// This is the scaffold: only a placeholder `ping` tool is registered.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	cfgPath := defaultConfigPath()
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		log.Fatalf("mac-shell-mcp: config: %v", err)
	}
	if cfg.Mode == modeOpen {
		log.Printf("WARN: mac-shell-mcp running in 'open' mode — any binary on PATH "+
			"can be invoked by the MCP client. Switch to 'allowlist' in %s for safety.", cfgPath)
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "mac-shell-mcp",
		Version: "0.0.1",
	}, nil)

	type pingArgs struct{}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "ping",
		Description: "Health check. Returns \"pong\".",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ pingArgs) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "pong"}},
		}, nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "run_command",
		Description: "Run a binary directly (no shell interpretation, no injection). " +
			"Captures stdout, stderr, exit code, and runtime. Combined output is " +
			"capped at 1 MiB (truncated=true if hit). Default timeout 30s, max 300s. " +
			"cwd defaults to $HOME and supports ~ expansion. " +
			"A non-zero exit_code from a process that ran to completion is normal " +
			"and is reported in exit_code, not error.",
		InputSchema: runCommandInputSchema(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in RunCommandInput) (*mcp.CallToolResult, RunCommandOutput, error) {
		out := runCommand(ctx, cfg, in)
		// Also include a text rendering of the structured output for clients
		// that don't yet consume structuredContent.
		payload, _ := json.Marshal(out)
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: string(payload)}},
		}, out, nil
	})

	// Clean stdin closure (Claude Desktop quitting, smoke test pipe ending)
	// surfaces as an EOF-wrapped error from the SDK. Treat it as a normal
	// shutdown so we exit 0 instead of looking like a crash in logs.
	err = server.Run(context.Background(), &mcp.StdioTransport{})
	if err != nil && !errors.Is(err, io.EOF) && !strings.Contains(err.Error(), "EOF") {
		log.Fatalf("mac-shell-mcp: server exited: %v", err)
	}
}
