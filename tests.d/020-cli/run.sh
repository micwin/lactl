#!/usr/bin/env bash
# Check core CLI behavior against real Vaultline and Codex.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"

# These public commands require neither a model nor account credentials.
run --help
grep -Fq 'Usage:' "$root/out"
run list
test "$(cat "$root/out")" = demo
run list-short-aliases
grep -Fq demo "$root/out"
run --show-policy d
for line in 'alias: demo' "cd: $project" 'sandbox: workspace-write' 'approval: never'; do
    grep -Fxq "$line" "$root/out"
done
run contact-handoff-dir
test "$(cat "$root/out")" = "$handoff"
run provider-list
for shell in bash zsh fish; do
    run completion "$shell"
    grep -Fq completion "$root/out"
done
reject exec demo
reject open disabled
reject open discovered
reject delete demo
reject create demo

# Exercise genuine discovery, seal behavior and binding writes in both stores.
run list-discovered
test "$(cat "$root/out")" = $'demo\ndiscovered'
vaultline store seal lactl-test --keep-keys >/dev/null
reject list-discovered
grep -Fq "store 'lactl-test' is sealed" "$root/err"
run list
test "$(cat "$root/out")" = demo
vaultline store unseal lactl-test >/dev/null
run create demo "$original"
test "$(vaultline secret get lactl-test:codex.context.demo.id)" = "$original"

export CODEX_CTL_VAULTLINE_STORE=lactl-test-alt
run list-discovered
test "$(cat "$root/out")" = $'alt-only\ndemo'
run --show-policy demo
grep -Fxq 'session_key: lactl-test-alt:codex.context.demo.id' "$root/out"
vaultline secret delete lactl-test-alt:codex.context.demo.id >/dev/null
reject exec demo -- 'This session is absent.'
grep -Fq 'lactl-test-alt:codex.context.demo.id' "$root/err"
run create demo "$alternate"
test "$(vaultline secret get lactl-test-alt:codex.context.demo.id)" = "$alternate"
test "$(vaultline secret get lactl-test:codex.context.demo.id)" = "$original"
export CODEX_CTL_VAULTLINE_STORE=lactl-test

# Check that the wrapper forwards the requested ID to the real executable.
observe_codex delete delete "$original"
grep -Fq "\"--force\", \"$original\"" "$root/codex-launches"
echo 'CLI contract passed with real Vaultline and Codex'
