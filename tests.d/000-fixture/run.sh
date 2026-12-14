#!/usr/bin/env bash
# Check prerequisites and prepare the isolated CLI fixture once per suite.
set -euo pipefail

export LACTL_FIXTURE_ROOT="${SMOKEY_STATE_DIR:?}/lactl-fixture"

# Check suite tools before creating files.
missing=()
for tool in bash cat cmp codex cp env find grep ip ln mkdir realpath rm rmdir sed sleep strace taskr timeout unshare vaultline; do
    type -P "$tool" >/dev/null || missing+=("$tool")
done
if (( ${#missing[@]} )); then
    printf 'Missing required command: %s\n' "${missing[@]}" >&2
    exit 1
fi

# Ensure Vaultline can use its default port on a private loopback.
if ! unshare --user --map-root-user --net ip link set lo up; then
    echo "The suite requires an unprivileged user and network namespace." >&2
    exit 1
fi

# Resolve the configured executable or use the installed reference in place.
requested_binary="${TEST_BINARY:-${LACTL_CODEX_CTL_REFERENCE:?}}"
binary=$(type -P "$requested_binary") || {
    printf "Test executable not found: %s\n" "$requested_binary" >&2
    exit 1
}
export TEST_BINARY="$(realpath -s -- "$binary")"

smokey_env_save LACTL_FIXTURE_ROOT
smokey_env_save TEST_BINARY
