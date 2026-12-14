#!/usr/bin/env bash
# Verify policy edits and enforcement against the real isolated fixture.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"
cp "$config" "$root/before.toml"
chmod 0600 "$config"
run harness lock d
grep -Fxq 'Alias: demo' "$root/out"
grep -Fxq 'Locked: true' "$root/out"
test "$(stat -c '%a' "$config")" = 600
sed '/^harness_locked = true$/d' "$config" > "$root/without-lock.toml"
cmp "$root/before.toml" "$root/without-lock.toml"
cp "$config" "$root/locked.toml"
run harness lock demo
cmp "$root/locked.toml" "$config"
run harness show demo
grep -Fxq 'Locked: true' "$root/out"
grep -Fxq 'Managed: false' "$root/out"
expect_error 'is locked' harness switch d --harness pi --source "$root/no-source"
expect_error 'is locked' harness switch demo --harness codex
expect_error 'is locked' create demo --harness codex
test -z "$(find "$XDG_STATE_HOME/lactl/harness" -name current.json -print)"
export CODEX_CTL_CALLER_ROLE=specialist
expect_error 'human or primary' harness unlock demo
unset CODEX_CTL_CALLER_ROLE
cmp "$root/locked.toml" "$config"
run harness unlock d
run harness show demo
grep -Fxq 'Locked: false' "$root/out"
expect_error 'requires --source PATH' harness switch demo --harness codex
test "$(vaultline secret get lactl-test:codex.context.demo.id)" = "$original"
