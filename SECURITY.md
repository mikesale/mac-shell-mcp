# Security model

`mac-shell-mcp` lets an MCP client (typically Claude Desktop) execute
binaries on your Mac. This document spells out what that means so you
can decide whether the tradeoffs work for your setup.

## Privilege scope

The server runs as **the user that launched it**. Spawned processes
inherit that user's effective UID and GID, so they can read, write, and
delete anything that user can. There is no privilege drop, no sandbox,
no chroot.

**Do not run this as root or under sudo.** A root-owned `mac-shell-mcp`
turns every `run_command` invocation into a root invocation, which
defeats the entire point of the allowlist. If you launched Claude
Desktop as your normal user (the default), the MCP server it spawns is
also your normal user — that's the intended state.

## Network exposure

None. The server speaks MCP over stdio (stdin/stdout) to whichever
process spawned it. There is no listening socket, no HTTP transport,
no authentication needed because there is no remote attacker surface.
The threat model assumes a local attacker is already game over.

## Defense in depth

Two layers stand between an MCP client and arbitrary code execution:

1. **The server's policy layer (primary).** The default config runs in
   `allowlist` mode with a small set of read-mostly tools (`git`, `ls`,
   `cat`, `grep`, `rg`, `fd`, `brew`, `npm`, `node`, `go`, `python3`,
   `make`). Anything else returns a policy rejection with `exit_code:
   -1` and never reaches `exec`. You can also restrict which working
   directories are reachable via `allowed_cwd_roots`.

2. **Claude Desktop's per-call approval (secondary).** Claude Desktop
   prompts before invoking an MCP tool (subject to your approval
   settings). Even if the server would allow a command, you still see
   it before it runs.

Both layers can be weakened. `mode = "open"` disables the allowlist
entirely (and prints a startup WARN to stderr). Auto-approving every
tool call in Claude Desktop disables layer 2. If you turn off both,
you've consented to a chat client running arbitrary commands as you.

## Resource limits

Per-invocation hard caps prevent runaway processes from chewing the
machine:

- Combined stdout+stderr is capped (default 1 MiB; `max_output_bytes`).
  Bytes past the cap are dropped and `truncated: true` is returned.
- `timeout_seconds` is bounded by `max_timeout_seconds` (default 300).
  On timeout, the entire process group is sent SIGKILL, so background
  children spawned by the command don't survive.

Neither limit is a security boundary against a determined adversary —
both can be exhausted in ways that don't trip the cap (e.g., disk
writes, network calls, fork bombs that out-race our timeout). They are
ergonomic guards against accidental damage.

## What is logged

Every invocation appends a JSON line to
`~/Library/Logs/mac-shell-mcp.log`: timestamp, command, args, cwd,
exit code, duration. This is an audit trail, not a tamper-evident one
— anyone who can run as your user can also rewrite the log.

## Not designed for

- Multi-user systems where the MCP client is operated by someone other
  than the file owner.
- Hosting on a remote machine. Use a different transport and a real
  authentication story if you want that.
- Running commands that need elevated privileges. Add specific
  `sudo`-wrapped shims to your allowlist if you really need them, with
  a clear understanding of what you're authorizing.
- Untrusted prompt sources. The MCP client decides what to call; if
  you expose Claude Desktop to prompts from sources you don't trust,
  the allowlist is your only backstop.

## Reporting issues

Open a GitHub issue with reproduction steps. For something where
public disclosure would be irresponsible, contact the repository owner
directly.
