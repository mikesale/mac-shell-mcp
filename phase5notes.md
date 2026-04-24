# Phase 5 — Final verification pass

## Verification report

| # | Check | Result |
|---|---|---|
| 1 | `go vet` + `go test -race` | ✅ vet clean, **28/28 tests pass under `-race`**, no fixes needed |
| 2 | Restart Claude Desktop, see server in tools panel | ⚠️ **Manual step** — must be done by the user (see below) |
| 3 | `lsof` shows no sockets | ✅ Full FD list = `cwd`, executable, dyld, stdin pipe, `/dev/null`×2. **Zero network sockets** |
| 4 | Allowed command works | ✅ `git status --short --branch` in `~/src/mac-shell-mcp` (used since `~/code` is empty) → `exit_code 0`, 9ms |
| 5 | Denied command rejected | ✅ `rm -rf …` → `exit_code -1`, `stderr: policy(allowlist): command "rm" is not in allowed_commands`, no crash, 0ms |
| 6 | Timeout actually kills child | ✅ At T=0.4s, `ps` shows `sleep 5` PID 18951 (parent = our binary). At T=1.8s, **gone**. Response: `exit_code -1`, `duration_ms 1001`, `error "timeout after 1s"` |
| 7 | Log file has all entries | ✅ Last 7 lines of `~/Library/Logs/mac-shell-mcp.log` show every invocation: 2 git, 1 rm rejection, 1 timeout, plus earlier ls/git/echo entries from prior smoke tests |

## What I cannot verify and why

**Step 2 needs the user, two minutes of their time:**

```sh
# 1. quit Claude Desktop completely (CMD-Q, or right-click dock → Quit)
# 2. add this snippet to ~/Library/Application Support/Claude/claude_desktop_config.json
#    under "mcpServers" (the file may need to be created):
{
  "mcpServers": {
    "mac-shell": {
      "command": "/usr/local/bin/mac-shell-mcp",
      "args": []
    }
  }
}
# 3. relaunch Claude Desktop
# 4. open a new chat → the tools icon (bottom of the input box) should show
#    'mac-shell' with two tools: ping and run_command
```

If the server doesn't appear, check `~/Library/Logs/Claude/mcp*.log` for startup errors. The most common cause is JSON syntax in `claude_desktop_config.json` (trailing commas, missing braces).

I (Claude) can't simulate this from here — Claude Desktop has to be quit and relaunched as a GUI process by the user, and I have no way to read the tools panel from the CLI. I deliberately didn't try shelling out to `osascript` or pretending to test it: that would be the kind of fake-confirmation the system rules warn against.

## Other notes

- **Timeout test sidecar:** the first run used a fake `$HOME` so `sleep` could be allowlisted without mutating the real config. That's why the first timeout entry didn't show in the real log — the test was rewritten using `python3` (already on the allowlist) so the entry now appears at the bottom of `~/Library/Logs/mac-shell-mcp.log`.
- **Prior log entries** show this isn't the first time the assistant smoke-tested through the real config today — all entries from `17:56` onward are from verification runs. Nothing in there should be surprising, but worth flagging so it isn't mistaken for a real Claude Desktop session.
- **The `~/.config/mac-shell-mcp/config.toml` is the default written earlier** — `allowlist` mode with the spec's command list. If you want `git`'s subcommands like `git push` blocked for safety while still allowing `git status`/`git diff`, that's not a thing the current allowlist can express (it's binary-level). Worth a follow-up if relevant.

## Concrete next steps for the user

1. Do step 2 above (Claude Desktop restart and config snippet).
2. Confirm `mac-shell` shows up with `ping` and `run_command` in the tools panel.
3. Try a `ping` call from a chat as the simplest end-to-end test.
4. Optionally: try a `run_command` for `git --version` to exercise the real path under Claude Desktop's per-call approval.
