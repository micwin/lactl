#!/usr/bin/env bash
# Check ephemeral argument validation, launch failures and cleanup.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"

# Validate option parsing, mutually exclusive policies and missing workspace.
with_extended_policy
expect_error 'requires a path' ephemeral --cd
expect_error 'requires a value' ephemeral --sandbox
expect_error 'requires a value' ephemeral --approval
expect_error 'requires a value' ephemeral --model
expect_error 'requires a prompt after' ephemeral --
expect_error 'prompt is empty' ephemeral exec --stdin < /dev/null
expect_error 'additional arguments' ephemeral --stdin extra
expect_error 'cannot be combined' ephemeral --yolo --sandbox read-only
expect_error 'cannot be combined' ephemeral exec --yolo --approval never -- prompt
expect_error 'does not exist' ephemeral --cd "$root/absent"
expect_error 'custom provider cannot be combined' ephemeral exec --provider lab --model other -- prompt
expect_error 'applies only to interactive' --takeover ephemeral

# Check the wrapper's launch arguments and cleanup, independent of Codex errors.
cp "$config" "$root/ephemeral-before.toml"
observe_codex 'initial prompt' ephemeral "--cd=$project" -- 'initial prompt' < /dev/null
observe_codex 'stdin prompt' ephemeral --stdin <<< 'stdin prompt'
observe_codex exec ephemeral exec --sandbox invalid-mode -- 'offline prompt'
grep -Fq '"--ephemeral"' "$root/codex-launches"
cmp "$config" "$root/ephemeral-before.toml"
test -z "$(find "$XDG_RUNTIME_DIR" -mindepth 1 -print -quit)"
run list-discovered
test "$(cat "$root/out")" = $'demo\ndiscovered'
