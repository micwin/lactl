#!/usr/bin/env bash
# Provision and re-open independent fixture identities with the real services.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"
for tool in jq flock opencode pi; do
    command -v "$tool" >/dev/null || { printf 'Missing harness test command: %s\n' "$tool" >&2; exit 1; }
done
mkdir -p "$root/opencode project" "$root/codex project"
for alias in fresh-open fresh-codex; do
    cwd="$root/codex project"
    if [[ $alias == fresh-open ]]; then cwd="$root/opencode project"; fi
    cat >> "$config" <<TOML

[aliases.$alias]
enabled = true
session.source = "vaultline"
session.key = "lactl-test:codex.context.$alias.id"
cd = "$cwd"
add_dirs = ["$cwd"]
sandbox = "danger-full-access"
approval = "never"
TOML
done

run create fresh-open --harness opencode
run init fresh-codex --harness codex
run new "$root/nested with spaces/pi-project" --harness pi
grep -Fxq 'Resume with: lactl "pi-project"' "$root/out"
test -f "$root/nested with spaces/pi-project/AGENTS.md"
run harness show "pi-project"
grep -Fiq 'Harness: pi' "$root/out"
run harness check 'pi-project'
run harness check fresh-open
run harness check fresh-codex
for alias in fresh-open fresh-codex 'pi-project'; do
    id=$(vaultline secret get "lactl-test:codex.context.$alias.id")
    test "$id" != "$original"
    printf '%s\n' "$id"
done > "$root/fixture-identities"
test "$(sort -u "$root/fixture-identities" | wc -l)" -eq 3

expect_error 'already exists' create fresh-open --harness opencode
expect_error 'already exists' new "$root/nested with spaces/pi-project" --harness pi
expect_error 'unknown' create "$root/codex project" --harness pi
expect_error 'duplicate' --harness pi init fresh-codex --harness codex

manifest=$(find "$XDG_STATE_HOME/lactl/harness" -name current.json -exec grep -l 'opencode project' {} +)
before=$(sha256sum < "$manifest")
run harness switch fresh-open --harness opencode
test "$(sha256sum < "$manifest")" = "$before"
(
    flock -n 9
    expect_error 'busy' harness switch fresh-open --harness codex
) 9>"${manifest%/*}/.lock"
test "$(sha256sum < "$manifest")" = "$before"
run harness switch fresh-open --harness pi
run harness check fresh-open
test "$(vaultline secret get lactl-test:codex.context.fresh-open.id)" = "$(head -1 "$root/fixture-identities")"
echo 'New/create/init native provisioning, collision refusal, same-target switch and writer lock verified.'
