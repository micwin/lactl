#!/usr/bin/env bash
# A pin follows the persistent identity across aliases and Vaultline keys.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"
cat >> "$config" <<TOML

[aliases.same-key]
session.key = "lactl-test:codex.context.demo.id"
cd = "$project"

[aliases.other-key]
session.key = "lactl-test:codex.context.shared.id"
cd = "$project"

[aliases.unrelated]
session.key = "lactl-test:codex.context.unrelated.id"
cd = "$project"
TOML
vaultline secret set lactl-test:codex.context.shared.id --value "$original" >/dev/null
vaultline secret set lactl-test:codex.context.unrelated.id --value "$alternate" >/dev/null
sed -i '/^\[aliases.demo\]$/a allowed_callers = ["human", "primary"]' "$config"
run harness lock d
cp "$config" "$root/locked.toml"

export CODEX_CTL_CALLER_ROLE=specialist
expect_error 'not allowed' harness show demo
for alias in same-key other-key; do
    run harness show "$alias"
    grep -Fxq 'Locked: true' "$root/out"
    expect_error 'locked by alias' harness switch "$alias" --harness codex --source "$root/not-present"
    expect_error 'locked by alias' create "$alias" --harness codex
    expect_error 'locked by alias' create "$alias" "$alternate"
done
expect_error 'human or primary' harness unlock other-key
expect_error 'locked by alias' create unrelated "$original"
mkdir "$root/unconfigured"
expect_error 'locked by alias' create "$root/unconfigured" "$original"
cmp "$root/locked.toml" "$config"
unset CODEX_CTL_CALLER_ROLE

run harness lock other-key
run harness unlock demo
grep -Fxq 'Locked: true' "$root/out"
expect_error 'locked by alias' harness switch same-key --harness codex
run harness unlock other-key
run harness show same-key
grep -Fxq 'Locked: false' "$root/out"
expect_error 'requires --source PATH' harness switch same-key --harness codex
# Derive the exact fixture identity lock silently even if another ID was preflighted.
digest=$(printf "%s" "$original" | sha256sum | cut -d" " -f1)
identity_lock="$XDG_STATE_HOME/lactl/harness/identities/$digest/.lock"
(
    flock -n 9
    expect_error 'busy' harness switch other-key --harness codex
) 9<>"$identity_lock"
for key in demo shared; do
    test "$(vaultline secret get "lactl-test:codex.context.$key.id")" = "$original"
done
test "$(vaultline secret get lactl-test:codex.context.unrelated.id)" = "$alternate"
test -z "$(find "$XDG_STATE_HOME/lactl/harness" -name current.json -print)"
