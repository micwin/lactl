# Smokey command coverage

Run the full suite from the repository root with `smokey --tests-dir tests.d`.
Set `TEST_BINARY` to select the executable under test. By default the suite
uses the installed `codex-ctl` reference. Smokey continues after case failures
by default. Use `--fail-fast` to stop after the first failed case.

| Command | Test cases | Coverage |
| --- | --- | --- |
| `--help`, `-h`, `new --help` | [020](020-cli/run.sh), [030](030-inspection/run.sh) | Help output and the `new` usage line. |
| `list`, `--list` | [020](020-cli/run.sh), [030](030-inspection/run.sh) | Exact enabled alias list, alternate config, missing or malformed TOML, and listing while the test store is sealed. |
| `list-short-aliases`, `--list-short-aliases` | [020](020-cli/run.sh), [030](030-inspection/run.sh) | Short alias mapping, unknown target, duplicate declarations and canonical-name collision. |
| `list-discovered`, `--list-discovered` | [020](020-cli/run.sh), [060](060-ephemeral/run.sh), [070](070-stores/run.sh) | Exact results in both test stores, sealed and invalid store handling, and the same discovered keys after an ephemeral launch failure. |
| `provider-list`, `--provider-list` | [020](020-cli/run.sh), [030](030-inspection/run.sh) | Default and configured provider listing, and rejection of extra arguments. |
| `show-policy`, `--show-policy` | [020](020-cli/run.sh), [030](030-inspection/run.sh), [040](040-launch/run.sh), [050](050-provision/run.sh), [070](070-stores/run.sh) | Alias resolution, cwd and sandbox, config and provider selection, argument and alias errors, caller-role policy, imported directory policy, store selection, duplicate declarations and invalid alias fields. |
| `contact-handoff-dir` | [020](020-cli/run.sh), [030](030-inspection/run.sh) | Configured path, missing directory, relative path and extra arguments. |
| `open`, direct target | [020](020-cli/run.sh), [040](040-launch/run.sh) | Canonical, short, directory and qualified targets, caller restrictions, extra arguments, invalid paths, sandbox policy, override options and the session ID handed to the native process. |
| `exec` | [020](020-cli/run.sh), [040](040-launch/run.sh) | Prompt arguments and stdin, JSON option, invalid and empty prompts, disabled exec, missing bindings and the exact session ID and prompt handed to the native process. |
| `create` | [020](020-cli/run.sh), [050](050-provision/run.sh) | Explicit imports, directory-derived policy, binding verification in both test stores, existing binding protection and invalid arguments. |
| `new` | [030](030-inspection/run.sh), [050](050-provision/run.sh) | Help and preflight errors for invalid input, alias and binding collisions, existing files, symlinks and registry conflicts. |
| `delete` | [020](020-cli/run.sh), [050](050-provision/run.sh) | UUID requirement, extra arguments, the forwarded UUID and force flag and preservation of its Vaultline binding. |
| `ephemeral`, `ephemeral exec` | [060](060-ephemeral/run.sh) | Prompt and option validation, conflicting policies, invalid cwd, process arguments and removal of the temporary runtime. |
| `completion` | [020](020-cli/run.sh), [030](030-inspection/run.sh) | Bash, Zsh and Fish output and rejection of an unsupported shell. |

[000-fixture](000-fixture/README.md) validates prerequisites.
[010-taskr](010-taskr/run.sh) validates the Taskr workspace.
[999-cleanup](999-cleanup/run.sh) removes suite-owned fixtures. CLI checks use real local
Codex and Vaultline with private loopback and temporary test stores. Successful
model-backed sessions and interactive TUI behavior require a separate acceptance run.
Launch checks observe the real Codex process arguments with `strace`. They do not
assert Codex or harness error text.

## Reference comparisons

The setup verifies the installed reference against
[`000-fixture/reference/SHA256SUMS`](000-fixture/reference/SHA256SUMS).
`LACTL_CODEX_CTL_REFERENCE` can point to another installation with matching
assets. The suite uses both executables in place. If `TEST_BINARY` is unset,
it runs the reference on both sides to check the comparison itself.

| Case | Compares |
| --- | --- |
| [080-parity-inspection](080-parity-inspection/run.sh) | Exit status and exact stdout and stderr for help, lists, policy, alternate configuration, provider selection and completions. |
| [090-parity-errors](090-parity-errors/run.sh) | Exit status and exact diagnostics for rejected input, alias and configuration errors, invalid policy and unavailable stores. |
| [100-parity-state](100-parity-state/run.sh) | TOML, test binding contents and visible filesystem state after imports, store overrides and rejected mutations. |
| [110-parity-launch](110-parity-launch/run.sh) | Real Codex executable and arguments for configured launches, resume, exec, delete and ephemeral modes, plus post-launch state. |

Each side gets a fresh filesystem fixture and a real private Vaultline daemon.
The comparator replaces each side's temporary root with `@FIXTURE@` and removes
process IDs and environment counts from trace records. The duplicate canonical
alias table and duplicate short alias key cases compare the parser error cause,
require empty stdout and still compare the exact nonzero exit status. Other
output stays exact.
The launch case compares the wrapper's handoff to Codex independently of native
errors or model responses.

To inspect both recordings after a mismatch, use Smokey's `--preserve`.
The recordings use synthetic session IDs and test stores only.

- `120-harness` covers explicit switching, native transcript formats, binary attachments, portable MCP, stable Vaultline identity and rollback on unsupported inputs.
- `130-harness-lifecycle` covers new/create/init, identity separation, repeat provisioning, same-target switch and writer exclusion.
- `140-harness-lock` covers short aliases, policy edits, permissions, idempotency, and rejection before harness staging.
- `150-jeff-launcher` checks Jeff command contracts, exact alias precedence, native resume, handoff policy, and read-only shared config discovery.
- `160-harness-identity-lock` checks identity-wide pins through shared and distinct keys, caller permissions, protected imports, and independent pin removal.
