#!/usr/bin/env bash
# Deploy mac-shell-mcp on this Mac.
#   - builds the binary (requires Go on PATH)
#   - installs to /usr/local/bin (escalates with sudo if needed)
#   - triggers default config creation at ~/.config/mac-shell-mcp/config.toml
#     (the binary writes it on first run if missing)
#   - prints the snippet to paste into Claude Desktop's config
#
# Safe to re-run; install overwrites the binary, config is left untouched
# if it already exists.

set -euo pipefail

PREFIX="/usr/local"
BINDIR="$PREFIX/bin"
BINARY="mac-shell-mcp"
CONFIG_DIR="$HOME/.config/mac-shell-mcp"
CONFIG_PATH="$CONFIG_DIR/config.toml"
CLAUDE_CFG="$HOME/Library/Application Support/Claude/claude_desktop_config.json"

cd "$(dirname "$0")"

if ! command -v go >/dev/null 2>&1; then
  echo "error: 'go' not found on PATH. Install Go (e.g. 'brew install go') and retry." >&2
  exit 1
fi

# Pick sudo only if we actually need it. Avoids prompting users whose
# /usr/local is writable (common on Intel Macs with Homebrew).
asroot() {
  if [ -w "$BINDIR" ] || { [ ! -e "$BINDIR" ] && [ -w "$PREFIX" ]; }; then
    "$@"
  else
    sudo "$@"
  fi
}

echo "==> building $BINARY"
go build -o "$BINARY" .

echo "==> installing to $BINDIR/$BINARY"
asroot install -d "$BINDIR"
asroot install -m 0755 "$BINARY" "$BINDIR/$BINARY"

echo "==> ensuring default config at $CONFIG_PATH"
if [ -f "$CONFIG_PATH" ]; then
  echo "    (already exists — leaving it alone)"
else
  # Run the binary briefly with stdin closed; on startup it creates the
  # default config, then exits cleanly when stdin hits EOF. Single source
  # of truth: the default lives in Go code, not duplicated here.
  "$BINDIR/$BINARY" </dev/null >/dev/null 2>&1 || true
  if [ -f "$CONFIG_PATH" ]; then
    echo "    wrote default config"
  else
    echo "    warning: config not created (server may have failed silently)" >&2
  fi
fi

cat <<EOF

==> done.

Add this to "$CLAUDE_CFG" under the "mcpServers" key:

  "mac-shell": {
    "command": "$BINDIR/$BINARY",
    "args": []
  }

If the file doesn't exist yet, create it with:

{
  "mcpServers": {
    "mac-shell": {
      "command": "$BINDIR/$BINARY",
      "args": []
    }
  }
}

Then quit and relaunch Claude Desktop. The 'run_command' and 'ping'
tools should appear in the MCP tools list.

Edit $CONFIG_PATH to adjust the allowlist or change policy mode.
Logs land in ~/Library/Logs/mac-shell-mcp.log.
EOF
