#!/usr/bin/env bash
# Delete only the suite-owned fixtures.
set -euo pipefail
rm -rf -- "${SMOKEY_STATE_DIR:?}/lactl-fixture"
