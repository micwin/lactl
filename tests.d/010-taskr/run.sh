#!/usr/bin/env bash
# Verify that the repository's Taskr worktree is valid.
set -euo pipefail
cd "${SMOKEY_TEST_ROOT:?}/.."
exec taskr doctor
