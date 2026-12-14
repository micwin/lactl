package main

// Commands for explicit, identity-preserving harness transitions.
import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (a *app) harnessOption(value string) error {
	if a.harness != "" {
		return invalid("duplicate --harness selection.")
	}
	h, err := parseHarness(value)
	if err == nil {
		a.harness = h
	}
	return err
}

func (a *app) extractHarness(args []string) ([]string, error) {
	out := make([]string, 0, len(args))
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		name, value, equal := strings.Cut(arg, "=")
		if name != "--harness" {
			out = append(out, arg)
			continue
		}
		if !equal {
			if len(args) == 0 || strings.HasPrefix(args[0], "-") {
				return nil, invalid("--harness requires codex, opencode, or pi.")
			}
			value, args = args[0], args[1:]
		}
		if err := a.harnessOption(value); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (a *app) harnessCommand(args []string) error {
	if err := a.rejectOptions("harness", false, false, false); err != nil {
		return err
	}
	if len(args) < 2 {
		return invalid("usage: lactl harness (show|check|switch|lock|unlock) <alias> [--harness NAME] [--source PATH]")
	}
	command, alias, options := args[0], args[1], args[2:]
	if !contains([]string{"show", "check", "switch", "lock", "unlock"}, command) {
		return invalid("unknown harness subcommand '%s'.", command)
	}
	source := ""
	if command != "switch" && (len(options) != 0 || a.harness != "") {
		return invalid("harness %s requires exactly one alias.", command)
	}
	if command == "switch" {
		rest, err := a.extractHarness(options)
		if err != nil {
			return err
		}
		if a.harness == "" {
			return invalid("harness switch requires --harness codex, opencode, or pi.")
		}
		if len(rest) != 0 {
			if len(rest) != 2 || rest[0] != "--source" || rest[1] == "" {
				return invalid("harness switch accepts only --source PATH in addition to --harness.")
			}
			source = rest[1]
		}
	}
	p, err := a.loadPolicy(alias)
	if err != nil {
		return err
	}
	if command == "lock" || command == "unlock" {
		return a.setHarnessPinned(p, command == "lock")
	}
	if command == "switch" {
		return a.switchHarness(p, source)
	}
	if err := require("vaultline"); err != nil {
		return err
	}
	id, err := sessionID(p.key)
	if err != nil {
		return err
	}
	if !uuidPattern.MatchString(id) {
		return invalid("harness management requires a valid persistent specialist UUID.")
	}
	dir := harnessDirectory(p.key)
	state, err := readHarnessState(dir, id, p.cwd)
	if err != nil {
		return err
	}
	if command == "show" {
		cfg, err := a.load()
		if err != nil {
			return err
		}
		pin, err := a.pinnedAlias(cfg, p.key, id)
		if err != nil {
			return err
		}
		fmt.Printf("Locked: %t\n", pin != "")
		if state == nil {
			fmt.Println("Harness: codex\nManaged: false")
		} else {
			fmt.Printf("Harness: %s\nManaged: true\nRuntime directory: %s\n", state.Harness, state.home(dir))
		}
		return nil
	}
	if command == "check" {
		if state == nil {
			return invalid("specialist still uses unmanaged Codex storage; import an explicit rollout to manage it.")
		}
		unlock, err := harnessLocked(dir)
		if err != nil {
			return err
		}
		defer unlock()
		release, err := identityWriterLock(id)
		if err != nil {
			return err
		}
		defer release()
		state, err = readHarnessState(dir, id, p.cwd)
		if err != nil {
			return err
		}
		if state == nil {
			return invalid("managed harness manifest disappeared.")
		}
		if err := state.verifyRuntime(dir, p); err != nil {
			return err
		}
		_, log, err := state.verify(dir)
		if err != nil {
			return err
		}
		fmt.Printf("Verified %s harness: %d portable turns.\n", state.Harness, len(log.Turns))
		return nil
	}
	return nil
}

func (a *app) validateHarnessPolicy(p policy, h harness) error {
	if p.cwd == "" || !existsDir(p.cwd) || filepath.Clean(realPath(p.cwd)) != p.cwd {
		return invalid("managed harnesses require a real, absolute project working directory.")
	}
	if h != codexHarness && (p.sandbox != "danger-full-access" || p.approval != "never") {
		return invalid("this harness requires an existing danger-full-access / never alias policy; no sandbox downgrade was applied.")
	}
	if _, err := parseMCP(p.harnessMCP); err != nil {
		return err
	}
	return requireHarness(h)
}

func (a *app) switchHarness(p policy, source string) error {
	if p.harnessPinned {
		return invalid("harness for alias %q is locked; use harness unlock first.", p.name)
	}
	dir := harnessDirectory(p.key)
	unlock, err := harnessLocked(dir)
	if err != nil {
		return err
	}
	defer unlock()
	fresh, err := a.loadPolicy(p.requested)
	if err != nil {
		return err
	}
	if fresh.key != p.key || fresh.name != p.name {
		return invalid("alias changed while acquiring the harness lock; retry.")
	}
	p = fresh
	if p.harnessPinned {
		return invalid("harness for alias %q is locked; use harness unlock first.", p.name)
	}
	if err := require("vaultline"); err != nil {
		return err
	}
	id, err := sessionID(p.key)
	if err != nil {
		return err
	}
	if !uuidPattern.MatchString(id) {
		return invalid("harness management requires a valid persistent specialist UUID.")
	}
	release, err := identityWriterLock(id)
	if err != nil {
		return err
	}
	defer release()
	if err := a.checkSwitchPin(p, id); err != nil {
		return err
	}
	if err := a.validateHarnessPolicy(p, a.harness); err != nil {
		return err
	}
	current, err := readHarnessState(dir, id, p.cwd)
	if err != nil {
		return err
	}
	var raw []byte
	var log portableLog
	if current != nil {
		if source != "" {
			return invalid("--source is only accepted for first adoption of an unmanaged Codex rollout.")
		}
		if current.Harness == a.harness {
			if err := current.verifyRuntime(dir, p); err != nil {
				return err
			}
			_, log, err := current.verify(dir)
			if err != nil {
				return err
			}
			fmt.Printf("Already using %s; verified %d portable turns.\n", current.Harness, len(log.Turns))
			return nil
		}
		raw, log, err = current.verify(dir)
	} else {
		if source == "" {
			return invalid("first switch from unmanaged Codex requires --source PATH to its exact rollout JSONL; no shared storage is modified.")
		}
		raw, err = readSnapshot(source, maxHarnessFile)
		if err == nil {
			log, err = parseNative(codexHarness, raw, nil, "")
		}
		if err == nil && (log.NativeID != id || filepath.Clean(log.CWD) != p.cwd) {
			return invalid("source Codex rollout does not match the stored identity and configured working directory.")
		}
	}
	if err != nil {
		return err
	}
	next, err := stageHarness(dir, id, p, a.harness, current, raw, log.Turns)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(next.home(dir))
		}
	}()
	// Detect changes by external writers without deleting shared data. Managed
	// launches are already excluded by the per-binding lock.
	if current != nil {
		err = checkUnchanged(*current, dir, raw)
	} else {
		var reread []byte
		reread, err = readSnapshot(source, maxHarnessFile)
		if err == nil && !bytes.Equal(raw, reread) {
			err = invalid("source changed during the switch; close any external writer before retrying.")
		}
	}
	if err != nil {
		return err
	}
	currentID, err := sessionID(p.key)
	if err != nil {
		return err
	}
	if currentID != id {
		return invalid("Vaultline identity changed during the switch; no harness was activated.")
	}
	if err := a.checkSwitchPin(p, id); err != nil {
		return err
	}
	if err := writeManifest(dir, next, current != nil); err != nil {
		return err
	}
	committed = true
	if err := syncHarnessPath(dir); err != nil {
		return invalid("harness was activated but directory sync failed; run harness check before retrying.")
	}
	fmt.Printf("Switched %s to %s; verified %d portable turns. Previous data remains inactive.\n", p.name, next.Harness, len(log.Turns))
	return nil
}

// Fresh managed sessions are materialized offline. The stable identity never
// encodes a native harness identifier and is written only once to Vaultline.
func (a *app) createManaged(p policy) error {
	if p.harnessPinned {
		return invalid("harness for alias %q is locked; use harness unlock first.", p.name)
	}
	if err := a.validateHarnessPolicy(p, a.harness); err != nil {
		return err
	}
	dir := harnessDirectory(p.key)
	unlock, err := harnessLocked(dir)
	if err != nil {
		return err
	}
	defer unlock()
	release, err := a.lockCreationIdentities(p, "")
	if err != nil {
		return err
	}
	defer release()
	if err := absentKey(p.key); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(dir, "current.json")); !os.IsNotExist(err) {
		return invalid("managed identity already exists or could not be checked; inspect recovery state first.")
	}
	id, err := randomIdentity()
	if err != nil {
		return err
	}
	state, err := stageHarness(dir, id, p, a.harness, nil, nil, nil)
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(state.home(dir))
		}
	}()
	if err := absentKey(p.key); err != nil {
		return err
	}
	if err := writeManifest(dir, state, false); err != nil {
		return err
	}
	published = true
	// Retain the manifest if Vaultline fails: a retry cannot allocate a
	// replacement identity for an already materialized native session.
	if err := syncHarnessPath(dir); err != nil {
		return invalid("failed to sync managed session recovery; do not retry before checking the local manifest.")
	}
	if err := storeBinding(p.key, id); err != nil {
		return invalid("binding failed; managed session retained for recovery. Do not retry allocation.")
	}
	return nil
}

func (a *app) managedLaunch(p policy, id string, interactive, jsonOutput bool, prompt string, extra []string) (bool, error) {
	dir := harnessDirectory(p.key)
	path := filepath.Join(dir, "current.json")
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		if len(p.harnessMCP) != 0 {
			return true, invalid("portable MCP policy requires a managed harness; use harness switch before launching.")
		}
		return false, nil
	} else if err != nil {
		return true, err
	}
	unlock, err := harnessLocked(dir)
	if err != nil {
		return true, err
	}
	defer unlock()
	release, err := identityWriterLock(id)
	if err != nil {
		return true, err
	}
	defer release()
	state, err := readHarnessState(dir, id, p.cwd)
	if err != nil {
		return true, err
	}
	if state == nil {
		return true, invalid("managed harness manifest disappeared.")
	}
	if len(extra) != 0 {
		return true, invalid("managed harness launches accept no raw native arguments.")
	}
	if strings.HasPrefix(prompt, "/") && state.Harness == piHarness {
		// In interactive Pi, slash commands are harness actions rather than
		// literal prompt text. Leave them to the human in the native UI.
		return true, invalid("Pi managed exec does not accept a slash command as a prompt.")
	}
	return true, a.launchManaged(dir, *state, p, interactive, jsonOutput, prompt)
}
