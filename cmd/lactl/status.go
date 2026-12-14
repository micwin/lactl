package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type vaultlineStatus struct {
	Store         string   `json:"store"`
	SessionStores []string `json:"session_stores"`
	Binary        *string  `json:"binary"`
	Version       *string  `json:"version"`
}

func (a *app) status(args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return invalid("usage: lactl status [--json]")
	}
	cfg, err := a.load(false)
	if err != nil {
		return err
	}
	aliases, err := mapField(cfg, "aliases")
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(filepath.Dir(a.config))
	if err != nil {
		return err
	}
	names := enabledAliases(aliases)
	result := struct {
		Version   string          `json:"version"`
		ConfigDir string          `json:"config_dir"`
		Sessions  int             `json:"sessions"`
		Vaultline vaultlineStatus `json:"vaultline"`
	}{version, dir, len(names), a.vaultlineStatus(aliases, names)}

	if asJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	fmt.Printf("Version: %s\nConfig directory: %s\nSessions (configured): %d\n", result.Version, result.ConfigDir, result.Sessions)
	fmt.Printf("Vaultline store (discovery): %s\n", result.Vaultline.Store)
	stores := strings.Join(result.Vaultline.SessionStores, ", ")
	if stores == "" {
		stores = "none"
	}
	fmt.Printf("Vaultline session stores: %s\n", stores)
	fmt.Printf("Vaultline binary: %s\nVaultline version: %s\n", displayStatusValue(result.Vaultline.Binary), displayStatusValue(result.Vaultline.Version))
	return nil
}

func (a *app) vaultlineStatus(aliases table, names []string) vaultlineStatus {
	stores := table{}
	for _, name := range names {
		policy := aliases[name].(table)
		session, err := mapField(policy, "session")
		if err != nil || text(session, "source", "vaultline") != "vaultline" {
			continue
		}
		store, key, qualified := strings.Cut(text(session, "key", ""), ":")
		if !qualified || store == "" || key == "" {
			continue
		}
		if a.store != "" {
			store = a.store
		}
		stores[store] = nil
	}
	result := vaultlineStatus{Store: a.discoveryStore(), SessionStores: sortedKeys(stores)}
	path, err := exec.LookPath("vaultline")
	if err != nil {
		return result
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return result
	}
	result.Binary = &path
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.WaitDelay = 250 * time.Millisecond
	if data, err := cmd.Output(); err == nil {
		if value := strings.TrimSpace(string(data)); value != "" {
			result.Version = &value
		}
	}
	return result
}

func displayStatusValue(value *string) string {
	if value == nil {
		return "unavailable"
	}
	return *value
}
