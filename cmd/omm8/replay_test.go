package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"omm8/internal/recording"
	"omm8/internal/wire"
)

// replay --steps names each step by every button held in it, with its
// arrow presses counted: edit+left*2, not edit.
func TestReplayStepsNameTheWholeChord(t *testing.T) {
	var buf bytes.Buffer
	w, err := recording.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []wire.Buttons{
		wire.Edit, wire.Edit | wire.Left, wire.Edit, wire.Edit | wire.Left, wire.Edit, 0,
		wire.Shift, wire.Shift | wire.Right, wire.Shift, 0,
		wire.Down, 0,
	} {
		if err := w.Write(recording.ToM8, wire.Controller(b)); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "steps.bin")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := replay([]string{"--steps", path}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"before press #1 (edit+left*2) @", "before press #2 (shift+right) @", "before press #3 (down) @"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}

// A recording cut short (omm8 killed mid-write) shows what came before
// the cut, and says so.
func TestReplayTruncated(t *testing.T) {
	b, err := os.ReadFile("../../testdata/recordings/model02/first.bin")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cut.bin")
	if err := os.WriteFile(path, b[:20000], 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := replay([]string{path}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"===== final =====", "ends in a cut record", "view:"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}
