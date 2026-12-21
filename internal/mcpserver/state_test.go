package mcpserver

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"omm8/internal/model"
	"omm8/internal/vm8"
)

func TestChangeReport(t *testing.T) {
	now := time.Now()
	at := func(s int) time.Time { return now.Add(time.Duration(s-100) * time.Second) }
	changes := []model.Change{
		// omm8 steps a shape through every value: its own receipts said so.
		{At: at(1), Cell: "instrument 06 SHAPE", Before: "SAW", After: "PULSE 12%", Source: "omm8"},
		{At: at(2), Cell: "instrument 06 SHAPE", Before: "PULSE 12%", After: "PULSE 25%", Source: "omm8"},
		// The user does the same: one change, from the first value to the last.
		{At: at(3), Cell: "instrument 01 CUTOFF", Before: "40", After: "41", Source: "user"},
		{At: at(4), Cell: "phrase 00 row 0 note", Before: "---", After: "C-4", Source: "user"},
		{At: at(5), Cell: "instrument 01 CUTOFF", Before: "41", After: "48", Source: "user"},
		// Put back as it was: no change.
		{At: at(6), Cell: "song row 01 track 1", Before: "00", After: "01", Source: "user"},
		{At: at(7), Cell: "song row 01 track 1", Before: "01", After: "00", Source: "user"},
	}
	list, older, ours := changeReport(changes, now)
	b, _ := json.Marshal(list)
	want := `[{"after":"C-4","ago_s":96,"before":"---","cell":"phrase 00 row 0 note","source":"user"},` +
		`{"after":"48","ago_s":95,"before":"40","cell":"instrument 01 CUTOFF","source":"user"}]`
	if string(b) != want || older != 0 || ours != 1 {
		t.Fatalf("got %s, %d older, %d ours\nwant %s", b, older, ours, want)
	}

	// Only the latest are listed.
	changes = nil
	for i := range maxStateChanges + 5 {
		changes = append(changes, model.Change{At: at(i), Cell: "phrase 00 row " + string(rune('A'+i)), Before: "a", After: "b", Source: "user"})
	}
	if list, older, _ := changeReport(changes, now); len(list) != maxStateChanges || older != 5 || list[0]["cell"] != "phrase 00 row F" {
		t.Fatalf("%d listed, %d older, first %v", len(list), older, list[0])
	}
	if list, _, _ := changeReport(nil, now); list == nil {
		t.Fatal("no changes must be [], not null")
	}
}

func TestKnownReport(t *testing.T) {
	got := knownReport([]string{"chain 00", "chain 01", "chain 02", "chain 07", "phrase 1A", "instrument 7F", "instrument 7E"})
	want := map[string]string{"chain": "00-02 07", "phrase": "1A", "instrument": "7E-7F"}
	if b, w := mustJSON(got), mustJSON(want); b != w {
		t.Fatalf("got %s want %s", b, w)
	}
}

func TestCompactJSON(t *testing.T) {
	out := compactJSON(map[string]any{"view": "song", "changes": []map[string]any{{"cell": "a"}, {"cell": "b"}}, "known": map[string]string{}})
	want := "{\n \"changes\": [\n  {\"cell\":\"a\"},\n  {\"cell\":\"b\"}\n ],\n \"known\": {},\n \"view\": \"song\"\n}"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || !strings.Contains(out, "\"view\"") {
		t.Fatalf("not JSON: %v", err)
	}
}

// mustJSON is v as JSON.
func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A value JSON can't hold (NaN) leaves the answer JSON, saying so.
func TestCompactJSONNaN(t *testing.T) {
	out := compactJSON(map[string]any{"bands": []float64{math.NaN()}, "timeline": []map[string]any{{"rms": math.NaN()}}})
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || !strings.Contains(out, "not encoded") {
		t.Fatalf("%v: %s", err, out)
	}
}

// The EQ editors and the MIDI mappings have no track display: there
// m8_state can't tell whether the song plays (null), rather than false.
func TestStatePlayingWithoutTrackDisplay(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
		m.Phrases[0][0].Note = 48
		m.PlayRows = map[int]int{1: 0}
	})
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"playing": true`) {
		t.Fatalf("on the song view: %s", out)
	}
	call(t, cs, "m8_press", map[string]any{"chords": "shift+down"})
	call(t, cs, "m8_press", map[string]any{"chords": "edit"}) // the mixer ignores its first press
	call(t, cs, "m8_press", map[string]any{"chords": "right*6"})
	call(t, cs, "m8_press", map[string]any{"chords": "up"})
	if out := call(t, cs, "m8_press", map[string]any{"chords": "edit"}); !strings.Contains(out, "MIX EQ") {
		t.Fatalf("not on the mix EQ: %s", out)
	}
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"view": "mix eq"`) || !strings.Contains(out, `"playing": null`) ||
		!strings.Contains(out, `"track_notes": null`) {
		t.Fatalf("on the mix EQ: %s", out)
	}
	blind := s.profile().Firmware.Layout.NoTrackDisplay
	if got, _ := playback(model.UI{Kind: "midi mapping"}, blind); got != nil {
		t.Errorf("on the MIDI mappings: playing %v", got)
	}
}

// The cursor's row is in hex too, as the other tools take it.
func TestStateCursorRowHex(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	call(t, cs, "m8_press", map[string]any{"chords": "down*16"})
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"row":16,"row_hex":"10"`) {
		t.Fatalf("song row 10: %s", out)
	}
	call(t, cs, "m8_press", map[string]any{"chords": "shift+down"})
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"view": "mixer"`) || strings.Contains(out, "row_hex") {
		t.Fatalf("on the mixer, a screen line: %s", out)
	}
}
