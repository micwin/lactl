# Exercise the CLI against an actual Vaultline daemon in the suite namespace.
set -euo pipefail
trap 'printf "CLI assertion failed at line %s\n" "$LINENO" >&2' ERR

root=$1
binary=$2
project="$root/project with spaces/demo"
handoff="$root/gatehouse/specialists"
original=00000000-0000-4000-8000-000000000011
alternate=00000000-0000-4000-8000-000000000022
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
vaultline store init ai "$root/ai-store" >/dev/null
vaultline store init alternate "$root/alternate-store" >/dev/null
vaultline secret set ai:codex.context.demo.id --value "$original" >/dev/null
vaultline secret set ai:codex.context.discovered.id --value "$original" >/dev/null
vaultline secret set alternate:codex.context.demo.id --value "$alternate" >/dev/null
vaultline secret set alternate:codex.context.alt-only.id --value "$alternate" >/dev/null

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

# These public commands require neither a model nor account credentials.
run --help
grep -Fq 'Usage:' "$root/out"
run list
test "$(cat "$root/out")" = demo
run list-short-aliases
grep -Fq demo "$root/out"
run --show-policy d
for line in 'alias: demo' "cd: $project" 'sandbox: workspace-write' 'approval: never'; do
    grep -Fxq "$line" "$root/out"
done
run contact-handoff-dir
test "$(cat "$root/out")" = "$handoff"
run provider-list
for shell in bash zsh fish; do
    run completion "$shell"
    grep -Fq completion "$root/out"
done
reject exec demo
reject open disabled
reject open discovered
reject delete demo
reject create demo

# Exercise genuine discovery, seal behavior and binding writes in both stores.
run list-discovered
test "$(cat "$root/out")" = $'demo\ndiscovered'
vaultline store seal ai --keep-keys >/dev/null
reject list-discovered
grep -Fq "store 'ai' is sealed" "$root/err"
run list
test "$(cat "$root/out")" = demo
vaultline store unseal ai >/dev/null
run create demo "$original"
test "$(vaultline secret get ai:codex.context.demo.id)" = "$original"

export CODEX_CTL_VAULTLINE_STORE=alternate
run list-discovered
test "$(cat "$root/out")" = $'alt-only\ndemo'
run --show-policy demo
grep -Fxq 'session_key: alternate:codex.context.demo.id' "$root/out"
vaultline secret delete alternate:codex.context.demo.id >/dev/null
reject exec demo -- 'This session is absent.'
grep -Fq 'alternate:codex.context.demo.id' "$root/err"
run create demo "$alternate"
test "$(vaultline secret get alternate:codex.context.demo.id)" = "$alternate"
test "$(vaultline secret get ai:codex.context.demo.id)" = "$original"
unset CODEX_CTL_VAULTLINE_STORE

# Exercise a real offline Codex invocation through the wrapper's delete path.
# The placeholder identity has no thread in our empty CODEX_HOME.
codex --version
reject delete "$original"
grep -Ei 'failed to delete session|not found|no (saved |local )?(session|thread)|does not exist' "$root/err" >/dev/null
echo 'CLI contract passed with real Vaultline and Codex'
