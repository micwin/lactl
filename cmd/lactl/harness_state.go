package main

// Managed harness data is published by replacing one manifest after the target
// has been prepared and verified. Older generations are cold snapshots.
import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type harnessState struct {
	Version    int               `json:"version"`
	Identity   string            `json:"identity"`
	Harness    harness           `json:"harness"`
	NativeID   string            `json:"native_id"`
	CWD        string            `json:"cwd"`
	Generation string            `json:"generation"`
	Previous   string            `json:"previous,omitempty"`
	Assets     map[string]string `json:"assets"`
}

var generationPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func randomHex() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return hex.EncodeToString(b[:]), nil
}

func randomIdentity() (string, error) {
	s, err := randomHex()
	if err != nil {
		return "", err
	}
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
}

func harnessDirectory(key string) string {
	home, _ := os.UserHomeDir()
	base := env("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	return filepath.Join(base, "lactl", "harness", fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}

func harnessLocked(dir string) (func(), error) {
	if err := rejectSymlinks(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	fd, err := syscall.Open(filepath.Join(dir, ".lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = syscall.Close(fd)
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, invalid("specialist is busy; close its managed writer before switching or reopening.")
		}
		return nil, err
	}
	return func() { _ = syscall.Close(fd) }, nil
}

func readHarnessState(dir, identity, cwd string) (*harnessState, error) {
	path := filepath.Join(dir, "current.json")
	if err := rejectSymlinks(path); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, invalid("invalid managed harness manifest file.")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var state harnessState
	if err := json.Unmarshal(data, &state); err != nil || state.Version != 1 || !generationPattern.MatchString(state.Generation) {
		return nil, invalid("invalid managed harness manifest.")
	}
	if state.Identity != identity || state.CWD != cwd {
		return nil, invalid("managed harness does not match the stored identity or configured working directory.")
	}
	if _, err := parseHarness(string(state.Harness)); err != nil {
		return nil, err
	}
	if !validNativeID(state.Harness, state.NativeID) || state.NativeID != nativeID(state.Harness, state.Identity) {
		return nil, invalid("managed harness has an invalid native session identity.")
	}
	if err := rejectSymlinks(state.home(dir)); err != nil {
		return nil, err
	}
	if !existsDir(state.home(dir)) {
		return nil, invalid("managed harness runtime is missing; inspect the archived generations before retrying.")
	}
	return &state, nil
}

func (s harnessState) home(dir string) string {
	return filepath.Join(dir, "generations", s.Generation)
}

func (s harnessState) attachments(dir string) (map[string]portablePart, error) {
	files := make(map[string]portablePart, len(s.Assets))
	for digest, mime := range s.Assets {
		raw, err := hex.DecodeString(digest)
		if err != nil || len(raw) != sha256.Size || mime == "" || strings.ContainsAny(mime, "\r\n;, ") {
			return nil, invalid("invalid attachment metadata.")
		}
		path := filepath.Join(s.home(dir), "attachments", digest+attachmentExt(mime))
		data, err := readSnapshot(path, maxAttachment)
		if err != nil {
			return nil, err
		}
		part := portablePart{Kind: "file", MIME: mime, Data: data}
		if strings.HasPrefix(mime, "image/") {
			part.Kind = "image"
		}
		if attachmentDigest(part) != digest {
			return nil, invalid("managed attachment checksum mismatch.")
		}
		files[digest] = part
	}
	return files, nil
}

func readSnapshot(path string, limit int64) ([]byte, error) {
	if err := rejectSymlinks(path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, invalid("native snapshot is not a regular file or exceeds its size limit.")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := limitedRead(f)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, invalid("native snapshot exceeds its size limit.")
	}
	return data, nil
}

func writeManifest(dir string, state harnessState, replace bool) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := publish(filepath.Join(dir, "current.json"), append(data, '\n'), 0600, replace); err != nil {
		return err
	}
	return nil
}

func syncHarnessPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// A failed target remains unpublished. A successful target contains both the
// native projection and a lossless copy of the input snapshot.
func syncHarnessTree(root string) error {
	var directories []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			directories = append(directories, path)
			return nil
		}
		if !entry.Type().IsRegular() {
			return invalid("unexpected non-regular file in staged harness state.")
		}
		return syncHarnessPath(path)
	})
	if err != nil {
		return err
	}
	for i := len(directories) - 1; i >= 0; i-- {
		if err := syncHarnessPath(directories[i]); err != nil {
			return err
		}
	}
	return nil
}

func stageHarness(dir, identity string, p policy, target harness, source *harnessState, raw []byte, turns []turn) (harnessState, error) {
	name, err := randomHex()
	if err != nil {
		return harnessState{}, err
	}
	state := harnessState{Version: 1, Identity: identity, Harness: target, NativeID: nativeID(target, identity), CWD: p.cwd, Generation: name, Assets: map[string]string{}}
	if source != nil {
		state.Previous = source.Generation
	}
	home := state.home(dir)
	if err := os.MkdirAll(filepath.Dir(home), 0700); err != nil {
		return state, err
	}
	if err := os.Mkdir(home, 0700); err != nil {
		return state, err
	}
	staged := false
	defer func() {
		if !staged {
			_ = os.RemoveAll(home)
		}
	}()
	assetsDir := filepath.Join(home, "attachments")
	if err := os.Mkdir(assetsDir, 0700); err != nil {
		return state, err
	}
	attachments := map[string]portablePart{}
	for _, t := range turns {
		for _, part := range t.Parts {
			if part.Kind == "text" {
				continue
			}
			digest := attachmentDigest(part)
			if old, ok := attachments[digest]; ok {
				if old.MIME != part.MIME {
					return state, invalid("one attachment has conflicting MIME types.")
				}
				continue
			}
			attachments[digest], state.Assets[digest] = part, part.MIME
			if err := writeExclusive(filepath.Join(assetsDir, digest+attachmentExt(part.MIME)), part.Data, 0600); err != nil {
				return state, err
			}
		}
	}
	if raw != nil {
		if err := writeExclusive(filepath.Join(home, "source.snapshot"), raw, 0600); err != nil {
			return state, err
		}
	}
	if err := state.prepareRuntime(dir, p); err != nil {
		return state, err
	}
	data, err := renderNative(target, state.NativeID, p.cwd, p.name, assetsDir, turns, time.Now())
	if err != nil {
		return state, err
	}
	if len(data) > maxHarnessFile {
		return state, invalid("translated native session exceeds the 128 MiB limit.")
	}
	if err = state.installNative(dir, data); err != nil {
		return state, err
	}
	native, err := state.snapshot(dir)
	if err != nil {
		return state, err
	}
	if err := state.verifyRuntime(dir, p); err != nil {
		return state, err
	}
	out, err := parseNative(target, native, attachments, assetsDir)
	if err != nil {
		return state, err
	}
	if err := state.checkLog(out); err != nil {
		return state, err
	}
	expected := turns
	if expected == nil {
		expected = []turn{}
	}
	if !reflect.DeepEqual(expected, out.Turns) {
		return state, invalid("destination transcript or attachments failed round-trip verification.")
	}
	manifest, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return state, err
	}
	if err := writeExclusive(filepath.Join(home, "generation.json"), append(manifest, '\n'), 0600); err != nil {
		return state, err
	}
	if err := syncHarnessTree(home); err != nil {
		return state, err
	}
	if err := syncHarnessPath(filepath.Dir(home)); err != nil {
		return state, err
	}
	staged = true
	return state, nil
}

func (s harnessState) checkLog(log portableLog) error {
	if log.NativeID != s.NativeID || filepath.Clean(log.CWD) != s.CWD {
		return invalid("native session identity or working directory does not match its manifest.")
	}
	return nil
}

func (s harnessState) verify(dir string) ([]byte, portableLog, error) {
	files, err := s.attachments(dir)
	if err != nil {
		return nil, portableLog{}, err
	}
	data, err := s.snapshot(dir)
	if err != nil {
		return nil, portableLog{}, err
	}
	log, err := parseNative(s.Harness, data, files, filepath.Join(s.home(dir), "attachments"))
	if err != nil {
		return nil, portableLog{}, err
	}
	if err := s.checkLog(log); err != nil {
		return nil, portableLog{}, err
	}
	return data, log, nil
}

func checkUnchanged(s harnessState, dir string, snapshot []byte) error {
	current, err := s.snapshot(dir)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, snapshot) {
		return invalid("source changed during the switch; close any external writer before retrying.")
	}
	return nil
}
