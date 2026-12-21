package turns

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/editor"
	"omm8/internal/explain"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/recipe"
	"omm8/internal/view"
)

// TestDevice writes a phrase and a table above 7F (the gate recipe) on a
// real M8, and empties them again. It runs only with OMM8_DEVICE set (a port, or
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

	// The views around the grids: each is read, a value written as it
	// already is (which must write nothing), and the cursor put back where
	// the step found it. The groove, scale, pool and instrument views open
	// from a phrase: the test's own, while it is there.
	fromPhrase := func(ed *editor.Editor) error { return nil2(ed.OpenPhraseNumber(phrase)) }
	look := func(what string, action func(*editor.Editor) (any, error)) {
		t.Helper()
		var from view.Position
		yes := true
		if hook != nil {
			hook(what)
		}
		start := time.Now()
		res := tu.Do(ctx, Options{Restore: &yes}, func(ed *editor.Editor) (any, error) {
			from = ed.Where()
			return action(ed)
		})
		t.Logf("%s (%.1f s): %s", what, time.Since(start).Seconds(), res.Status)
		if res.Status != OK {
			t.Logf("%s", res.Text())
			t.FailNow()
		}
		if len(res.Receipts) != 0 {
			t.Errorf("%s: writing the values read wrote %v", what, res.Receipts)
		}
		if at := positionOf(tu.model.UI()); at != from {
			t.Errorf("%s: the cursor was not put back: %+v, not %+v", what, at, from)
		}
	}
	look("the mixer", func(ed *editor.Editor) (any, error) {
		mix, err := ed.ReadMixer()
		if err != nil {
			return nil, err
		}
		for _, k := range []string{"SPEAKER VOL", "OUTPUT VOL"} { // the label the M8 shows
			if v, ok := mix[k]; ok {
				return nil, nil2(ed.SetMixer(map[string]string{k: v}))
			}
		}
		return nil, fmt.Errorf("no output level in %v", mix)
	})
	look("the effect settings", func(ed *editor.Editor) (any, error) {
		fx, err := ed.ReadEffects()
		if err != nil {
			return nil, err
		}
		for _, k := range slices.Sorted(maps.Keys(fx)) {
			if hexByte(fx[k]) {
				return nil, nil2(ed.SetEffects(map[string]string{k: fx[k]}))
			}
		}
		return nil, fmt.Errorf("no effect setting with a hex value: %v", fx)
	})
	look("scale 00", func(ed *editor.Editor) (any, error) {
		if err := fromPhrase(ed); err != nil {
			return nil, err
		}
		sc, err := ed.ReadScale(0)
		if err != nil {
			return nil, err
		}
		return nil, nil2(ed.SetScale(0, map[string]string{"KEY": sc["KEY"]}))
	})
	for _, name := range eqNames(ctx, tu) {
		look(name, func(ed *editor.Editor) (any, error) {
			eq, err := ed.ReadEQ(name)
			if err != nil {
				return nil, err
			}
			return nil, nil2(ed.SetEQ(name, map[string]string{"LOW TYPE": eq["LOW TYPE"]}))
		})
	}
	var inst string // an instrument of the song, when it has one
	look("the instrument pool", func(ed *editor.Editor) (any, error) {
		if err := fromPhrase(ed); err != nil {
			return nil, err
		}
		pool, err := ed.ReadPool()
		if err != nil || len(pool) == 0 {
			return nil, err
		}
		inst = slices.Sorted(maps.Keys(pool))[0]
		n, _ := strconv.ParseUint(inst, 16, 8)
		return nil, nil2(ed.SetPool(map[int]map[string]string{int(n): {"DRY": pool[inst]["DRY"]}}))
	})
	if inst != "" {
		look("instrument "+inst, func(ed *editor.Editor) (any, error) {
			if err := fromPhrase(ed); err != nil {
				return nil, err
			}
			n, _ := strconv.ParseUint(inst, 16, 8)
			return ed.ReadInstrument(int(n))
		})
	}
	look("the MIDI mappings", func(ed *editor.Editor) (any, error) { return ed.ReadMappings() })
	look("the project", func(ed *editor.Editor) (any, error) {
		p, err := ed.ReadProject()
		if err != nil {
			return nil, err
		}
		return nil, nil2(ed.SetProject(map[string]string{"TRANSPOSE": p["TRANSPOSE"]}))
	})
	// A read started from the project view ends there, on the item the
	// cursor was on (dev-open-2): LOAD, where nothing presses EDIT. The
	// cursor goes there in a step of its own, which doesn't put it back.
	no := false
	if hook != nil {
		hook("the project's LOAD")
	}
	if res := tu.Do(ctx, Options{Restore: &no}, func(ed *editor.Editor) (any, error) {
		return nil, nil2(ed.GotoProjectItem("PROJECT", "LOAD"))
	}); res.Status != OK {
		t.Logf("the project's LOAD: %s", res.Text())
		t.FailNow()
	}
	look(fmt.Sprintf("chain %02X from the project", chain), func(ed *editor.Editor) (any, error) {
		return ed.ReadGrid("chain", chain)
	})
	if ui := tu.model.UI(); ui.Kind != "project" || ui.CursorText == nil || strings.TrimSpace(*ui.CursorText) != "LOAD" {
		t.Errorf("chain %02X from the project: the cursor was not put back on LOAD: %+v", chain, positionOf(ui))
	}
	look("groove 00", func(ed *editor.Editor) (any, error) {
		if err := fromPhrase(ed); err != nil {
			return nil, err
		}
		g, err := ed.ReadGrid("groove", 0)
		if err != nil {
			return nil, err
		}
		return nil, nil2(ed.SetGroove(0, grooveTicks(g)))
	})

	// The last groove, when it holds a new project's ticks, written far
	// from them (06 to 18 is no single edit+left/right step, and edit+up
	// moves the swing there), read back, and put back.
	if conn, _, err := tu.dev.Conn(ctx); err == nil {
		fw := conn.Profile().Firmware
		number, fresh := fw.Nav.Last["groove"], fw.NewGroove
		var ticks []int
		do("read the last groove", func(ed *editor.Editor) (any, error) {
			if err := fromPhrase(ed); err != nil {
				return nil, err
			}
			g, err := ed.ReadGrid("groove", number)
			ticks = grooveTicks(g)
			return nil, err
		})
		if slices.Equal(ticks, fresh) && len(fresh) == 2 {
			undo = append(undo, func(ed *editor.Editor) (any, error) { return nil, nil2(ed.SetGroove(number, fresh)) })
			far := []int{fresh[0] + 0x12, fresh[1]}
			do("write the last groove far", func(ed *editor.Editor) (any, error) { return nil, nil2(ed.SetGroove(number, far)) })
			got := do("read the last groove back", func(ed *editor.Editor) (any, error) { return ed.ReadGrid("groove", number) })
			if g := grooveTicks(got.Value.(editor.Grid)); !slices.Equal(g, far) {
				t.Errorf("groove %02X reads %02X, not %02X", number, g, far)
			}
			do("put the last groove back", func(ed *editor.Editor) (any, error) { return nil, nil2(ed.SetGroove(number, fresh)) })
			undo = undo[:len(undo)-1]
		} else {
			t.Logf("groove %02X holds %02X, not a new project's: not written", number, ticks)
		}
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
	// The gate recipe, as m8_table_recipe writes it: its rows read back, and
	// what they do, explained from the screen, is a gate (rows 0-1, the
	// THO row taking no time, every column at the recipe's TIC).
	gate, err := recipe.BuiltIn()["gate"].Expand(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{}
	do("write table FF", func(ed *editor.Editor) (any, error) {
		rows := map[int]editor.TableRow{}
		for _, r := range gate {
			n, _ := strconv.ParseUint(r.Row, 16, 8)
			row := editor.TableRow{Transpose: r.Transpose, Volume: r.Volume}
			want[r.Row] = map[string]string{}
			for i, f := range []*string{r.FX1, r.FX2, r.FX3} {
				row.FX = append(row.FX, nil)
				if f != nil {
					row.FX[i] = &editor.FX{Command: (*f)[:3], Value: (*f)[3:]}
					want[r.Row][fmt.Sprintf("fx%d", i+1)] = *f
				}
			}
			if r.Volume != nil {
				want[r.Row]["volume"] = *r.Volume
			}
			rows[int(n)] = row
		}
		return nil, nil2(ed.SetTable(aux, rows, true))
	})
	got = do("read table FF", func(ed *editor.Editor) (any, error) { return ed.ReadGrid("table", aux) })
	rows = got.Value.(editor.Grid).Rows
	for r, cells := range want {
		for k, v := range cells {
			if rows[r][k] != v {
				t.Errorf("table %02X row %s %s reads %q, want %q: %v", aux, r, k, rows[r][k], v, rows)
			}
		}
	}
	does := explain.TableIn{Rows: explain.TableRows(rows)}.Explain(explain.Rules{TicksPerBeat: 24})
	if loop := strings.Join(does.Loop, "; "); !strings.Contains(loop, "play rows 0-1 again and again: 2 rows") ||
		strings.Contains(loop, "takes no time") || strings.Contains(does.Speed, "no TIC in the column") {
		t.Errorf("table %02X, the gate, does %+v", aux, does)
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

// grooveTicks are a groove's ticks, up to its first empty row.
func grooveTicks(g editor.Grid) []int {
	var ticks []int
	for r := range 16 {
		n, err := strconv.ParseUint(g.Rows[fmt.Sprintf("%X", r)]["ticks"], 16, 8)
		if err != nil {
			break // the groove ends at its first empty row
		}
		ticks = append(ticks, int(n))
	}
	return ticks
}

// nil2 keeps only the error of a two-valued call.
func nil2[T any](_ T, err error) error { return err }

// positionOf is the cursor's place in what the observer saw last.
func positionOf(ui model.UI) view.Position {
	p := view.Position{Kind: ui.Kind, Number: -1, Row: -1}
	if ui.Number != nil {
		p.Number = *ui.Number
	}
	if ui.CursorRow != nil {
		p.Row = *ui.CursorRow
	}
	if ui.CursorColumn != nil {
		p.Column = *ui.CursorColumn
	}
	return p
}

// hexByte tells a value written as two hex digits.
func hexByte(s string) bool {
	_, err := strconv.ParseUint(s, 16, 8)
	return len(s) == 2 && err == nil
}

// eqNames lists the EQ editors of the M8 tu drives, as its profile knows
// them.
func eqNames(ctx context.Context, tu *Turns) []string {
	conn, _, err := tu.dev.Conn(ctx)
	if err != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(conn.Profile().Firmware.Nav.EQ))
}
