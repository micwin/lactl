#!/usr/bin/env bash
# Compare this scenario against the pinned codex-ctl reference.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
source "$SMOKEY_TEST_ROOT/lib/parity.sh"
parity_setup "$0"

# Compare exact wrapper diagnostics and statuses for rejected invocations.
with_extended_policy
record_cli missing-alias open
record_cli unknown-alias open unknown
record_cli disabled-alias open disabled
record_cli unknown-policy show-policy unknown
record_cli missing-policy-target show-policy
record_cli unknown-role open restricted
record_cli missing-project open missing
record_cli missing-project-exec exec missing -- request
record_cli forbidden-extra open d --no-alt-screen
record_cli forbidden-override open extra --sandbox danger-full-access
record_cli git-write-conflict open git-policy
record_cli no-exec exec noexec -- request
record_cli no-prompt exec demo --
record_cli empty-prompt exec demo -- ''
record_cli empty-stdin exec demo --json --stdin < /dev/null
record_cli stdin-extra exec demo --stdin extra
record_cli repeated-json exec demo --json --json -- request
record_cli unknown-binding exec unbound -- request
record_cli takeover-exec --takeover exec demo -- request
record_cli yolo-list --yolo list
record_cli provider-missing --provider
record_cli provider-invalid --provider=missing show-policy demo
record_cli provider-repeated --provider=lab --provider=default show-policy demo
record_cli provider-extra provider-list extra
record_cli missing-config --config "$root/missing.toml" list
record_cli config-no-value --config
record_cli invalid-completion completion powershell
record_cli extra-handoff-arg contact-handoff-dir extra
record_cli delete-alias delete demo
record_cli delete-too-many delete "$original" extra
record_cli new-too-many new one two
record_cli new-reserved new exec
record_cli create-conflict create demo
record_cli import-provider --provider=default create demo "$original"
record_cli ephemeral-empty ephemeral exec --stdin < /dev/null
record_cli ephemeral-conflict ephemeral --yolo --sandbox read-only
record_cli ephemeral-provider-conflict ephemeral exec --provider lab --model other -- request
record_cli ephemeral-missing-directory ephemeral --cd "$root/absent"
CODEX_CTL_VAULTLINE_STORE='bad:store' record_cli invalid-store list-discovered
CODEX_CTL_VAULTLINE_STORE=absent-test-store record_cli missing-store list-discovered
vaultline store seal lactl-test-alt --keep-keys >/dev/null
CODEX_CTL_VAULTLINE_STORE=lactl-test-alt record_cli sealed-store list-discovered

# Compare duplicate errors by cause while retaining exact exit and stdout checks.
# The two TOML implementations format their parser diagnostics differently.
record_toml_duplicate() {
    local name=$1 cause=$2 pattern=$3
    shift 3
    record_cli "$name" "$@"
    if ! grep -Eq '^[1-9][0-9]*$' "$observations/$name.exit" ||
        [[ -s $observations/$name.stdout ]] ||
        ! grep -Eq -- "$pattern" "$observations/$name.stderr"; then
        printf 'Expected %s with a nonzero exit and empty stdout.\n' "$cause" >&2
        cat "$observations/$name.stderr" >&2
        return 1
    fi
    printf '%s\n' "$cause" > "$observations/$name.stderr"
}

# TOML collisions and bad mappings are rejected before use.
cp "$config" "$root/duplicate.toml"
printf '\n[aliases.demo]\nsession.key = "lactl-test:codex.context.other.id"\n' >> "$root/duplicate.toml"
record_toml_duplicate duplicate-canonical 'duplicate canonical alias table' \
    "tomllib\.TOMLDecodeError: Cannot declare \('aliases', 'demo'\) twice|toml: table demo already exists" \
    --config "$root/duplicate.toml" list
sed '/^d = "demo"$/p' "$config" > "$root/duplicate-short.toml"
record_toml_duplicate duplicate-short 'duplicate short alias key' \
    'tomllib\.TOMLDecodeError: Cannot overwrite a value|toml: key d is already defined' \
    --config "$root/duplicate-short.toml" list-short-aliases
sed 's/^d = "demo"/d = "missing-target"/' "$config" > "$root/dangling.toml"
record_cli dangling-short --config "$root/dangling.toml" show-policy d
