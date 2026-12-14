# CLI fixtures

Run `smokey --tests-dir tests.d` from the project root. `TEST_BINARY` selects
the executable directly and defaults to `LACTL_CODEX_CTL_REFERENCE` (installed
`codex-ctl` on PATH).

The suite requires installed Codex and Vaultline executables and permission to
create an unprivileged Linux user and network namespace. The CLI case runs a
real Vaultline daemon on private loopback, with test stores and an empty Codex
home under Smokey state. It exercises offline operations with these programs.
Successful model-backed session creation and resume require a separate
authenticated acceptance environment.
