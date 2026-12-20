package raster_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"omm8/internal/golden"
	"omm8/internal/raster"
)

// The screen as the golden files read it, frame by frame, from real
// sessions (see internal/golden).
func TestGolden(t *testing.T) {
	paths, err := golden.Recordings("../../testdata/recordings")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			g, final, err := golden.Replay(path, func(f golden.Frame, s *raster.Screen) {
				if m, _ := s.Metrics(); !reflect.DeepEqual(f.Metrics, []int{m.CW, m.RH, m.X0, m.Y0}) {
					t.Errorf("record %d: grid %v, file %v", f.Record, m, f.Metrics)
				}
				where := fmt.Sprintf("record %d (%.3fs)", f.Record, f.At)
				lines := s.Lines()
				if !reflect.DeepEqual(nonNil(lines), nonNil(f.Lines)) {
					t.Errorf("%s: text differs\n go:\n%s\n file:\n%s", where,
						strings.Join(lines, "\n"), strings.Join(f.Lines, "\n"))
					return
				}
				if got := golden.FromRaster(s.Cursor()); !reflect.DeepEqual(got, f.Cursor) {
					t.Errorf("%s: cursor %v, file %v", where, got, f.Cursor)
				}
				accent, ok := s.AccentColor()
				if f.Accent == nil && ok || f.Accent != nil && (!ok || accent.String() != *f.Accent) {
					t.Errorf("%s: accent %v (found: %v), file %v", where, accent, ok, deref(f.Accent))
				}
				if got := golden.FromRaster(s.Accents()); !reflect.DeepEqual(got, f.Accents) {
					t.Errorf("%s: accents %v, file %v", where, got, f.Accents)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := final.Render(); got != g.FinalRender {
				t.Errorf("final render differs\n go:\n%s\n file:\n%s", got, g.FinalRender)
			}
		})
	}
}

// nonNil is s, or an empty slice for nil, as the golden files write it.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// deref is the text s points to, or "none".
func deref(s *string) string {
	if s == nil {
		return "none"
	}
	return *s
}
