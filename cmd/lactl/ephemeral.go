package main

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

func (a *app) ephemeral(args []string) error {
	cwd, _ := os.Getwd()
	mode, sandbox, approval, model := "interactive", "workspace-write", "never", "gpt-5.5"
	explicitSandbox, explicitApproval, explicitModel := false, false, false
	prelude := true
	for len(args) > 0 {
		raw := args[0]
		if prelude && raw == "exec" {
			mode = "exec"
			args = args[1:]
			prelude = false
			continue
		}
		name, value, equal := strings.Cut(raw, "=")
		switch name {
		case "--yolo":
			if equal {
				prelude = false
				goto prompt
			}
			a.yolo = true
		case "--provider", "--cd", "--sandbox", "--approval", "--model":
			if name != "--provider" {
				prelude = false
			}
			if !equal {
				if len(args) < 2 {
					if name == "--provider" {
						return invalid("--provider requires a name.")
					}
					needed := "a value"
					if name == "--cd" {
						needed = "a path"
					}
					return invalid("codex-ctl ephemeral %s requires %s.", name, needed)
				}
				value = args[1]
				args = args[1:]
			}
			switch name {
			case "--provider":
				if e := a.providerOption(value, equal); e != nil {
					return e
				}
			case "--cd":
				cwd = value
			case "--sandbox":
				sandbox = value
				explicitSandbox = true
			case "--approval":
				approval = value
				explicitApproval = true
			case "--model":
				model = value
				explicitModel = true
			}
		default:
			goto prompt
		}
		args = args[1:]
	}
prompt:
	input, e := promptArg(args, true, mode == "interactive")
	if e != nil {
		return e
	}
	if mode == "exec" && input == "" {
		return invalid("codex-ctl ephemeral exec prompt is empty.")
	}
	if a.yolo && (explicitSandbox || explicitApproval) {
		return invalid("codex-ctl ephemeral --yolo cannot be combined with --sandbox or --approval.")
	}
	if a.yolo {
		sandbox = "danger-full-access"
		approval = "never"
	}
	if !existsDir(cwd) {
		return invalid("codex-ctl ephemeral cd path does not exist: %s", cwd)
	}
	if e = require("codex"); e != nil {
		return e
	}
	provider, e := a.selectedProvider("")
	if e != nil {
		return e
	}
	if provider.id != "default" && explicitModel {
		return invalid("a custom provider cannot be combined with ephemeral --model; set model in [providers.<name>].")
	}
	base := env("XDG_RUNTIME_DIR", os.TempDir())
	if e = os.MkdirAll(base, 0700); e != nil {
		return e
	}
	root, e := os.MkdirTemp(base, "codex-ctl-ephemeral.")
	if e != nil {
		return e
	}
	defer os.RemoveAll(root)
	runtime := map[string]string{"HOME": "home", "CODEX_HOME": "codex-home", "XDG_CONFIG_HOME": "xdg-config", "XDG_CACHE_HOME": "xdg-cache", "XDG_STATE_HOME": "xdg-state", "XDG_DATA_HOME": "xdg-data", "TMPDIR": "tmp"}
	for k, v := range runtime {
		path := filepath.Join(root, v)
		if e = os.MkdirAll(path, 0700); e != nil {
			return e
		}
		runtime[k] = path
	}
	home, _ := os.UserHomeDir()
	if e = copyCodexInputs(env("CODEX_HOME", filepath.Join(home, ".codex")), runtime["CODEX_HOME"]); e != nil {
		return e
	}
	modelArgs := []string{"--model", model}
	if provider.id != "default" {
		modelArgs = provider.args
	}
	var cmd []string
	if mode == "exec" {
		cmd = []string{"exec", "--ephemeral", "--json", "--skip-git-repo-check", "--sandbox", sandbox, "-c", "approval_policy=" + jsonText(approval, true), "--cd", cwd}
		cmd = append(overrides(append(cmd, modelArgs...)), input)
	} else {
		cmd = []string{"-c", `history.persistence="none"`, "--sandbox", sandbox}
		cmd = append(cmd, modelArgs...)
		cmd = overrides(append(cmd, "--ask-for-approval", approval, "--cd", cwd))
		if input != "" {
			cmd = append(cmd, input)
		}
	}
	c := exec.Command("codex", cmd...)
	c.Env = overrideEnv(runtime)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	var events string
	if mode == "exec" {
		events = filepath.Join(root, "events.jsonl")
		f, e := os.OpenFile(events, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		c.Stdout = io.MultiWriter(os.Stdout, f)
		defer f.Close()
	}
	result := runWithSignals(c)
	id := ""
	if events != "" {
		id = eventID(events)
	} else {
		id = runtimeID(runtime["CODEX_HOME"])
	}
	if uuidPattern.MatchString(id) {
		// Clean up only in the disposable Codex home, never in the caller's profile.
		clean := exec.Command("codex", "-c", networkConfig, "delete", "--force", id)
		clean.Env = c.Env
		_ = clean.Run()
	}
	if os.Getenv("TMUX") != "" {
		_ = exec.Command("tmux", "clear-history").Run()
	}
	return result
}
func overrideEnv(overrides map[string]string) []string {
	out := make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, ok := overrides[key]; !ok {
			out = append(out, entry)
		}
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}
func runWithSignals(c *exec.Cmd) error {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	if e := c.Start(); e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	termination := 0
	for {
		select {
		case s := <-signals:
			termination = 128 + int(s.(syscall.Signal))
			_ = c.Process.Signal(s)
		case e := <-done:
			if termination != 0 {
				return fail(termination, "")
			}
			return exitStatus(e)
		}
	}
}
func copyCodexInputs(source, dest string) error {
	for _, file := range []string{"auth.json", "config.toml", "credentials.json"} {
		src := filepath.Join(source, file)
		if st, e := os.Stat(src); e == nil && st.Mode().IsRegular() {
			if e = copyPrivate(src, filepath.Join(dest, file)); e != nil {
				return e
			}
		}
	}
	for _, part := range []string{"codex_apps_server_info", "codex_apps_tools", "codex_app_directory"} {
		directory := filepath.Join(source, "cache", part)
		if !existsDir(directory) {
			continue
		}
		err := filepath.WalkDir(directory, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if !d.Type().IsRegular() {
				return nil
			}
			name, e := filepath.Rel(directory, path)
			if e != nil {
				return e
			}
			return copyPrivate(path, filepath.Join(dest, "cache", part, name))
		})
		if err != nil {
			return err
		}
	}
	return nil
}
func copyPrivate(src, dest string) error {
	b, e := os.ReadFile(src)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
		return e
	}
	return writeExclusive(dest, b, 0600)
}
func eventID(path string) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 65536), 8<<20)
	for scan.Scan() {
		var ev map[string]any
		if json.Unmarshal(scan.Bytes(), &ev) != nil {
			continue
		}
		for _, key := range []string{"thread_id", "session_id", "id"} {
			if s, ok := ev[key].(string); ok && uuidPattern.MatchString(s) {
				return s
			}
		}
	}
	return ""
}
func runtimeID(home string) string {
	if id := eventID(filepath.Join(home, "session_index.jsonl")); id != "" {
		return id
	}
	var id string
	_ = filepath.WalkDir(filepath.Join(home, "sessions"), func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() && strings.HasSuffix(path, ".jsonl") {
			if id = eventID(path); id != "" {
				return fs.SkipAll
			}
		}
		return nil
	})
	return id
}
