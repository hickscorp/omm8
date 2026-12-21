package golden_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"omm8/internal/golden"
)

// TestMessages checks the messages read from the recordings: the view
// map's X, on the row below the mixer and the effect settings, is no
// message (none was shown on those views), while the M8's own messages
// (ASSIGNED MIDIMAP) still read.
func TestMessages(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/recordings/*/*.bin")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recordings: %v", err)
	}
	seen := map[string]int{}
	for _, rec := range paths {
		g, err := golden.Make(rec)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range g.Frames {
			var v struct{ Kind, Message string }
			if err := json.Unmarshal(f.View, &v); err != nil {
				t.Fatal(err)
			}
			seen[v.Message]++
			if v.Message != "" && (len(v.Message) == 1 || v.Kind == "mixer" || v.Kind == "effect settings") {
				t.Errorf("%s record %d (%s): message %q", filepath.Base(rec), f.Record, v.Kind, v.Message)
			}
		}
	}
	if seen["ASSIGNED MIDIMAP"] == 0 {
		t.Errorf("no ASSIGNED MIDIMAP read: %v", seen)
	}
}
