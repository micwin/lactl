package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func harnessFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "tests.d", "120-harness", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPortableHarnessFixtureRoundTrips(t *testing.T) {
	assets := t.TempDir()
	data := harnessFixture(t, "codex-rollout.jsonl")
	input, err := parseNative(codexHarness, data, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Turns) != 3 {
		t.Fatalf("got %d turns", len(input.Turns))
	}
	known := make(map[string]portablePart)
	for _, turn := range input.Turns {
		for _, part := range turn.Parts {
			if part.Kind != "text" {
				known[attachmentDigest(part)] = part
			}
		}
	}
	for _, name := range []string{"pixel.png", "notes.pdf"} {
		found := false
		want := harnessFixture(t, name)
		for _, part := range known {
			found = found || bytes.Equal(part.Data, want)
		}
		if !found {
			t.Errorf("missing exact fixture attachment %s", name)
		}
	}
	for _, h := range []harness{codexHarness, piHarness, openHarness} {
		t.Run(string(h), func(t *testing.T) {
			id := nativeID(h, input.NativeID)
			data, err := renderNative(h, id, input.CWD, "sample", assets, input.Turns, time.Unix(1, 0).UTC())
			if err != nil {
				t.Fatal(err)
			}
			got, err := parseNative(h, data, known, assets)
			if err != nil {
				t.Fatal(err)
			}
			if got.NativeID != id || got.CWD != input.CWD || !reflect.DeepEqual(got.Turns, input.Turns) {
				t.Fatal("translation did not preserve the portable transcript and identity")
			}
		})
	}
}

func TestRefuseUnsupportedTranscriptAndExternalAttachment(t *testing.T) {
	if _, err := parseNative(codexHarness, harnessFixture(t, "codex-tool-rollout.jsonl"), nil, ""); err == nil {
		t.Error("accepted a tool invocation without lossless translation")
	}
	if _, err := attachmentURL("https://example.com/image.png"); err == nil {
		t.Error("accepted a remote attachment URL")
	}
	if _, err := attachmentURL("data:image/png;base64,%%!"); err == nil {
		t.Error("accepted malformed base64")
	}
}

func TestRefusePiBranches(t *testing.T) {
	_, err := parseNative(piHarness, harnessFixture(t, "pi-branch.jsonl"), nil, "")
	if err == nil || !strings.Contains(err.Error(), "branched") {
		t.Fatalf("expected the branch guard, got %v", err)
	}
}
