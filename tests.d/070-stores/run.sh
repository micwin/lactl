#!/usr/bin/env bash
# Check Vaultline store selection, discovery and seal handling.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"

# Store selection is invocation scoped and works with the native store registry.
run --list-discovered
test "$(cat "$root/out")" = $'demo\ndiscovered'
# With no override, an explicitly configured key still names the test store.
CODEX_CTL_VAULTLINE_STORE='' run show-policy demo
grep -Fxq 'session_key: lactl-test:codex.context.demo.id' "$root/out"
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt run list-discovered
test "$(cat "$root/out")" = $'alt-only\ndemo'
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt run show-policy lactl-test-alt:codex.context.demo.id
grep -Fxq 'session_key: lactl-test-alt:codex.context.demo.id' "$root/out"
CODEX_CTL_VAULTLINE_STORE='bad:store' expect_error 'CODEX_CTL_VAULTLINE_STORE' list-discovered
CODEX_CTL_VAULTLINE_STORE=nonexistent-store expect_error 'nonexistent-store' list-discovered
vaultline store seal lactl-test-alt --keep-keys >/dev/null
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt expect_error "store 'lactl-test-alt' is sealed" list-discovered
run list-discovered
test "$(cat "$root/out")" = $'demo\ndiscovered'
