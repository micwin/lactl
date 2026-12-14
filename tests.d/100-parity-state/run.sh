#!/usr/bin/env bash
# Compare this scenario against the pinned codex-ctl reference.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
source "$SMOKEY_TEST_ROOT/lib/parity.sh"
parity_setup "$0"

# Compare successful explicit imports and rejected provisioning side effects.
record_state initial
mkdir -p "$root/nested folder/imported"
record_cli directory-import create "$root/nested folder/imported" "$alternate"
record_state after-directory-import
record_cli imported-policy show-policy imported
record_cli repeat-fresh-create create imported
record_state after-rejected-create
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt record_cli alternate-binding create demo "$original"
record_state after-store-override

mkdir -p "$root/another/demo"
printf 'existing project content\n' > "$root/existing-file"
ln -s "$project" "$root/symlink"
record_cli canonical-collision new "$root/another/demo"
record_cli short-collision new d
record_cli vaultline-collision new discovered
record_cli file-target new existing-file
record_cli symlink-target new symlink
record_state after-rejected-new
test "$(cat "$root/existing-file")" = 'existing project content'
test ! -e "$root/discovered"
