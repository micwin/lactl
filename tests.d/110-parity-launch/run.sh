#!/usr/bin/env bash
# Compare this scenario against the pinned codex-ctl reference.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
source "$SMOKEY_TEST_ROOT/lib/parity.sh"
parity_setup "$0"

# Record real Codex launches without comparing model or TUI responses.
record_launch alias resume demo < /dev/null
record_launch short-alias resume open d < /dev/null
record_launch directory resume open "$project" < /dev/null
record_launch qualified-target resume open lactl-test:codex.context.demo.id < /dev/null
record_launch yolo resume --yolo open demo < /dev/null
record_launch takeover resume open --takeover demo < /dev/null
with_extended_policy
record_launch provider resume --provider lab open demo < /dev/null
record_launch text-exec exec exec demo -- 'First prompt with spaces'
record_launch json-exec exec exec demo --json --stdin <<< 'Second prompt from stdin'
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt record_launch alternate-store exec exec d -- 'Alternate session'
record_launch native-delete delete delete "$original"
record_launch ephemeral-interactive 'initial prompt' ephemeral --cd "$project" -- 'initial prompt' < /dev/null
record_launch ephemeral-yolo 'initial prompt' ephemeral --yolo -- 'initial prompt' < /dev/null
record_launch ephemeral-exec exec ephemeral exec --sandbox invalid-mode --stdin <<< 'ephemeral prompt'
record_state after-launches
