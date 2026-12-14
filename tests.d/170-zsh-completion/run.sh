#!/usr/bin/env bash
# Verify candidate generation with the real lactl configuration reader.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"
command -v zsh >/dev/null
run completion zsh
grep -Fxq '#compdef lactl' "$root/out"
zsh -f -c '
    local -a words
    words=("$TEST_BINARY" open "")
    CURRENT=3
    compadd() {
        [[ $1 == -- ]] || return 1
        shift
        print -rl -- "$@"
    }
    complete_lactl() { source "$1"; }
    complete_lactl "$1"
' zsh "$root/out" > "$root/candidates"
printf '%s\n' demo d | cmp - "$root/candidates"
