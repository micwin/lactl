#!/usr/bin/env bash
# Compare this scenario against the pinned codex-ctl reference.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
source "$SMOKEY_TEST_ROOT/lib/parity.sh"
parity_setup "$0"

# Public listings, formatting, aliases, help, completions and option spellings.
record_cli help --help
record_cli short-help -h
record_cli new-help new --help
record_cli list list
record_cli flag-list --list
record_cli short-aliases list-short-aliases
record_cli flag-short-aliases --list-short-aliases
record_cli discovered list-discovered
record_cli flag-discovered --list-discovered
record_cli policy show-policy demo
record_cli flag-policy --show-policy d
record_cli handoff contact-handoff-dir
record_cli providers-empty provider-list
# Zsh has its own behavioral test for lactl alias completion.
for shell in bash fish; do
    record_cli "completion-$shell" completion "$shell"
done

# Provider and config selection use only the suite-owned files.
with_extended_policy
record_cli providers --provider-list
record_cli provider-policy --provider=lab show-policy demo
record_cli default-provider --provider default show-policy demo
cp "$config" "$root/override path.toml"
sed -i 's/approval = "never"/approval = "on-request"/' "$root/override path.toml"
record_cli explicit-config --config "$root/override path.toml" show-policy demo
record_cli equals-config "--config=$root/override path.toml" list
CODEX_CTL_CONFIG="$root/override path.toml" record_cli environment-config show-policy demo
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt record_cli alternate-discovery list-discovered
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt record_cli alternate-policy show-policy d
CODEX_CTL_CALLER_ROLE=primary record_cli allowed-role show-policy restricted
