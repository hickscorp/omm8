package mcpserver

import "testing"

// tracksArg takes a track or a range of them, and refuses anything else
// rather than reading what it can of it.
func TestTracksArg(t *testing.T) {
	for in, want := range map[string][2]int{"1-8": {1, 8}, "3": {3, 3}, " 2 - 4 ": {2, 4}} {
		if first, last, err := tracksArg(in); err != nil || first != want[0] || last != want[1] {
			t.Errorf("%q: %d-%d, %v", in, first, last, err)
		}
	}
	for _, in := range []string{"", "1,3", "1 3", "1.5", "3abc", "2-4x", "0-2", "5-3", "1-9"} {
		if first, last, err := tracksArg(in); err == nil {
			t.Errorf("%q read as %d-%d", in, first, last)
		}
	}
}
