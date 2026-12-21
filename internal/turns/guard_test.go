package turns

import (
	"context"
	"strings"
	"testing"

	"omm8/internal/editor"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// A button the player puts down during a write stops it: omm8's moves
// would otherwise reach the M8 as chords with the player's button (EDIT
// and DOWN, which changes the note under the cursor).
func TestPlayerHoldsDuringAWrite(t *testing.T) {
	r, tu := newRig(t)
	ctx := context.Background()
	res := tu.Do(ctx, Options{Force: true, Restore: new(false)}, func(ed *editor.Editor) (any, error) {
		if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
			return nil, err
		}
		if _, err := ed.WritePhrase(map[int]editor.Step{0: {Note: ptrStr("C-5")}}, false); err != nil {
			return nil, err
		}
		row := 0
		return ed.MoveCursor(&row, "note")
	})
	if res.Status != OK {
		t.Fatalf("%s", res.Text())
	}
	note := func() (n int) {
		r.m8.Do(func(m *vm8.M8) { n = m.Phrases[m.Chains[m.Song[0][0]][0].Phrase][0].Note })
		return n
	}
	want := note()
	res = tu.Do(ctx, Options{Force: true}, func(ed *editor.Editor) (any, error) {
		r.conn.SetPlayerButtons(wire.Edit)
		row := 5
		return ed.MoveCursor(&row, "note")
	})
	r.conn.SetPlayerButtons(0)
	if res.Status != Stopped || !strings.Contains(res.Reason, "holding edit") {
		t.Fatalf("want STOPPED for the player's EDIT: %s", res.Text())
	}
	if got := note(); got != want {
		t.Fatalf("the note under the cursor went from %d to %d", want, got)
	}
}

// Whatever an action leaves held, a cancel included, is let go when it
// ends: the player's arrows would otherwise go out as EDIT+arrow.
func TestActionLetsGoOfWhatItHeld(t *testing.T) {
	r, tu := newRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res := tu.Do(ctx, Options{Force: true}, func(ed *editor.Editor) (any, error) {
		if err := r.conn.Hold(ctx, wire.Edit, 0); err != nil {
			return nil, err
		}
		cancel()
		return nil, ctx.Err()
	})
	if res.Status != Stopped || r.conn.Held() != 0 {
		t.Fatalf("held %s: %s", r.conn.Held(), res.Text())
	}
}
