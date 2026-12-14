# Specialist harnesses

```bash
lactl new ./my-project --harness pi
lactl create configured-alias --harness opencode
lactl init configured-alias --harness codex
lactl harness show my-project
lactl harness check my-project
lactl harness switch my-project --harness opencode
lactl harness switch my-project --harness codex
```

`init` is an alias for `create`. Omitting `--harness` preserves the usual
Codex workflow. After a successful switch, `lactl ALIAS` and `lactl exec
ALIAS -- PROMPT` use the selected harness. A launch cannot override the
selection. Pi and OpenCode require an existing `danger-full-access` /
`never` alias. Their native policy and authentication differ from Codex.
Managed launches reject raw native flags, takeover and Codex-only provider
overrides.

To adopt an existing Codex session, close all native writers first, then run
`lactl harness switch ALIAS --harness NAME --source /absolute/rollout.jsonl`.
The rollout must match both the Vaultline identity and the alias cwd. The
original rollout remains untouched. Remote attachments, tool activity,
compaction, branches and other unsupported transcript data can block a
switch. An error keeps the previous harness active. Avoid changes to the alias
or unmanaged session while the switch is in progress.

The Vaultline identity stays fixed. Each active generation has a private native
runtime under `${XDG_STATE_HOME:-$HOME/.local/state}/lactl/harness/`. A switch
imports and verifies the destination before publishing it. Previous managed
generations and the exact source snapshot are kept as inactive recovery data.
They occupy disk space and may contain private transcript data. lactl
serializes its own launches and switches. Launching the same files directly
through a native CLI bypasses that coordination.

The portable projection carries ordered user and assistant text, supported
inline images and attached files. When the destination lacks a native document
part, the transcript includes a reference to the private copy and the original
bytes remain available for the next switch. This does not give a model native
PDF ingestion. Native reasoning metadata and runtime-specific state are
retained in the archived source, outside the portable transcript.

Project instructions remain at their original path and follow each client's
normal discovery rules. Define portable MCP servers by name:

```toml
[aliases.example.harness_mcp.local_docs]
command = "docs-mcp"
args = ["--readonly"]
env_vars = ["DOCS_TOKEN"]

[aliases.example.harness_mcp.remote_docs]
url = "https://example.com/mcp"
enabled = false
```

Set environment references at launch time. lactl translates this explicit
subset. Provider credentials, global MCP configurations,
plugin state and arbitrary native configuration stay in their original locations. Check each harness's native
authentication and provider requirements before inference.

Jeff and other callers must invoke lactl for managed aliases. A caller still
hardwired to the older codex-ctl executable bypasses the selected harness and
can open the retained Codex rollout. This branch does not change those callers.
`exec --json` preserves the selected
client's schema.

Vaultline does not expose a create-only operation through its CLI. lactl
checks for an existing key while holding its per-key lock, then checks again
before publication. Keep direct Vaultline writers out of provisioning. If
binding fails after staging, preserve the recovery files and inspect the key
before retrying. Codex-only flags and features such as Codex web search or
Memories have no automatic equivalent in other harnesses.

Use `lactl harness lock ALIAS` to prevent switches, including first adoption.
`lactl harness unlock ALIAS` permits switches again. Both operate on the
canonical alias policy, including when invoked with a short alias.
`harness show` reports `Locked:`. The commands preserve the current engine
and Vaultline binding. Human and primary callers can edit the lock, and
anyone with direct config write access can edit `harness_locked`. Use an
explicit `[aliases.NAME]` table for command-line lock edits.

A configured pin protects the persistent identity across aliases in the active
configuration, including aliases with separate Vaultline keys that contain the
same identity. Policy edits still affect one canonical alias. Unlocking it
leaves other pins effective. lactl serializes managed transitions and binding
edits by identity and stops when a pinned key's value cannot be verified.
External Vaultline writers, older launchers, and independent configurations
are outside this coordination.
