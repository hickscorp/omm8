package turns

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/editor"
	"omm8/internal/model"
	"omm8/internal/observer"
)

// TestDevice writes a phrase and a table above 7F on a real M8, and
// empties them again. It runs only with OMM8_DEVICE set (a port, or
// "auto"). It works in a song cell no track reaches (an empty cell between
// empty cells at the end of track 1), and in table FF only when it is
// empty, so it can run on any song. OMM8_RECORD names a recording to write
// (make device makes it absolute: go test runs in internal/turns).
//
// A failed step stops the test, but what it wrote is emptied all the same
// (undo), on a context of its own: the player's song keeps nothing of it.
func TestDevice(t *testing.T) {
	port := os.Getenv("OMM8_DEVICE")
	if port == "" {
		t.Skip("set OMM8_DEVICE to run on a real M8")
	}
	if port == "auto" {
		port = ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	conn, err := device.Open(ctx, device.Options{Port: port, Record: os.Getenv("OMM8_RECORD")})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// The observer outlives the 3-minute context, for the undo: it stops
	// after the undo (defers run last first) and before conn.Close.
	obsCtx, stopObs := context.WithCancel(context.Background())
	defer stopObs()
	p := conn.Profile()
	m := model.New(&p.Firmware.Layout)
	r := &rig{conn: conn, model: m, obs: observer.Start(obsCtx, conn, m)}
	runDevice(ctx, t, New(r, m), nil)
}

// runDevice runs TestDevice's steps with turns tu. hook, when not nil,
// runs before each step, with its name: the virtual M8's test of the undo
// steps in there.
func runDevice(ctx context.Context, t testing.TB, tu *Turns, hook func(step string)) {
	t.Helper()
	// undo empties what the steps so far wrote, last first, when a step
	// fails: a defer here runs before TestDevice's conn.Close, where a
	// t.Cleanup would run after.
	var undo []func(*editor.Editor) (any, error)
	defer func() {
		for i := len(undo) - 1; i >= 0; i-- {
			emptyAgain(t, tu, undo[i])
		}
	}()
	do := func(what string, action func(*editor.Editor) (any, error)) Result {
		t.Helper()
		if hook != nil {
			hook(what)
		}
		start := time.Now()
		res := tu.Do(ctx, Options{}, action)
		t.Logf("%s (%.1f s): %s", what, time.Since(start).Seconds(), res.Text())
		if res.Status != OK {
			t.FailNow()
		}
		return res
	}

	var row int
	do("find a free song row", func(ed *editor.Editor) (any, error) {
		var err error
		row, err = ed.FreeSongRow(1, -16)
		return row, err
	})
	if row < 0 {
		t.Skip("track 1 has no empty cell between empty cells at the end of the song")
	}
	// From here on the cell may hold a chain and a phrase of the test's,
	// before their numbers are known.
	undo = append(undo, func(ed *editor.Editor) (any, error) { return nil, emptySongCell(ed, row, 1) })
	var chain, phrase int
	do("write phrase", func(ed *editor.Editor) (any, error) {
		v, err := ed.OpenPhrase(row, 1, 0)
		if err != nil {
			return nil, err
		}
		phrase = *v.Number
		steps := map[int]editor.Step{
			0: {Note: ptrStr("C-4"), Volume: ptrStr("40")},
			4: {Note: ptrStr("D#4"), FX: []*editor.FX{{Command: "ARP", Value: "37"}, {Command: "VT3", Value: "40"}}},
			8: {Note: ptrStr("OFF")},
		}
		if _, err := ed.WritePhrase(steps, false); err != nil {
			return nil, err
		}
		w, err := ed.GotoView("chain")
		if err != nil {
			return nil, err
		}
		chain = *w.Number
		return nil, nil
	})
	got := do("read phrase", func(ed *editor.Editor) (any, error) { return ed.ReadGrid("phrase", phrase) })
	rows := got.Value.(editor.Grid).Rows
	if rows["0"]["note"] != "C-4" || rows["0"]["volume"] != "40" || rows["4"]["fx1"] != "ARP37" || rows["4"]["fx2"] != "VT340" || rows["8"]["note"] != "OFF" {
		t.Errorf("phrase %02X reads %v", phrase, rows)
	}
	again := do("write it again", func(ed *editor.Editor) (any, error) {
		return nil, nil2(ed.SetPhrase(phrase, map[int]editor.Step{0: {Note: ptrStr("C-4"), Volume: ptrStr("40")}}, false, false))
	})
	if len(again.Receipts) != 0 {
		t.Errorf("a repeated write wrote %v", again.Receipts)
	}
	do("empty it all", func(ed *editor.Editor) (any, error) {
		if _, err := ed.SetPhrase(phrase, nil, true, false); err != nil {
			return nil, err
		}
		if _, err := ed.SetChain(chain, nil, true, false); err != nil {
			return nil, err
		}
		return nil, nil2(ed.SetSong(map[editor.SongCell]*int{{Row: row, Track: 1}: nil}))
	})
	undo = undo[:0]

	// A table above 7F, which belongs to no instrument: FF, when it is
	// empty (a song may use it, through TBX).
	const aux = 0xFF
	before := do("read table FF", func(ed *editor.Editor) (any, error) { return ed.ReadGrid("table", aux) })
	if len(before.Value.(editor.Grid).Rows) != 0 {
		t.Logf("table %02X is in use: not written", aux)
		return
	}
	undo = append(undo, func(ed *editor.Editor) (any, error) { return nil, nil2(ed.SetTable(aux, nil, true)) })
	do("write table FF", func(ed *editor.Editor) (any, error) {
		return nil, nil2(ed.SetTable(aux, map[int]editor.TableRow{
			1:   {FX: []*editor.FX{{Command: "HOP", Value: "00"}}},
			0xF: {FX: []*editor.FX{{Command: "TIC", Value: "60"}}},
		}, false))
	})
	got = do("read table FF", func(ed *editor.Editor) (any, error) { return ed.ReadGrid("table", aux) })
	if rows := got.Value.(editor.Grid).Rows; rows["1"]["fx1"] != "HOP00" || rows["F"]["fx1"] != "TIC60" {
		t.Errorf("table %02X reads %v", aux, rows)
	}
	do("empty table FF", func(ed *editor.Editor) (any, error) { return nil, nil2(ed.SetTable(aux, nil, true)) })
	undo = undo[:0]
	if got = do("read table FF", func(ed *editor.Editor) (any, error) { return ed.ReadGrid("table", aux) }); len(got.Value.(editor.Grid).Rows) != 0 {
		t.Errorf("table %02X not emptied: %v", aux, got.Value.(editor.Grid).Rows)
	}
}

// emptyAgain runs an undo step of TestDevice after a failure, on a context
// of its own (the test's may be what ran out). It waits while the player
// is busy, and says what is left when it can't.
func emptyAgain(t testing.TB, tu *Turns, action func(*editor.Editor) (any, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		res := tu.Do(ctx, Options{}, action)
		t.Logf("empty what the test wrote: %s", res.Text())
		if res.Status == OK {
			return
		}
		if res.Status != Busy || ctx.Err() != nil {
			t.Errorf("not emptied, empty it on the M8 by hand: %s", res.Reason)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

// emptySongCell empties the chain in a song cell, the phrases in it and
// the cell itself: TestDevice found the cell free, so all of it is the
// test's. An empty cell is left alone.
func emptySongCell(ed *editor.Editor, row, track int) error {
	v, err := ed.OpenSongCell(row, track, false)
	if err != nil {
		return err
	}
	if v.CursorText == nil {
		return nil
	}
	chain, err := strconv.ParseUint(strings.TrimSpace(*v.CursorText), 16, 8)
	if err != nil {
		return nil
	}
	g, err := ed.ReadGrid("chain", int(chain))
	if err != nil {
		return err
	}
	for _, cells := range g.Rows {
		if p, err := strconv.ParseUint(cells["phrase"], 16, 8); err == nil {
			if _, err := ed.SetPhrase(int(p), nil, true, false); err != nil {
				return err
			}
		}
	}
	if _, err := ed.SetChain(int(chain), nil, true, false); err != nil {
		return err
	}
	return nil2(ed.SetSong(map[editor.SongCell]*int{{Row: row, Track: track}: nil}))
}

// nil2 keeps only the error of a two-valued call.
func nil2[T any](_ T, err error) error { return err }
