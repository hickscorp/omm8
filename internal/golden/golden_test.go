package golden_test

import (
	"encoding/json"
	"flag"
	"path/filepath"
	"reflect"
	"testing"

	"omm8/internal/golden"
)

var update = flag.Bool("update", false, "rewrite the golden files from the recordings")

// The golden files are what omm8 reads from the recordings. A change to
// how it reads the screen shows here first: check the difference, then
// rewrite them with `go test ./internal/golden -update`.
func TestMake(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/recordings/*/*.bin")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recordings: %v", err)
	}
	for _, rec := range paths {
		t.Run(filepath.Base(rec), func(t *testing.T) {
			if *update {
				g, err := golden.Write(rec)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("%d frames", len(g.Frames))
				return
			}
			got, err := golden.Make(rec)
			if err != nil {
				t.Fatal(err)
			}
			want, err := golden.Load(rec[:len(rec)-len(".bin")] + ".golden.json")
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Frames) != len(want.Frames) {
				t.Errorf("%d frames, the file has %d", len(got.Frames), len(want.Frames))
			}
			for i := range min(len(got.Frames), len(want.Frames)) {
				g, w := asAny(t, got.Frames[i]), asAny(t, want.Frames[i])
				if !reflect.DeepEqual(g, w) {
					t.Errorf("frame %d (record %d) differs:\n got  %v\n file %v", i, want.Frames[i].Record, g, w)
					break
				}
			}
			if got.FinalRender != want.FinalRender {
				t.Errorf("final render differs")
			}
		})
	}
}

// asAny is v through JSON, for comparisons that ignore Go types.
func asAny(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
