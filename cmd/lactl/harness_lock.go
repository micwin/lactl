package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"syscall"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

func (a *app) setHarnessPinned(p policy, pinned bool) error {
	if a.caller != "human" && a.caller != "primary" {
		return invalid("harness policy changes require a human or primary caller.")
	}
	path, err := filepath.EvalSymlinks(a.config)
	if err != nil {
		return err
	}
	unlock, err := harnessLocked(harnessDirectory(p.key))
	if err != nil {
		return err
	}
	defer unlock()
	id, err := bindingIfPresent(p.key)
	if err != nil {
		return err
	}
	release, err := identityWriterLock(id)
	if err != nil {
		return err
	}
	defer release()

	fd, err := syscall.Open(path+".new.lock", syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return invalid("session config is busy; retry the harness policy change.")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	old, err := readSnapshot(path, 8<<20)
	if err != nil {
		return err
	}
	var cfg table
	if err := toml.Unmarshal(old, &cfg); err != nil {
		return invalid("cannot edit invalid session config.")
	}
	fresh, err := a.resolvePolicy(cfg, p.requested)
	if err != nil {
		return err
	}
	if fresh.key != p.key || fresh.name != p.name {
		return invalid("alias changed while acquiring the harness lock; retry.")
	}
	currentID, err := bindingIfPresent(p.key)
	if err != nil {
		return err
	}
	if currentID != id {
		return invalid("binding changed during the harness policy edit; retry.")
	}
	cfg["aliases"].(table)[p.name].(table)["harness_locked"] = pinned
	effective, err := a.pinnedAlias(cfg, p.key, id)
	if err != nil {
		return err
	}
	if fresh.harnessPinned != pinned {
		updated, err := editHarnessPinned(old, p.name, pinned)
		if err != nil {
			return err
		}
		var candidate table
		if toml.Unmarshal(updated, &candidate) != nil || !reflect.DeepEqual(cfg, candidate) {
			return invalid("harness policy edit would change other session config.")
		}
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(current, old) {
			return invalid("session config changed concurrently; retry.")
		}
		if err := publish(path, updated, info.Mode().Perm(), true); err != nil {
			return err
		}
		if err := syncHarnessPath(filepath.Dir(path)); err != nil {
			return err
		}
	}
	fmt.Printf("Alias: %s\nLocked: %t\n", p.name, effective != "")
	return nil
}

// Edit the parsed token or insert a field in an explicit alias table. Preserve
// comments and every byte outside the field, including unrelated tables.
func editHarnessPinned(data []byte, name string, pinned bool) ([]byte, error) {
	var parser unstable.Parser
	parser.Reset(data)
	inAlias, insert := false, -1
	value := strconv.FormatBool(pinned)
	for parser.NextExpression() {
		expr := parser.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			key := expr.Key()
			inAlias = expr.Kind == unstable.Table && key.Next() && string(key.Node().Data) == "aliases" &&
				key.Next() && string(key.Node().Data) == name && key.IsLast()
			if inAlias {
				start := int(key.Node().Raw.Offset)
				eol := bytes.IndexByte(data[start:], '\n')
				insert = len(data)
				if eol >= 0 {
					insert = start + eol + 1
				}
			}
		case unstable.KeyValue:
			key := expr.Key()
			if inAlias && key.Next() && key.IsLast() && string(key.Node().Data) == "harness_locked" {
				r := parser.Range(expr.Value().Data)
				out := append(bytes.Clone(data[:r.Offset]), value...)
				return append(out, data[r.Offset+r.Length:]...), nil
			}
		}
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	if insert < 0 {
		return nil, invalid("use an explicit [aliases.%q] table to edit its harness lock.", name)
	}
	out := bytes.Clone(data[:insert])
	if insert > 0 && data[insert-1] != '\n' {
		out = append(out, '\n')
	}
	out = append(out, "harness_locked = "+value+"\n"...)
	return append(out, data[insert:]...), nil
}
