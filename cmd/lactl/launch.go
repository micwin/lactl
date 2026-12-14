package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const networkConfig = "sandbox_workspace_write.network_access=true"

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

func require(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return invalid("%s is not installed or not in PATH.", name)
	}
	return nil
}
func launch(name string, args []string) error {
	path, err := exec.LookPath(name)
	if err != nil {
		return require(name)
	}
	return syscall.Exec(path, append([]string{name}, args...), os.Environ())
}
func exitStatus(e error) error {
	if e == nil {
		return nil
	}
	var ee *exec.ExitError
	if errors.As(e, &ee) {
		code := ee.ExitCode()
		if code < 0 {
			if s, ok := ee.Sys().(syscall.WaitStatus); ok {
				code = 128 + int(s.Signal())
			}
		}
		return fail(code, "")
	}
	return e
}
func vault(args ...string) (string, string, error) {
	c := exec.Command("vaultline", args...)
	var errBytes bytes.Buffer
	c.Stderr = &errBytes
	out, e := c.Output()
	return string(out), errBytes.String(), e
}
func sessionID(key string) (string, error) {
	out, diagnostic, e := vault("secret", "get", key)
	if e != nil {
		if diagnostic != "" {
			fmt.Fprint(os.Stderr, diagnostic)
		}
		l := strings.ToLower(diagnostic)
		if strings.Contains(l, "socket: operation not permitted") || strings.Contains(l, "operation not permitted") {
			return "", invalid("Vaultline socket access is blocked while resolving '%s'.\nRun this from Jeff/primary outside the restricted specialist sandbox, or write a handoff for Jeff to broker. Do not expose session ids to specialists.", key)
		}
		return "", invalid("could not read session id from Vaultline key '%s'.", key)
	}
	out = strings.NewReplacer("\r", "", "\n", "").Replace(out)
	if out == "" {
		return "", invalid("Vaultline key '%s' returned an empty session id.", key)
	}
	return out, nil
}
func (a *app) discover() error {
	if err := require("vaultline"); err != nil {
		return err
	}
	store := a.discoveryStore()
	out, diag, err := vault("--output", "json", "store", "show", store)
	if err != nil {
		if diag != "" {
			fmt.Fprint(os.Stderr, diag)
		}
		return invalid("could not inspect Vaultline store '%s' for discovering Codex contexts.", store)
	}
	var status struct{ Sealed bool }
	if err = json.Unmarshal([]byte(out), &status); err != nil {
		return err
	}
	if status.Sealed {
		return invalid("Vaultline store '%s' is sealed; unseal it before discovering Codex contexts.", store)
	}
	prefix := store + ":codex.context."
	out, diag, err = vault("--output", "json", "secret", "glob", prefix+"*.id")
	if err != nil {
		if diag != "" {
			fmt.Fprint(os.Stderr, diag)
		}
		return invalid("could not discover Codex contexts from Vaultline store '%s'.", store)
	}
	var result struct{ Keys []struct{ Name string } }
	if err = json.Unmarshal([]byte(out), &result); err != nil {
		return err
	}
	names := table{}
	for _, entry := range result.Keys {
		if n, ok := strings.CutPrefix(entry.Name, prefix); ok && strings.HasSuffix(n, ".id") {
			names[strings.TrimSuffix(n, ".id")] = nil
		}
	}
	for _, n := range sortedKeys(names) {
		fmt.Println(n)
	}
	return nil
}
func (a *app) validate(p policy) error {
	if !a.yolo && p.gitWrite && p.sandbox != "danger-full-access" {
		return invalid("alias '%s' sets git_write=true but sandbox='%s'.\nGit commits need write access to .git metadata, which is not reliable in workspace-write sandboxes.\nUse sandbox=\"danger-full-access\" for commit-capable aliases, or leave git_write=false and let host Jeff commit.", p.name, p.sandbox)
	}
	if p.cwd != "" && !existsDir(p.cwd) {
		return invalid("configured cd path for alias '%s' does not exist: %s", p.name, p.cwd)
	}
	for _, d := range p.dirs {
		if d != "" && !existsDir(d) {
			return invalid("configured add_dir for alias '%s' does not exist: %s", p.name, d)
		}
	}
	if p.handoff != "" && !existsDir(p.handoff) {
		return invalid("configured contact handoff directory does not exist: %s", p.handoff)
	}
	return nil
}
func overrides(args []string) []string {
	for _, c := range []string{networkConfig, "check_for_update_on_startup=false", "features.memories=true", "tui.show_tooltips=false", "features.browser_use=false", "features.browser_use_external=false", "features.plugins=true", `plugins."browser@openai-bundled".enabled=false`, `plugins."unified-computer-use@openai-bundled".enabled=false`} {
		args = append(args, "-c", c)
	}
	return args
}
func (a *app) policyOptions(args []string, p policy, kind string) ([]string, error) {
	provider, err := a.selectedProvider(p.provider)
	if err != nil {
		return nil, err
	}
	if a.yolo {
		p.sandbox = "danger-full-access"
		p.approval = "never"
	}
	args = append(args, "--sandbox", p.sandbox)
	if provider.id != "default" {
		args = append(args, provider.args...)
	} else if p.modelExplicit && p.model != "" {
		args = append(args, "--model", p.model)
	}
	if kind == "exec" {
		args = append(args, "-c", "approval_policy="+jsonText(p.approval, true), "--skip-git-repo-check")
	} else {
		args = append(args, "--ask-for-approval", p.approval)
		if p.search {
			args = append(args, "--search")
		}
	}
	args = overrides(args)
	if p.sandbox == "workspace-write" && p.handoff != "" && !contains(p.dirs, p.handoff) {
		p.dirs = append(p.dirs, p.handoff)
	}
	if len(p.dirs) > 0 {
		args = append(args, "-c", "sandbox_workspace_write.writable_roots="+jsonText(p.dirs, true))
	}
	if p.cwd != "" {
		args = append(args, "--cd", p.cwd)
	}
	for _, d := range p.dirs {
		if d != "" {
			args = append(args, "--add-dir", d)
		}
	}
	return args, nil
}
func (a *app) open(args []string) error {
	if len(args) == 0 {
		return a.usageError()
	}
	if err := require("vaultline"); err != nil {
		return err
	}
	for len(args) > 0 && (args[0] == "--takeover" || args[0] == "--yolo") {
		if args[0] == "--takeover" {
			a.takeover = true
		} else {
			a.yolo = true
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return invalid("codex-ctl open requires an alias or directory.")
	}
	p, err := a.loadPolicy(a.alias(args[0]))
	if err != nil {
		return err
	}
	extra := args[1:]
	for _, arg := range extra {
		key, _, _ := strings.Cut(arg, "=")
		if contains([]string{"--sandbox", "--approval", "--ask-for-approval", "--add-dir", "--cd", "--model", "--search", "--yolo"}, key) {
			return invalid("extra argument '%s' is blocked by this alias policy.", arg)
		}
	}
	if !p.extra && len(extra) > 0 {
		return invalid("alias '%s' does not allow extra Codex arguments.", p.name)
	}
	if err = a.validate(p); err != nil {
		return err
	}
	sid, err := sessionID(p.key)
	if err != nil {
		return err
	}
	if managed, err := a.managedLaunch(p, sid, true, false, "", extra); managed {
		return err
	}
	cmd, err := a.policyOptions([]string{"resume"}, p, "resume")
	if err != nil {
		return err
	}
	if a.takeover {
		if err = takeOver(sid); err != nil {
			return err
		}
	}
	return launch("codex", append(append(cmd, sid), extra...))
}
func (a *app) execute(args []string) error {
	if len(args) < 2 {
		return a.usageError()
	}
	if err := require("vaultline"); err != nil {
		return err
	}
	p, e := a.loadPolicy(a.alias(args[0]))
	if e != nil {
		return e
	}
	if !p.execEnabled {
		return invalid("alias '%s' does not enable codex exec. Set exec.enabled = true in the alias or defaults policy.", p.name)
	}
	args = args[1:]
	cmd := []string{"exec"}
	if args[0] == "--json" {
		cmd = append(cmd, "--json")
		args = args[1:]
	}
	prompt, e := promptArg(args, false, false)
	if e != nil {
		return e
	}
	if prompt == "" {
		return invalid("codex-ctl exec prompt is empty.")
	}
	if e = a.validate(p); e != nil {
		return e
	}
	id, e := sessionID(p.key)
	if e != nil {
		return e
	}
	if managed, err := a.managedLaunch(p, id, false, len(cmd) > 1, prompt, nil); managed {
		return err
	}
	cmd, e = a.policyOptions(cmd, p, "exec")
	if e != nil {
		return e
	}
	return launch("codex", append(cmd, "resume", id, prompt))
}
func promptArg(args []string, ephemeral, interactive bool) (string, error) {
	prefix := "codex-ctl exec"
	if ephemeral {
		prefix = "codex-ctl ephemeral"
	}
	if len(args) > 0 {
		if args[0] == "--stdin" {
			if len(args) > 1 {
				return "", invalid("%s --stdin does not accept additional arguments.", prefix)
			}
			b, e := io.ReadAll(os.Stdin)
			return strings.TrimRight(string(b), "\n"), e
		}
		if args[0] == "--" {
			if len(args) < 2 {
				return "", invalid("%s requires a prompt after --.", prefix)
			}
			return strings.Join(args[1:], " "), nil
		}
	}
	if len(args) == 0 && interactive {
		return "", nil
	}
	if ephemeral {
		if interactive {
			return "", invalid("codex-ctl ephemeral expects options followed by optional '-- <initial-prompt>' or '--stdin'.")
		}
		if len(args) == 0 {
			return "", invalid("codex-ctl ephemeral exec prompt is empty.")
		}
		return "", invalid("codex-ctl ephemeral exec requires '-- <prompt>' or '--stdin'.")
	}
	return "", invalid("codex-ctl exec requires '-- <prompt>' or '--stdin' (optionally preceded by '--json').")
}
func procArgs(pid int) []string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
}
func parentPID(pid int) int {
	data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	i := strings.LastIndex(string(data), ") ")
	if i < 0 {
		return 0
	}
	fields := strings.Fields(string(data[i+2:]))
	if len(fields) < 2 {
		return 0
	}
	p, _ := strconv.Atoi(fields[1])
	return p
}
func takeOver(id string) error {
	ancestors := map[int]bool{}
	for p := os.Getpid(); p > 1 && !ancestors[p]; p = parentPID(p) {
		ancestors[p] = true
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return err
	}
	matches := map[int]string{}
	var blocked []int
	for _, f := range entries {
		pid, e := strconv.Atoi(f.Name())
		if e != nil || pid == os.Getpid() {
			continue
		}
		args := procArgs(pid)
		if !contains(args, id) || !contains(args, "resume") {
			continue
		}
		// Limit signaling to a Codex process actually resuming this ID.
		if len(args) == 0 || (filepath.Base(args[0]) != "codex" && !strings.HasPrefix(filepath.Base(args[0]), "codex-")) {
			continue
		}
		if ancestors[pid] {
			blocked = append(blocked, pid)
			continue
		}
		matches[pid] = strings.Join(args, "\x00")
	}
	if len(blocked) > 0 {
		sort.Ints(blocked)
		fmt.Fprintf(os.Stderr, "Error: refusing --takeover because session %s is present in the current parent process chain.\n", id)
		for _, pid := range blocked {
			args := procArgs(pid)
			if len(args) > 8 {
				args = args[:8]
			}
			fmt.Fprintf(os.Stderr, "  ancestor pid %d: %s\n", pid, strings.Join(args, " "))
		}
		return fail(2, "")
	}
	if len(matches) == 0 {
		fmt.Fprintf(os.Stderr, "codex-ctl --takeover: no active local writer found for session %s.\n", id)
		return nil
	}
	fmt.Fprintf(os.Stderr, "codex-ctl --takeover: terminating %d local writer process(es) for session %s.\n", len(matches), id)
	signalMatches := func(sig syscall.Signal) {
		for pid, cmd := range matches {
			if strings.Join(procArgs(pid), "\x00") != cmd {
				delete(matches, pid)
				continue
			}
			_ = syscall.Kill(pid, sig)
		}
	}
	signalMatches(syscall.SIGTERM)
	deadline := time.Now().Add(3 * time.Second)
	for len(matches) > 0 && time.Now().Before(deadline) {
		for pid, cmd := range matches {
			if strings.Join(procArgs(pid), "\x00") != cmd {
				delete(matches, pid)
			}
		}
		if len(matches) > 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	signalMatches(syscall.SIGKILL)
	if len(matches) > 0 {
		fmt.Fprintf(os.Stderr, "codex-ctl --takeover: sent SIGKILL to %d remaining writer process(es).\n", len(matches))
	}
	return nil
}
