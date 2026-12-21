package golden_test

import (
	"encoding/json"
	"testing"

	"omm8/internal/golden"
)

// TestScaleOffsetSign reads scale 0E with C's OFFSET stepped below zero
// on 6.6.5 (C  ON-01.00, the cursor on 01): the offset keeps its sign, the
// cursor is on it, and TUNE reads without its dot (reading-6).
func TestScaleOffsetSign(t *testing.T) {
	g, err := golden.Make("../../testdata/recordings/model02/scale-offset.bin")
	if err != nil {
		t.Fatal(err)
	}
	var offsets []string
	for _, f := range g.Frames {
		var v struct {
			Kind         string
			CursorColumn *string `json:"cursor_column"`
			Params       map[string]string
		}
		if err := json.Unmarshal(f.View, &v); err != nil {
			t.Fatal(err)
		}
		if v.Kind != "scale" || v.Params["C OFFSET"] == "" {
			continue
		}
		if tune := v.Params["TUNE"]; tune != "440" {
			t.Errorf("record %d: TUNE %q", f.Record, tune)
		}
		if n := len(offsets); n == 0 || offsets[n-1] != v.Params["C OFFSET"] {
			offsets = append(offsets, v.Params["C OFFSET"])
		}
		if len(f.Cursor) == 1 && f.Cursor[0].Row == 7 && f.Cursor[0].ColStart == 7 &&
			(v.CursorColumn == nil || *v.CursorColumn != "C OFFSET") {
			t.Errorf("record %d: the cursor on C's offset reads as %v", f.Record, v.CursorColumn)
		}
	}
	if len(offsets) != 3 || offsets[0] != "00" || offsets[1] != "-01" || offsets[2] != "00" {
		t.Errorf("C OFFSET read %q, want 00, -01, 00", offsets)
	}
}
