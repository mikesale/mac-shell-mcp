# Phase 3 — Config layer

## What landed

| File | Change |
| --- | --- |
| `config.go` | New. `Config` struct, default TOML, `loadConfig`, `CheckCommand`, `CheckCWD`, `expandTilde`, `isWithin`. |
| `config_test.go` | New. 17 tests: loader, all three modes, basename matching, cwd policy + symlink resolution + sibling-prefix collision, runCommand integration. |
| `run_command.go` | `runCommand` now takes `*Config`; applies command and cwd policy before spawning; uses `cfg.MaxTimeoutSeconds` and `cfg.MaxOutputBytes`; rejections set both `stderr` and `error` with exit_code -1. |
| `run_command_test.go` | Updated all calls to pass `permissiveTestConfig()` (open mode, default caps). |
| `main.go` | Loads config at startup; `log.Fatal` on parse error; logs WARN on stderr if mode is `"open"`. |
| `go.mod` / `go.sum` | + `github.com/BurntSushi/toml v1.6.0`. |

## Verified live

- First run with no config → server writes the default to `~/.config/mac-shell-mcp/config.toml` (mode 0600, `mkdir -p` for parent), proceeds.
- `ls -1 /tmp` and `git --version` succeed (both on default allowlist).
- `rm -rf /tmp/nope` → `exit_code: -1`, `stderr: "policy(allowlist): command \"rm\" is not in allowed_commands"` — successful tool result, not an MCP error.
- `echo` (not on the spec's default allowlist) is correctly blocked. Worth noting since smoke tests need to use `ls`/`git`, not `echo`.
- Open-mode WARN fires on startup when `mode = "open"` is configured.

## Design choices worth flagging

1. **Basename matching for the command policy.** `"git"` in the allowlist matches `git`, `/usr/bin/git`, and `./git`. Predictable but it does mean a hostile `command = "/tmp/git"` would pass the allowlist if `/tmp/git` were a binary the attacker placed there — anyone can put any binary on disk and pick a basename that's allowed. For local Claude Desktop with the user as the prompt source this is acceptable; if you ever want stricter, switch to exact-string match and require absolute paths.

2. **Symlink-resolved comparison on both sides for `allowed_cwd_roots`.** A `cwd` of `/tmp/foo` (which resolves to `/private/tmp/foo` on macOS) gets matched against roots that also get resolved. The sibling-prefix collision (`/foo` vs `/foobar`) is guarded by going through `filepath.Rel` instead of string-prefix.

3. **Config caps clamp user input, they don't error.** Asking for `timeout_seconds: 9999` with `max_timeout_seconds: 60` silently clamps to 60 — same pattern as the original 300s cap. If you'd rather error on "user asked for more than the cap", that's a one-liner.

4. **No hot reload.** Config is read once at process start. Restart the server to pick up edits. Mentioned in the default TOML comment.

5. **Non-existent roots in `allowed_cwd_roots` are silently skipped.** So a typo in the config doesn't crash the server, it just narrows what's allowed. Tradeoff: typos can be confusing. A startup log-on-validation-failure could help — easy to add later.
