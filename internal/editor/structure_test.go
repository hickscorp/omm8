package editor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"omm8/internal/view"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// cloneRig is a song with chains 05, 06 and 07 on rows 00-02 of track 1,
// and an earlier copy, of chain 09, in the M8's copy buffer.
func cloneRig(t *testing.T) *rig {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[1][0], m.Song[2][0] = 5, 6, 7
		for c := 5; c <= 7; c++ {
			m.Chains[c][0].Phrase = c
		}
		m.Clip = [][]int{{9}}
	})
	return r
}

// track1 is rows 00-04 of track 1.
func track1(r *rig) (col [5]int) {
	r.m8.Do(func(m *vm8.M8) {
		for i := range col {
			col[i] = m.Song[i][0]
		}
	})
	return col
}

// A clone whose OPTION the M8 drops taps no EDIT, which would paste the
// copy buffer: it tries again.
func TestCloneDroppedOption(t *testing.T) {
	for _, deep := range []bool{false, true} {
		t.Run(fmt.Sprint(deep), func(t *testing.T) {
			r := cloneRig(t)
			r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Option: 1} })
			ed := r.editor()
			ed.Observe() // the song set up drawn
			if _, err := ed.OpenSongCell(0, 1, false); err != nil {
				r.fail(t, ed, err)
			}
			_, n, err := ed.Clone(deep)
			if err != nil {
				r.fail(t, ed, err)
			}
			if col := track1(r); col != [5]int{n, 6, 7, vm8.Empty, vm8.Empty} || n == 5 {
				t.Fatalf("track 1 holds %X, clone %02X", col, n)
			}
		})
	}
}

// A clone whose EDIT the M8 drops leaves a selection open: it is closed,
// the receipt says the copy buffer changed, and the clone tried again.
func TestCloneDroppedEdit(t *testing.T) {
	r := cloneRig(t)
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Edit: 1} })
	ed := r.editor()
	ed.Observe() // the song set up drawn
	if _, err := ed.OpenSongCell(0, 1, false); err != nil {
		r.fail(t, ed, err)
	}
	_, n, err := ed.Clone(false)
	if err != nil {
		r.fail(t, ed, err)
	}
	if col := track1(r); col != [5]int{n, 6, 7, vm8.Empty, vm8.Empty} || n == 5 {
		t.Fatalf("track 1 holds %X, clone %02X", col, n)
	}
	if rs := ed.Receipts(); len(rs) != 1 || len(rs[0].Notes) == 0 || !strings.Contains(rs[0].Notes[0], "copy buffer") {
		t.Errorf("receipts %+v", rs)
	}
	if _, err := ed.SetSong(map[SongCell]*int{{3, 1}: ptr(6)}); err != nil {
		r.fail(t, ed, err)
	}
}

// In a chain, a phrase clone with OPTION or EDIT dropped tries again too.
func TestCloneChainDropped(t *testing.T) {
	for _, chord := range []wire.Buttons{wire.Shift | wire.Option, wire.Shift | wire.Edit} {
		t.Run(chord.String(), func(t *testing.T) {
			r := cloneRig(t)
			ed := r.editor()
			ed.Observe() // the song set up drawn
			if _, err := ed.OpenExisting(0, 1, nil); err != nil {
				r.fail(t, ed, err)
			}
			row := 0
			if _, err := ed.MoveCursor(&row, "phrase"); err != nil {
				r.fail(t, ed, err)
			}
			r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{chord: 1} })
			_, n, err := ed.Clone(false)
			if err != nil {
				r.fail(t, ed, err)
			}
			var p int
			r.m8.Do(func(m *vm8.M8) { p = m.Chains[5][0].Phrase })
			if p != n || n == 5 {
				t.Fatalf("chain 05 row 0 holds phrase %02X, clone %02X", p, n)
			}
		})
	}
}

// A paste found after a clone is said as such, with receipts.
func TestClonePasted(t *testing.T) {
	r := cloneRig(t)
	ed := r.editor()
	ed.Observe() // the song set up drawn
	row := func(n int, tracks ...string) view.Row { return view.Row{Row: n, Tracks: tracks} }
	v := view.View{Kind: "song", CursorRow: ptr(0), CursorColumn: ptr("track1"),
		Rows: []view.Row{row(0, "05", "--"), row(1, "06", "--"), row(2, "--", "--")}}
	w := view.View{Kind: "song", CursorRow: ptr(1), CursorColumn: ptr("track1"),
		Rows: []view.Row{row(0, "09", "--"), row(1, "05", "--"), row(2, "06", "--")}}
	k, _ := cellKey(v)
	err := ed.pasted(v, w, k)
	if err == nil || !strings.Contains(err.Error(), "pasted its copy buffer") {
		t.Fatalf("got %v", err)
	}
	if n := len(ed.Receipts()); n != 3 {
		t.Errorf("%d receipts, want 3", n)
	}
	moved := w
	moved.Rows = v.Rows
	if err := ed.pasted(v, moved, k); err != nil {
		t.Errorf("a cursor moved down, nothing changed: %v", err)
	}
}

// A phrase whose chain plays in two song cells is shared, though the M8
// marks only the chain: writing it needs allow_shared, and a read says so.
func TestPhraseSharedThroughChain(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[4][0] = 5, 5
		m.Chains[5][0].Phrase = 1
	})
	ed := r.editor()
	ed.Observe()
	steps := map[int]Step{0: {Note: ptr("E-4")}}
	_, err := ed.WritePhraseAt(4, 1, 0, steps, false)
	if err == nil || !strings.Contains(err.Error(), "chain 05 in song row 00 track 1, song row 04 track 1") {
		r.fail(t, ed, fmt.Errorf("want a refusal, got %v", err))
	}
	if _, err := ed.SetPhrase(1, steps, false, false); err == nil || !strings.Contains(err.Error(), "allow_shared") {
		r.fail(t, ed, fmt.Errorf("want a refusal, got %v", err))
	}
	var note int
	r.m8.Do(func(m *vm8.M8) { note = m.Phrases[1][0].Note })
	if note != vm8.Empty {
		t.Fatalf("phrase 01 written: note %d", note)
	}
	g, err := ed.ReadGrid("phrase", 1)
	if err != nil || !g.Shared {
		t.Errorf("read %+v, %v: want shared", g, err)
	}
	if _, err := ed.WritePhraseAt(4, 1, 0, steps, true); err != nil {
		r.fail(t, ed, err)
	}
}

// The player moves the cursor right after omm8 took out the chain a missed
// double tap inserted: omm8 stops, and doesn't follow the cursor to empty
// the player's cell, which holds the same chain.
func TestMissedTapRemovalInterrupted(t *testing.T) {
	r := newRig(t)
	stage := 0
	r.m8.Do(func(m *vm8.M8) {
		m.Song[3][0], m.Chains[5][0].Phrase = 5, 5
		m.SetLast("song", 5)
		m.MissDoubleTaps = 1
		m.AfterPress = func(m *vm8.M8) {
			switch {
			case stage == 0 && m.Song[4][0] == 5:
				stage = 1 // the missed double tap inserted chain 05
			case stage == 1 && m.Song[4][0] == vm8.Empty:
				stage = 2 // omm8 took it out again: the player goes up
				m.PressLocked(wire.Up)
			}
		}
	})
	ed := r.editor()
	ed.Observe()
	_, err := ed.WritePhraseAt(4, 1, 0, map[int]Step{0: {Note: ptr("E-4")}}, false)
	if !IsInterference(err) {
		r.fail(t, ed, fmt.Errorf("want the user's move to stop omm8, got %v", err))
	}
	var col [5]int
	r.m8.Do(func(m *vm8.M8) { col = [5]int{m.Song[3][0], m.Song[4][0], m.Chains[5][0].Phrase} })
	if stage != 2 || col[0] != 5 || col[1] != vm8.Empty || col[2] != 5 {
		t.Fatalf("stage %d; rows 03-04 of track 1 hold %X, chain 05 row 0 %X", stage, col[:2], col[2])
	}
}

// A value write cancelled halfway leaves the cell part of the way: the
// receipt says where.
func TestCancelledWriteReceipt(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x10
		m.AfterPress = func(m *vm8.M8) {
			if m.Song[0][0] == 0x30 {
				cancel()
			}
		}
	})
	ed := New(ctx, r.conn, r.model, r.obs)
	ed.Observe()
	_, err := ed.SetSong(map[SongCell]*int{{0, 1}: ptr(0x55)})
	if !errors.Is(err, context.Canceled) {
		r.fail(t, ed, fmt.Errorf("want a cancel, got %v", err))
	}
	var now int
	r.m8.Do(func(m *vm8.M8) { now = m.Song[0][0] })
	rs := ed.Receipts()
	if now == 0x10 || len(rs) != 1 || rs[0].Before != "10" || rs[0].After != fmt.Sprintf("%02X", now) {
		t.Fatalf("cell %02X, receipts %+v", now, rs)
	}
}
