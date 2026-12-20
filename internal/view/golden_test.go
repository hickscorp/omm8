package view_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"omm8/internal/golden"
	"omm8/internal/raster"
	"omm8/internal/view"
)

// Views as the golden files have them, frame by frame, from real sessions
// (see internal/golden).
func TestGolden(t *testing.T) {
	paths, err := golden.Recordings("../../testdata/recordings")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	kinds := map[string]int{}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			_, _, err := golden.Replay(path, func(f golden.Frame, s *raster.Screen) {
				v := view.Parse(s)
				kinds[v.Kind]++
				got, want := asAny(t, v), asAny(t, f.View)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("record %d (%.3fs), %s: %s\n%s", f.Record, f.At, v.Summary(),
						diff(got.(map[string]any), want.(map[string]any)), strings.Join(f.Lines, "\n"))
				}
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Logf("views checked: %v", kinds)
}

// asAny turns v into plain JSON values (maps, slices, numbers), as the
// golden files hold them.
func asAny(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if raw, ok := v.(json.RawMessage); ok {
		b = raw
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// diff lists the keys whose values differ between got and want, one per
// line.
func diff(got, want map[string]any) string {
	var keys []string
	for k := range want {
		keys = append(keys, k)
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		if !reflect.DeepEqual(got[k], want[k]) {
			out = append(out, fmt.Sprintf("  %s: go %v, file %v", k, got[k], want[k]))
		}
	}
	return strings.Join(out, "\n")
}
