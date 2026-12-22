package editor

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/golden"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// rig is an editor on a virtual M8.
type rig struct {
	m8    *vm8.M8
	conn  *device.Conn
	model *model.Model
	obs   *observer.Observer
	ctx   context.Context
}

func newRig(t *testing.T) *rig { t.Helper(); return newThemedRig(t, nil) }

// newThemedRig is a rig on an M8 drawing with another theme.
func newThemedRig(t *testing.T, theme map[wire.Color]wire.Color) *rig {
	t.Helper()
	t.Parallel() // each on its own M8; the M8's double-tap window makes them slow
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	m8 := vm8.New(profile.Fallback())
	m8.Theme = theme
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	p := conn.Profile()
	m := model.New(&p.Firmware.Layout)
	return &rig{m8: m8, conn: conn, model: m, obs: observer.Start(ctx, conn, m), ctx: ctx}
}

func (r *rig) editor() *Editor { return New(r.ctx, r.conn, r.model, r.obs) }

func (r *rig) fail(t *testing.T, ed *Editor, err error) {
	t.Helper()
	t.Fatalf("%v\npresses: %v\nscreen:\n%s", err, ed.Log, r.m8.Text())
}

func TestWritePhrase(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 2, 0); err != nil {
		r.fail(t, ed, err)
	}
	steps := map[int]Step{
		0:   {Note: ptr("C-4"), Volume: ptr("64"), Instrument: ptr("02"), FX: []*FX{{"ARP", "37"}}},
		4:   {Note: ptr("e-5")},
		8:   {Note: ptr("OFF")},
		0xC: {Note: ptr("G#3"), Volume: ptr("10")},
	}
	if _, err := ed.WritePhrase(steps, false); err != nil {
		r.fail(t, ed, err)
	}
	if c := r.m8.Song[0][1]; c != 0 {
		t.Errorf("song 00 track 2 holds chain %d, want 0", c)
	}
	if p := r.m8.Chains[0][0].Phrase; p != 0 {
		t.Errorf("chain 00 row 0 holds phrase %d, want 0", p)
	}
	ph := r.m8.Phrases[0]
	arp := -1
	for i, f := range profile.Fallback().Firmware.FX {
		if f.Name == "ARP" {
			arp = i
		}
	}
	for _, c := range []struct {
		what      string
		got, want int
	}{
		{"0 note", ph[0].Note, 48}, {"0 volume", ph[0].Volume, 0x64}, {"0 instrument", ph[0].Instrument, 2},
		{"0 fx1", ph[0].FX[0].Command, arp}, {"0 fx1 value", ph[0].FX[0].Value, 0x37},
		{"4 note", ph[4].Note, 64}, {"8 note", ph[8].Note, vm8.Off},
		{"C note", ph[0xC].Note, 44}, {"C volume", ph[0xC].Volume, 0x10},
	} {
		if c.got != c.want {
			t.Errorf("row %s: %d, want %d", c.what, c.got, c.want)
		}
	}
	got := map[string]string{}
	for _, rc := range ed.Receipts() {
		got[rc.Cell] = rc.Before + ">" + rc.After
	}
	if got["phrase 00 row 0 note"] != "--->C-4" || got["phrase 00 row 8 note"] != "--->OFF" {
		t.Errorf("receipts %v", got)
	}

	// The same phrase again changes nothing.
	ed = r.editor()
	if _, err := ed.SetPhrase(0, steps, false, false); err != nil {
		r.fail(t, ed, err)
	}
	if rs := ed.Receipts(); len(rs) != 0 {
		t.Errorf("a repeated write wrote %v", rs)
	}
}

func TestSetSongAndChain(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.SetSong(map[SongCell]*int{{0x12, 3}: ptr(5), {0, 1}: ptr(0x21)}); err != nil {
		r.fail(t, ed, err)
	}
	if r.m8.Song[0x12][2] != 5 || r.m8.Song[0][0] != 0x21 {
		t.Fatalf("song cells %d %d", r.m8.Song[0x12][2], r.m8.Song[0][0])
	}
	ed = r.editor()
	if _, err := ed.SetChain(5, map[int]ChainRow{0: {Phrase: ptr("03"), Transpose: ptr("0C")}, 2: {Phrase: ptr("1F")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	c := r.m8.Chains[5]
	if c[0].Phrase != 3 || c[0].Transpose != 0x0C || c[2].Phrase != 0x1F {
		t.Fatalf("chain 05 rows %v", c[:3])
	}
	// exact clears what is not given.
	ed = r.editor()
	if _, err := ed.SetChain(5, map[int]ChainRow{0: {Phrase: ptr("03")}}, true, false); err != nil {
		r.fail(t, ed, err)
	}
	if c := r.m8.Chains[5]; c[0].Transpose != 0 || c[2].Phrase != -1 {
		t.Fatalf("exact chain 05 rows %v", c[:3])
	}
	// The phrase is found through the chain the model saw.
	ed = r.editor()
	if _, err := ed.SetPhrase(3, map[int]Step{1: {Note: ptr("A-2")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	if n := r.m8.Phrases[3][1].Note; n != 33 {
		t.Fatalf("phrase 03 row 1 note %d", n)
	}
	g, err := ed.ReadGrid("chain", 5)
	if err != nil {
		r.fail(t, ed, err)
	}
	if g.Rows["0"]["phrase"] != "03" || len(g.Rows) != 1 {
		t.Fatalf("read chain 05: %v", g.Rows)
	}
	song, err := ed.ReadSong(0x10, 4)
	if err != nil {
		r.fail(t, ed, err)
	}
	if len(song) != 1 || song[0x12][3] != "05" {
		t.Fatalf("read song: %v", song)
	}
}

func TestDroppedPresses(t *testing.T) {
	r := newRig(t)
	r.m8.DropEvery = 9
	ed := r.editor()
	if _, err := ed.OpenPhrase(1, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.WritePhrase(map[int]Step{3: {Note: ptr("D-6"), Volume: ptr("7A")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	s := r.m8.Phrases[0][3]
	if s.Note != 74 || s.Volume != 0x7A {
		t.Fatalf("row 3: note %d volume %X", s.Note, s.Volume)
	}
}

func TestUserInterferes(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Interrupt(3, wire.Down)
	_, err := ed.WritePhrase(map[int]Step{0: {Note: ptr("C-4"), Volume: ptr("40")}, 1: {Note: ptr("C-5")}}, false)
	if !IsInterference(err) {
		t.Fatalf("want interference, got %v\npresses %v\n%s", err, ed.Log, r.m8.Text())
	}
	if !strings.Contains(err.Error(), "the user is using the M8") && !strings.Contains(err.Error(), "someone else") {
		t.Fatalf("message: %v", err)
	}
}

func TestCreateRefusesUsedNumber(t *testing.T) {
	// A missed double tap inserts the last chain used: not new.
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0
		m.Chains[0][0].Phrase = 7
	})
	ed := r.editor()
	if _, err := ed.OpenPhrase(1, 1, 0); err != nil { // a new chain: chain 01
		r.fail(t, ed, err)
	}
	if r.m8.Song[1][0] != 1 {
		t.Fatalf("song 01 track 1 holds %d, want a new chain 01", r.m8.Song[1][0])
	}
	if p := r.m8.Chains[1][0].Phrase; p == 7 || p < 0 {
		t.Fatalf("chain 01 row 0 holds phrase %d, want a new one", p)
	}
}

func TestOutOfDateModel(t *testing.T) {
	// The model saw chain 05 at song row 12 track 3, holding phrase 03 at
	// row 0. Then the song changed while omm8 was on another view: the
	// writes look on the screen instead of giving up.
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.SetSong(map[SongCell]*int{{0x12, 3}: ptr(5), {0x12, 4}: ptr(6)}); err != nil {
		r.fail(t, ed, err)
	}
	ed = r.editor()
	if _, err := ed.SetChain(5, map[int]ChainRow{0: {Phrase: ptr("03")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	// Phrase 03 on screen: the song and the chains are off screen.
	if _, err := ed.GotoView("phrase"); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0x12][2] = -1 // chain 05 left its cell
		m.Song[0x11][0] = 5  // for this one
		m.Chains[5][0].Phrase = -1
		m.Chains[6][4].Phrase = 3 // phrase 03 moved to chain 06
	})
	if _, _, ok := r.model.FindChainRow(3); !ok {
		t.Fatal("the model does not remember phrase 03 in chain 05")
	}

	// The phrase: chain 05 is no longer where the model saw it, and no
	// longer holds phrase 03.
	ed = r.editor()
	if _, err := ed.SetPhrase(3, map[int]Step{2: {Note: ptr("D-3")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	if n := r.m8.Phrases[3][2].Note; n != 38 {
		t.Fatalf("phrase 03 row 2 note %d", n)
	}
	// The chain, found in its new cell.
	ed = r.editor()
	if _, err := ed.SetChain(5, map[int]ChainRow{1: {Phrase: ptr("1A")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	if p := r.m8.Chains[5][1].Phrase; p != 0x1A {
		t.Fatalf("chain 05 row 1 holds phrase %d", p)
	}
}

func TestNameIsRefusedBeforeAnyPress(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	before := r.m8.Presses()
	_, err := ed.SetInstrument(0, "", map[string]string{"CUTOFF": "60", "NAME": "PAD"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NAME is text") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if n := r.m8.Presses() - before; n != 0 {
		t.Fatalf("%d presses before the refusal: %v", n, ed.Log)
	}
}

// ccPort is a MIDI port for tests: a CC away from rest changes the volume
// of every step of phrase 00 when mapped, as a mapped parameter would.
type ccPort struct {
	m8     *vm8.M8
	mapped bool
	rest   int
	sent   []int
}

func (p *ccPort) CC(_, _, value int) error {
	p.sent = append(p.sent, value)
	if p.mapped {
		p.m8.Do(func(m *vm8.M8) {
			for i := range m.Phrases[0] {
				m.Phrases[0][i].Volume = 0x20 + value - p.rest
			}
		})
	}
	return nil
}

func TestFollowsCC(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	row := 0
	if _, err := ed.MoveCursor(&row, "volume"); err != nil {
		r.fail(t, ed, err)
	}
	key := model.GridKey(model.Phrase, 0, 0, "volume")
	for _, mapped := range []bool{true, false} {
		port := &ccPort{m8: r.m8, mapped: mapped, rest: 64}
		follows, err := ed.followsCC(port, 1, 3, 64, key)
		if err != nil {
			t.Fatal(err)
		}
		if follows != mapped {
			t.Errorf("mapped %v: follows %v", mapped, follows)
		}
		if last := port.sent[len(port.sent)-1]; last != 64 {
			t.Errorf("mapped %v: left the CC at %d, not 64 (sent %v)", mapped, last, port.sent)
		}
	}
}

// While the song plays, a new chain reaches its song cell only once its
// phrase is written: the track never plays it empty.
func TestNewChainWhilePlaying(t *testing.T) {
	r := newRig(t)
	var early []string
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
		m.AfterPress = func(m *vm8.M8) {
			c := m.Song[1][1]
			if c < 0 {
				return
			}
			if p := m.Chains[c][0].Phrase; p < 0 || m.Phrases[p][0].Note < 0 {
				early = append(early, fmt.Sprintf("song row 01 track 2 holds chain %02X before its phrase is written", c))
			}
		}
	})
	ed := r.editor()
	if _, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{0: {Note: ptr("E-4")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	if early != nil {
		t.Fatal(early[0])
	}
	c := r.m8.Song[1][1]
	if c < 0 || r.m8.Chains[c][0].Phrase < 0 || r.m8.Phrases[r.m8.Chains[c][0].Phrase][0].Note != 52 {
		t.Fatalf("song row 01 track 2: chain %d\n%s", c, r.m8.Text())
	}
	for row := range 256 {
		if row != 0 && row != 1 && r.m8.Song[row][1] >= 0 {
			t.Errorf("song row %02X track 2 still holds chain %02X", row, r.m8.Song[row][1])
		}
	}
	// The cursor ends on the row written, not where the chain was built.
	if v := ed.View(); v.Kind != "song" || v.CursorRow == nil || *v.CursorRow != 1 {
		t.Errorf("ended on %s, want song row 01", v.Summary())
	}
}

// An effect command from another group (mixer after sequencer, and back)
// is reached through the picker; one that doesn't exist changes nothing.
func TestEffectGroups(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	fx := profile.Fallback().Firmware.FX
	index := func(name string) int {
		return slices.IndexFunc(fx, func(f profile.FXCommand) bool { return f.Name == name })
	}
	for _, c := range []struct{ command, value string }{{"ARP", "37"}, {"VT3", "40"}, {"SNG", "02"}, {"OTI", "11"}} {
		if _, err := ed.setFX(0, 1, c.command, c.value); err != nil {
			r.fail(t, ed, err)
		}
		if got := r.m8.Phrases[0][0].FX[0]; got.Command != index(c.command) {
			t.Fatalf("fx1 holds %s, want %s", fx[got.Command].Name, c.command)
		}
	}
	if _, err := ed.setFX(0, 1, "ZZZ", "00"); err == nil || !strings.Contains(err.Error(), "not offered") {
		t.Fatalf("ZZZ: %v", err)
	}
	if got := r.m8.Phrases[0][0].FX[0].Command; got != index("OTI") {
		t.Fatalf("after ZZZ fx1 holds %s, want OTI", fx[got].Name)
	}
}

// With no free song row at the end of the track, a new chain is built in
// its own cell while the song plays, as before, and nothing else changes.
func TestNewChainWithoutAFreeRow(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		for row := 0xF0; row <= 0xFF; row += 2 {
			m.Song[row][1] = 0 // every other cell: none between empty cells
		}
		m.PlayRows = map[int]int{1: 0}
	})
	ed := r.editor()
	if _, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{0: {Note: ptr("E-4")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	if c := r.m8.Song[1][1]; c < 1 || r.m8.Phrases[r.m8.Chains[c][0].Phrase][0].Note != 52 {
		t.Fatalf("song row 01 track 2: chain %d", c)
	}
	for row := 0xF0; row <= 0xFF; row++ {
		want := -1
		if row%2 == 0 {
			want = 0
		}
		if r.m8.Song[row][1] != want {
			t.Errorf("song row %02X track 2 holds %d, want %d", row, r.m8.Song[row][1], want)
		}
	}
}

// playRig is a virtual M8 whose song has chains on rows 00 and 20 (track
// 1), playing from row 00 with the song cursor moved to row 30: the play
// markers are off screen, only the track display shows the song plays.
func playRig(t *testing.T) (*rig, *Editor) {
	t.Helper()
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[0x20][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
	})
	ed := r.editor()
	if _, err := ed.GotoView("song"); err != nil {
		r.fail(t, ed, err)
	}
	row := 0x30
	v, err := ed.MoveCursor(&row, "")
	if err != nil {
		r.fail(t, ed, err)
	}
	if len(v.PlayingTracks) != 0 || len(v.NowPlaying) == 0 {
		t.Fatalf("want the play markers off screen and notes in the track display: %v %v\n%s",
			v.PlayingTracks, v.NowPlaying, r.m8.Text())
	}
	return r, ed
}

// Stop stops a song whose playing rows are scrolled off screen.
func TestStopOffScreen(t *testing.T) {
	r, ed := playRig(t)
	if _, err := ed.Stop(); err != nil {
		r.fail(t, ed, err)
	}
	if r.m8.Playing() {
		t.Fatalf("the song still plays\n%s", r.m8.Text())
	}
	if _, err := ed.Stop(); err != nil || r.m8.Playing() { // stopped: nothing to do
		t.Fatalf("Stop on a stopped song: %v, playing %v", err, r.m8.Playing())
	}
}

// Play restarts a song whose playing rows are scrolled off screen, from
// the row asked.
func TestPlayOffScreen(t *testing.T) {
	r, ed := playRig(t)
	if _, err := ed.Play(0x20); err != nil {
		r.fail(t, ed, err)
	}
	var rows map[int]int
	r.m8.Do(func(m *vm8.M8) { rows = maps.Clone(m.PlayRows) })
	if rows[1] != 0x20 {
		t.Fatalf("plays %v, want track 1 from row 20\n%s", rows, r.m8.Text())
	}
}

// A preview note in the track display of a stopped song is not playback:
// Stop leaves the song stopped, Play starts it.
func TestPreviewIsNotPlayback(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.Preview = map[int]string{2: "E-4"}
	})
	ed := r.editor()
	if _, err := ed.Stop(); err != nil {
		r.fail(t, ed, err)
	}
	if r.m8.Playing() {
		t.Fatalf("Stop started the song\n%s", r.m8.Text())
	}
	if _, err := ed.Play(0); err != nil {
		r.fail(t, ed, err)
	}
	if !r.m8.Playing() {
		t.Fatalf("Play did not start the song\n%s", r.m8.Text())
	}
}

// On the M8 (editor1.bin), the song played while the song view showed rows
// 10-1F: no play marker on screen, the notes in the track display.
func TestSongPlaysScrolledAway(t *testing.T) {
	seen := 0
	_, _, err := golden.Replay("../../testdata/recordings/model02/editor1.golden.json", func(f golden.Frame, s *raster.Screen) {
		v := view.Parse(s)
		if v.Kind != "song" || v.FirstRow != 0x10 || len(v.PlayingTracks) != 0 {
			return
		}
		seen++
		if !songPlays(v) {
			t.Errorf("record %d: the song plays, read as stopped: %v", f.Record, v.NowPlaying)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Fatal("no song screen scrolled away from the playing rows in editor1.bin")
	}
}

// A double tap missed during playback inserts the last number used: it is
// taken out again and tried once more.
func TestMissedDoubleTapIsRetried(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
		m.MissDoubleTaps = 1
	})
	ed := r.editor()
	if _, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{0: {Note: ptr("E-4")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	c := r.m8.Song[1][1]
	if c < 1 || r.m8.Phrases[r.m8.Chains[c][0].Phrase][0].Note != 52 {
		t.Fatalf("song row 01 track 2: chain %d\n%s", c, r.m8.Text())
	}
	missed := false
	r.m8.Do(func(m *vm8.M8) { missed = m.MissDoubleTaps == 0 })
	if !missed {
		t.Fatal("no double tap was missed")
	}
}

// When building a chain out of the way fails, the chain is taken back out
// of the song: nothing is left parked at the end of the track.
func TestFailedScratchChainIsRemoved(t *testing.T) {
	r := newRig(t)
	armed := false
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
		m.AfterPress = func(m *vm8.M8) {
			if !armed && m.Song[0xFF][1] >= 1 { // the new chain is built: miss the phrase's taps
				armed, m.MissDoubleTaps = true, 2
			}
		}
	})
	ed := r.editor()
	_, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{0: {Note: ptr("E-4")}}, false)
	if err == nil || !strings.Contains(err.Error(), "taken out of the song again") {
		t.Fatalf("want a failure that removed the chain, got %v", err)
	}
	// The phrase the missed taps inserted is phrase 00, used in chain 00.
	if !strings.Contains(err.Error(), "its title mark '^' says it is used elsewhere") {
		t.Fatalf("the failure does not say why the phrase is not new: %v", err)
	}
	for row := range 256 {
		if row != 0 && r.m8.Song[row][1] >= 0 {
			t.Errorf("song row %02X track 2 holds chain %02X", row, r.m8.Song[row][1])
		}
	}
}

// A note on an empty step brings the last volume and instrument used: the
// receipts say those cells were empty, so a revert empties them again.
func TestReceiptsOfFilledCells(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.WritePhrase(map[int]Step{0: {Note: ptr("C-4")}, 1: {Note: ptr("D-4"), Volume: ptr("40")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	got := map[string]string{}
	for _, rc := range ed.Receipts() {
		got[rc.Cell] = rc.Before + ">" + rc.After
	}
	for cell, want := range map[string]string{
		"phrase 00 row 0 note": "--->C-4", "phrase 00 row 0 volume": "-->7F", "phrase 00 row 0 instrument": "-->00",
		"phrase 00 row 1 volume": "-->40",
	} {
		if got[cell] != want {
			t.Errorf("%s: %q, want %q (all: %v)", cell, got[cell], want, got)
		}
	}
}

// A phrase in a chain far down the song, which a new session has not seen,
// is found by reading the whole song.
func TestPhraseBelowTheScreen(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0x40][2], m.Chains[9][3].Phrase = 9, 0x15
	})
	ed := r.editor()
	if _, err := ed.SetPhrase(0x15, map[int]Step{2: {Note: ptr("D-3")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	if n := r.m8.Phrases[0x15][2].Note; n != 38 {
		t.Fatalf("phrase 15 row 2 note %d", n)
	}
	if _, err := ed.SetChain(9, map[int]ChainRow{4: {Phrase: ptr("16")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
}

// A volume above the M8's highest (7F) is refused before any press.
func TestVolumeAboveTheTop(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	before := r.m8.Presses()
	_, err := ed.WritePhraseAt(0, 1, 0, map[int]Step{0: {Note: ptr("C-4"), Volume: ptr("90")}}, false)
	if err == nil || !strings.Contains(err.Error(), "volume 90 is above 7F") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if _, err := ed.SetTable(0, map[int]TableRow{1: {Volume: ptr("80")}}, false); err == nil {
		t.Fatal("table volume 80 accepted")
	}
	if n := r.m8.Presses() - before; n != 0 {
		t.Fatalf("%d presses before the refusals", n)
	}
}

// Two writes of the same row in one action: the receipt keeps the value
// from before the first.
func TestReceiptsAcrossTwoWrites(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.WritePhrase(map[int]Step{3: {Note: ptr("C-4"), Volume: ptr("40")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.WritePhrase(map[int]Step{3: {Note: ptr("D-4")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	for _, rc := range ed.Receipts() {
		if rc.Cell == "phrase 00 row 3 volume" && (rc.Before != "--" || rc.After != "40") {
			t.Fatalf("volume receipt %s > %s, want -- > 40", rc.Before, rc.After)
		}
		if rc.Cell == "phrase 00 row 3 note" && (rc.Before != "---" || rc.After != "D-4") {
			t.Fatalf("note receipt %s > %s, want --- > D-4", rc.Before, rc.After)
		}
	}
}

// A write that fails halfway through a chain built out of the way empties
// that chain and its phrase before taking it out of the song: an unused
// phrase that keeps notes would be offered by the next double tap, and
// rejected as not new.
func TestFailedScratchChainIsEmptied(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
	})
	ed := r.editor()
	_, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{
		0: {Note: ptr("E-4")},
		1: {Note: ptr("F-4"), FX: []*FX{{Command: "ZZZ", Value: "00"}}},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "was emptied and taken out of the song again") {
		t.Fatalf("want a failure that emptied the chain, got %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		for row := range 256 {
			if row != 0 && m.Song[row][1] >= 0 {
				t.Errorf("song row %02X track 2 holds chain %02X", row, m.Song[row][1])
			}
		}
		for c := 1; c < 4; c++ {
			for i, cr := range m.Chains[c] {
				if cr.Phrase >= 0 {
					t.Errorf("chain %02X row %X still holds phrase %02X", c, i, cr.Phrase)
				}
			}
		}
		for p := 1; p < 4; p++ {
			for i, st := range m.Phrases[p] {
				if st.Note >= 0 || st.Volume >= 0 || st.Instrument >= 0 {
					t.Errorf("phrase %02X row %X still holds %+v", p, i, st)
				}
			}
		}
	})
}

// The modulator labels are checked against the screen, except those of a
// modulator that the same call gives another type.
func TestCheckMods(t *testing.T) {
	v := view.View{Kind: "inst. mods", Params: map[string]string{"MOD1": "AHD ENV", "MOD1 DEST": "OFF", "MOD1 DEC": "80", "MOD2": "AHD ENV", "MOD2 DEC": "80"}}
	if err := checkMods(v, map[string]string{"MOD1 DEST": "VOLUME", "MOD1 DEC": "C0"}); err != nil {
		t.Fatal(err)
	}
	if err := checkMods(v, map[string]string{"MOD1 FREQ": "10"}); err == nil || !strings.Contains(err.Error(), "MOD1 FREQ") {
		t.Fatalf("an unknown label: %v", err)
	}
	if err := checkMods(v, map[string]string{"MOD1 FREQ": "10", "MOD1": "AHD ENV"}); err == nil {
		t.Fatal("an unknown label of a modulator keeping its type was allowed")
	}
	if err := checkMods(v, map[string]string{"MOD2": "LFO", "MOD2 FREQ": "10"}); err != nil {
		t.Fatalf("a new modulator type: %v", err)
	}
}

// Putting the cursor back on a phrase omm8 can't see near (in no chain of
// the song rows on screen) gives up rather than read the whole song.
func TestRestoreLooksNear(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0x40][2], m.Chains[9][3].Phrase = 9, 0x15
	})
	ed := r.editor()
	before := r.m8.Presses()
	ed.Restore(view.Position{Kind: "phrase", Number: 0x15, Row: -1})
	if v := ed.View(); shows(v, "phrase", 0x15) {
		t.Fatalf("Restore read the song down to row 40 (%d presses)", r.m8.Presses()-before)
	}
	if _, err := ed.OpenPhraseNumber(0x15); err != nil {
		r.fail(t, ed, err)
	}
}

// A preview note in the track display, with the song cursor where no play
// marker would show: Stop's PLAY starts the song, which it then can't see
// but in the track display. It stops it again.
func TestPreviewOffScreen(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0x30][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.Preview = map[int]string{1: "D-6"}
		m.StartRows = map[int]int{1: 0x30} // seen on the M8 (fw 6.6.5)
	})
	ed := r.editor()
	if _, err := ed.GotoView("song"); err != nil {
		r.fail(t, ed, err)
	}
	row := 0x50
	if _, err := ed.MoveCursor(&row, "track1"); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.Stop(); err != nil {
		r.fail(t, ed, err)
	}
	if r.m8.Playing() {
		t.Fatalf("Stop left the song playing\n%s", r.m8.Text())
	}
}

// A chain in two song cells is refused, and the refusal says where it is.
func TestSharedChainSaysWhere(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[2][0], m.Song[5][3], m.Chains[7][0].Phrase = 7, 7, 3
	})
	ed := r.editor()
	_, err := ed.SetChain(7, map[int]ChainRow{1: {Phrase: ptr("04")}}, false, false)
	if err == nil || !strings.Contains(err.Error(), "in song row 02 track 1, song row 05 track 4") {
		t.Fatalf("want the song cells named, got %v", err)
	}
	if _, err := ed.SetChain(7, map[int]ChainRow{1: {Phrase: ptr("04")}}, false, true); err != nil {
		t.Fatalf("allow_shared: %v", err)
	}
	var got int
	r.m8.Do(func(m *vm8.M8) { got = m.Chains[7][1].Phrase })
	if got != 4 {
		t.Fatalf("allow_shared: chain 07 row 1 phrase %02X", got)
	}
}

// Emptying a phrase: deleting a note clears its step's volume and
// instrument too, so omm8 doesn't go to them.
func TestEmptyingAPhrase(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase = 0, 4
		for row := range 4 {
			st := &m.Phrases[4][row]
			st.Note, st.Volume, st.Instrument = 48+row, 0x60, 1
		}
	})
	ed := r.editor()
	if _, err := ed.OpenPhraseNumber(4); err != nil {
		r.fail(t, ed, err)
	}
	before := r.m8.Presses()
	if _, err := ed.SetPhrase(4, nil, true, false); err != nil {
		r.fail(t, ed, err)
	}
	if n := r.m8.Presses() - before; n > 10 {
		t.Errorf("%d presses to empty 4 steps: %v", n, ed.Log)
	}
	r.m8.Do(func(m *vm8.M8) {
		for row := range 4 {
			if st := m.Phrases[4][row]; st.Note != -1 || st.Volume != -1 || st.Instrument != -1 {
				t.Errorf("row %d: %+v", row, st)
			}
		}
	})
}

// A keyjazz note omm8 played stays in the track display of a stopped song:
// once the model holds it, Stop presses nothing and Play starts the song
// with one press.
func TestHeldNoteIsNotPlayback(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.GotoView("song"); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	if _, err := ed.Observe(); err != nil {
		r.fail(t, ed, err)
	}
	before := r.model.UI()
	r.m8.Do(func(m *vm8.M8) { m.Preview = map[int]string{1: "C-6"} })
	if _, err := ed.Observe(); err != nil {
		r.fail(t, ed, err)
	}
	r.model.HoldNotes(before)
	start := len(ed.Log)
	if _, err := ed.Stop(); err != nil {
		r.fail(t, ed, err)
	}
	if n := len(ed.Log) - start; n != 0 || r.m8.Playing() {
		t.Fatalf("Stop pressed %d times, playing %v\n%s", n, r.m8.Playing(), r.m8.Text())
	}
	if _, err := ed.Play(0); err != nil {
		r.fail(t, ed, err)
	}
	if n := len(ed.Log) - start; n != 1 || !r.m8.Playing() {
		t.Fatalf("Play pressed %d times, playing %v\n%s", n, r.m8.Playing(), r.m8.Text())
	}
}

// A command picked into an empty effect slot brings the last value used.
// When the user takes the cursor away before omm8 sets the value, the
// receipts still say what the slot holds (the M8 is no longer showing it).
func TestCarriedEffectValueReported(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase = 0, 4
		m.Phrases[4][0].Note, m.Phrases[4][0].Volume, m.Phrases[4][0].Instrument = 48, 0x40, 1
	})
	ed := r.editor()
	if _, err := ed.OpenPhraseNumber(4); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		m.SetLast("fx_value", 2)
		left := false
		m.AfterPress = func(m *vm8.M8) {
			if fx := m.Phrases[4][0].FX[0]; !left && fx.Command != vm8.Empty && !m.Picking() {
				left = true
				m.PressLocked(wire.Shift | wire.Left) // back to the chain
			}
		}
	})
	_, err := ed.WritePhrase(map[int]Step{0: {FX: []*FX{{Command: "DEL", Value: "01"}}}}, false)
	if !IsInterference(err) {
		t.Fatalf("want interference, got %v\n%s", err, r.m8.Text())
	}
	if !strings.Contains(err.Error(), "phrase 04 row 0 fx1 may hold a command with the value the M8 brought with it") {
		t.Fatalf("the stop doesn't say what the slot may hold: %v", err)
	}
}

// A screen cleared and drawn again while the picker walks to a command (no
// view for a moment) is not taken for the user closing the picker.
func TestPickerBlankScreen(t *testing.T) {
	for blankAt := 1; blankAt < 12; blankAt++ {
		t.Run(fmt.Sprint(blankAt), func(t *testing.T) { testPickerBlankScreen(t, blankAt) })
	}
}

func testPickerBlankScreen(t *testing.T, blankAt int) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase = 0, 4
		m.Phrases[4][0].Note, m.Phrases[4][0].Volume, m.Phrases[4][0].Instrument = 48, 0x40, 1
	})
	ed := r.editor()
	if _, err := ed.OpenPhraseNumber(4); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		picks := 0
		m.AfterPress = func(m *vm8.M8) {
			if m.Picking() {
				if picks++; picks == blankAt { // just after omm8 saw the press
					time.AfterFunc(20*time.Millisecond, func() { r.m8.Do(func(m *vm8.M8) { m.Blank(300 * time.Millisecond) }) })
				}
			}
		}
	})
	if _, err := ed.WritePhrase(map[int]Step{0: {FX: []*FX{{Command: "KIL", Value: "01"}}}}, false); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if fx := m.Phrases[4][0].FX[0]; fx.Value != 1 {
			t.Errorf("fx1 %+v", fx)
		}
	})
}

// A new project's chains FD and FE (song row 00, tracks 7 and 8) are
// chains like any other: their phrases are found through them.
func TestPhraseInChainFD(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][6], m.Chains[0xFD][0].Phrase = 0xFD, 0xFD
		m.Song[0][7], m.Chains[0xFE][0].Phrase, m.Phrases[0xFE][0].Note = 0xFE, 0xFE, 48
	})
	ed := r.editor()
	if _, err := ed.OpenPhraseNumber(0xFD); err != nil {
		r.fail(t, ed, err)
	}
	if g, err := ed.ReadGrid("phrase", 0xFE); err != nil {
		r.fail(t, ed, err)
	} else if len(g.Rows) == 0 {
		t.Fatalf("phrase FE read no rows")
	}
}

// A restart's PLAY dropped during playback is pressed again, once the stop
// had time to show, rather than failing.
func TestPlayRestartPressDropped(t *testing.T) {
	r, ed := playRig(t)
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Play: 1} })
	if _, err := ed.Play(0x20); err != nil {
		r.fail(t, ed, err)
	}
	var rows map[int]int
	r.m8.Do(func(m *vm8.M8) { rows = maps.Clone(m.PlayRows) })
	if rows[1] != 0x20 {
		t.Fatalf("plays %v, want track 1 from row 20\n%s", rows, r.m8.Text())
	}
}

// Notes are read in other spellings than the M8's: D#-4, Eb4, c4.
func TestNoteSpellings(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	steps := map[int]Step{0: {Note: ptr("D#-4")}, 1: {Note: ptr("Eb4")}, 2: {Note: ptr("c4")}}
	if _, err := ed.WritePhraseAt(0, 1, 0, steps, false); err != nil {
		r.fail(t, ed, err)
	}
	for row, want := range []int{51, 51, 48} {
		if n := r.m8.Phrases[0][row].Note; n != want {
			t.Errorf("row %d note %d, want %d", row, n, want)
		}
	}
	// Written again, they are already there: nothing to do.
	ed = r.editor()
	before := r.m8.Presses()
	if _, err := ed.WritePhraseAt(0, 1, 0, steps, false); err != nil {
		r.fail(t, ed, err)
	}
	if got := ed.Receipts(); len(got) != 0 {
		t.Errorf("rewriting the same notes made receipts: %+v (%d presses)", got, r.m8.Presses()-before)
	}
}

// A dropped EDIT on an empty cell is pressed again, not taken for the user
// (bug 43: "still empty after EDIT ... someone else edited it").
func TestDroppedInsertIsRetried(t *testing.T) {
	t.Parallel()
	for _, chord := range []wire.Buttons{wire.Edit, wire.Edit | wire.Option} {
		t.Run(chord.String(), func(t *testing.T) { droppedInsert(t, chord) })
	}
}

func droppedInsert(t *testing.T, chord wire.Buttons) {
	{
		r := newRig(t)
		r.m8.Do(func(m *vm8.M8) {
			m.Song[0][0] = 0x10
			m.DropPresses = map[wire.Buttons]int{chord: 1}
		})
		ed := r.editor()
		if chord == wire.Edit {
			if _, err := ed.SetChain(0x10, map[int]ChainRow{0: {Phrase: ptr("03")}}, false, false); err != nil {
				r.fail(t, ed, err)
			}
			if p := r.m8.Chains[0x10][0].Phrase; p != 3 {
				t.Fatalf("chain 10 row 0 phrase %d", p)
			}
			return
		}
		if _, err := ed.OpenPhrase(1, 1, 0); err != nil {
			r.fail(t, ed, err)
		}
		if _, err := ed.WritePhrase(map[int]Step{2: {Note: ptr("OFF")}}, false); err != nil {
			r.fail(t, ed, err)
		}
		if n := r.m8.Phrases[0][2].Note; n != vm8.Off {
			t.Fatalf("phrase 00 row 2 note %d", n)
		}
	}
}

// A new note with instrument "" and volume "" keeps them empty: the M8 fills
// both on note entry, and "" must clear what it filled (bug 47).
func TestNewNoteWithoutInstrument(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(1, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.WritePhrase(map[int]Step{0: {Note: ptr("C-4"), Instrument: ptr("02")},
		1: {Note: ptr("D-4"), Instrument: ptr(""), Volume: ptr("")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	if s := r.m8.Phrases[0][1]; s.Note != 50 || s.Instrument != -1 || s.Volume != -1 {
		t.Fatalf("phrase 00 row 1: %+v", s)
	}
}

// A phrase repeated within one chain is not shared (bug 48); one also in
// another chain is, and the refusal says where.
func TestPhraseRepeatedInOneChain(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x0B
		m.Chains[0x0B][0].Phrase, m.Chains[0x0B][2].Phrase = 6, 6
		m.Chains[0x0B][1].Phrase = 7
	})
	ed := r.editor()
	if _, err := ed.ReadGrid("chain", 0x0B); err != nil {
		r.fail(t, ed, err)
	}
	// Until omm8 has read the whole song, another chain may use it too
	// (dev-write-9).
	if _, err := ed.SetPhrase(6, map[int]Step{0: {Note: ptr("C-4")}}, false, false); err == nil || !strings.Contains(err.Error(), "used elsewhere") {
		t.Fatalf("written on a guess: %v", err)
	}
	if n := r.m8.Phrases[6][0].Note; n != -1 {
		t.Fatalf("phrase 06 row 0 note %d", n)
	}
	ed = r.editor()
	if _, err := ed.ReadSong(0, 256); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.SetPhrase(6, map[int]Step{0: {Note: ptr("C-4")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	if n := r.m8.Phrases[6][0].Note; n != 48 {
		t.Fatalf("phrase 06 row 0 note %d", n)
	}
	r.m8.Do(func(m *vm8.M8) { m.Song[1][0], m.Chains[0x0C][0].Phrase = 0x0C, 6 })
	ed = r.editor()
	if _, err := ed.ReadGrid("chain", 0x0C); err != nil {
		r.fail(t, ed, err)
	}
	_, err := ed.SetPhrase(6, map[int]Step{1: {Note: ptr("C-4")}}, false, false)
	if err == nil || !strings.Contains(err.Error(), "in chain 0B row 0, 2; chain 0C row 0") {
		t.Fatalf("want a refusal that says where, got %v", err)
	}
}

// songPlays tells whether the song plays, read in the song view: from its
// play markers, or from the track display on its right, which shows the
// notes of the playing tracks wherever the cursor is. A note shown there
// can also be a preview (keyjazz, a MIDI note): Play and Stop check what
// PLAY did.
func songPlays(v view.View) bool { return playing(v) || len(v.NowPlaying) > 0 }

// A missed double tap during playback inserts a chain in use; when the
// SHIFT+LEFT back to its cell is dropped too, omm8 must not delete
// anything from where it landed, nor empty that chain's phrases: they are
// the player's.
func TestMissedTapThenDroppedShiftLeft(t *testing.T) {
	r := newRig(t)
	armed := false
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[5][0].Note = 0, 5, 48
		m.PlayRows = map[int]int{1: 0}
		m.MissDoubleTaps = 1
		m.AfterPress = func(m *vm8.M8) {
			if !armed && m.MissDoubleTaps == 0 { // once the tap was missed
				armed = true
				m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Left: 1}
			}
		}
	})
	ed := r.editor()
	// SHIFT+LEFT pressed again gets back to the cell, the chain in use is
	// taken out, and a new one is made.
	if _, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{0: {Note: ptr("E-4")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Chains[0][0].Phrase != 5 || m.Phrases[5][0].Note != 48 {
			t.Errorf("the player's chain 00 or phrase 05 was changed: phrase %d, note %d", m.Chains[0][0].Phrase, m.Phrases[5][0].Note)
		}
		if c := m.Song[1][1]; c <= 0 { // -1 is empty
			t.Errorf("song row 01 track 2 holds %d, not a new chain", c)
		}
	})
}

// When omm8 can't get back to the cell at all, it stops, and leaves the
// chain in use and its phrases as they are.
func TestMissedTapThenNoWayBack(t *testing.T) {
	r := newRig(t)
	armed := false
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[5][0].Note = 0, 5, 48
		m.PlayRows = map[int]int{1: 0}
		m.MissDoubleTaps = 1
		m.AfterPress = func(m *vm8.M8) {
			if !armed && m.MissDoubleTaps == 0 {
				armed = true
				m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Left: 2}
			}
		}
	})
	ed := r.editor()
	_, err := ed.WritePhraseAt(1, 2, 0, map[int]Step{0: {Note: ptr("E-4")}}, false)
	if err == nil || !strings.Contains(err.Error(), "could not go back") || !strings.Contains(err.Error(), "the chain itself is untouched") {
		t.Fatalf("err: %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Chains[0][0].Phrase != 5 || m.Phrases[5][0].Note != 48 {
			t.Errorf("the player's chain 00 or phrase 05 was changed: phrase %d, note %d", m.Chains[0][0].Phrase, m.Phrases[5][0].Note)
		}
	})
}

// Relative presses the M8 draws late, after omm8 has pressed them again,
// land twice: omm8 sees the value move on, and goes on from it to the value
// asked for, instead of answering ok on a value that then moves.
func TestLatePressesLandTwice(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(1, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	var changes, held int
	r.m8.Do(func(m *vm8.M8) {
		m.Phrases[0][0].Note, m.Phrases[0][0].Volume = 48, 0x10
		last := 0x10
		m.AfterPress = func(m *vm8.M8) {
			v := &m.Phrases[0][0].Volume
			if *v == last {
				return
			}
			changes++
			switch {
			case changes <= 2: // the first presses: drawn only later
				held += *v - last
				*v = last
			case changes == 4: // the retry's presses are in: the first ones land
				d := held
				time.AfterFunc(50*time.Millisecond, func() {
					r.m8.Do(func(m *vm8.M8) { m.Phrases[0][0].Volume += d })
				})
			}
			last = *v
		}
	})
	if _, err := ed.WritePhrase(map[int]Step{0: {Volume: ptr("30")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	time.Sleep(200 * time.Millisecond) // any change still to land
	if v := r.m8.Phrases[0][0].Volume; v != 0x30 || changes < 4 {
		t.Fatalf("phrase 00 row 0 volume %02X after %d changes", v, changes)
	}
}

// An exact write that keeps a step's volume and drops its note leaves the
// volume asked for, though deleting the note clears it (dev-write-8).
func TestExactWriteKeepsTheVolumeOfAClearedNote(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase = 0, 4
		st := &m.Phrases[4][0]
		st.Note, st.Volume, st.Instrument = 51, 0x60, 1
	})
	ed := r.editor()
	if _, err := ed.SetPhrase(4, map[int]Step{0: {Volume: ptr("60")}}, true, false); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if st := m.Phrases[4][0]; st.Note != -1 || st.Volume != 0x60 || st.Instrument != -1 {
			t.Errorf("row 0: %+v", st)
		}
	})
	for _, rc := range ed.Receipts() {
		if rc.Cell == "phrase 04 row 0 volume" {
			t.Errorf("the volume kept has a receipt: %+v", rc)
		}
	}
}

// A command the picker lacks, in an empty slot, leaves the slot empty: EDIT
// inserted the last command used there first (dev-write-10).
func TestCommandNotOfferedLeavesTheSlotEmpty(t *testing.T) {
	r := newRig(t)
	cha := slices.IndexFunc(profile.Fallback().Firmware.FX, func(f profile.FXCommand) bool { return f.Name == "CHA" })
	r.m8.Do(func(m *vm8.M8) {
		m.SetLast("fx", cha)
		m.SetLast("fx_value", 0x80)
	})
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	_, err := ed.setFX(0, 3, "ZZZ", "10")
	if err == nil || !strings.Contains(err.Error(), "not offered") || !strings.Contains(err.Error(), "emptied again") {
		t.Fatalf("ZZZ: %v", err)
	}
	if got := r.m8.Phrases[0][0].FX[2].Command; got != vm8.Empty {
		t.Fatalf("fx3 holds command %d", got)
	}
	for _, rc := range ed.Receipts() {
		if strings.HasPrefix(rc.Cell, "phrase") {
			t.Errorf("receipt %+v", rc)
		}
	}
}

// While the song plays, a new chain is built out of the way with all its
// phrases, and put in its song cell only then: its track never plays it
// short.
func TestWriteChainWhilePlaying(t *testing.T) {
	r := newRig(t)
	var early []string
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
		m.AfterPress = func(m *vm8.M8) {
			c := m.Song[1][1]
			if c < 0 {
				return
			}
			for row := range 3 {
				if p := m.Chains[c][row].Phrase; p < 0 || m.Phrases[p][0].Note < 0 {
					early = append(early, fmt.Sprintf("song row 01 track 2 holds chain %02X before its row %d is written", c, row))
					return
				}
			}
		}
	})
	ed := r.editor()
	phrases := map[int]map[int]Step{0: {0: {Note: ptr("E-4")}}, 1: {0: {Note: ptr("G-4")}}, 2: {0: {Note: ptr("OFF")}}}
	if _, err := ed.WriteChainAt(1, 2, phrases, false); err != nil {
		r.fail(t, ed, err)
	}
	if early != nil {
		t.Fatal(early[0])
	}
	c := r.m8.Song[1][1]
	if c < 0 {
		t.Fatalf("song row 01 track 2 empty\n%s", r.m8.Text())
	}
	for row, want := range []int{52, 55, vm8.Off} {
		p := r.m8.Chains[c][row].Phrase
		if p < 0 || r.m8.Phrases[p][0].Note != want {
			t.Fatalf("chain %02X row %d: phrase %d\n%s", c, row, p, r.m8.Text())
		}
	}
	for row := range 256 {
		if row != 0 && row != 1 && r.m8.Song[row][1] >= 0 {
			t.Errorf("song row %02X track 2 still holds chain %02X", row, r.m8.Song[row][1])
		}
	}
}
