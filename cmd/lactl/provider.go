package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type provider struct {
	id, model, baseURL string
	context            any
	args               []string
}

var providerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func jsonText(v any, compact bool) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	out := strings.TrimSuffix(b.String(), "\n")
	if !compact { // Provider lists historically use a space between JSON array elements.
		if xs, ok := v.([]string); ok {
			parts := make([]string, len(xs))
			for i, s := range xs {
				parts[i] = jsonText(s, true)
			}
			return "[" + strings.Join(parts, ", ") + "]"
		}
	}
	return out
}
func (a *app) providers(required bool) (string, map[string]provider, error) {
	out := map[string]provider{"default": {id: "default"}}
	if _, err := os.Stat(a.config); os.IsNotExist(err) && !required {
		return "default", out, nil
	}
	cfg, err := a.load(required)
	if err != nil {
		return "", nil, err
	}
	items, err := mapField(cfg, "providers")
	if err != nil {
		return "", nil, fail(2, "%s", err)
	}
	defs, err := mapField(cfg, "defaults")
	if err != nil {
		return "", nil, fail(2, "%s", err)
	}
	def := text(defs, "provider", "default")
	if def == "" {
		return "", nil, fail(2, "Error: defaults.provider must be a non-empty string")
	}
	for _, name := range sortedKeys(items) {
		p, d := providerFrom(name, items[name])
		if d != nil {
			return "", nil, d
		}
		out[name] = p
	}
	if _, ok := out[def]; !ok {
		return "", nil, fail(2, "Error: unknown provider '%s' in defaults.provider", def)
	}
	return def, out, nil
}
func providerFrom(name string, raw any) (provider, error) {
	p := provider{id: name}
	failProvider := func(format string, args ...any) (provider, error) { return p, fail(2, "Error: "+format, args...) }
	if name == "default" || !providerName.MatchString(name) {
		return failProvider("provider names must be simple identifiers; 'default' is reserved")
	}
	t, ok := raw.(table)
	if !ok {
		return failProvider("provider '%s' must be a table", name)
	}
	allowed := []string{"name", "model", "base_url", "wire_api", "context_window", "supports_websockets", "api_key_env", "api_key_secret", "reasoning_effort"}
	for k := range t {
		if !contains(allowed, k) {
			return failProvider("provider '%s' contains unsupported settings; store only credential references", name)
		}
	}
	p.model = text(t, "model", "")
	p.baseURL = text(t, "base_url", "")
	for _, field := range []string{"model", "base_url"} {
		if strings.TrimSpace(text(t, field, "")) == "" {
			return failProvider("provider '%s' must define a non-empty %s", name, field)
		}
	}
	u, err := url.Parse(p.baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return failProvider("provider '%s' base_url must be HTTP(S) without embedded credentials, query, or fragment", name)
	}
	if strings.ContainsFunc(p.baseURL+p.model, func(c rune) bool { return c < 32 }) {
		return failProvider("provider '%s' contains control characters", name)
	}
	if text(t, "wire_api", "responses") != "responses" {
		return failProvider("provider '%s' wire_api must be 'responses'", name)
	}
	var window int64
	if v, ok := t["context_window"]; ok {
		window, ok = v.(int64)
		if !ok || window <= 0 {
			return failProvider("provider '%s' context_window must be a positive integer", name)
		}
		p.context = window
	}
	for _, field := range []string{"name", "api_key_env", "api_key_secret"} {
		if v, ok := t[field]; ok {
			if s, ok := v.(string); !ok || strings.TrimSpace(s) == "" {
				return failProvider("provider '%s' %s must be a non-empty string", name, field)
			}
		}
	}
	keyEnv, keySecret := text(t, "api_key_env", ""), text(t, "api_key_secret", "")
	if keyEnv != "" && !envName.MatchString(keyEnv) {
		return failProvider("provider '%s' api_key_env must name an environment variable", name)
	}
	if keyEnv != "" && keySecret != "" {
		return failProvider("provider '%s' cannot combine api_key_secret and api_key_env", name)
	}
	ws, ok := first(t, "supports_websockets", false).(bool)
	if !ok {
		return failProvider("provider '%s' supports_websockets must be boolean", name)
	}
	effort := text(t, "reasoning_effort", "")
	if _, ok := t["reasoning_effort"]; ok && !contains([]string{"none", "minimal", "low", "medium", "high", "xhigh"}, effort) {
		return failProvider("provider '%s' reasoning_effort is unsupported", name)
	}
	p.args = []string{"--model", p.model}
	config := func(k string, v any) { p.args = append(p.args, "-c", k+"="+jsonText(v, false)) }
	prefix := "model_providers." + name + "."
	config("model_provider", name)
	config(prefix+"name", text(t, "name", name))
	config(prefix+"base_url", p.baseURL)
	config(prefix+"wire_api", "responses")
	config(prefix+"supports_websockets", ws)
	config(prefix+"capabilities.remote_compaction", "unsupported")
	if effort != "" {
		config("model_reasoning_effort", effort)
	}
	if keySecret != "" {
		config(prefix+"auth.command", "vaultline")
		config(prefix+"auth.args", []string{"secret", "get", keySecret})
	} else {
		config(prefix+"requires_openai_auth", false)
		if keyEnv != "" {
			config(prefix+"env_key", keyEnv)
		}
	}
	if window > 0 {
		config("model_context_window", window)
		config("model_auto_compact_token_limit", window/10*9+(window%10)*9/10)
	}
	return p, nil
}
func (a *app) selectedProvider(requested string) (provider, error) {
	if a.provider != "" {
		requested = a.provider
	}
	def, all, err := a.providers(requested != "" && requested != "default")
	if err != nil {
		return provider{}, err
	}
	if requested == "" {
		requested = def
	}
	p, ok := all[requested]
	if !ok {
		return p, fail(2, "Error: unknown provider '%s'; use --provider-list", requested)
	}
	return p, nil
}
func (a *app) listProviders() error {
	def, all, err := a.providers(true)
	if err != nil {
		return err
	}
	fmt.Println("  PROVIDER\tMODEL\tENDPOINT\tCONTEXT")
	marker := func(n string) string {
		if n == def {
			return "*"
		}
		return " "
	}
	fmt.Printf("%s default\t(alias/Codex config)\t(Codex config)\t(Codex config)\n", marker("default"))
	names := table{}
	for k := range all {
		if k != "default" {
			names[k] = nil
		}
	}
	for _, n := range sortedKeys(names) {
		p := all[n]
		v := p.context
		if v == nil {
			v = "(Codex config)"
		}
		fmt.Printf("%s %s\t%s\t%s\t%v\n", marker(n), n, p.model, p.baseURL, v)
	}
	fmt.Println("* default selection; aliases and --provider may override it.")
	return nil
}
