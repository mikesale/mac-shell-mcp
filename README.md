# mac-shell-mcp

A local [Model Context Protocol](https://modelcontextprotocol.io) server
that exposes shell command execution to Claude Desktop on macOS. Speaks
MCP over stdio — no HTTP, no listening socket.

Built on the official [Go MCP SDK](https://github.com/modelcontextprotocol/go-sdk).

## Tools

| Tool          | Description                                                                  |
| ------------- | ---------------------------------------------------------------------------- |
| `ping`        | Health check. Returns `pong`.                                                |
| `run_command` | Run a binary directly (no shell), with output, exit code, and timeout caps. |

`run_command` invokes the binary directly via `exec` — no `sh -c`, no shell
metacharacter interpretation, no injection surface. Output is capped, the
process group is killed on timeout, and command/cwd policy is enforced
from config. See [`SECURITY.md`](SECURITY.md) for the full threat model.

## Requirements

- Go 1.22+ (for building)
- macOS

## Quick deploy

The fastest path on a fresh Mac:

```sh
./deploy.sh
```

That builds the binary, installs it to `/usr/local/bin/mac-shell-mcp`
(prompting for `sudo` only if needed), creates the default config at
`~/.config/mac-shell-mcp/config.toml`, and prints the JSON snippet to
paste into Claude Desktop's config.

## Manual build / install

```sh
make build       # produces ./mac-shell-mcp
make test        # runs go test ./...
make install     # copies to /usr/local/bin/mac-shell-mcp (may need sudo)
make uninstall   # removes it
```

## Wiring into Claude Desktop

Edit `~/Library/Application Support/Claude/claude_desktop_config.json`
and add `mac-shell` under `mcpServers`:

```json
{
  "mcpServers": {
    "mac-shell": {
      "command": "/usr/local/bin/mac-shell-mcp",
      "args": []
    }
  }
}
```

Quit and relaunch Claude Desktop. The `ping` and `run_command` tools
should appear in the MCP tools list. If they don't, check
`~/Library/Logs/Claude/mcp*.log` for startup errors.

## Configuration

Server config lives at `~/.config/mac-shell-mcp/config.toml`. The file
is created with sensible defaults on first run. Key fields:

```toml
mode = "allowlist"   # or "denylist" or "open"
allowed_commands = ["git", "ls", "cat", "grep", "rg", "fd",
                    "brew", "npm", "node", "go", "python3", "make"]
denied_commands = ["rm", "dd", "mkfs", "shutdown", "reboot"]
max_timeout_seconds = 300
max_output_bytes = 1048576
default_cwd = "~"
allowed_cwd_roots = []   # optional; if set, cwd must be inside one
```

Changes are picked up on server restart (i.e., relaunch Claude Desktop).

## Logs

Every invocation appends a JSON line to
`~/Library/Logs/mac-shell-mcp.log` with timestamp, command, args, cwd,
exit code, and duration. Useful for auditing what Claude has actually run.

## Smoke test (without Claude Desktop)

You can drive the server by hand to confirm it works:

```sh
(
  printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}'
  printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"git","args":["--version"]}}}'
  sleep 1
) | /usr/local/bin/mac-shell-mcp
```

You should see the initialize result followed by a `tools/call` result
containing `git version ...`.

## Security

See [`SECURITY.md`](SECURITY.md). Short version: this runs as the
invoking user with that user's full permissions. Do not run it as
root. The allowlist is your primary defense; Claude Desktop's per-call
approval is your secondary defense.
