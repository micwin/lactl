#!/usr/bin/env bash
# Exercise the launcher contract used by Jeff with real isolated native tools.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"
mkdir -p "$root/other"
cat >> "$config" <<TOML

[aliases.other]
session.key = "lactl-test:codex.context.other.id"
cd = "$root/other"

[aliases.jeff-coordinator]
session.key = "lactl-test:codex.context.demo.id"
cd = "$project"
add_dirs = ["$project"]
allowed_callers = ["primary"]
TOML
vaultline secret set lactl-test:codex.context.other.id --value "$alternate" >/dev/null
ln -s "$root/other" "$root/jeff-coordinator"
ln -s "$root/other" "$root/d"

# A caller's working directory cannot redirect a configured target or bypass policy.
expect_error 'not allowed' exec jeff-coordinator -- 'offline contact'
CODEX_CTL_CALLER_ROLE=primary run --config "$config" show-policy jeff-coordinator
grep -Fxq 'alias: jeff-coordinator' "$root/out"
grep -Fxq "cd: $project" "$root/out"
grep -Fxq 'session_key: lactl-test:codex.context.demo.id' "$root/out"
run show-policy d
grep -Fxq 'alias: demo' "$root/out"
run show-policy ./d
grep -Fxq 'alias: other' "$root/out"
CODEX_CTL_CALLER_ROLE=primary observe_codex exec exec jeff-coordinator -- 'offline contact'
grep -Fq "\"resume\", \"$original\", \"offline contact\"" "$root/codex-launches"
grep -Fq "\"--add-dir\", \"$handoff\"" "$root/codex-launches"

# Archive, room discovery and contact use the same policy through either path.
mkdir -p "$XDG_CONFIG_HOME/lactl"
mv "$config" "$XDG_CONFIG_HOME/lactl/sessions.toml"
rmdir "$XDG_CONFIG_HOME/codex-ctl"
ln -s lactl "$XDG_CONFIG_HOME/codex-ctl"
policy_sum=$(sha256sum < "$config")
run list
printf '%s\n' demo jeff-coordinator other | cmp - "$root/out"
run list-short-aliases
grep -Fxq 'd -> demo' "$root/out"
run --config "$config" contact-handoff-dir
grep -Fxq "$handoff" "$root/out"
test "$(sha256sum < "$config")" = "$policy_sum"
test "$(vaultline secret get lactl-test:codex.context.demo.id)" = "$original"

# A historical codex-resume policy does not become an active one on inspection.
mkdir -p "$XDG_CONFIG_HOME/codex-resume"
mv "$config" "$XDG_CONFIG_HOME/codex-resume/sessions.toml"
expect_error 'config not found' list
expect_error 'config not found' show-policy demo
expect_error 'config not found' contact-handoff-dir
test ! -e "$XDG_CONFIG_HOME/lactl/sessions.toml"
test "$(sha256sum < "$XDG_CONFIG_HOME/codex-resume/sessions.toml")" = "$policy_sum"
