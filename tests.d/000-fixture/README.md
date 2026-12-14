# CLI fixtures

Run `smokey --tests-dir tests.d` from the project root. Smokey continues after
individual case failures by default and reports them at the end. Add
`--fail-fast` only when you want the first failed case to stop the suite.

`TEST_BINARY` selects the executable directly and defaults to
`LACTL_CODEX_CTL_REFERENCE` (installed `codex-ctl` on PATH). Every case runs the
same assertions regardless of executable name.

Each numbered case defines its own commands and assertions in its `run.sh`.
`tests.d/lib/fixture.sh` provides the shared environment, Vaultline setup,
and command helpers.

The suite requires installed Codex and Vaultline executables and permission to
create an unprivileged Linux user and network namespace. Each CLI case starts a
real Vaultline daemon on private loopback, with separate test stores and an empty
Codex home under Smokey state. It exercises offline operations, including native
error paths. Successful model-backed session creation, interactive sessions and
noninteractive inference require a separate authenticated acceptance environment.

The fixture creates `lactl-test` and `lactl-test-alt`. It sets
`CODEX_CTL_VAULTLINE_STORE=lactl-test` for CLI calls by default, and the fixture
TOML also uses `lactl-test`-qualified session keys.
