#!/usr/bin/env bash
# Build the local lactl binary and optionally install it for the current user.
set -euo pipefail

usage() {
    printf '%s\n' 'Usage: ./build.sh [--install]' \
        'Build dist/lactl. With --install, also install to ${LACTL_INSTALL_DIR:-$HOME/.local/bin}/lactl.'
}

install_requested=false
case "$#:${1:-}" in
    0:) ;;
    1:--install) install_requested=true ;;
    1:--help|1:-h) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
esac

project_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
binary="$project_dir/dist/lactl"
cd -- "$project_dir"
mkdir -p -- dist
go build -o "$binary" ./cmd/lactl
printf 'Built %s\n' "$binary"

if "$install_requested"; then
    install_dir="${LACTL_INSTALL_DIR:-${HOME:?}/.local/bin}"
    mkdir -p -- "$install_dir"
    install -m 0755 -T -- "$binary" "$install_dir/lactl"
    printf 'Installed %s\n' "$install_dir/lactl"
fi
