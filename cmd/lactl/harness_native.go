package main

// Native runtime isolation and the supported, credential-free MCP subset.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type portableMCP struct {
	command, url string
	args, env    []string
	enabled      bool
}

func parseMCP(cfg table) (map[string]portableMCP, error) {
	out := map[string]portableMCP{}
	seen := map[string]bool{}
	for _, name := range sortedKeys(cfg) {
		raw, ok := cfg[name].(table)
		normalized := strings.ReplaceAll(name, "-", "_")
		if !ok || !mcpName.MatchString(name) || seen[normalized] {
			return nil, invalid("invalid or colliding harness MCP server %q.", name)
		}
		seen[normalized] = true
		for field := range raw {
			if !contains([]string{"command", "args", "url", "env_vars", "enabled"}, field) {
				return nil, invalid("harness MCP server %q uses unsupported field %q.", name, field)
			}
		}
		command, commandOK := first(raw, "command", "").(string)
		endpoint, urlOK := first(raw, "url", "").(string)
		args, argsOK := stringList(first(raw, "args", []string{}))
		envVars, envOK := stringList(first(raw, "env_vars", []string{}))
		enabled, enabledOK := first(raw, "enabled", true).(bool)
		if !commandOK || !urlOK || !argsOK || !envOK || !enabledOK || (command == "") == (endpoint == "") {
			return nil, invalid("harness MCP server %q requires one valid command or URL.", name)
		}
		if endpoint != "" {
			u, err := url.Parse(endpoint)
			if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
				(u.Scheme != "https" && u.Scheme != "http") || len(args) != 0 || len(envVars) != 0 {
				return nil, invalid("harness MCP server %q requires a URL without embedded credentials or stdio fields.", name)
			}
		}
		for _, variable := range envVars {
			if !envName.MatchString(variable) {
				return nil, invalid("harness MCP server %q has an invalid environment variable reference.", name)
			}
		}
		out[name] = portableMCP{command, endpoint, args, envVars, enabled}
	}
	return out, nil
}

func (s harnessState) runtimeConfig(p policy) (string, []byte, error) {
	servers, err := parseMCP(p.harnessMCP)
	if err != nil {
		return "", nil, err
	}
	configured := table{}
	for name, server := range servers {
		fields := table{}
		if s.Harness == openHarness {
			fields["enabled"] = server.enabled
			if server.command != "" {
				fields["type"], fields["command"] = "local", append([]string{server.command}, server.args...)
				if len(server.env) > 0 {
					refs := map[string]string{}
					for _, variable := range server.env {
						refs[variable] = "{env:" + variable + "}"
					}
					fields["environment"] = refs
				}
			} else {
				fields["type"], fields["url"] = "remote", server.url
			}
		} else {
			fields["enabled"] = server.enabled
			if server.command != "" {
				fields["command"], fields["args"] = server.command, server.args
				if s.Harness == codexHarness && len(server.env) > 0 {
					fields["env_vars"] = server.env
				}
				if s.Harness == piHarness && len(server.env) > 0 {
					refs := map[string]string{}
					for _, variable := range server.env {
						refs[variable] = "${" + variable + "}"
					}
					fields["env"] = refs
				}
			} else {
				fields["url"] = server.url
			}
		}
		configured[name] = fields
	}
	switch s.Harness {
	case codexHarness:
		data, err := toml.Marshal(table{"mcp_servers": configured})
		return "codex/config.toml", data, err
	case piHarness:
		data, err := json.MarshalIndent(table{"mcpServers": configured}, "", "  ")
		return "pi/mcp.json", data, err
	default:
		// 1.x and 2.x use different schemas. This adapter targets the tested
		// 1.x native import/export format and its flat mcp configuration.
		data, err := json.MarshalIndent(table{"$schema": "https://opencode.ai/config.json", "mcp": configured, "autoupdate": false, "share": "disabled"}, "", "  ")
		return "opencode.json", data, err
	}
}

func (s harnessState) prepareRuntime(dir string, p policy) error {
	home := s.home(dir)
	path, config, err := s.runtimeConfig(p)
	if err != nil {
		return err
	}
	for _, folder := range []string{"codex/sessions", "pi/sessions", "xdg/config", "xdg/data", "xdg/cache", "xdg/state"} {
		if err := os.MkdirAll(filepath.Join(home, folder), 0700); err != nil {
			return err
		}
	}
	return writeExclusive(filepath.Join(home, path), config, 0600)
}

func (s harnessState) verifyRuntime(dir string, p policy) error {
	path, content, err := s.runtimeConfig(p)
	if err != nil {
		return err
	}
	current, err := readSnapshot(filepath.Join(s.home(dir), path), 1<<20)
	if err != nil {
		return fmt.Errorf("read managed %s MCP config: %w", s.Harness, err)
	}
	if bytes.Equal(current, content) {
		return nil
	}
	decode := json.Unmarshal
	if s.Harness == codexHarness {
		decode = toml.Unmarshal
	}
	var actual, expected table
	if decode(current, &actual) == nil && decode(content, &expected) == nil && reflect.DeepEqual(actual, expected) {
		return nil
	}
	return invalid("managed %s MCP config differs from the alias policy (%s).", s.Harness, path)
}

func (s harnessState) environment(dir string) []string {
	home := s.home(dir)
	switch s.Harness {
	case codexHarness:
		return overrideEnv(map[string]string{"CODEX_HOME": filepath.Join(home, "codex")})
	case piHarness:
		return overrideEnv(map[string]string{
			"PI_CODING_AGENT_DIR": filepath.Join(home, "pi"), "PI_CODING_AGENT_SESSION_DIR": filepath.Join(home, "pi", "sessions"),
			"PI_TELEMETRY": "0",
		})
	default:
		return overrideEnv(map[string]string{
			"XDG_CONFIG_HOME": filepath.Join(home, "xdg", "config"), "XDG_DATA_HOME": filepath.Join(home, "xdg", "data"),
			"XDG_CACHE_HOME": filepath.Join(home, "xdg", "cache"), "XDG_STATE_HOME": filepath.Join(home, "xdg", "state"),
			"OPENCODE_DB": filepath.Join(home, "opencode.db"), "OPENCODE_CONFIG": filepath.Join(home, "opencode.json"),
			"OPENCODE_CONFIG_CONTENT": "", "OPENCODE_DISABLE_AUTOUPDATE": "true", "OPENCODE_DISABLE_MODELS_FETCH": "true",
			"OPENCODE_DISABLE_PROJECT_CONFIG": "true",
		})
	}
}

func requireHarness(h harness) error {
	return require(string(h))
}

func (s harnessState) openCodeCommand(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "opencode", append(args, "--pure")...)
	cmd.Dir, cmd.Env = s.CWD, s.environment(dir)
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := limitedRead(stdout)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if err != nil {
		return nil, invalid("OpenCode %s failed in the isolated runtime.", args[0])
	}
	return data, nil
}

func (s harnessState) piFile(dir string) string {
	return filepath.Join(s.home(dir), "pi", "sessions", s.NativeID+".jsonl")
}

func (s harnessState) installNative(dir string, data []byte) error {
	home := s.home(dir)
	switch s.Harness {
	case piHarness:
		return writeExclusive(s.piFile(dir), data, 0600)
	case codexHarness:
		now := time.Now().UTC()
		date := filepath.Join(home, "codex", "sessions", now.Format("2006"), now.Format("01"), now.Format("02"))
		if err := os.MkdirAll(date, 0700); err != nil {
			return err
		}
		name := "rollout-" + now.Format("2006-01-02T15-04-05") + "-" + s.NativeID + ".jsonl"
		return writeExclusive(filepath.Join(date, name), data, 0600)
	default:
		path := filepath.Join(home, "import.json")
		if err := writeExclusive(path, data, 0600); err != nil {
			return err
		}
		defer os.Remove(path)
		_, err := s.openCodeCommand(dir, "import", path)
		return err
	}
}

func (s harnessState) snapshot(dir string) ([]byte, error) {
	switch s.Harness {
	case piHarness:
		return readSnapshot(s.piFile(dir), maxHarnessFile)
	case openHarness:
		db := filepath.Join(s.home(dir), "opencode.db")
		if err := rejectSymlinks(db); err != nil {
			return nil, err
		}
		if st, err := os.Stat(db); err != nil || !st.Mode().IsRegular() {
			return nil, invalid("managed OpenCode database is missing.")
		}
		return s.openCodeCommand(dir, "export", s.NativeID)
	default:
		path, err := findCodexRollout(filepath.Join(s.home(dir), "codex", "sessions"), s.NativeID)
		if err != nil {
			return nil, err
		}
		return readSnapshot(path, maxHarnessFile)
	}
}

func findCodexRollout(dir, id string) (string, error) {
	var matches []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), "-"+id+".jsonl") {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if len(matches) != 1 {
		return "", invalid("expected exactly one native Codex rollout for the managed identity.")
	}
	return matches[0], nil
}

func (a *app) launchManaged(dir string, state harnessState, p policy, interactive, jsonOutput bool, prompt string) error {
	if err := requireHarness(state.Harness); err != nil {
		return err
	}
	if err := a.validate(p); err != nil {
		return err
	}
	if a.takeover {
		return invalid("--takeover is unavailable for managed harness sessions; close the writer normally.")
	}
	if a.provider != "" || p.provider != "default" {
		return invalid("Codex provider overrides are unavailable for managed harness profiles; configure their native model.")
	}
	if state.Harness != codexHarness && (p.sandbox != "danger-full-access" || p.approval != "never") {
		return invalid("this harness requires an existing danger-full-access / never alias policy; no sandbox downgrade was applied.")
	}
	if err := state.verifyRuntime(dir, p); err != nil {
		return err
	}
	if _, err := state.attachments(dir); err != nil {
		return err
	}
	data, err := state.snapshot(dir)
	if err != nil {
		return err
	}
	// On ordinary resume, check identity and cwd even if newly appended
	// native events are not in the portable subset for a future switch.
	header, err := readNativeHeader(state.Harness, data)
	if err != nil {
		return err
	}
	if err := state.checkLog(header); err != nil {
		return err
	}
	var args []string
	switch state.Harness {
	case codexHarness:
		if interactive {
			args, err = a.policyOptions([]string{"resume"}, p, "resume")
			args = append(args, state.NativeID)
		} else {
			args = []string{"exec"}
			if jsonOutput {
				args = append(args, "--json")
			}
			args, err = a.policyOptions(args, p, "exec")
			args = append(args, "resume", state.NativeID, prompt)
		}
	case piHarness:
		args = []string{"--session", state.piFile(dir), "--session-dir", filepath.Dir(state.piFile(dir))}
		if p.modelExplicit && p.model != "" {
			args = append(args, "--model", p.model)
		}
		if !interactive {
			args = append(args, "--print")
			if jsonOutput {
				args = append(args, "--mode", "json")
			}
			args = append(args, "--", prompt)
		}
	case openHarness:
		if !interactive {
			args = append(args, "run")
		}
		args = append(args, "--pure", "--session", state.NativeID)
		if p.modelExplicit && p.model != "" {
			args = append(args, "--model", p.model)
		}
		if !interactive {
			if jsonOutput {
				args = append(args, "--format", "json")
			}
			args = append(args, "--", prompt)
		} else {
			args = append(args, p.cwd)
		}
	}
	if err != nil {
		return err
	}
	child := exec.Command(string(state.Harness), args...)
	child.Dir, child.Env = p.cwd, state.environment(dir)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	return runWithSignals(child)
}

func readNativeHeader(h harness, data []byte) (portableLog, error) {
	if h == openHarness {
		doc, err := jsonObject(data)
		if err != nil {
			return portableLog{}, invalid("invalid OpenCode export.")
		}
		info := obj(doc, "info")
		return portableLog{NativeID: text(info, "id", ""), CWD: text(info, "directory", "")}, nil
	}
	line, _, _ := bytes.Cut(data, []byte("\n"))
	doc, err := jsonObject(line)
	if err != nil {
		return portableLog{}, invalid("invalid native session header.")
	}
	if h == codexHarness && text(doc, "type", "") == "session_meta" {
		p := obj(doc, "payload")
		return portableLog{NativeID: text(p, "id", ""), CWD: text(p, "cwd", "")}, nil
	}
	if h == piHarness && text(doc, "type", "") == "session" && doc["version"] == float64(3) {
		return portableLog{NativeID: text(doc, "id", ""), CWD: text(doc, "cwd", "")}, nil
	}
	return portableLog{}, fmt.Errorf("unexpected %s session header", h)
}
