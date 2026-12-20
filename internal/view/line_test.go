package view

import "testing"

// TestLineCell checks that a cell off either end of a line reads as blanks
// instead of panicking: a track at column 0 has its play marker at -1.
func TestLineCell(t *testing.T) {
	l := line("ab")
	for _, c := range []struct {
		col, width int
		want       string
	}{{0, 2, "ab"}, {1, 2, "b "}, {2, 1, " "}, {-1, 1, " "}} {
		if got := l.cell(c.col, c.width); got != c.want {
			t.Errorf("cell(%d, %d) = %q, want %q", c.col, c.width, got, c.want)
		}
	}
}
