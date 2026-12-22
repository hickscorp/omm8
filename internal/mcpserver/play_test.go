package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"omm8/internal/view"
	"omm8/internal/vm8"
)

// noteMIDI is the virtual M8's MIDI input: a note shows in the track
// display of the track its channel names, as on the M8 by default, and
// stays shown after it ends.
type noteMIDI struct{ m8 *vm8.M8 }

func (n noteMIDI) CC(channel, cc, value int) error { return nil }
func (n noteMIDI) NoteOn(channel, note, velocity int) error {
	n.m8.Do(func(m *vm8.M8) {
		if m.Preview == nil {
			m.Preview = map[int]string{}
		}
		m.Preview[channel] = view.NoteName(note)
	})
	return nil
}
func (n noteMIDI) NoteOff(channel, note int) error { return nil }
func (n noteMIDI) Close() error                    { return nil }

// A note m8_midi_note plays on a stopped song stays in the track display
// for seconds: m8_state doesn't read it as playback, and m8_stop presses
// nothing for it (PLAY would start the player's song).
func TestMIDINoteIsNoPlayback(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"playing": false`) {
		t.Fatalf("before the note: %s", out)
	}
	s.mu.Lock()
	s.midi = noteMIDI{m8}
	s.mu.Unlock()
	if out := call(t, cs, "m8_midi_note", map[string]any{"note": 60, "duration_ms": 50, "channel": 3}); out != "ok" {
		t.Fatalf("note: %s", out)
	}
	eventually(t, "the note in the track display", func() bool {
		c := s.Current()
		return c != nil && strings.Contains(screen(c), "3 C-5")
	})
	presses := m8.Presses()
	if out := call(t, cs, "m8_stop", nil); !strings.HasPrefix(out, "ok") {
		t.Fatalf("stop: %s", out)
	}
	if n := m8.Presses() - presses; n != 0 || m8.Playing() {
		t.Fatalf("m8_stop pressed %d times, playing %v\n%s", n, m8.Playing(), m8.Text())
	}
	// The model has seen the note now: it is held, not playback.
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"playing": false`) || !strings.Contains(out, `"track_notes": {"3":"C-5"}`) {
		t.Fatalf("after the note: %s", out)
	}
}

// m8_keyjazz answers the note the track display shows, or that none
// appeared: the M8 sometimes plays nothing.
func TestKeyjazzSaysWhatShowed(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	if out := call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0}); !strings.HasPrefix(out, "FAILED: the note was sent, but no note appeared") {
		t.Fatalf("nothing shown: %s", out)
	}
	m8.Do(func(m *vm8.M8) { m.KeyjazzTrack = 2 })
	if out := call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0}); out != "ok: the track display shows track 2 C-5" {
		t.Fatalf("shown: %s", out)
	}
	if out := call(t, cs, "m8_keyjazz", map[string]any{"note": 60, "duration_ms": 0}); !strings.HasPrefix(out, "ok: the note was sent; the track display shows what it showed before") {
		t.Fatalf("the same note again: %s", out)
	}
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"playing": false`) {
		t.Fatalf("state: %s", out)
	}
}

// m8_play in live mode says "unless cued" in its warnings, though Play
// leaves live mode to read the song.
func TestPlayWarnsUnlessCuedInLiveMode(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Live = true
		m.Song[0][0], m.Song[2][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 0, 48
	})
	eventually(t, "m8_state says live", func() bool {
		return strings.Contains(call(t, cs, "m8_state", nil), `"live": true`)
	})
	out := call(t, cs, "m8_play", map[string]any{})
	if !strings.Contains(out, "track 1: loops at empty row 01 back to row 00") || !strings.Contains(out, "unless cued") ||
		!strings.Contains(out, `"from_row": "00"`) {
		t.Fatalf("play: %s", out)
	}
}

// With the rows playing scrolled off the song view, m8_listen says why it
// has no position, says the song plays, and gives the last position seen
// before, with its age.
func TestListenPlayingOffScreen(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	withAudio(s, sine440, sine440)
	m8.Do(func(m *vm8.M8) {
		m.Song[0x20][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0x20}
	})
	s.listening.saw(position{at: time.Now().Add(-2 * time.Second), text: "song row 20"})
	v := listenJSON(t, call(t, cs, "m8_listen", map[string]any{"seconds": 1}))
	tl := v["timeline"].([]any)
	if at, _ := tl[0].(map[string]any)["at"].(string); !strings.HasPrefix(at, "playing, position not on screen (song row 20 seen ") {
		t.Errorf("timeline: %v", tl)
	}
	if notes := fmt.Sprint(v["notes"]); !strings.Contains(notes, "no song position while the rows playing were off the song view's screen (its cursor on row 00)") {
		t.Errorf("notes: %s", notes)
	}
}

// Once m8_midi_mappings read the song's mappings, m8_midi_cc says a CC the
// song doesn't map moves nothing, instead of asking to read them.
func TestCCNotMappedInTheSong(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{})
	t.Cleanup(s.Close)
	s.midi = &fakeMIDI{}
	if got := contentText(s.midiCC(119, 64, nil, 0, nil)); !strings.Contains(got, "If it is mapped, m8_midi_mappings tells omm8") {
		t.Fatalf("before reading: %s", got)
	}
	s.mappings(map[string]map[string]string{
		"00": {"CH": "1", "CTL": "1", "V": "--", "MIN": "00", "MAX": "FF", "DEST": "I00:CUTOFF"},
		"01": {"CH": "1", "CTL": "5", "V": "--", "MIN": "00", "MAX": "FF", "DEST": "MIX:VOL"},
	})
	if got := contentText(s.midiCC(119, 64, nil, 0, nil)); !strings.Contains(got, "CC 119 is not mapped in this song") {
		t.Errorf("unmapped: %s", got)
	}
	if got := contentText(s.midiCC(5, 64, nil, 0, nil)); !strings.Contains(got, "CC 5 is mapped in this song, but not to an instrument parameter") {
		t.Errorf("mapped elsewhere: %s", got)
	}
	if got := contentText(s.midiCC(1, 64, nil, 0, nil)); !strings.Contains(got, "(instrument 00 CUTOFF)") || strings.Contains(got, "note:") {
		t.Errorf("mapped: %s", got)
	}
}
