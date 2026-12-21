package model

import (
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"omm8/internal/golden"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
)

// ptr returns a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }

// t0 is the tests' clock origin.
var t0 = time.Unix(1000, 0)

// at is s seconds after t0.
func at(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

// newModel returns an empty model with the fallback layout.
func newModel() *Model {
	lay := profile.Fallback().Firmware.Layout
	return New(&lay)
}

// phraseView is a whole phrase view with notes by row, the cursor on the
// note column of cursorRow.
func phraseView(number int, notes map[int]string, cursorRow int) view.View {
	v := view.View{Kind: "phrase", Number: ptr(number), CursorRow: ptr(cursorRow), CursorColumn: ptr("note")}
	text := "---"
	if n, ok := notes[cursorRow]; ok {
		text = n
	}
	v.CursorText = ptr(text)
	for r := range 16 {
		note := "---"
		if n, ok := notes[r]; ok {
			note = n
		}
		v.Rows = append(v.Rows, view.Row{Row: r, Cells: map[string]string{
			"note": note, "volume": "--", "instrument": "--",
			"fx1": "---", "fx1_value": "00", "fx2": "---", "fx2_value": "00", "fx3": "---", "fx3_value": "00",
		}})
	}
	return v
}

// songView is a whole song view from song row first, with chains by (song
// row, track), the cursor on cursorRow and cursorCol.
func songView(cells map[[2]int]string, first, cursorRow int, cursorCol string) view.View {
	v := view.View{Kind: "song", CursorRow: ptr(cursorRow), CursorColumn: ptr(cursorCol), CursorText: ptr("--"), FirstRow: first}
	for i := range 16 {
		r := view.Row{Row: first + i}
		for t := 1; t <= 8; t++ {
			c := "--"
			if x, ok := cells[[2]int{first + i, t}]; ok {
				c = x
			}
			r.Tracks = append(r.Tracks, c)
		}
		v.Rows = append(v.Rows, r)
	}
	return v
}

// change is a Change without its time, to compare.
type change struct{ cell, before, after, source string }

// changes strips the times off cs.
func changes(cs []Change) []change {
	var out []change
	for _, c := range cs {
		out = append(out, change{c.Cell, c.Before, c.After, c.Source})
	}
	return out
}

// TestSnapshotsReplaceAndAttribute checks that a newer value replaces the
// older one, and that each change is attributed to omm8 or the user.
func TestSnapshotsReplaceAndAttribute(t *testing.T) {
	m := newModel()
	m.now = func() time.Time { return at(2.5) }
	m.Observe(phraseView(10, map[int]string{0: "C-4"}, 0), at(1), false)
	if v, _ := m.Fresh(GridKey(Phrase, 10, 0, "note")); v != "C-4" {
		t.Fatalf("row 0: %q", v)
	}
	if v, ok := m.Fresh(GridKey(Phrase, 10, 1, "note")); !ok || v != "" {
		t.Fatalf("row 1: %q %v", v, ok)
	}
	if len(m.changes) != 0 {
		t.Fatal("first sight is not a change")
	}
	// The user edits row 0, then omm8 edits row 1 (announced).
	m.Observe(phraseView(10, map[int]string{0: "D-4"}, 0), at(2), false)
	m.Expect(GridKey(Phrase, 10, 1, "note"))
	m.Observe(phraseView(10, map[int]string{0: "D-4", 1: "E-4"}, 0), at(3), true)
	want := []change{
		{"phrase 0A row 0 note", "C-4", "D-4", "user"},
		{"phrase 0A row 1 note", "", "E-4", "omm8"},
	}
	if got := changes(m.ChangesSince("test")); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if len(m.ChangesSince("test")) != 0 {
		t.Fatal("changes returned twice")
	}
	// Another reader has its own bookmark: it still gets both.
	if got := changes(m.ChangesSince("ui")); !reflect.DeepEqual(got, want) {
		t.Fatalf("second reader: %v", got)
	}
	// ChangesAfter reads without moving a bookmark.
	if got := m.ChangesAfter(0); len(got) != 2 || len(m.ChangesAfter(m.Seq())) != 0 {
		t.Fatalf("after: %v", got)
	}
	if ua, _ := m.UserActive(); !ua.Equal(at(2)) {
		t.Fatalf("user active %v", ua)
	}
}

// TestHalfDrawnRowsAreIgnored checks that a row caught half drawn is not
// recorded, while the complete rows of the same screen are.
func TestHalfDrawnRowsAreIgnored(t *testing.T) {
	m := newModel()
	m.Observe(phraseView(1, map[int]string{0: "C-4"}, 0), at(1), false)
	half := phraseView(1, map[int]string{0: "D-4", 5: "E"}, 0)
	half.Rows[6].Cells["volume"] = "0"
	m.Observe(half, at(2), false)
	if v, _ := m.Fresh(GridKey(Phrase, 1, 0, "note")); v != "D-4" {
		t.Fatalf("complete row: %q", v)
	}
	if v, _ := m.Fresh(GridKey(Phrase, 1, 5, "note")); v != "" {
		t.Fatalf("half-drawn row kept: %q", v)
	}
	if e, _ := m.Get(GridKey(Phrase, 1, 6, "volume")); !e.Seen.Equal(at(1)) {
		t.Fatalf("seen %v", e.Seen)
	}
}

// TestUserMovesAndStaleMarks checks that only moves omm8 did not make count
// as the user's, and that a prompt makes what was seen stale.
func TestUserMovesAndStaleMarks(t *testing.T) {
	m := newModel()
	cells := map[[2]int]string{{0, 1}: "00"}
	m.Observe(songView(cells, 0, 0, "track1"), at(1), false)
	m.Observe(songView(cells, 0, 3, "track2"), at(2), true)
	if ua, _ := m.UserActive(); !ua.IsZero() {
		t.Fatal("omm8's move counted as the user's")
	}
	m.Observe(songView(cells, 0, 4, "track2"), at(3), false)
	if ua, _ := m.UserActive(); !ua.Equal(at(3)) {
		t.Fatal("the user's move not seen")
	}
	if r, tr, ok := m.FindSongCell(0); !ok || r != 0 || tr != 1 {
		t.Fatal("song cell")
	}
	prompt := songView(cells, 0, 4, "track2")
	prompt.Prompt = ptr("NEW PROJECT?")
	m.Observe(prompt, at(4), false)
	if _, ok := m.Fresh(SongKey(0, 1)); ok {
		t.Fatal("anything may have changed after a prompt")
	}
	if _, _, ok := m.FindSongCell(0); ok {
		t.Fatal("stale song cell found")
	}
}

// TestFindChainRowNeedsTheChainInTheSong checks that FindChainRow only
// answers with a chain the song is known to hold.
func TestFindChainRowNeedsTheChainInTheSong(t *testing.T) {
	m := newModel()
	chain := view.View{Kind: "chain", Number: ptr(2), CursorRow: ptr(0), CursorColumn: ptr("phrase"), CursorText: ptr("05")}
	for r := range 16 {
		p := "--"
		if r == 3 {
			p = "05"
		}
		chain.Rows = append(chain.Rows, view.Row{Row: r, Cells: map[string]string{"phrase": p, "transpose": "00"}})
	}
	m.Observe(chain, at(1), false)
	if _, _, ok := m.FindChainRow(5); ok {
		t.Fatal("chain not in the song yet")
	}
	m.Observe(songView(map[[2]int]string{{7, 4}: "02"}, 0, 0, "track1"), at(2), false)
	if c, r, ok := m.FindChainRow(5); !ok || c != 2 || r != 3 {
		t.Fatalf("%d %d %v", c, r, ok)
	}
}

// TestInstrumentTypeChange checks that a new instrument type forgets the
// parameters the old one had.
func TestInstrumentTypeChange(t *testing.T) {
	m := newModel()
	inst := view.View{Kind: "instrument", Number: ptr(0), Params: map[string]string{"TYPE": "WAVSYNTH", "SHAPE": "00PULSE"}}
	m.Observe(inst, at(1), false)
	inst.Params = map[string]string{"TYPE": "HYPERSYN", "CHORD": "00"}
	m.Observe(inst, at(2), false)
	got := m.Instrument(0)
	if _, ok := got["SHAPE"]; ok || got["TYPE"].Value != "HYPERSYN" {
		t.Fatalf("%v", got)
	}
}

// TestWroteIsOmm8s checks that a value omm8 wrote is omm8's change when it
// is seen, even after its action ended.
func TestWroteIsOmm8s(t *testing.T) {
	m := newModel()
	m.now = func() time.Time { return at(1.5) }
	m.Observe(phraseView(1, nil, 0), at(1), false)
	k := GridKey(Phrase, 1, 0, "note")
	m.Wrote(k, "C-4")
	// Seen later, with no target left: still omm8's, by its value.
	m.Observe(phraseView(1, map[int]string{0: "C-4"}, 0), at(5), false)
	if v, _ := m.Fresh(k); v != "C-4" {
		t.Fatal(v)
	}
	for _, c := range m.ChangesSince("test") {
		if c.Source != "omm8" {
			t.Fatalf("%+v", c)
		}
	}
}

// TestKnown checks that Known lists the numbered items seen, not the song.
func TestKnown(t *testing.T) {
	p := profile.Fallback()
	m := New(&p.Firmware.Layout)
	m.Wrote(GridKey(Phrase, 3, 0, "note"), "C-4")
	m.Wrote(GridKey(Chain, 0x1A, 0, "phrase"), "03")
	m.Wrote(SongKey(0, 1), "1A")
	if got := strings.Join(m.Known(), ","); got != "chain 1A,phrase 03" {
		t.Fatalf("known %s", got)
	}
}

// Recent must not panic on a negative or oversized count.
func TestRecentBounds(t *testing.T) {
	p := profile.Fallback()
	m := New(&p.Firmware.Layout)
	if got := m.Recent(-1); len(got) != 0 {
		t.Fatalf("Recent(-1) = %v", got)
	}
	if got := m.Recent(1000); len(got) != 0 {
		t.Fatalf("Recent(1000) = %v", got)
	}
}

// TestUIIsACopy checks that changing the UI returned leaves the model's
// alone.
func TestUIIsACopy(t *testing.T) {
	m := newModel()
	v := phraseView(3, nil, 0)
	v.NowPlaying = map[int]string{1: "C-4"}
	v.PlayingTracks = []int{1}
	m.Observe(v, at(1), false)
	ui := m.UI()
	ui.NowPlaying[1] = "D-5"
	ui.Playing[0] = 8
	if again := m.UI(); again.NowPlaying[1] != "C-4" || again.Playing[0] != 1 {
		t.Fatalf("the caller changed the model: %v %v", again.NowPlaying, again.Playing)
	}
}

// A value that is the start of the one before is a real change: the name
// words of a value are read with it (view.ParamLayout).
func TestShorterValueIsAChange(t *testing.T) {
	m := newModel()
	inst := view.View{Kind: "instrument", Number: ptr(2), Params: map[string]string{"TYPE": "WAVSYNTH", "FINE": "100"}}
	m.Observe(inst, at(1), false)
	inst.Params = map[string]string{"TYPE": "WAVSYNTH", "FINE": "10"}
	m.Observe(inst, at(2), false)
	if got := m.Instrument(2)["FINE"].Value; got != "10" {
		t.Fatalf("FINE %q", got)
	}
	if cs := m.ChangesSince("test"); len(cs) != 1 {
		t.Fatalf("changes %+v", cs)
	}
}

// A value omm8's MIDI moved while its view was not on screen, seen long
// after, is omm8's change, and the instrument omm8 set up stays its own
// (device pass: CUTOFF, AMP and RES, moved from the project view, were
// the player's once seen, and the instrument's TYPE change was refused).
// A change seen after the value was seen since the move is the player's.
func TestMovesSeenLater(t *testing.T) {
	m := newModel()
	now := at(0)
	m.now = func() time.Time { return now }
	inst := func(cutoff, res string) view.View {
		return view.View{Kind: Instrument, Number: ptr(0), Params: map[string]string{"TYPE": "WAVSYNTH", "CUTOFF": cutoff, "RES": res, "DRY": "C0"}}
	}
	pool := func(dry string) view.View {
		return view.View{Kind: Pool, Rows: []view.Row{{Row: 0, Cells: map[string]string{"NAME": "------------", "DRY": dry}}}}
	}
	m.Observe(inst("20", "00"), at(0), true)
	m.Observe(pool("C0"), at(0), true)
	m.SetUp(0)
	m.Observe(songView(nil, 0, 0, "track1"), at(1), true)
	now = at(2)
	m.Moved(InstrumentKey(0, "CUTOFF"), 0, time.Second)
	m.Moved(InstrumentKey(0, "DRY"), 3*time.Second, time.Second) // a sweep
	m.Observe(inst("FF", "00"), at(30), true)
	m.Observe(pool("80"), at(31), true)
	cs := m.ChangesSince("test")
	if len(cs) != 2 {
		t.Fatalf("changes %+v", cs)
	}
	for _, c := range cs {
		if c.Source != "omm8" {
			t.Fatalf("omm8's move seen later taken for the player's: %+v", c)
		}
	}
	if !m.OwnInstrument(0) {
		t.Fatal("omm8's moves ended its ownership of the instrument")
	}
	// Seen since the move: the player's change after it is theirs.
	m.Observe(inst("10", "00"), at(40), false)
	if cs := m.ChangesSince("test"); len(cs) != 1 || cs[0].Source != "user" {
		t.Fatalf("the player's change: %+v", cs)
	}
	if m.OwnInstrument(0) {
		t.Fatal("still own after the player changed it")
	}
}

// TestSweepsKeepTheirWindows checks that ending one sweep or action keeps
// the window of a longer sweep.
func TestSweepsKeepTheirWindows(t *testing.T) {
	// Two sweeps: the shorter one ending, or an editor action ending, must
	// not end the longer sweep's window.
	m := newModel()
	now := at(0)
	m.now = func() time.Time { return now }
	cutoff := InstrumentKey(0, "CUTOFF")
	inst := func(value string) view.View {
		return view.View{Kind: "instrument", Number: ptr(0), Params: map[string]string{"TYPE": "WAVSYNTH", "CUTOFF": value}}
	}
	m.Observe(inst("20"), at(0), false)
	m.ExpectFor(cutoff, 33*time.Second)
	m.ExpectFor(InstrumentKey(2, "CUTOFF"), 17*time.Second)
	m.Expect(GridKey(Phrase, 1, 0, "note")) // an editor action...
	m.EndAction(time.Second)                // ...that ends
	now = at(25)
	m.Observe(inst("60"), at(25), false)
	for _, c := range m.ChangesSince("test") {
		if c.Source != "omm8" {
			t.Fatalf("the sweep's change was taken for the user's: %+v", c)
		}
	}
	if at, _ := m.UserActive(); !at.IsZero() {
		t.Fatalf("user active at %v", at)
	}
}

// TestMixer checks that the mixer is recorded only once all its cells are
// drawn.
func TestMixer(t *testing.T) {
	lay := profile.Fallback().Firmware.Layout
	lay.Placed = map[string][]profile.Cell{"mixer": {{Name: "MIX", Row: 17, Col: 28, Width: 2}, {Name: "INPUT", Row: 17, Col: 13, Width: 2}}}
	m := New(&lay)
	// Half drawn: INPUT isn't shown yet.
	m.Observe(view.View{Kind: "mixer", Params: map[string]string{"MIX": "E0"}}, at(1), false)
	if _, ok := m.Get(MixerKey("MIX")); ok {
		t.Fatal("a half-drawn mixer was recorded")
	}
	m.Observe(view.View{Kind: "mixer", Params: map[string]string{"MIX": "E0", "INPUT": "00"}}, at(2), false)
	m.Observe(view.View{Kind: "mixer", Params: map[string]string{"MIX": "C0", "INPUT": "00"}}, at(3), false)
	cs := m.ChangesSince("test")
	if len(cs) != 1 || cs[0].Cell != "mixer MIX" || cs[0].Before != "E0" || cs[0].After != "C0" || cs[0].Source != "user" {
		t.Fatalf("changes %+v", cs)
	}
	if k := m.Known(); len(k) != 0 {
		t.Fatalf("known %v", k)
	}
}

// A parameter caught half drawn, then whole a moment later, is no change.
func TestHalfDrawnParameter(t *testing.T) {
	m := newModel()
	inst := view.View{Kind: "instrument", Number: ptr(0x40), Params: map[string]string{"TYPE": "FMSYNTH", "MOD": "----- -"}}
	m.Observe(inst, at(1), false)
	inst.Params = map[string]string{"TYPE": "FMSYNTH", "MOD": "----- ----- ----- -----"}
	m.Observe(inst, at(1.3), false)
	if c := m.ChangesSince("test"); len(c) != 0 {
		t.Fatalf("changes: %+v", c)
	}
	if got := m.Instrument(0x40)["MOD"].Value; got != "----- ----- ----- -----" {
		t.Fatalf("MOD %q", got)
	}
	// Later, a real change is one.
	inst.Params = map[string]string{"TYPE": "FMSYNTH", "MOD": "----- ----- ----- -----", "CUTOFF": "FF"}
	m.Observe(inst, at(5), false)
	inst.Params["CUTOFF"] = "F0"
	m.Observe(inst, at(9), false)
	if c := m.ChangesSince("test"); len(c) != 1 {
		t.Fatalf("changes: %+v", c)
	}
}

// The modulators of an instrument are recorded apart from its parameters,
// and a change to them is the player's.
func TestMods(t *testing.T) {
	m := newModel()
	m.Observe(view.View{Kind: "instrument", Number: ptr(3), Params: map[string]string{"TYPE": "FMSYNTH", "DEC": "10"}}, at(1), false)
	mods := view.View{Kind: Mods, Number: ptr(3), Params: map[string]string{"MOD1": "AHD ENV", "MOD1 DEST": "OFF", "MOD1 DEC": "80"}}
	m.Observe(mods, at(2), false)
	mods.Params = map[string]string{"MOD1": "LFO", "MOD1 DEST": "OFF", "MOD1 FREQ": "10"}
	m.Observe(mods, at(5), false)
	cs := m.ChangesSince("test")
	if len(cs) != 1 || cs[0].Cell != "instrument 03 mods MOD1" || cs[0].Before != "AHD ENV" || cs[0].After != "LFO" || cs[0].Source != "user" {
		t.Fatalf("changes %+v", cs)
	}
	if _, ok := m.Get(ModsKey(3, "MOD1 DEC")); ok {
		t.Error("the envelope's DEC is still known after MOD1 became an LFO")
	}
	if e, ok := m.Get(InstrumentKey(3, "DEC")); !ok || e.Value != "10" {
		t.Errorf("the instrument's DEC: %+v %v", e, ok)
	}
}

// A parameter of several cells caught with only its first ones drawn,
// however long after it was last seen, is no change either.
func TestCutParameter(t *testing.T) {
	m := newModel()
	full := "----- ----- ----- -----"
	inst := view.View{Kind: "instrument", Number: ptr(0x40), Params: map[string]string{"TYPE": "FMSYNTH", "MOD": full, "FINE": "100"}}
	m.Observe(inst, at(1), false)
	inst.Params = map[string]string{"TYPE": "FMSYNTH", "MOD": "----", "FINE": "100"}
	m.Observe(inst, at(20), false)
	inst.Params = map[string]string{"TYPE": "FMSYNTH", "MOD": full, "FINE": "100"}
	m.Observe(inst, at(25), false)
	if c := m.ChangesSince("test"); len(c) != 0 {
		t.Fatalf("changes: %+v", c)
	}
	if got := m.Instrument(0x40)["MOD"].Value; got != full {
		t.Fatalf("MOD %q", got)
	}
}

// A single value that grows is a change, however soon after: only values
// of several cells are drawn a cell at a time.
func TestLongerValueIsAChange(t *testing.T) {
	m := newModel()
	inst := view.View{Kind: "instrument", Number: ptr(1), Params: map[string]string{"TYPE": "WAVSYNTH", "SHAPE": "00PULSE"}}
	m.Observe(inst, at(1), false)
	inst.Params = map[string]string{"TYPE": "WAVSYNTH", "SHAPE": "00PULSE 12%"}
	m.Observe(inst, at(1.2), false)
	if c := m.ChangesSince("test"); len(c) != 1 {
		t.Fatalf("changes: %+v", c)
	}
}

// A keyjazz note left in the track display is held: it doesn't sound, until
// the track shows another note or a play marker shows.
func TestHeldNotes(t *testing.T) {
	m := newModel()
	v := songView(nil, 0, 0, "track6")
	m.Observe(v, at(1), false)
	before := m.UI()
	v.NowPlaying = map[int]string{6: "C-6"}
	m.Observe(v, at(2), false)
	m.HoldNotes(before)
	if s := m.UI().Sounding(); len(s) != 0 {
		t.Fatalf("held note sounds: %v", s)
	}
	m.Observe(v, at(3), false)
	if s := m.UI().Sounding(); len(s) != 0 {
		t.Fatalf("held note sounds after a redraw: %v", s)
	}
	v.NowPlaying = map[int]string{6: "D-6"}
	m.Observe(v, at(4), false)
	if s := m.UI().Sounding(); s[6] != "D-6" {
		t.Fatalf("a new note on the track is not sounding: %v", s)
	}
	// Notes shown before the keyjazz: the song may play out of sight.
	before = m.UI()
	v.NowPlaying = map[int]string{1: "E-4", 6: "C-6"}
	m.Observe(v, at(5), false)
	m.HoldNotes(before)
	if s := m.UI().Sounding(); len(s) != 2 {
		t.Fatalf("held while something sounded: %v", s)
	}
}

// A MIDI note omm8 sends to a track is held once the track display shows
// it, until its window ends; not while something else sounds.
func TestExpectedNote(t *testing.T) {
	m := newModel()
	v := songView(nil, 0, 0, "track1")
	m.Observe(v, at(1), false)
	m.ExpectNote(2, at(3))
	v.NowPlaying = map[int]string{2: "C-5"}
	m.Observe(v, at(2), false)
	if s := m.UI().Sounding(); len(s) != 0 {
		t.Fatalf("omm8's MIDI note sounds: %v", s)
	}
	// Too late: the window ended before the track showed a note.
	v.NowPlaying = nil
	m.Observe(v, at(4), false)
	m.ExpectNote(2, at(5))
	v.NowPlaying = map[int]string{2: "D-5"}
	m.Observe(v, at(6), false)
	if s := m.UI().Sounding(); s[2] != "D-5" {
		t.Fatalf("a note after the window is held: %v", s)
	}
	// Something sounds already: the song may play out of sight.
	m.ExpectNote(3, at(8))
	v.NowPlaying = map[int]string{2: "D-5", 3: "E-5"}
	m.Observe(v, at(7), false)
	if s := m.UI().Sounding(); s[3] != "E-5" {
		t.Fatalf("held while something sounded: %v", s)
	}
}

// An instrument omm8 set up stays its own until the user changes one of
// its cells, or omm8 reconnects.
func TestOwnInstrument(t *testing.T) {
	m := newModel()
	m.now = func() time.Time { return at(2) }
	inst := view.View{Kind: "instrument", Number: ptr(0x41), Params: map[string]string{"TYPE": "WAVSYNTH", "FINE": "80"}}
	m.Observe(inst, at(1), false)
	m.SetUp(0x41)
	if !m.OwnInstrument(0x41) || m.OwnInstrument(0x42) {
		t.Fatal("own instruments wrong")
	}
	// omm8's own edit keeps it.
	m.Expect(InstrumentKey(0x41, "FINE"))
	inst.Params = map[string]string{"TYPE": "WAVSYNTH", "FINE": "70"}
	m.Observe(inst, at(2), true)
	m.EndAction(0)
	if !m.OwnInstrument(0x41) {
		t.Fatal("lost by omm8's own edit")
	}
	// The user's edit, later, ends it.
	inst.Params = map[string]string{"TYPE": "WAVSYNTH", "FINE": "60"}
	m.Observe(inst, at(10), false)
	if m.OwnInstrument(0x41) {
		t.Fatal("still own after the user changed it")
	}
	m.SetUp(0x41)
	m.MarkStale()
	if m.OwnInstrument(0x41) {
		t.Fatal("still own after a reconnect")
	}
}

// A blank screen between two views keeps what was seen; a view omm8
// doesn't know (a file browser) makes it stale. The blank frame, caught by
// a slow observer, made TestPhraseRepeatedInOneChain fail under -race.
func TestBlankScreenKeepsCells(t *testing.T) {
	m := newModel()
	m.Observe(songView(map[[2]int]string{{0, 1}: "05"}, 0, 0, "track1"), at(0), true)
	m.Observe(view.View{Kind: "unknown", Blank: true}, at(1), true)
	if _, _, ok := m.FindSongCell(5); !ok {
		t.Fatal("a blank screen made the song stale")
	}
	m.Observe(view.View{Kind: "unknown"}, at(2), true)
	if _, _, ok := m.FindSongCell(5); ok {
		t.Fatal("an unknown view left the song fresh")
	}
}

// A new connection's "unknown" activity, dated in the past, doesn't hide
// a press the player made since.
func TestPlayerActiveAtOnlyMovesForward(t *testing.T) {
	m := newModel()
	m.PlayerPressed("pressed DOWN")
	pressed, _ := m.UserActive()
	m.PlayerActiveAt("unknown: omm8 just connected", pressed.Add(-3*time.Second))
	if at, what := m.UserActive(); !at.Equal(pressed) || what != "pressed DOWN" {
		t.Fatalf("the press was replaced: %v %q", at, what)
	}
	m.PlayerActiveAt("later", pressed.Add(time.Second))
	if _, what := m.UserActive(); what != "later" {
		t.Fatalf("a later activity was not kept: %q", what)
	}
}

// A write to a cell a sweep moves doesn't cut the sweep's window short:
// once the write ends, the sweep's changes are still omm8's.
func TestWriteKeepsSweepWindow(t *testing.T) {
	m := newModel()
	m.now = func() time.Time { return at(0) }
	k := Key{Kind: Instrument, Number: 0, Column: "CUTOFF"}
	m.ExpectFor(k, 10*time.Second)
	m.Expect(k)
	m.EndAction(500 * time.Millisecond)
	if src := m.source(k, at(2)); src != "omm8" {
		t.Fatalf("2 s into a 10 s sweep: %s", src)
	}
	if src := m.source(k, at(11)); src != "user" {
		t.Fatalf("after the sweep: %s", src)
	}
}

// TestReconnectForgetsTheScreen checks that MarkStale (a new connection)
// forgets live mode and the cursor: the M8 may have left live mode, or
// restarted, meanwhile.
func TestReconnectForgetsTheScreen(t *testing.T) {
	m := newModel()
	live := songView(nil, 0, 0, "track1")
	live.Kind = "live"
	m.Observe(live, at(1), false)
	if ui := m.UI(); ui.Live == nil || !*ui.Live {
		t.Fatal("live mode not seen")
	}
	m.MarkStale()
	if ui := m.UI(); ui.Live != nil || ui.Kind != "" || ui.CursorRow != nil {
		t.Fatalf("the old screen survived a reconnect: %+v", ui)
	}
}

// TestUserPastePastTheScreen checks that the user's change on the song
// screen's last row forgets the song cells below it, which a paste taller
// than the screen changes unseen, and that a change inside the screen
// keeps them.
func TestUserPastePastTheScreen(t *testing.T) {
	m := newModel()
	cells := map[[2]int]string{{0x10, 1}: "01", {0x11, 1}: "02"}
	m.Observe(songView(cells, 0x10, 0x10, "track1"), at(1), true)
	m.Observe(songView(cells, 0, 0, "track1"), at(2), true)
	cells[[2]int{5, 2}] = "03"
	m.Observe(songView(cells, 0, 5, "track2"), at(3), false)
	if v, ok := m.Fresh(SongKey(0x10, 1)); !ok || v != "01" {
		t.Fatal("a change inside the screen forgot the rows below it")
	}
	cells[[2]int{0x0F, 1}] = "04"
	m.Observe(songView(cells, 0, 0x0F, "track1"), at(4), false)
	if _, ok := m.Fresh(SongKey(0x10, 1)); ok {
		t.Fatal("the rows below a change on the screen's last row are still known")
	}
	if v, ok := m.Fresh(SongKey(0x0F, 1)); !ok || v != "04" {
		t.Fatal("the screen's own rows were forgotten")
	}
	// Seen again, the forgotten rows are known again, with no change made up.
	cells[[2]int{0x10, 1}] = "05"
	m.Observe(songView(cells, 0x10, 0x10, "track1"), at(5), false)
	if v, ok := m.Fresh(SongKey(0x10, 1)); !ok || v != "05" {
		t.Fatal("row 10 not known again")
	}
	for _, c := range m.ChangesAfter(0) {
		if c.Cell == SongKey(0x10, 1).Name() {
			t.Fatalf("a change made up from a forgotten value: %+v", c)
		}
	}
}

// scaleView is scale 3 with every placed value of the layout, from values
// (by label) or a plain default.
func scaleView(values map[string]string) view.View {
	v := view.View{Kind: Scale, Number: ptr(3), Params: map[string]string{}}
	for _, c := range profile.Fallback().Firmware.Layout.Placed[Scale] {
		value := "00"
		switch {
		case c.Name == "KEY":
			value = "C"
		case strings.HasSuffix(c.Name, " EN"):
			value = "ON"
		case c.Name == "TUNE":
			value = "440"
		case c.Name == "NAME":
			value = "MINOR-----------"
		}
		if x, ok := values[c.Name]; ok {
			value = x
		}
		v.Params[c.Name] = value
	}
	return v
}

// omm8's own scale write, seen after its action ended, stays omm8's: the
// model keeps "--" as the screen shows it, as omm8 wrote it (reading-3).
func TestOwnScaleWrite(t *testing.T) {
	m := newModel()
	m.now = func() time.Time { return at(2) }
	m.Observe(scaleView(nil), at(1), false)
	m.Expect(ScaleKey(3, "D EN"))
	m.Wrote(ScaleKey(3, "D EN"), "--")
	m.EndAction(0)
	m.Observe(scaleView(map[string]string{"D EN": "--"}), at(9), false)
	for _, c := range m.ChangesSince("test") {
		if c.Source != "omm8" {
			t.Fatalf("omm8's write taken for the player's: %+v", c)
		}
	}
	if e, _ := m.Get(ScaleKey(3, "D EN")); e.Value != "--" {
		t.Fatalf("D EN %q", e.Value)
	}
	if at, _ := m.UserActive(); !at.IsZero() {
		t.Fatalf("player active at %v", at)
	}
}

// A pool level is the instrument's own: omm8's write to the pool, seen on
// the instrument view, is omm8's, during its action and after (arch-4).
func TestPoolWriteIsTheInstruments(t *testing.T) {
	m := newModel()
	m.now = func() time.Time { return at(2) }
	inst := view.View{Kind: Instrument, Number: ptr(3), Params: map[string]string{"TYPE": "WAVSYNTH", "DRY": "C0", "MFX": "00"}}
	m.Observe(inst, at(1), false)
	m.SetUp(3)
	m.Expect(PoolKey(3, "DRY"))
	m.Wrote(PoolKey(3, "DRY"), "80")
	inst.Params = map[string]string{"TYPE": "WAVSYNTH", "DRY": "80", "MFX": "00"}
	m.Observe(inst, at(2), false)
	m.Expect(PoolKey(3, "MX"))
	m.Wrote(PoolKey(3, "MX"), "40")
	m.EndAction(0)
	inst.Params = map[string]string{"TYPE": "WAVSYNTH", "DRY": "80", "MFX": "40"}
	m.Observe(inst, at(9), false)
	cs := m.ChangesSince("test")
	if len(cs) != 2 {
		t.Fatalf("changes %+v", cs)
	}
	for _, c := range cs {
		if c.Source != "omm8" {
			t.Fatalf("omm8's pool write taken for the player's: %+v", c)
		}
	}
	if !m.OwnInstrument(3) {
		t.Fatal("omm8's pool write ended its ownership of the instrument")
	}
}

// The effect settings caught half drawn, their title over the mixer's
// body (effects-and-scale.bin, record 758, after 781 whole), are no change
// (reading-5). Nor is a groove's ticks cell caught half drawn.
func TestHalfDrawnPlacedView(t *testing.T) {
	views := map[int]view.View{}
	_, _, err := golden.Replay("../../testdata/recordings/model02/effects-and-scale.golden.json", func(f golden.Frame, s *raster.Screen) {
		if f.Record == 758 || f.Record == 781 {
			views[f.Record] = view.Parse(s)
		}
	})
	if err != nil || len(views) != 2 {
		t.Fatalf("%d views: %v", len(views), err)
	}
	m := newModel()
	m.Observe(views[781], at(1), false)
	m.Observe(views[758], at(5), false)
	if cs := m.ChangesSince("test"); len(cs) != 0 {
		t.Fatalf("changes from a half-drawn view: %+v", cs)
	}
	if e, _ := m.Get(EffectsKey("DELAY TIME L")); e.Value != "30" {
		t.Fatalf("DELAY TIME L %q", e.Value)
	}
	groove := func(first string) view.View {
		v := view.View{Kind: Groove, Number: ptr(0)}
		for r := range 16 {
			ticks := "--"
			if r == 0 {
				ticks = first
			}
			v.Rows = append(v.Rows, view.Row{Row: r, Cells: map[string]string{"ticks": ticks}})
		}
		return v
	}
	m.Observe(groove("06"), at(6), false)
	m.Observe(groove("C-"), at(7), false)
	if cs := m.ChangesSince("test"); len(cs) != 0 {
		t.Fatalf("changes from a half-drawn groove: %+v", cs)
	}
}

// The project view drawn over the MIDI mappings, caught with LIVE QUANTIZ
// cut short (project-over-mappings.bin, its last record, from a device
// pass: "00CHA", then "00CHAIN LEN" again, came back as the player's
// changes) is no change, read settled or not, and the value seen after it
// is none either. A value redrawn in place, caught half way ("02C
// MINORN", the new name over the old one's end), fits its format: read
// while the M8 draws, it counts once a second reading agrees.
func TestHalfDrawnProject(t *testing.T) {
	var whole view.View
	_, end, err := golden.Replay("../../testdata/recordings/model02/project-over-mappings.golden.json", func(f golden.Frame, s *raster.Screen) {
		if v := view.Parse(s); v.Kind == Project && v.Params["LIVE QUANTIZ"] == "00CHAIN LEN" && v.Params["NAME"] == "BLANK-------" {
			whole = v
		}
	})
	if err != nil || whole.Kind != Project {
		t.Fatalf("no whole project view: %v", err)
	}
	half := view.Parse(end)
	if half.Kind != Project || strings.TrimSpace(half.Params["LIVE QUANTIZ"]) != "00CHA" {
		t.Fatalf("the last record: %s %q", half.Kind, half.Params)
	}
	noChanges := func(m *Model, what string) {
		t.Helper()
		if cs := m.ChangesSince("test"); len(cs) != 0 {
			t.Fatalf("%s: changes %+v", what, cs)
		}
		if at, what := m.UserActive(); !at.IsZero() {
			t.Fatalf("player active at %v: %s", at, what)
		}
	}
	// omm8 moved the cursor, as it did then.
	m := newModel()
	m.Observe(whole, at(1), true)
	m.Observe(half, at(2), true)
	m.ObserveDrawing(half, at(3), true)
	m.Observe(whole, at(4), true)
	noChanges(m, "cut short")
	if e, _ := m.Get(ProjectKey("LIVE QUANTIZ")); e.Value != "00CHAIN LEN" {
		t.Fatalf("LIVE QUANTIZ %q", e.Value)
	}
	m = newModel()
	m.ObserveDrawing(half, at(1), true)
	m.Observe(whole, at(2), true)
	noChanges(m, "cut short, seen first")

	scale := func(v view.View, value string) view.View {
		v.Params = maps.Clone(v.Params)
		v.Params["SCALE"] = value
		return v
	}
	m = newModel()
	m.Observe(scale(whole, "02C MINOR"), at(1), true)
	m.ObserveDrawing(scale(whole, "02C MINORN"), at(2), true)
	m.ObserveDrawing(scale(whole, "02C MINOR"), at(3), true)
	m.ObserveDrawing(scale(whole, "02C MINORN"), at(4), true)
	m.Observe(songView(nil, 0, 0, "track1"), at(5), true) // another drawing next
	m.ObserveDrawing(scale(whole, "02C MINORN"), at(6), true)
	noChanges(m, "redrawn in place")
	// The player's change, read twice while the M8 draws, or once settled.
	m.ObserveDrawing(scale(whole, "05C MIXOLYDIAN"), at(6), true)
	m.ObserveDrawing(scale(whole, "05C MIXOLYDIAN"), at(7), true)
	m.Observe(scale(whole, "01C MAJOR"), at(8), true)
	cs := m.ChangesSince("test")
	if len(cs) != 2 || cs[0].After != "05C MIXOLYDIAN" || cs[1].After != "01C MAJOR" || cs[1].Source != "user" {
		t.Fatalf("the player's changes: %+v", cs)
	}
}

// A scale's KEY is the project's (manual p. 28): one cell, whichever scale
// shows it, and omm8's KEY write seen in the project's SCALE, after its
// action ended, is omm8's too (dev-write-1, dev-write-5).
func TestKeyIsTheProjects(t *testing.T) {
	if got := ScaleKey(0x0F, "KEY").Name(); got != "project KEY" {
		t.Fatalf("KEY is named %q", got)
	}
	m := newModel()
	m.now = func() time.Time { return at(2) }
	project := view.View{Kind: Project, Params: map[string]string{"SCALE": "02C MINOR", "TEMPO": "120.00"}}
	m.Observe(project, at(1), false)
	m.Observe(scaleView(nil), at(1), false)
	m.Expect(ScaleKey(3, "KEY"))
	m.Wrote(ScaleKey(3, "KEY"), "C#")
	m.EndAction(0)
	other := scaleView(map[string]string{"KEY": "C#"})
	other.Number = ptr(0x0F)
	m.Observe(other, at(9), false)
	project.Params["SCALE"] = "12C#MINOR"
	m.Observe(project, at(10), false)
	for _, c := range m.ChangesSince("test") {
		if c.Source != "omm8" || strings.HasPrefix(c.Cell, "scale") {
			t.Fatalf("omm8's KEY write seen as %+v", c)
		}
	}
	if at, _ := m.UserActive(); !at.IsZero() {
		t.Fatalf("player active at %v", at)
	}
	if v, _ := m.Get(ProjectKey("KEY")); v.Value != "C#" {
		t.Fatalf("KEY %q", v.Value)
	}
	// The player's own KEY change, later, is theirs.
	m.Observe(scaleView(map[string]string{"KEY": "D"}), at(20), false)
	if cs := m.ChangesSince("test"); len(cs) != 1 || cs[0].Source != "user" {
		t.Fatalf("the player's KEY change: %+v", cs)
	}
}

// An instrument's title over the table it replaces, whose rows read as
// parameters ("F": "00 -- ---00 ---00 ---00"), is no change (dev-write-4).
// A grid's rows caught this way are left out with the whole frame.
func TestInstrumentOverAGrid(t *testing.T) {
	m := newModel()
	inst := view.View{Kind: Instrument, Number: ptr(0x70), Params: map[string]string{"TYPE": "MACROSYN", "AMP": "00", "LIM": "01SIN"}}
	m.Observe(inst, at(1), false)
	half := view.View{Kind: Instrument, Number: ptr(0x70), Params: map[string]string{"TYPE": "MACROSYN", "AMP": "00",
		"E": "00 -- ---00 ---00 ---00", "F": "00 -- ---00 ---00 ---00"}}
	m.Observe(half, at(2), false)
	phrase := view.View{Kind: Instrument, Number: ptr(0x70), Params: map[string]string{"TYPE": "MACROSYN", "AMP": "00",
		"LIM": "01SIN", "8": "--- -- -- ---00 ---00 ---00", "9": "C-4 40 00 ---00 ---00 ---00"}}
	m.Observe(phrase, at(3), false)
	if cs := m.ChangesSince("test"); len(cs) != 0 {
		t.Fatalf("changes from a half-drawn instrument: %+v", cs)
	}
	if cells := m.Instrument(0x70); len(cells) != 3 {
		t.Fatalf("instrument 70: %v", cells)
	}
	if at, _ := m.UserActive(); !at.IsZero() {
		t.Fatalf("player active at %v", at)
	}
}
