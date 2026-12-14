#!/usr/bin/env bash
# Check imports, provisioning preflight and deletion errors.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"

# Explicit import supports a directory-derived alias and quoted workspace paths.
mkdir -p "$root/nested folder/imported"
run create "$root/nested folder/imported" "$alternate"
run show-policy imported
grep -Fxq "cd: $root/nested folder/imported" "$root/out"
grep -Fxq 'sandbox: workspace-write' "$root/out"
test "$(vaultline secret get lactl-test:codex.context.imported.id)" = "$alternate"
expect_error 'already exists' create imported
expect_error 'at most two arguments' create demo "$original" extra
expect_error 'cannot be combined' --provider default create demo "$original"
expect_error 'unknown codex-ctl alias' create unknown "$original"

# Preflight cases must not touch the runtime policy, project or bindings.
cp "$config" "$root/preflight.toml"
mkdir -p "$root/other/demo"
printf 'existing data\n' > "$root/existing-file"
ln -s "$project" "$root/symlink"
expect_error 'usage' new
expect_error 'usage' new one two
expect_error 'already exists' new "$root/other/demo"
expect_error 'already exists' new d
expect_error 'reserved' new exec
expect_error 'reserved' new .hidden
expect_error 'not a directory' new existing-file
expect_error 'symlink' new symlink
expect_error 'binding already exists' new discovered
mkdir -p "$XDG_DATA_HOME/jeff/specialists"
printf '{}\n' > "$XDG_DATA_HOME/jeff/specialists/registered.json"
expect_error 'registry entry already exists' new registered
test "$(cat "$XDG_DATA_HOME/jeff/specialists/registered.json")" = '{}'
test "$(cat "$root/existing-file")" = 'existing data'
cmp "$config" "$root/preflight.toml"
test ! -e "$root/discovered"
test ! -e "$XDG_DATA_HOME/jeff/specialists/discovered.json"
expect_error 'explicit session UUID' delete
expect_error 'explicit session UUID' delete demo
expect_error 'explicit session UUID' delete "$original" extra
observe_codex delete delete "$original"
grep -Fq "\"--force\", \"$original\"" "$root/codex-launches"
test "$(vaultline secret get lactl-test:codex.context.demo.id)" = "$original"
