# lactl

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
