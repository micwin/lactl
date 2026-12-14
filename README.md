# lactl

Build the binary with `./build.sh`. The output is `dist/lactl`.
Run `./build.sh --install` to build and install it to `~/.local/bin/lactl`
as the current user. Set `LACTL_INSTALL_DIR` to use another directory.

Run `lactl help` for the lactl command overview. `lactl --help` and `-h`
retain the original codex-ctl help output for compatibility.

`lactl skill` prints a complete Agent Skill document on stdout. Redirect
its output to `SKILL.md` in the desired `lactl` skill directory.

`lactl status` shows the version, the effective configuration directory, the
number of enabled canonical aliases, and the Vaultline stores, executable and
version. The count excludes short aliases and disabled aliases. Status runs
only the local `vaultline version` command and works without the daemon.
Use `lactl status --json` for JSON output. Unavailable executable or version
details are represented by `null`.

The default session configuration is
`${XDG_CONFIG_HOME:-$HOME/.config}/lactl/sessions.toml`. When that file is
absent, lactl can use an existing `codex-ctl/sessions.toml` in the same XDG
config directory. `--config PATH` and `CODEX_CTL_CONFIG` still override the
default. To share the migrated configuration with codex-ctl, move its config
directory to `lactl` and leave a relative `codex-ctl -> lactl` symlink. Existing
Vaultline keys and persistent session bindings require no migration.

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

## Specialist harnesses

See [Specialist harnesses](docs/harness.md) for managed Codex, OpenCode and Pi provisioning, switching, portable MCP and recovery data.

## Jeff launcher integration

Jeff can invoke `lactl exec ALIAS -- PROMPT`, `lactl list`,
`lactl list-short-aliases`, `lactl show-policy ALIAS` and
`lactl contact-handoff-dir` using the existing output formats.
Keep the caller role and explicit config override when replacing the
executable. Configured canonical and short aliases take precedence over
local directories with the same name. Use an explicit directory path to
request directory-based resolution.

For native Codex sessions, the launcher cutover uses the existing Vaultline
bindings and Codex home. Keep existing Jeff registry transport labels
until Jeff's readers and writers are ready to change together. Historical
`codex-resume` configuration is never imported as a side effect of a command.

For Zsh completion, add the following after `compinit` or Oh My Zsh startup.
`lactl open <Tab>` lists enabled canonical aliases and short aliases.

```zsh
_lactl() { eval "$(lactl completion zsh)" }
compdef _lactl lactl
```
