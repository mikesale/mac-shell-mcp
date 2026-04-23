# Phase 4 — Deployment story

## What landed

| File | Purpose |
| --- | --- |
| `Makefile` | `build`, `install`, `uninstall`, `test`. `install` chains `build` and uses `install(1)` for the copy + dir creation. |
| `deploy.sh` | One-shot Mac deploy: builds, installs (auto-`sudo` only when needed), triggers default config creation, prints the Claude Desktop snippet. Idempotent. |
| `SECURITY.md` | Threat model: user-perms scope, no-network stdio, allowlist as primary defense, Claude Desktop approval as secondary, explicit "do not run as root", what the resource caps are and aren't, audit log. |
| `README.md` | Rewritten — no longer says "scaffold only". Now headlines deploy.sh + Makefile, shows the exact `claude_desktop_config.json` snippet, documents config and logs, points at SECURITY.md. |

## Verified

- `make test` → 28 tests pass.
- `make build` → produces `./mac-shell-mcp` (8.4 MB).
- `make -n install` → emits exactly `install -d /usr/local/bin` then `install -m 0755 mac-shell-mcp /usr/local/bin/mac-shell-mcp`.
- `make -n uninstall` → `rm -f /usr/local/bin/mac-shell-mcp`.
- `bash -n deploy.sh` → no syntax errors.
- The "run the binary with stdin closed to write the default config" trick works: confirmed against a fake `$HOME` — config.toml gets created, binary exits cleanly.

## Choices worth flagging

1. **Makefile doesn't bake in `sudo`.** If `make install` hits permission denied on `/usr/local/bin`, the user re-runs as `sudo make install`. That's the standard convention and keeps the Makefile honest about what it's doing. The `deploy.sh` script does auto-escalate because it's the "ship it" path.

2. **`deploy.sh` doesn't duplicate the default config TOML.** It just runs the freshly-installed binary with `</dev/null`; on startup the server writes the default and exits on EOF. Single source of truth — the default lives in `config.go` and only there. Side benefit: if you ever change the default, the deploy script automatically picks it up without edits.

3. **`deploy.sh` doesn't write to `claude_desktop_config.json` itself.** Editing JSON in shell is a known foot-gun (preserving formatting, handling missing/existing `mcpServers` keys, jq-or-not). It prints the snippet and lets you paste — safer and less surprising. If you want auto-merge later, a `jq`-based step would be the right addition.

4. **`SECURITY.md` is opinionated about "don't run as root".** Stated twice because in practice it's the failure mode that turns a defense-in-depth shell tool into a root-RCE-by-LLM. If you'd rather soften it, that section is one paragraph to edit.

5. **Logs path is hard-coded to `~/Library/Logs/mac-shell-mcp.log`.** Not configurable yet. If someone wants to redirect (e.g., for shipping to a SIEM), that's a follow-up.

## Project tree after this phase

```
.gitignore  Makefile  README.md  SECURITY.md  deploy.sh
go.mod  go.sum  main.go
config.go  config_test.go
run_command.go  run_command_test.go
phase3notes.md  phase4notes.md
```
