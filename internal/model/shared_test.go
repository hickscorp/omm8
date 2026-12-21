package model

import (
	"testing"
	"time"

	"omm8/internal/profile"
	"omm8/internal/view"
)

// A chain's shared mark is kept as its view last showed it, until omm8
// marks everything stale.
func TestGridShared(t *testing.T) {
	p := profile.Fallback()
	m := New(&p.Firmware.Layout)
	n := 5
	v := view.View{Kind: "chain", Number: &n, Shared: true}
	for r := range p.Firmware.Layout.GridRows {
		v.Rows = append(v.Rows, view.Row{Row: r, Cells: map[string]string{"phrase": "--", "transpose": "00"}})
	}
	m.Observe(v, time.Now(), true)
	if g, ok := m.Grid("chain", 5); !ok || g.Shared == nil || !*g.Shared {
		t.Fatalf("shared mark %v", g.Shared)
	}
	m.MarkStale()
	if g, _ := m.Grid("chain", 5); g.Shared != nil {
		t.Errorf("after MarkStale: %v", *g.Shared)
	}
}
