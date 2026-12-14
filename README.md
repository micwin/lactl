# lactl

Build the binary with `./build.sh`. The output is `dist/lactl`.
Run `./build.sh --install` to build and install it to `~/.local/bin/lactl`
as the current user. Set `LACTL_INSTALL_DIR` to use another directory.

`lactl version` and `lactl --version` report the lactl version. The first
version is `0.1.0` because codex-ctl has no published semantic version. The
exact compatibility reference is recorded in
[`tests.d/000-fixture/reference/SHA256SUMS`](tests.d/000-fixture/reference/SHA256SUMS).

Run the full Smokey suite from the project root:

```sh
smokey --tests-dir tests.d
```

The suite runs the installed `codex-ctl` directly by default. To test a different
executable, set `TEST_BINARY` to an absolute path or a command on PATH. The
reference default lives in `tests.d/env.preseed`.

```sh
TEST_BINARY=/absolute/path/to/lactl smokey --tests-dir tests.d
```

Run cases through Smokey so they receive the suite environment and managed state.
The CLI checks use installed Codex and Vaultline with private loopback, a
temporary Codex home, and temporary Vaultline stores. Setup checks the tools
and Linux namespace support before running the suite.
