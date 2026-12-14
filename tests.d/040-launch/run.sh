#!/usr/bin/env bash
# Check persistent launch policy, target resolution and prompt handling.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"

with_extended_policy
# Paths, caller roles and restricted argument forwarding are validated first.
expect_error 'Usage:' open
expect_error 'requires an alias' open --yolo
expect_error 'unknown codex-ctl alias' "$root"
expect_error 'disabled' open disabled
expect_error 'configured cd path' open missing
expect_error 'does not allow extra' open d --no-alt-screen
expect_error 'blocked by this alias policy' open extra --sandbox danger-full-access
expect_error 'sets git_write=true' open git-policy
observe_codex resume --yolo open git-policy < /dev/null
grep -Fq '"danger-full-access"' "$root/codex-launches"
expect_error 'not allowed' open restricted
CODEX_CTL_CALLER_ROLE=primary run show-policy restricted
grep -Fxq 'alias: restricted' "$root/out"

# The prompt interface accepts both forms and rejects missing or ambiguous input.
expect_error 'does not enable codex exec' exec noexec -- prompt
expect_error 'requires a prompt after' exec demo --
expect_error 'prompt is empty' exec demo -- ''
expect_error 'prompt is empty' exec demo --json --stdin < /dev/null
expect_error 'does not accept additional arguments' exec demo --stdin extra
expect_error 'requires' exec demo --json --json -- prompt
expect_error 'applies only to interactive' --takeover exec demo -- prompt
expect_error 'applies only to launch' --yolo list

# Both valid prompt forms proceed to the same real Vaultline lookup.
expect_error 'lactl-test:codex.context.unbound.id' exec unbound -- 'test prompt'
expect_error 'lactl-test:codex.context.unbound.id' exec unbound --json --stdin <<< 'test prompt'

# Check the ID delivered to Codex for each equivalent alias spelling.
for target in demo d "$project" lactl-test:codex.context.demo.id; do
    observe_codex resume open "$target" < /dev/null
    grep -Fq "\"$original\"" "$root/codex-launches"
done
observe_codex resume open --takeover d < /dev/null
grep -Fq "\"$original\"" "$root/codex-launches"
observe_codex exec exec demo -- 'offline prompt'
grep -Fq "\"resume\", \"$original\", \"offline prompt\"" "$root/codex-launches"
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt observe_codex exec exec d --json --stdin <<< 'alternate prompt'
grep -Fq "\"resume\", \"$alternate\", \"alternate prompt\"" "$root/codex-launches"

# An existing binding cannot turn a missing project directory into a launch.
rmdir "$project"
expect_error 'configured cd path' open demo
expect_error 'configured cd path' exec d -- 'offline prompt'
test ! -e "$project"
