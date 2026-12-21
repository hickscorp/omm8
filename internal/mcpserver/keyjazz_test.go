package mcpserver

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"omm8/internal/midi"
	"omm8/internal/vm8"
)

// After its note, m8_keyjazz sends a MIDI note off of the same note on the
// channel of the track it showed on: on the M8 a keyjazz note that
// sustains rang on after K FF, and a MIDI note of it on the track's
// channel ended it.
func TestKeyjazzCure(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	out := &logMIDI{}
	s.midi = out
	// The track display shows nothing: the track isn't known, nothing is sent.
	call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0})
	if got := out.sent(); len(got) != 0 {
		t.Fatalf("no track shown: sent %q", got)
	}
	m8.Do(func(m *vm8.M8) { m.KeyjazzTrack = 2 })
	if got := call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0}); got != "ok: the track display shows track 2 C-5" {
		t.Fatalf("keyjazz: %s", got)
	}
	if got := out.sent(); !slices.Equal(got, []string{"off 2 60"}) {
		t.Fatalf("after the note: sent %q", got)
	}
	// The same note again shows nothing new: it plays on the same track.
	call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0})
	if got := out.sent(); !slices.Equal(got, []string{"off 2 60", "off 2 60"}) {
		t.Fatalf("the same note again: sent %q", got)
	}
	m8.Do(func(m *vm8.M8) { m.KeyjazzTrack = 3 })
	call(t, cs, "m8_keyjazz", map[string]any{"note": 62, "duration_ms": 0})
	if got := out.sent(); len(got) != 3 || got[2] != "off 3 62" {
		t.Fatalf("on track 3: sent %q", got)
	}
}

// Without the M8's MIDI, m8_keyjazz answers as before.
func TestKeyjazzWithoutMIDI(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	s.openMIDI = func(string) (midi.Out, error) { return nil, errors.New("no MIDI here") }
	m8.Do(func(m *vm8.M8) { m.KeyjazzTrack = 2 })
	if got := call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0}); got != "ok: the track display shows track 2 C-5" {
		t.Fatalf("keyjazz: %s", got)
	}
}

// A keyjazz note left on (a player gone with a key down, a handshake,
// Close) gets the cure on every track's channel, its track not known,
// unless the song plays.
func TestKeyjazzCureLeftOn(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	out := &logMIDI{}
	s.midi = out
	c, err := s.Connect(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	c.Keyjazz(60, 100) // a player's, through the bridge
	c.StopKeyjazz()
	want := []string{"off 1 60", "off 2 60", "off 3 60", "off 4 60", "off 5 60", "off 6 60", "off 7 60", "off 8 60"}
	if got := out.sent(); !slices.Equal(got, want) {
		t.Fatalf("sent %q, want %q", got, want)
	}
	m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	call(t, cs, "m8_play", map[string]any{})
	if !strings.Contains(call(t, cs, "m8_state", nil), `"playing": true`) {
		t.Fatal("not playing")
	}
	c.Keyjazz(60, 100)
	c.StopKeyjazz()
	if got := out.sent(); len(got) != len(want) {
		t.Fatalf("while the song plays: sent %q", got)
	}
}
