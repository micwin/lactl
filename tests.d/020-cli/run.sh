#!/usr/bin/env bash
# Keep the real Vaultline daemon and Codex process on private loopback.
set -euo pipefail

root="${LACTL_FIXTURE_ROOT:?Run the full Smokey suite}"
exec env -i HOME="$root/home" PATH="$PATH" TMPDIR="$root/tmp" \
    CODEX_HOME="$root/codex" XDG_CONFIG_HOME="$root/config" \
    XDG_DATA_HOME="$root/data" XDG_CACHE_HOME="$root/cache" \
    XDG_STATE_HOME="$root/state" XDG_RUNTIME_DIR="$root/runtime" \
    unshare --user --map-root-user --net bash "${SMOKEY_TEST_DIR:?}/check.sh" "$root" "${TEST_BINARY:?}"
