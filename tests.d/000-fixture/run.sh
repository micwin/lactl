#!/usr/bin/env bash
# Check prerequisites and prepare the isolated CLI fixture once per suite.
set -euo pipefail

assets="${SMOKEY_TEST_DIR:?Run the full Smokey suite}"
export LACTL_FIXTURE_ROOT="${SMOKEY_STATE_DIR:?}/lactl-fixture"
root=$LACTL_FIXTURE_ROOT

# Check suite tools before creating files.
missing=()
for tool in bash cat codex env grep ip mkdir realpath rm sed sleep taskr timeout unshare vaultline; do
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

# Stage policy and private filesystem paths for the real programs.
project="$root/project with spaces/demo"
handoff="$root/gatehouse/specialists"
mkdir -p "$project" "$handoff" "$root"/{home,tmp,codex} "$root/config/codex-ctl"
mkdir -m 700 -p "$root/runtime"
sed -e "s|@PROJECT@|$project|g" -e "s|@HANDOFF@|$handoff|g" \
    "$assets/sessions.toml" > "$root/config/codex-ctl/sessions.toml"

smokey_env_save LACTL_FIXTURE_ROOT
smokey_env_save TEST_BINARY
