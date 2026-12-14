#!/usr/bin/env bash
# Switch real native session formats inside the suite-owned directory.
set -euo pipefail

source "${SMOKEY_TEST_ROOT:?Run the full Smokey suite}/lib/fixture.sh"
setup_fixture "$0"
fixtures="$SMOKEY_TEST_ROOT/120-harness/fixtures"
for tool in jq sha256sum base64 opencode pi; do
    command -v "$tool" >/dev/null || { printf 'Missing harness test command: %s\n' "$tool" >&2; exit 1; }
done
mkdir -p "$root/source"
sed "s|@PROJECT@|$project|g" "$fixtures/codex-rollout.jsonl" > "$root/source/codex-rollout.jsonl"
source_rollout="$root/source/codex-rollout.jsonl"
source_digest=$(sha256sum < "$source_rollout")
cp "$fixtures/AGENTS.fixture.md" "$project/AGENTS.md"
sed "s|@PROJECT@|$project|g" "$fixtures/codex-tool-rollout.jsonl" > "$root/source/codex-tool-rollout.jsonl"
sed -i 's/00000000-0000-4000-8000-000000000011/00000000-0000-4000-8000-000000000022/' "$root/source/codex-tool-rollout.jsonl"

# The old global directory and original identity remain external and untouched.
run harness show demo
grep -Fxq 'Managed: false' "$root/out"
expect_error 'danger-full-access / never' harness switch demo --harness pi --source "$source_rollout"
sed -i 's/sandbox = "workspace-write"/sandbox = "danger-full-access"/' "$config"
cat "$fixtures/mcp.fixture.toml" >> "$config"
expect_error 'requires --source PATH' harness switch demo --harness pi
expect_error 'unknown harness' harness switch demo --harness fictional
expect_error 'original session retained' harness switch demo --harness pi --source "$root/source/codex-tool-rollout.jsonl"
sed "s|@PROJECT@|$root/incorrect|g" "$fixtures/codex-rollout.jsonl" > "$root/source/wrong.jsonl"
expect_error 'does not match the stored identity' harness switch demo --harness pi --source "$root/source/wrong.jsonl"

# Take a checked-in image and PDF through native OpenCode, Pi and Codex files.
run harness switch demo --harness opencode --source "$source_rollout"
grep -Fq 'verified 3 portable turns' "$root/out"
state_path=$(find "$XDG_STATE_HOME/lactl/harness" -name current.json -print)
test -f "$state_path"
managed_dir=${state_path%/*}
runtime() { printf '%s/generations/%s\n' "$managed_dir" "$(jq -er .generation "$state_path")"; }
binding() { vaultline secret get lactl-test:codex.context.demo.id; }
assets_match() {
    local home=$1 digest
    digest=$(sha256sum < "$fixtures/pixel.png" | cut -d' ' -f1)
    cmp "$fixtures/pixel.png" "$home/attachments/$digest.png"
    digest=$(sha256sum < "$fixtures/notes.pdf" | cut -d' ' -f1)
    cmp "$fixtures/notes.pdf" "$home/attachments/$digest.pdf"
}

open_home=$(runtime)
test -f "$open_home/opencode.db"
cmp "$source_rollout" "$open_home/source.snapshot"
jq -e '.mcp.local_docs.command == ["fixture-mcp","--readonly","path with spaces"] and .mcp.remote_docs.enabled == false' "$open_home/opencode.json" >/dev/null
(cd "$project" && OPENCODE_CONFIG="$open_home/opencode.json" OPENCODE_DB="$open_home/opencode.db" \
    OPENCODE_DISABLE_MODELS_FETCH=true XDG_CONFIG_HOME="$open_home/xdg/config" \
    XDG_DATA_HOME="$open_home/xdg/data" XDG_CACHE_HOME="$open_home/xdg/cache" \
    XDG_STATE_HOME="$open_home/xdg/state" timeout 10 opencode mcp list --pure) > "$root/opencode-mcp"
grep -Eq 'local_docs.*disabled' "$root/opencode-mcp"
grep -Eq 'remote_docs.*disabled' "$root/opencode-mcp"
run harness check demo
assets_match "$open_home"
test "$(binding)" = "$original"

run harness switch demo --harness pi
pi_home=$(runtime)
test "$pi_home" != "$open_home"
test -f "$open_home/opencode.db"
test ! -e "$pi_home/opencode.db"
jq -e '.mcpServers.local_docs.args[1] == "path with spaces" and .mcpServers.remote_docs.enabled == false' "$pi_home/pi/mcp.json" >/dev/null
(cd "$project" && PI_OFFLINE=1 PI_TELEMETRY=0 PI_CODING_AGENT_DIR="$pi_home/pi" timeout 10 pi mcp list) > "$root/pi-mcp"
grep -Eq 'local_docs.*disabled' "$root/pi-mcp"
grep -Eq 'remote_docs.*disabled' "$root/pi-mcp"
assets_match "$pi_home"
PI_OFFLINE=1 PI_TELEMETRY=0 PI_CODING_AGENT_DIR="$pi_home/pi" timeout 20 pi --export "$pi_home/pi/sessions/$original.jsonl" "$root/pi.html" > "$root/pi-export.log" 2>&1
sed -n 's|.*<script id="session-data" type="application/json">\([^<]*\)</script>.*|\1|p' "$root/pi.html" | base64 --decode > "$root/pi-export.json"
jq -e 'any(.entries[]?.message.content[]?; .text == "Continue with the second turn.")' "$root/pi-export.json" >/dev/null
run harness check demo
test "$(binding)" = "$original"

run harness switch demo --harness codex
codex_home=$(runtime)
assets_match "$codex_home"
grep -Fq 'fixture-mcp' "$codex_home/codex/config.toml"
CODEX_HOME="$codex_home/codex" timeout 10 codex mcp list > "$root/codex-mcp"
grep -Eq 'local_docs.*disabled' "$root/codex-mcp"
grep -Eq 'remote_docs.*disabled' "$root/codex-mcp"
{
    printf '%s\n' '{"id":1,"method":"initialize","params":{"clientInfo":{"name":"lactl-fixture","version":"0.1.0"}}}'
    printf '%s\n' '{"method":"initialized"}'
    printf '{"id":2,"method":"thread/read","params":{"threadId":"%s","includeTurns":false}}\n' "$original"
    sleep 2
} | CODEX_HOME="$codex_home/codex" timeout 10 codex app-server --listen stdio:// > "$root/codex-thread.jsonl" 2> "$root/codex-server.log"
jq -es --arg id "$original" --arg cwd "$project" 'any(.[]; .id == 2 and .result.thread.id == $id and .result.thread.cwd == $cwd)' "$root/codex-thread.jsonl" >/dev/null
run harness check demo
test "$(binding)" = "$original"
run harness switch demo --harness opencode
assets_match "$(runtime)"
run harness check demo
test "$(binding)" = "$original"
test "$(sha256sum < "$source_rollout")" = "$source_digest"
cmp "$fixtures/AGENTS.fixture.md" "$project/AGENTS.md"

# A failed switch cannot alter the current manifest or Vaultline binding.
before=$(sha256sum < "$state_path")
asset_digest=$(sha256sum < "$fixtures/notes.pdf" | cut -d' ' -f1)
asset_path="$(runtime)/attachments/$asset_digest.pdf"
printf 'tampered\n' > "$asset_path"
expect_error 'attachment checksum mismatch' harness switch demo --harness codex
expect_error 'attachment checksum mismatch' open demo
cp "$fixtures/notes.pdf" "$asset_path"
run harness check demo
expect_error 'first adoption' harness switch demo --harness codex --source "$source_rollout"
expect_error 'explicit switch' --harness pi open demo
test "$(sha256sum < "$state_path")" = "$before"
test "$(binding)" = "$original"
# Complete the directed matrix using the same real image/PDF history.
for harness in codex pi opencode; do
    run harness switch demo --harness "$harness"
    run harness check demo
    assets_match "$(runtime)"
    test "$(binding)" = "$original"
done
test -z "$(find "$CODEX_HOME" -type f -print -quit)"
echo 'Native harness round trips, attachments, configuration and stable binding verified.'
