---
name: lactl
description: Inspect and operate existing Codex session aliases with the lactl CLI. Use when asked to find a configured specialist, check its launch policy, resume a session, or run a bounded prompt in it.
---

# Use lactl

## Find the intended session

- Use `lactl status --json` to see the active configuration directory and Vaultline selection.
- Use `lactl list` for runnable canonical aliases and `lactl list-short-aliases` for short names. `lactl list-discovered` searches Vaultline and can include keys without runnable policies.
- Use `lactl show-policy <alias>` to verify the canonical alias, working directory and permissions before launching. The output shows the session key name. Let lactl resolve the stored ID.

## Launch the session

- For an interactive session, use `lactl open <alias>` from a terminal.
- For a bounded prompt, use `lactl exec <alias> -- "<prompt>"`. For multiline input or structured Codex events, use `lactl exec <alias> --json --stdin` and supply the prompt on stdin.
- If another writer holds the session, report the conflict. With explicit authorization to stop that writer, use `lactl --takeover <alias>` from the target terminal. Wrapper flags belong before the alias.
- For disposable work, use `lactl ephemeral` interactively or `lactl ephemeral exec -- "<prompt>"` for one run.

## Preserve session identity

Use the existing alias when the user asks to continue an existing session. A
missing binding, sealed store or denied policy does not authorize creating a
replacement, switching stores or overriding permissions. Use `new`, `create`
or `delete` only for an explicitly requested provisioning, binding or deletion
operation. Keep Vaultline values and raw session IDs out of prompts and reports.

Run `lactl help` for the current command reference.
