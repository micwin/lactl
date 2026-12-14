package main

import (
	"path/filepath"
	"strings"
)

// A missing key has no identity yet. Other lookup failures are ambiguous and
// must prevent mutation when checking whether a protected identity is involved.
func bindingIfPresent(key string) (string, error) {
	out, diagnostic, err := vault("secret", "get", key)
	if err != nil {
		if strings.Contains(strings.ToLower(diagnostic), "secret not found in ") {
			return "", nil
		}
		return "", invalid("cannot verify session binding for Vaultline key %q.", key)
	}
	id := strings.NewReplacer("\r", "", "\n", "").Replace(out)
	if id == "" {
		return "", invalid("Vaultline key %q returned an empty session id.", key)
	}
	return id, nil
}

func identityWriterLock(id string) (func(), error) {
	if id == "" {
		return func() {}, nil
	}
	dir := filepath.Join(filepath.Dir(harnessDirectory("")), "identities",
		filepath.Base(harnessDirectory(strings.ToLower(id))))
	return harnessLocked(dir)
}

// Read all declared pins independently of whether the caller can launch the
// alias that owns a pin. Check both configured and effective store keys.
func (a *app) pinnedAlias(cfg table, key, id string) (string, error) {
	aliases, err := mapField(cfg, "aliases")
	if err != nil {
		return "", err
	}
	checked := map[string]string{}
	for _, name := range sortedKeys(aliases) {
		entry, err := mapField(aliases, name)
		if err != nil {
			return "", err
		}
		pinned, ok := first(entry, "harness_locked", false).(bool)
		if !ok {
			return "", invalid("alias %q field harness_locked must be boolean.", name)
		}
		if !pinned {
			continue
		}
		configured := *a
		configured.store = ""
		base, err := configured.aliasSessionKey(entry, name)
		if err != nil {
			return "", err
		}
		effective, err := a.aliasSessionKey(entry, name)
		if err != nil {
			return "", err
		}
		for _, candidate := range []string{base, effective} {
			if candidate == key {
				return name, nil
			}
			if id == "" {
				continue
			}
			value, seen := checked[candidate]
			if !seen {
				value, err = bindingIfPresent(candidate)
				if err != nil {
					return "", err
				}
				checked[candidate] = value
			}
			if strings.EqualFold(value, id) {
				return name, nil
			}
		}
	}
	return "", nil
}

func (a *app) requireUnpinned(cfg table, key, id string) error {
	name, err := a.pinnedAlias(cfg, key, id)
	if err != nil {
		return err
	}
	if name != "" {
		return invalid("harness is locked by alias %q; unlock the protecting policy before changing this session.", name)
	}
	return nil
}

func (a *app) checkSwitchPin(p policy, id string) error {
	cfg, err := a.load()
	if err != nil {
		return err
	}
	fresh, err := a.resolvePolicy(cfg, p.requested)
	if err != nil {
		return err
	}
	if fresh.key != p.key || fresh.name != p.name || fresh.cwd != p.cwd {
		return invalid("alias changed during the harness operation; retry.")
	}
	return a.requireUnpinned(cfg, p.key, id)
}

// Call with the key writer lock held. Explicit imports can affect both the
// existing identity and the proposed one, so keep both protected until done.
func (a *app) lockCreationIdentities(p policy, proposed string) (func(), error) {
	before, err := bindingIfPresent(p.key)
	if err != nil {
		return nil, err
	}
	releaseBefore, err := identityWriterLock(before)
	if err != nil {
		return nil, err
	}
	releaseProposed := func() {}
	release := func() { releaseProposed(); releaseBefore() }
	if !strings.EqualFold(before, proposed) {
		unlock, err := identityWriterLock(proposed)
		if err != nil {
			release()
			return nil, err
		}
		releaseProposed = unlock
	}
	if err := a.checkSwitchPin(p, before); err != nil {
		release()
		return nil, err
	}
	if proposed != "" && !strings.EqualFold(before, proposed) {
		if err := a.checkSwitchPin(p, proposed); err != nil {
			release()
			return nil, err
		}
	}
	after, err := bindingIfPresent(p.key)
	if err != nil || after != before {
		release()
		return nil, invalid("binding could not be confirmed before creation.")
	}
	return release, nil
}
