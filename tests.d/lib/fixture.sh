# Shared process isolation, real service setup, and CLI assertion helpers.

setup_fixture() {
    local script=$1
    if [[ -z ${LACTL_CASE_ROOT:-} ]]; then
        local case_root="${LACTL_FIXTURE_ROOT:?Run the full Smokey suite}/${SMOKEY_TEST_DIR##*/}"
        mkdir -p "$case_root"
        exec env -i HOME="$case_root/home" PATH="$PATH" TMPDIR="$case_root/tmp" \
            CODEX_HOME="$case_root/codex" XDG_CONFIG_HOME="$case_root/config" \
            XDG_DATA_HOME="$case_root/data" XDG_CACHE_HOME="$case_root/cache" \
            XDG_STATE_HOME="$case_root/state" XDG_RUNTIME_DIR="$case_root/runtime" \
            LACTL_CASE_ROOT="$case_root" SMOKEY_TEST_ROOT="${SMOKEY_TEST_ROOT:?}" \
            TEST_BINARY="${TEST_BINARY:?}" \
            unshare --user --map-root-user --net bash "$script"
    fi

    root=$LACTL_CASE_ROOT
    binary=${TEST_BINARY:?}
    export CODEX_CTL_VAULTLINE_STORE=lactl-test
    assets="$SMOKEY_TEST_ROOT/000-fixture"
    trap 'printf "%s:%s: CLI assertion failed\n" "${BASH_SOURCE[0]}" "$LINENO" >&2' ERR
    project="$root/project with spaces/demo"
    handoff="$root/gatehouse/specialists"
    original=00000000-0000-4000-8000-000000000011
    alternate=00000000-0000-4000-8000-000000000022
    mkdir -p "$project" "$handoff" "$HOME" "$TMPDIR" "$CODEX_HOME" "$XDG_CONFIG_HOME/codex-ctl"
    mkdir -m 700 -p "$XDG_RUNTIME_DIR"
    sed -e "s|@PROJECT@|$project|g" -e "s|@HANDOFF@|$handoff|g" \
        "$assets/sessions.toml" > "$XDG_CONFIG_HOME/codex-ctl/sessions.toml"
    config="$XDG_CONFIG_HOME/codex-ctl/sessions.toml"
    cd "$root"

    # Use the standard Vaultline endpoint inside the namespace.
    ip link set lo up
    vaultline daemon --store-dir "$root/default-store" --config-file "$XDG_CONFIG_HOME/vaultline/stores.json" \
        --daemon-config-file "$root/daemon.json" > "$root/vaultline.log" 2>&1 &
    daemon_pid=$!
    trap 'kill "$daemon_pid" 2>/dev/null || true; wait "$daemon_pid" 2>/dev/null || true' EXIT
    for ((attempt=0; attempt<50; attempt++)); do
        if vaultline health >/dev/null 2>&1; then break; fi
        if ! kill -0 "$daemon_pid" 2>/dev/null; then break; fi
        sleep 0.1
    done
    if ! vaultline health >/dev/null 2>&1; then
        echo 'Isolated Vaultline daemon did not become ready.' >&2
        exit 1
    fi
    vaultline store init lactl-test "$root/lactl-test-store" >/dev/null
    vaultline store init lactl-test-alt "$root/lactl-test-alt-store" >/dev/null
    vaultline secret set lactl-test:codex.context.demo.id --value "$original" >/dev/null
    vaultline secret set lactl-test:codex.context.discovered.id --value "$original" >/dev/null
    vaultline secret set lactl-test-alt:codex.context.demo.id --value "$alternate" >/dev/null
    vaultline secret set lactl-test-alt:codex.context.alt-only.id --value "$alternate" >/dev/null
}

invoke() {
    timeout 15 "$binary" "$@" > "$root/out" 2> "$root/err"
}
run() {
    invoke "$@" || { cat "$root/err" >&2; echo "Unexpected failure: $*" >&2; exit 1; }
}
reject() {
    local code=0
    invoke "$@" || code=$?
    if (( code == 0 || code == 124 )); then
        echo "Expected a bounded command error: $*" >&2
        exit 1
    fi
}

expect_error() {
    local message=$1
    shift
    reject "$@"
    if ! grep -Fiq -- "$message" "$root/err" "$root/out"; then
        printf 'Expected diagnostic %q for %s\n' "$message" "$*" >&2
        cat "$root/err" >&2
        return 1
    fi
}

# Inspect the real process launch, independently of the Codex response.
observe_codex() {
    local native_command=$1 code=0
    shift
    timeout 15 strace -f -qq -s 4096 -e trace=execve -o "$root/exec.trace" \
        "$binary" "$@" > "$root/out" 2> "$root/err" || code=$?
    if (( code == 124 )); then
        printf 'Timed out before the observed command finished: %s\n' "$*" >&2
        return 1
    fi
    grep -E 'execve\("[^"]*/codex", .* = 0$' "$root/exec.trace" > "$root/codex-launches"
    grep -Fq "\"$native_command\"" "$root/codex-launches"
}

with_extended_policy() {
    sed "s|@PROJECT@|$project|g" "$assets/extended.toml" >> "$config"
}
