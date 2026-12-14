package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type table = map[string]any

func (a *app) load(migrate bool) (table, error) {
	data, err := os.ReadFile(a.config)
	if os.IsNotExist(err) && migrate && a.config == a.defaultPath {
		if old, readErr := os.ReadFile(a.legacyPath); readErr == nil {
			if err = os.MkdirAll(filepath.Dir(a.config), 0700); err != nil {
				return nil, err
			}
			if err = writeExclusive(a.config, old, 0600); err != nil {
				return nil, err
			}
			fmt.Fprintf(os.Stderr, "Migrated config: %s -> %s\n", a.legacyPath, a.defaultPath)
			data = old
		}
	}
	if os.IsNotExist(err) {
		return nil, invalid("codex-ctl config not found at '%s'.\nCreate it from sessions.example.toml or set CODEX_CTL_CONFIG.", a.config)
	}
	if err != nil {
		return nil, err
	}
	cfg := table{}
	if err = toml.Unmarshal(data, &cfg); err != nil {
		return nil, invalid("invalid TOML in '%s': %v", a.config, err)
	}
	return cfg, nil
}
func mapField(t table, key string) (table, error) {
	v, ok := t[key]
	if !ok {
		return table{}, nil
	}
	if m, ok := v.(table); ok {
		return m, nil
	}
	return nil, invalid("config field '%s' must be a table.", key)
}
func sortedKeys(t table) []string {
	keys := make([]string, 0, len(t))
	for key := range t {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func first(t table, key string, fallback any) any {
	if v, ok := t[key]; ok {
		return v
	}
	return fallback
}
func text(t table, key, fallback string) string { v, _ := first(t, key, fallback).(string); return v }
func enabled(t table) bool                      { v, ok := t["enabled"].(bool); return !ok || v }
func existsDir(p string) bool                   { s, e := os.Stat(p); return e == nil && s.IsDir() }
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
func (a *app) alias(target string) string {
	for _, store := range []string{"ai", a.discoveryStore()} {
		if tail, ok := strings.CutPrefix(target, store+":codex.context."); ok && strings.HasSuffix(tail, ".id") {
			return strings.TrimSuffix(tail, ".id")
		}
	}
	if strings.HasSuffix(target, ".id") {
		return strings.TrimSuffix(target, ".id")
	}
	if existsDir(target) {
		abs, _ := filepath.Abs(target)
		return filepath.Base(realPath(abs))
	}
	return target
}
func shorts(cfg, aliases table) (table, error) {
	short, err := mapField(cfg, "short_aliases")
	if err != nil {
		return nil, err
	}
	for _, name := range sortedKeys(short) {
		target, ok := short[name].(string)
		if !ok {
			return nil, invalid("short_aliases entries must map strings to strings.")
		}
		if _, ok = aliases[name]; ok {
			return nil, invalid("short alias '%s' conflicts with a configured alias.", name)
		}
		if _, ok = short[target]; ok {
			return nil, invalid("short alias '%s' targets another short alias '%s'. Use a canonical alias target.", name, target)
		}
		if _, ok = aliases[target]; !ok {
			return nil, invalid("short alias '%s' targets unknown canonical alias '%s'.", name, target)
		}
	}
	return short, nil
}
func (a *app) list(short bool) error {
	cfg, err := a.load(true)
	if err != nil {
		return err
	}
	aliases, err := mapField(cfg, "aliases")
	if err != nil {
		return err
	}
	if short {
		m, err := shorts(cfg, aliases)
		if err != nil {
			return err
		}
		for _, n := range sortedKeys(m) {
			fmt.Printf("%s -> %s\n", n, m[n])
		}
	} else {
		for _, name := range enabledAliases(aliases) {
			fmt.Println(name)
		}
	}
	return nil
}

func enabledAliases(aliases table) []string {
	names := make([]string, 0, len(aliases))
	for _, name := range sortedKeys(aliases) {
		if policy, ok := aliases[name].(table); ok && enabled(policy) {
			names = append(names, name)
		}
	}
	return names
}

func handoff(cfg table, required bool) (string, error) {
	contact, err := mapField(cfg, "contact")
	if err != nil {
		return "", err
	}
	raw, has := contact["handoff_dir"]
	v, ok := raw.(string)
	if required && (!ok || v == "") {
		return "", invalid("config field 'contact.handoff_dir' must be a non-empty string.")
	}
	if !has || (ok && v == "") {
		return "", nil
	}
	if !ok || !filepath.IsAbs(v) {
		return "", invalid("config field 'contact.handoff_dir' must be absolute.")
	}
	v = filepath.Clean(realPath(v))
	if filepath.Base(v) != "specialists" || filepath.Base(filepath.Dir(v)) != "gatehouse" {
		return "", invalid("config field 'contact.handoff_dir' must end in gatehouse/specialists.")
	}
	if required && !existsDir(v) {
		return "", invalid("configured contact handoff directory does not exist: %s", v)
	}
	return v, nil
}

type policy struct {
	name, requested, description, key, sandbox, approval, model, provider, cwd, handoff string
	modelExplicit, search, gitWrite, delegate, extra, execEnabled                       bool
	dirs, callers                                                                       []string
	harnessMCP                                                                          table
	harnessPinned                                                                       bool
}

func (a *app) loadPolicy(requested string) (policy, error) {
	var p policy
	cfg, err := a.load(true)
	if err != nil {
		return p, err
	}
	return a.resolvePolicy(cfg, requested)
}
func (a *app) resolvePolicy(cfg table, requested string) (policy, error) {
	p := policy{requested: requested, name: requested}
	defaults, err := mapField(cfg, "defaults")
	if err != nil {
		return p, err
	}
	aliases, err := mapField(cfg, "aliases")
	if err != nil {
		return p, err
	}
	if _, err = mapField(cfg, "contact"); err != nil {
		return p, err
	}
	short, err := shorts(cfg, aliases)
	if err != nil {
		return p, err
	}
	if n, ok := short[requested].(string); ok {
		p.name = n
	}
	raw, ok := aliases[p.name]
	if !ok {
		return p, fail(2, "Error: unknown codex-ctl alias '%s'. Add it to [aliases] or map it in [short_aliases]; Vaultline discovery alone is not runnable.", requested)
	}
	alias, ok := raw.(table)
	if !ok {
		return p, invalid("alias '%s' must be a table.", p.name)
	}
	if !enabled(alias) {
		return p, fail(2, "Error: alias '%s' is disabled in config.", p.name)
	}
	aliasExec, err := mapField(alias, "exec")
	if err != nil {
		return p, invalid("alias '%s' exec must be a table.", p.name)
	}
	defaultsExec, err := mapField(defaults, "exec")
	if err != nil {
		return p, invalid("config field 'defaults.exec' must be a table.")
	}
	session, err := mapField(alias, "session")
	if err != nil {
		return p, invalid("alias '%s' session must be a table.", p.name)
	}
	if s := first(session, "source", "vaultline"); s != "vaultline" {
		return p, invalid("alias '%s' uses unsupported session source '%v'.", p.name, s)
	}
	p.key = text(session, "key", "")
	if p.key == "" {
		return p, invalid("alias '%s' must define session.key.", p.name)
	}
	if a.store != "" {
		_, key, ok := strings.Cut(p.key, ":")
		if !ok || key == "" {
			return p, invalid("alias '%s' session.key must use store:key syntax.", p.name)
		}
		p.key = a.store + ":" + key
	}
	delegated, ok := first(alias, "delegate", first(defaults, "delegate", false)).(bool)
	if !ok {
		return p, invalid("alias '%s' field 'delegate' must be boolean.", p.name)
	}
	p.delegate = delegated
	callers := []string{"human", "primary"}
	if !p.delegate {
		callers = append(callers, "specialist")
	}
	p.callers, ok = stringList(first(alias, "allowed_callers", first(defaults, "allowed_callers", callers)))
	if !ok {
		return p, invalid("alias '%s' field 'allowed_callers' must be a string list.", p.name)
	}
	if !contains(p.callers, a.caller) {
		return p, fail(2, "Error: caller role '%s' is not allowed to run alias '%s'.", a.caller, p.name)
	}
	for _, f := range []struct {
		name, def string
		dest      *string
	}{
		{"cd", "", &p.cwd}, {"description", "", &p.description}, {"sandbox", "workspace-write", &p.sandbox}, {"approval", "on-request", &p.approval}, {"model", "gpt-5.5", &p.model}, {"provider", "default", &p.provider},
	} {
		*f.dest, ok = first(alias, f.name, first(defaults, f.name, f.def)).(string)
		if !ok {
			return p, invalid("alias '%s' field '%s' must be a string.", p.name, f.name)
		}
	}
	p.dirs, ok = stringList(first(alias, "add_dirs", first(defaults, "add_dirs", []string{})))
	if !ok {
		return p, invalid("alias '%s' field 'add_dirs' must be a string list.", p.name)
	}
	if p.cwd != "" && !filepath.IsAbs(p.cwd) {
		return p, invalid("alias '%s' field 'cd' must use absolute paths: %s", p.name, p.cwd)
	}
	for _, dir := range p.dirs {
		if dir != "" && !filepath.IsAbs(dir) {
			return p, invalid("alias '%s' field 'add_dirs' must use absolute paths: %s", p.name, dir)
		}
	}
	p.handoff, err = handoff(cfg, false)
	if err != nil {
		return p, err
	}
	p.harnessPinned, ok = first(alias, "harness_locked", false).(bool)
	if !ok {
		return p, invalid("alias %q field harness_locked must be boolean.", p.name)
	}
	p.harnessMCP, err = mapField(alias, "harness_mcp")
	if err != nil {
		return p, err
	}
	for _, f := range []struct {
		name string
		def  bool
		dest *bool
	}{{"search", true, &p.search}, {"git_write", false, &p.gitWrite}, {"allow_extra_args", false, &p.extra}} {
		*f.dest, ok = first(alias, f.name, first(defaults, f.name, f.def)).(bool)
		if !ok {
			return p, invalid("alias '%s' field '%s' must be boolean.", p.name, f.name)
		}
	}
	p.execEnabled, ok = first(aliasExec, "enabled", first(defaultsExec, "enabled", false)).(bool)
	if !ok {
		return p, invalid("alias '%s' field 'exec.enabled' must be boolean.", p.name)
	}
	_, p.modelExplicit = alias["model"]
	return p, nil
}
func stringList(v any) ([]string, bool) {
	if s, ok := v.([]string); ok {
		return s, true
	}
	xs, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}
func contains(xs []string, s string) bool {
	for _, v := range xs {
		if v == s {
			return true
		}
	}
	return false
}
func (a *app) showPolicy(alias string) error {
	p, e := a.loadPolicy(alias)
	if e != nil {
		return e
	}
	provider, e := a.selectedProvider(p.provider)
	if e != nil {
		return e
	}
	if provider.id != "default" {
		p.model = provider.model
		p.modelExplicit = true
	}
	for _, f := range []struct {
		key   string
		value any
	}{
		{"alias", p.name}, {"requested_alias", p.requested}, {"description", p.description}, {"session_source", "vaultline"}, {"session_key", p.key}, {"sandbox", p.sandbox}, {"approval", p.approval}, {"model", p.model}, {"model_explicit", p.modelExplicit}, {"provider", provider.id}, {"provider_base_url", provider.baseURL}, {"provider_context_window", provider.context}, {"search", p.search}, {"git_write", p.gitWrite}, {"delegate", p.delegate}, {"allow_extra_args", p.extra}, {"exec_enabled", p.execEnabled}, {"cd", p.cwd}, {"add_dirs", p.dirs}, {"contact_handoff_dir", p.handoff}, {"allowed_callers", p.callers},
	} {
		switch v := f.value.(type) {
		case bool:
			word := "False"
			if v {
				word = "True"
			}
			fmt.Printf("%s: %s\n", f.key, word)
		case []string:
			fmt.Printf("%s:\n", f.key)
			for _, item := range v {
				fmt.Printf("  - %s\n", item)
			}
		case nil:
			fmt.Printf("%s: None\n", f.key)
		default:
			fmt.Printf("%s: %v\n", f.key, v)
		}
	}
	return nil
}
