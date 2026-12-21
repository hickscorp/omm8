package editor

import (
	"testing"

	"omm8/internal/vm8"
)

// A track empty on the start row plays the chains above it, so the song
// can play with no play marker on screen (seen on the M8, fw 6.6.5):
// Start and Play read the track display too, and say it plays.
func TestStartOffScreen(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0x30][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.StartRows = map[int]int{1: 0x30}
	})
	ed := r.editor()
	started, _, err := ed.Start(0x50, func() {})
	if err != nil || !started || !r.m8.Playing() {
		t.Fatalf("Start: started %v, %v; playing %v\n%s", started, err, r.m8.Playing(), r.m8.Text())
	}
	if _, err := ed.Stop(); err != nil || r.m8.Playing() {
		t.Fatalf("Stop: %v, playing %v", err, r.m8.Playing())
	}
	if _, err := ed.Play(0x50); err != nil || !r.m8.Playing() {
		t.Fatalf("Play: %v, playing %v\n%s", err, r.m8.Playing(), r.m8.Text())
	}
}
