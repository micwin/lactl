#!/usr/bin/env bash
# Check listing, policy, providers, help and completions.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"

# Verify both flag and command spellings, alternate config and policy resolution.
run -h
grep -Fq 'Usage:' "$root/out"
run new --help
grep -Fq 'new <directory>' "$root/out"
run --list
test "$(cat "$root/out")" = demo
run --list-short-aliases
grep -Eq '^d([[:space:]]|$).*demo' "$root/out"
cp "$config" "$root/alternate config.toml"
sed -i 's/approval = "never"/approval = "on-request"/' "$root/alternate config.toml"
run --config "$root/alternate config.toml" show-policy d
grep -Fxq 'approval: on-request' "$root/out"
run "--config=$root/alternate config.toml" list
test "$(cat "$root/out")" = demo
export CODEX_CTL_CONFIG="$root/alternate config.toml"
run show-policy demo
grep -Fxq 'approval: on-request' "$root/out"
unset CODEX_CTL_CONFIG

# Provider discovery and policy inspection do not contact an inference endpoint.
with_extended_policy
run --provider-list
grep -Fq 'fixture-model' "$root/out"
run --provider=lab show-policy demo
grep -Fxq 'provider: lab' "$root/out"
grep -Fxq 'model: fixture-model' "$root/out"
run --provider default show-policy demo
grep -Fxq 'provider: default' "$root/out"
run list
test "$(cat "$root/out")" = $'demo\nextra\ngit-policy\nmissing\nnoexec\nrestricted\nunbound'

expect_error 'does not accept arguments' provider-list extra
expect_error 'duplicate --provider' --provider lab --provider default show-policy demo
expect_error 'requires a name' --provider
expect_error 'unknown provider' --provider unknown show-policy demo
expect_error 'requires a path' --config
expect_error 'requires exactly one alias' show-policy
expect_error 'unknown codex-ctl alias' show-policy unknown
expect_error 'disabled' show-policy disabled
expect_error 'does not accept arguments' contact-handoff-dir extra
expect_error 'requires bash, zsh, or fish' completion powershell
expect_error 'config not found' --config "$root/missing.toml" list
printf '[aliases\n' > "$root/malformed.toml"
reject --config "$root/malformed.toml" list

# Duplicate declarations are ambiguous even when they point at the same alias.
cp "$config" "$root/duplicate-alias.toml"
printf '\n[aliases.demo]\nsession.key = "lactl-test:codex.context.other.id"\n' >> "$root/duplicate-alias.toml"
reject --config "$root/duplicate-alias.toml" list
reject --config "$root/duplicate-alias.toml" show-policy demo
sed '/^d = "demo"$/p' "$config" > "$root/duplicate-short.toml"
reject --config "$root/duplicate-short.toml" list-short-aliases
reject --config "$root/duplicate-short.toml" show-policy d

# Invalid values and unsupported session sources fail at policy resolution.
sed 's/^cd = .*/cd = 123/' "$config" > "$root/invalid-cwd.toml"
expect_error "field 'cd' must be a string" --config "$root/invalid-cwd.toml" show-policy demo
sed 's/^session.key = "lactl-test:codex.context.demo.id"/session.source = "unsupported"/' "$config" > "$root/invalid-source.toml"
expect_error 'unsupported session source' --config "$root/invalid-source.toml" show-policy demo
sed '/^session.key = "lactl-test:codex.context.demo.id"$/d' "$config" > "$root/missing-key.toml"
expect_error 'must define session.key' --config "$root/missing-key.toml" show-policy demo

# Malformed short aliases and unsuitable handoff paths must fail explicitly.
sed 's/^d = "demo"/d = "unknown-target"/' "$config" > "$root/dangling.toml"
expect_error 'unknown canonical alias' --config "$root/dangling.toml" list-short-aliases
sed 's/^d = "demo"/demo = "demo"/' "$config" > "$root/shadow.toml"
expect_error 'conflicts' --config "$root/shadow.toml" list-short-aliases
sed 's|^handoff_dir.*|handoff_dir = "relative"|' "$config" > "$root/bad-handoff.toml"
expect_error 'absolute' --config "$root/bad-handoff.toml" contact-handoff-dir
rmdir "$handoff"
expect_error 'does not exist' contact-handoff-dir
