package main

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// The initial port retains the public help and completion text of codex-ctl.
//
//go:embed *.txt AGENTS.md index.md lactl-skill.md
var assets embed.FS

type cliError struct {
	code    int
	message string
}

func (e cliError) Error() string { return e.message }
func fail(code int, format string, args ...any) error {
	return cliError{code, fmt.Sprintf(format, args...)}
}
func invalid(format string, args ...any) error { return fail(1, "Error: "+format, args...) }

type app struct {
	config, defaultPath, legacyPath, caller, store, provider string
	yolo, takeover                                           bool
	harness                                                  harness
}

func env(name, fallback string) string {
	if s := os.Getenv(name); s != "" {
		return s
	}
	return fallback
}
func newApp() *app {
	home, _ := os.UserHomeDir()
	base := env("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	def := filepath.Join(base, "lactl", "sessions.toml")
	previous := filepath.Join(base, "codex-ctl", "sessions.toml")
	// Existing installations can keep using their old policy until it is moved.
	// An unreadable or dangling new config should report its own error.
	if _, err := os.Lstat(def); os.IsNotExist(err) {
		if _, previousErr := os.Lstat(previous); previousErr == nil {
			def = previous
		}
	}
	return &app{config: env("CODEX_CTL_CONFIG", def), defaultPath: def, legacyPath: filepath.Join(base, "codex-resume", "sessions.toml"), caller: env("CODEX_CTL_CALLER_ROLE", "human"), store: os.Getenv("CODEX_CTL_VAULTLINE_STORE")}
}
func (a *app) usage() string {
	raw, _ := assets.ReadFile("help.txt")
	return strings.ReplaceAll(string(raw), "${CONFIG_PATH}", a.config)
}
func (a *app) usageError() error { return fail(1, "%s", strings.TrimSuffix(a.usage(), "\n")) }
func (a *app) discoveryStore() string {
	if a.store != "" {
		return a.store
	}
	return "ai"
}
func (a *app) providerOption(value string, equal bool) error {
	if equal && (value == "" || a.provider != "") {
		return invalid("empty or duplicate --provider selection.")
	}
	if value == "" || strings.HasPrefix(value, "-") {
		return invalid("--provider requires a name.")
	}
	if a.provider != "" {
		return invalid("duplicate --provider selection.")
	}
	a.provider = value
	return nil
}

var storePattern = regexp.MustCompile(`^[a-z0-9-]+$`)

func (a *app) run(args []string) error {
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		return showVersion(args[1:])
	}
	if !storePattern.MatchString(a.discoveryStore()) {
		return invalid("CODEX_CTL_VAULTLINE_STORE must use lowercase letters, digits or hyphens.")
	}
	for len(args) > 0 {
		name, value, equal := strings.Cut(args[0], "=")
		switch {
		case name == "--config" || name == "--provider" || name == "--harness":
			if !equal {
				if len(args) < 2 {
					return invalid("%s requires a %s.", name, map[string]string{"--provider": "name", "--config": "path", "--harness": "name"}[name])
				}
				value = args[1]
				args = args[1:]
			}
			if name == "--provider" {
				if err := a.providerOption(value, equal); err != nil {
					return err
				}
			} else if name == "--harness" {
				if err := a.harnessOption(value); err != nil {
					return err
				}
			} else {
				a.config = value
			}
		case args[0] == "--yolo":
			a.yolo = true
		case args[0] == "--takeover":
			a.takeover = true
		default:
			return a.dispatch(args)
		}
		args = args[1:]
	}
	return a.usageError()
}
func (a *app) rejectOptions(command string, provider, yolo, takeover bool) error {
	if a.provider != "" && !provider {
		return invalid("--provider applies only to launches and show-policy.")
	}
	if a.yolo && !yolo {
		return invalid("--yolo applies only to launch commands: open, direct alias, exec, and ephemeral.\nCommand '%s' does not launch Codex and would not use the override.", command)
	}
	if a.takeover && !takeover {
		return invalid("--takeover applies only to interactive persistent launches: open and direct alias.\nCommand '%s' would not restart the session in the active TTY.", command)
	}
	return nil
}
func (a *app) dispatch(args []string) error {
	command, rest := args[0], args[1:]
	if a.harness != "" && !contains([]string{"new", "create", "init", "harness"}, command) {
		return invalid("--harness applies only to new, create, init, and harness switch; use an explicit switch before launching.")
	}
	switch command {
	case "skill":
		if len(rest) != 0 {
			return invalid("skill does not accept arguments.")
		}
		raw, err := assets.ReadFile("lactl-skill.md")
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(raw)
		return err
	case "help":
		if len(rest) != 0 {
			return invalid("help does not accept arguments.")
		}
		raw, err := assets.ReadFile("lactl-help.txt")
		if err != nil {
			return err
		}
		fmt.Print(strings.ReplaceAll(string(raw), "${CONFIG_PATH}", a.config))
		return nil
	case "--help", "-h":
		fmt.Print(a.usage())
		return nil
	case "--list", "--list-short-aliases", "--list-discovered", "--provider-list", "--show-policy":
		command = command[2:]
	}
	switch command {
	case "harness":
		return a.harnessCommand(rest)
	case "new":
		if err := a.rejectOptions("new (already provisions YOLO policy)", false, false, false); err != nil {
			if a.takeover && !a.yolo && a.provider == "" {
				return a.rejectOptions("new", false, false, false)
			}
			return err
		}
		if len(rest) == 1 && rest[0] == "--help" {
			fmt.Print(a.usage())
			return nil
		}
		var err error
		rest, err = a.extractHarness(rest)
		if err != nil {
			return err
		}
		if len(rest) != 1 {
			return invalid("usage: codex-ctl new <directory>")
		}
		return a.provision(rest[0])
	case "open":
		return a.open(rest)
	case "exec", "create", "init", "ephemeral":
		if err := a.rejectOptions(command, true, command != "create" && command != "init", false); err != nil {
			return err
		}
		switch command {
		case "exec":
			return a.execute(rest)
		case "create", "init":
			var err error
			rest, err = a.extractHarness(rest)
			if err != nil {
				return err
			}
			return a.create(rest)
		default:
			return a.ephemeral(rest)
		}
	case "list", "list-short-aliases", "list-discovered", "provider-list", "show-policy", "contact-handoff-dir", "delete", "completion", "status":
		if err := a.rejectOptions(command, command == "show-policy", false, false); err != nil {
			return err
		}
		switch command {
		case "status":
			return a.status(rest)
		case "list":
			return a.list(false)
		case "list-short-aliases":
			return a.list(true)
		case "list-discovered":
			return a.discover()
		case "provider-list":
			if len(rest) != 0 {
				return invalid("provider-list does not accept arguments.")
			}
			return a.listProviders()
		case "show-policy":
			if len(rest) != 1 {
				return invalid("show-policy requires exactly one alias.")
			}
			return a.showPolicy(a.alias(rest[0]))
		case "contact-handoff-dir":
			if len(rest) != 0 {
				return invalid("contact-handoff-dir does not accept arguments.")
			}
			cfg, err := a.load(true)
			if err != nil {
				return err
			}
			p, err := handoff(cfg, true)
			if err == nil {
				fmt.Println(p)
			}
			return err
		case "delete":
			if len(rest) != 1 || !uuidPattern.MatchString(rest[0]) {
				return invalid("codex-ctl delete requires one explicit session UUID.\nDeleting by alias is intentionally blocked because aliases/Vaultline bindings would still point at the deleted identity.")
			}
			return launch("codex", []string{"-c", networkConfig, "delete", "--force", rest[0]})
		case "completion":
			if len(rest) != 1 || (rest[0] != "bash" && rest[0] != "zsh" && rest[0] != "fish") {
				return invalid("codex-ctl completion requires bash, zsh, or fish.")
			}
			b, err := assets.ReadFile("completion-" + rest[0] + ".txt")
			if err == nil {
				fmt.Print(string(b))
			}
			return err
		}
	}
	return a.open(args)
}
func init() {
	// Keep process replacement on the startup thread. A successful execve
	// from another thread first replaces the original thread leader.
	runtime.LockOSThread()
}

func main() {
	if err := newApp().run(os.Args[1:]); err != nil {
		var e cliError
		if errors.As(err, &e) {
			if e.message != "" {
				fmt.Fprintln(os.Stderr, e.message)
			}
			os.Exit(e.code)
		}
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
