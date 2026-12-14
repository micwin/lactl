package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/pelletier/go-toml/v2"
)

var directoryAliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var newAliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_. -]*$`)
var embeddedUUID = regexp.MustCompile(`(?i)[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
var reserved = []string{"new", "list", "list-short-aliases", "list-discovered", "provider-list", "contact-handoff-dir", "show-policy", "open", "exec", "create", "delete", "ephemeral", "completion", "version", "help", "status", "skill", "harness", "init"}

// Prepare complete data in the target directory before publishing a new file.
func publish(path string, data []byte, mode os.FileMode, replace bool) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".codex-ctl-write-")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(data); e == nil {
		e = f.Chmod(mode)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if replace {
		return os.Rename(name, path)
	}
	return os.Link(name, path)
}
func writeExclusive(path string, data []byte, mode os.FileMode) error {
	return publish(path, data, mode, false)
}
func rejectSymlinks(path string) error {
	if !filepath.IsAbs(path) {
		cwd, e := os.Getwd()
		if e != nil {
			return e
		}
		path = cwd + "/" + path
	}
	cur := ""
	for _, part := range strings.Split(path, "/") {
		if part == "" {
			continue
		}
		cur = filepath.Join("/", cur, part)
		st, e := os.Lstat(cur)
		if e == nil && st.Mode()&os.ModeSymlink != 0 {
			return invalid("symlink paths are not supported by new: %s", cur)
		}
	}
	return nil
}
func (a *app) contextKey(alias string) string {
	return a.discoveryStore() + ":codex.context." + alias + ".id"
}
func (a *app) ensureDirectory(target string) error {
	if !existsDir(target) {
		return nil
	}
	cfg, err := a.load()
	if err != nil {
		return err
	}
	aliases, err := mapField(cfg, "aliases")
	if err != nil {
		return err
	}
	short, err := mapField(cfg, "short_aliases")
	if err != nil {
		return err
	}
	if _, ok := aliases[target]; ok {
		return nil
	}
	if _, ok := short[target]; ok {
		return nil
	}
	name := a.alias(target)
	if !directoryAliasPattern.MatchString(name) {
		return invalid("directory-derived alias '%s' is not a safe codex-ctl alias name.", name)
	}
	if _, ok := aliases[name]; ok {
		return nil
	}
	if _, ok := short[name]; ok {
		return invalid("cannot create alias '%s' because it already exists in [short_aliases].", name)
	}
	dir, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	dir = realPath(dir)
	block := fmt.Sprintf("\n\n[aliases.%s]\ndescription = %s\nenabled = true\nsession.source = \"vaultline\"\nsession.key = %s\ncd = %s\nadd_dirs = [\n  %s,\n]\ndelegate = false\nallow_extra_args = false\n", jsonText(name, true), jsonText("Directory-derived codex-ctl alias for "+dir+".", true), jsonText(a.contextKey(name), true), jsonText(dir, true), jsonText(dir, true))
	f, err := os.OpenFile(a.config, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(block)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Created codex-ctl alias '%s' in %s.\n", name, a.config)
	return nil
}
func (a *app) create(args []string) error {
	if len(args) == 0 {
		return a.usageError()
	}
	if e := require("vaultline"); e != nil {
		return e
	}
	id := ""
	if len(args) > 1 {
		id = args[1]
	}
	if id != "" && a.provider != "" {
		return invalid("--provider cannot be combined with importing a session id; import does not launch Codex.")
	}
	if len(args) > 2 || (len(args) == 2 && id == "") {
		return invalid("codex-ctl create takes at most two arguments (<alias|directory> [session-id]).")
	}
	if a.harness == "" {
		if id != "" && existsDir(args[0]) {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			if err := a.requireUnpinned(cfg, "", id); err != nil {
				return err
			}
		}
		if err := a.ensureDirectory(args[0]); err != nil {
			return err
		}
	}
	p, e := a.loadPolicy(args[0])
	if e != nil {
		return e
	}
	if a.harness != "" {
		if id != "" || a.provider != "" {
			return invalid("managed creation requires a fresh identity and no Codex provider override; adopt an existing session with harness switch.")
		}
		if e := a.createManaged(p); e != nil {
			return e
		}
		fmt.Printf("Stored %s session for alias '%s' in Vaultline key '%s'.\n", a.harness, p.name, p.key)
		return nil
	}
	unlock, e := harnessLocked(harnessDirectory(p.key))
	if e != nil {
		return e
	}
	defer unlock()
	release, e := a.lockCreationIdentities(p, id)
	if e != nil {
		return e
	}
	defer release()
	if _, e := os.Lstat(filepath.Join(harnessDirectory(p.key), "current.json")); !os.IsNotExist(e) {
		if e != nil {
			return e
		}
		return invalid("managed harness already owns the session; use harness switch rather than creating or importing an identity.")
	}
	if id == "" {
		if e = a.freshBinding(p, 0); e != nil {
			return e
		}
	} else if e = storeBinding(p.key, id); e != nil {
		return e
	}
	fmt.Printf("Stored Codex session for alias '%s' in Vaultline key '%s'.\n", p.name, p.key)
	return nil
}
func receiptPath(alias string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(env("XDG_STATE_HOME", filepath.Join(home, ".local", "state")), "codex-ctl", "pending", fmt.Sprintf("%x.json", sha256.Sum256([]byte(alias))))
}
func checkRecovery(alias string) error {
	path := receiptPath(alias)
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		if e != nil {
			return e
		}
		return invalid("unresolved session allocation for '%s'; preserve identity and inspect private recovery file %s", alias, path)
	}
	return nil
}
func notFound(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "not_found") || strings.Contains(m, "not found")
}
func absentKey(key string) error {
	_, diag, e := vault("secret", "get", key)
	if e == nil {
		return invalid("Vaultline binding already exists: %s; no identity replacement allowed", key)
	}
	if !notFound(diag) {
		return invalid("cannot verify Vaultline key absence: %s; check store access (no session created)", key)
	}
	return nil
}
func storeBinding(key, id string) error {
	c := exec.Command("vaultline", "secret", "set", key, "--stdin")
	c.Stdin = strings.NewReader(id)
	c.Stderr = os.Stderr
	if e := c.Run(); e != nil {
		return invalid("failed to store session id in Vaultline key '%s'.", key)
	}
	return nil
}
func captureNewID(path string) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 65536), 8<<20)
	for scan.Scan() {
		var ev struct {
			ThreadID string `json:"thread_id"`
		}
		if json.Unmarshal(scan.Bytes(), &ev) == nil && uuidPattern.MatchString(ev.ThreadID) {
			return ev.ThreadID
		}
	}
	return ""
}
func (a *app) freshBinding(p policy, bound time.Duration) error {
	if e := checkRecovery(p.name); e != nil {
		return e
	}
	_, diag, e := vault("secret", "get", p.key)
	if e == nil {
		return invalid("refusing to create a fresh session for alias '%s' because Vaultline key '%s' already exists.\nPass an explicit session id only when intentionally importing or replacing that alias identity.", p.name, p.key)
	}
	if !notFound(diag) {
		return invalid("failed to verify Vaultline key '%s' is absent before creating alias '%s'.\n%s", p.key, p.name, strings.TrimRight(diag, "\n"))
	}
	if e = require("codex"); e != nil {
		return e
	}
	if e = a.validate(p); e != nil {
		return e
	}
	cmd, e := a.policyOptions([]string{"exec"}, p, "exec")
	if e != nil {
		return e
	}
	prompt := fmt.Sprintf("Initialize persistent codex-ctl specialist session for alias '%s'. Read mandatory startup guidance only; do not implement project tasks, change project files, delegate or contact other agents. Reply exactly SESSION_READY.", p.name)
	cmd = append(cmd, "--json", prompt)
	f, e := os.CreateTemp("", "codex-ctl-create-")
	if e != nil {
		return e
	}
	name := f.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(name)
		}
	}()
	ctx := context.Background()
	if bound > 0 {
		child, cancel := context.WithTimeout(ctx, bound)
		defer cancel()
		ctx = child
	}
	child := exec.CommandContext(ctx, "codex", cmd...)
	child.Cancel = func() error { return child.Process.Signal(syscall.SIGTERM) }
	child.WaitDelay = 15 * time.Second
	child.Stdout = f
	child.Stderr = os.Stderr
	child.Stdin = os.Stdin
	launchErr := runWithSignals(child)
	_ = f.Close()
	id := captureNewID(name)
	if id == "" {
		return invalid("Codex did not report a new session id for alias '%s'.", p.name)
	}
	receipt := receiptPath(p.name)
	e = os.MkdirAll(filepath.Dir(receipt), 0700)
	if e == nil {
		e = rejectSymlinks(receipt)
	}
	if e == nil {
		data, _ := json.Marshal(map[string]string{"alias": p.name, "cwd": p.cwd, "session_id": id, "session_key": p.key})
		e = writeExclusive(receipt, append(data, '\n'), 0600)
	}
	if e != nil {
		keep = true
		return invalid("session recovery write failed; private native output retained at %s.", name)
	}
	if launchErr != nil {
		return invalid("native initialization failed; session recovery retained for '%s'.", p.name)
	}
	if e = absentKey(p.key); e != nil {
		return e
	}
	if e = storeBinding(p.key, id); e != nil {
		return e
	}
	return os.Remove(receipt)
}

type createdFiles struct {
	dirs  []string
	files map[string][]byte
}

func (c *createdFiles) mkdir(path string) error {
	if existsDir(path) {
		return nil
	}
	if e := c.mkdir(filepath.Dir(path)); e != nil {
		return e
	}
	if e := os.Mkdir(path, 0755); e != nil {
		return e
	}
	c.dirs = append(c.dirs, path)
	return nil
}
func (c *createdFiles) add(path string, data []byte, mode os.FileMode) error {
	if e := writeExclusive(path, data, mode); e != nil {
		return e
	}
	c.files[path] = data
	return nil
}
func (c *createdFiles) undo() {
	for p, expected := range c.files {
		st, e := os.Lstat(p)
		if e != nil || !st.Mode().IsRegular() {
			continue
		}
		if b, e := os.ReadFile(p); e == nil && bytes.Equal(b, expected) {
			_ = os.Remove(p)
		}
	}
	for i := len(c.dirs) - 1; i >= 0; i-- {
		_ = os.Remove(c.dirs[i])
	}
}
func (a *app) provision(target string) error {
	h := a.harness
	if h == "" {
		h = codexHarness
	}
	if e := requireHarness(h); e != nil {
		return e
	}
	if e := require("vaultline"); e != nil {
		return e
	}
	if target == "" || strings.HasPrefix(target, "-") {
		return invalid("new requires exactly one directory path (prefix ./ for names starting with -)")
	}
	if e := rejectSymlinks(target); e != nil {
		return e
	}
	dir, e := filepath.Abs(target)
	if e != nil {
		return e
	}
	name := filepath.Base(dir)
	if !newAliasPattern.MatchString(name) || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".id") || contains(reserved, name) {
		return invalid("invalid or reserved specialist basename: '%s'", name)
	}
	if _, e = os.Stat(dir); e == nil && !existsDir(dir) {
		return invalid("project target is not a directory: %s", dir)
	}
	config, e := filepath.Abs(a.config)
	if e != nil {
		return e
	}
	if e = rejectSymlinks(config); e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(config), 0755); e != nil {
		return e
	}
	fd, e := syscall.Open(config+".new.lock", syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer syscall.Close(fd)
	if e = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return invalid("another new invocation holds the provisioning lock for %s", config)
	}
	return a.provisionLocked(config, dir, name)
}
func (a *app) provisionLocked(config, dir, name string) error {
	old, e := os.ReadFile(config)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	cfg := table{}
	if e = toml.Unmarshal(old, &cfg); e != nil {
		return e
	}
	aliases, e := mapField(cfg, "aliases")
	if e != nil {
		return e
	}
	short, e := mapField(cfg, "short_aliases")
	if e != nil {
		return e
	}
	_, aliasExists := aliases[name]
	_, shortExists := short[name]
	if aliasExists || shortExists {
		return invalid("canonical/short alias '%s' already exists; new never reuses identities", name)
	}
	key := a.contextKey(name)
	for _, other := range sortedKeys(aliases) {
		p, ok := aliases[other].(table)
		if !ok {
			return invalid("alias policies must be tables")
		}
		if path := text(p, "cd", ""); path != "" && filepath.Clean(realPath(path)) == dir {
			return invalid("directory already belongs to alias '%s'", other)
		}
		s, _ := p["session"].(table)
		existing := text(s, "key", "")
		if a.store != "" {
			if _, suffix, ok := strings.Cut(existing, ":"); ok {
				existing = a.store + ":" + suffix
			}
		}
		if existing == key {
			return invalid("session key already assigned to alias '%s'", other)
		}
	}
	if e = checkRecovery(name); e != nil {
		return e
	}
	if e = absentKey(key); e != nil {
		return e
	}
	home, _ := os.UserHomeDir()
	registryRoot := filepath.Join(env("XDG_DATA_HOME", filepath.Join(home, ".local", "share")), "jeff", "specialists")
	registry := filepath.Join(registryRoot, name+".json")
	if e = rejectSymlinks(registry); e != nil {
		return e
	}
	if _, e = os.Stat(registry); e == nil {
		return invalid("specialist registry entry already exists: %s", registry)
	}
	entries, _ := filepath.Glob(filepath.Join(registryRoot, "*.json"))
	for _, entry := range entries {
		b, e := os.ReadFile(entry)
		if e != nil {
			return e
		}
		var r struct{ Target, Cwd string }
		if e = json.Unmarshal(b, &r); e != nil {
			return e
		}
		if r.Target == name || r.Cwd == dir {
			return invalid("registry target/directory already assigned: %s", entry)
		}
	}
	prefix := old
	if len(prefix) == 0 {
		prefix = []byte("version = 1\n")
	}
	description := "Project specialist for " + dir + "; purpose remains human-defined."
	block := fmt.Sprintf("\n\n[aliases.%s]\ndescription = %s\nenabled = true\nsession.source = \"vaultline\"\nsession.key = %s\nsandbox = \"danger-full-access\"\napproval = \"never\"\ngit_write = true\nsearch = true\ncd = %s\nadd_dirs = [%s]\ndelegate = false\nallow_extra_args = false\nallowed_callers = [\"human\", \"primary\", \"specialist\"]\nexec = { enabled = true }\n", jsonText(name, true), jsonText(description, true), jsonText(key, true), jsonText(dir, true), jsonText(dir, true))
	candidate := append(append([]byte(nil), prefix...), block...)
	if e = toml.Unmarshal(candidate, &cfg); e != nil {
		return e
	}
	p, e := a.resolvePolicy(cfg, name)
	if e != nil {
		return invalid("staged policy validation failed; check config/caller permissions")
	}
	for _, rel := range []string{"AGENTS.md", ".agents", ".agents/index.md"} {
		path := filepath.Join(dir, rel)
		if e = rejectSymlinks(path); e != nil {
			return e
		}
		if st, e := os.Stat(path); e == nil && st.IsDir() != (rel == ".agents") {
			return invalid("incompatible starter-file path: %s", path)
		}
	}
	created := createdFiles{files: map[string][]byte{}}
	published := false
	defer func() {
		if !published {
			created.undo()
		}
	}()
	if e = created.mkdir(filepath.Join(dir, ".agents")); e != nil {
		return e
	}
	memcastle := env("JEFF_MEMCASTLE_PATH", filepath.Join(home, ".local", "share", "jeff", "memcastle"))
	for _, file := range []struct{ path, asset string }{{"AGENTS.md", "AGENTS.md"}, {".agents/index.md", "index.md"}} {
		path := filepath.Join(dir, file.path)
		if _, e = os.Lstat(path); !os.IsNotExist(e) {
			if e != nil {
				return e
			}
			continue
		}
		tpl, e := assets.ReadFile(file.asset)
		if e != nil {
			return e
		}
		payload := strings.NewReplacer("@MEMCASTLE@", memcastle, "@ALIAS@", name).Replace(string(tpl))
		if e = created.add(path, []byte(payload), 0644); e != nil {
			return e
		}
	}
	f, e := os.CreateTemp(filepath.Dir(config), ".new-policy-*.toml")
	if e != nil {
		return e
	}
	stage := f.Name()
	attempted := false
	defer func() {
		if attempted && !published {
			fmt.Fprintf(os.Stderr, "Error: policy recovery plan retained at %s; check binding/recovery before retrying.\n", stage)
		} else {
			_ = os.Remove(stage)
		}
	}()
	_, e = f.Write(candidate)
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = absentKey(key); e != nil {
		return e
	}
	staged := *a
	staged.config = stage
	attempted = true
	if staged.harness != "" {
		e = staged.createManaged(p)
	} else {
		e = staged.freshBinding(p, 5*time.Minute)
	}
	if e != nil {
		message := embeddedUUID.ReplaceAllString(e.Error(), "[redacted identity]")
		return invalid("session creation/binding failed. %s", message)
	}
	current, e := os.ReadFile(config)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if !bytes.Equal(current, old) {
		return invalid("config changed concurrently; binding preserved, policy not published")
	}
	if e = created.mkdir(registryRoot); e != nil {
		return e
	}
	entry := struct {
		Alias       string   `json:"alias"`
		DisplayName string   `json:"display_name"`
		Description string   `json:"description"`
		Transport   string   `json:"transport"`
		Target      string   `json:"target"`
		Cwd         string   `json:"cwd"`
		Enabled     bool     `json:"enabled"`
		Tags        []string `json:"tags"`
	}{name, name, description, "codex-ctl", name, dir, true, []string{name}}
	payload, e := json.MarshalIndent(entry, "", "  ")
	if e != nil {
		return e
	}
	if e = created.add(registry, append(payload, '\n'), 0600); e != nil {
		return e
	}
	mode := os.FileMode(0600)
	if info, e := os.Stat(config); e == nil {
		mode = info.Mode().Perm()
	}
	if e = publish(config, candidate, mode, true); e != nil {
		return e
	}
	published = true
	fmt.Printf("Provisioned specialist '%s' in %s; binding stored at %s.\nResume with: lactl %s\n", name, dir, key, jsonText(name, true))
	return nil
}
