#!/usr/bin/env bash
# Check prerequisites and prepare the isolated CLI fixture once per suite.
set -euo pipefail

export LACTL_FIXTURE_ROOT="${SMOKEY_STATE_DIR:?}/lactl-fixture"

# Check suite tools before creating files.
missing=()
for tool in bash cat cmp codex cp diff dirname env find grep ip ln mkdir mktemp readlink realpath rm rmdir sed sha256sum sleep sort strace taskr timeout unshare vaultline; do
    type -P "$tool" >/dev/null || missing+=("$tool")
done
if (( ${#missing[@]} )); then
    printf 'Missing required command: %s\n' "${missing[@]}" >&2
    exit 1
fi

# Ensure the fixture has private loopback and its own process table for takeover.
if ! unshare --user --map-root-user --net --pid --mount-proc --kill-child ip link set lo up; then
    echo "The suite requires unprivileged user, network and PID namespaces." >&2
    exit 1
fi

# Verify the installed reference without copying its executable or modules.
reference=$(type -P "${LACTL_CODEX_CTL_REFERENCE:?}") || {
    printf 'Reference executable not found: %s\n' "$LACTL_CODEX_CTL_REFERENCE" >&2
    exit 1
}
export LACTL_REFERENCE_BINARY="$(readlink -f -- "$reference")"
reference_dir=$(dirname "$LACTL_REFERENCE_BINARY")
if [[ $LACTL_REFERENCE_BINARY != "$reference_dir/codex-ctl" ]]; then
    echo 'The reference must resolve to the pinned codex-ctl launcher.' >&2
    exit 1
fi
if ! (cd "$reference_dir" && sha256sum --quiet --strict -c "${SMOKEY_TEST_DIR:?}/reference/SHA256SUMS"); then
    echo 'Reference differs from the pinned codex-ctl assets. Select the matching checkout via LACTL_CODEX_CTL_REFERENCE.' >&2
    exit 1
fi

requested_binary="${TEST_BINARY:-$LACTL_REFERENCE_BINARY}"
binary=$(type -P "$requested_binary") || {
    printf 'Test executable not found: %s\n' "$requested_binary" >&2
    exit 1
}
export TEST_BINARY="$(realpath -s -- "$binary")"

smokey_env_save LACTL_FIXTURE_ROOT
smokey_env_save LACTL_REFERENCE_BINARY
smokey_env_save TEST_BINARY
