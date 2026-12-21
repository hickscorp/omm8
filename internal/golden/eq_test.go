package golden_test

import (
	"encoding/json"
	"slices"
	"testing"

	"omm8/internal/golden"
)

// TestEQGainSign reads the mix's EQ with LOW GAIN stepped below zero on
// 6.6.5 (GAIN -02.25, the cursor on 02.25, the sign a column left of it),
// down to -40.00 and back: the gain keeps its sign, and the cursor is on
// it (device pass 2).
func TestEQGainSign(t *testing.T) {
	g, err := golden.Make("../../testdata/recordings/model02/eq-gain-sign.bin")
	if err != nil {
		t.Fatal(err)
	}
	var gains []string
	for _, f := range g.Frames {
		var v struct {
			Kind         string
			CursorColumn *string `json:"cursor_column"`
			Params       map[string]string
		}
		if err := json.Unmarshal(f.View, &v); err != nil {
			t.Fatal(err)
		}
		if v.Kind != "mix eq" || v.Params["LOW GAIN"] == "" {
			continue
		}
		if n := len(gains); n == 0 || gains[n-1] != v.Params["LOW GAIN"] {
			gains = append(gains, v.Params["LOW GAIN"])
		}
		if len(f.Cursor) == 1 && f.Cursor[0].Row == 17 && f.Cursor[0].ColStart == 7 &&
			(v.CursorColumn == nil || *v.CursorColumn != "LOW GAIN") {
			t.Errorf("record %d: the cursor on LOW GAIN reads as %v", f.Record, v.CursorColumn)
		}
	}
	t.Logf("LOW GAIN read %q", gains)
	for _, want := range []string{"-00.25", "-01.25", "-02.25", "-10.00", "-40.00", "01.00", "02.00"} {
		if !slices.Contains(gains, want) {
			t.Errorf("LOW GAIN never read %s: %q", want, gains)
		}
	}
	for _, unsigned := range []string{"00.25", "01.25", "02.25", "10.00", "40.00"} {
		if slices.Contains(gains, unsigned) {
			t.Errorf("LOW GAIN read %s, without its sign: %q", unsigned, gains)
		}
	}
}
