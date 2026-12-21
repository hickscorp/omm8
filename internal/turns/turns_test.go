package turns

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/editor"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/profile"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// rig is a virtual M8 with omm8's connection, observer and model on it.
type rig struct {
	m8    *vm8.M8
	conn  *device.Conn
	obs   *observer.Observer
	model *model.Model
}

// Conn hands out the rig's connection: the Device of the turns.
func (r *rig) Conn(context.Context) (*device.Conn, *observer.Observer, error) {
	return r.conn, r.obs, nil
}

// newRig starts a rig whose observer has read the screen, and turns on it
// with short waits for the user.
func newRig(t *testing.T) (*rig, *Turns) {
	t.Helper()
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	r := &rig{m8: vm8.New(profile.Fallback())}
	var err error
	if r.conn, err = device.New(r.m8, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.conn.Close() })
	if err := r.conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	p := r.conn.Profile()
	r.model = model.New(&p.Firmware.Layout)
	r.obs = observer.Start(ctx, r.conn, r.model)
	for r.model.UI().Seen.IsZero() { // omm8 has seen where the user starts
		if ctx.Err() != nil {
			t.Fatal("the observer never read the screen")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tu := New(r, r.model)
	tu.Idle, tu.Wait = 300*time.Millisecond, 400*time.Millisecond
	return r, tu
}

// userMoves presses chords on the M8 as the user, and lets omm8 see them.
func (r *rig) userMoves(chords ...wire.Buttons) {
	for _, c := range chords {
		r.m8.UserPress(c)
		time.Sleep(120 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
}

// TestBusy checks that an action answers BUSY while the user is pressing.
func TestBusy(t *testing.T) {
	r, tu := newRig(t)
	tu.Wait = 0
	r.userMoves(wire.Down)
	ran := false
	res := tu.Do(context.Background(), Options{}, func(*editor.Editor) (any, error) { ran = true; return nil, nil })
	if res.Status != Busy || ran {
		t.Fatalf("status %s, ran %v: %s", res.Status, ran, res.Text())
	}
	if !strings.HasPrefix(res.Text(), "BUSY: the user is using the M8 (") {
		t.Fatalf("text: %s", res.Text())
	}
	res = tu.Do(context.Background(), Options{Force: true}, func(*editor.Editor) (any, error) { ran = true; return "done", nil })
	if res.Status != OK || !ran || res.Text() != "ok\ndone" {
		t.Fatalf("forced: %s", res.Text())
	}
}

// TestWriteRestoresCursor checks that a write puts back the cursor of a
// user who used the M8 lately.
func TestWriteRestoresCursor(t *testing.T) {
	r, tu := newRig(t)
	r.userMoves(wire.Down, wire.Down, wire.Down, wire.Right)
	time.Sleep(tu.Idle)
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		return ed.SetSong(map[editor.SongCell]*int{{Row: 0x20, Track: 5}: ptrInt(1)})
	})
	if res.Status != OK {
		t.Fatalf("%s", res.Text())
	}
	if r.m8.Song[0x20][4] != 1 {
		t.Fatalf("song 20 track 5: %d", r.m8.Song[0x20][4])
	}
	if !strings.Contains(res.Text(), `written: [{"cell":"song row 20 track 5","before":"--","after":"01"}]`) {
		t.Fatalf("receipts: %s", res.Text())
	}
	v := editor.New(context.Background(), r.conn, nil, nil).View()
	if v.CursorRow == nil || *v.CursorRow != 3 || *v.CursorColumn != "track2" {
		t.Fatalf("cursor not put back: %s\n%s", v.Summary(), r.m8.Text())
	}
}

// TestWriteRestoresEffectSettings checks that a write puts a user who was
// on the effect settings back there, on the same setting.
func TestWriteRestoresEffectSettings(t *testing.T) {
	r, tu := newRig(t)
	r.userMoves(wire.Shift|wire.Down, wire.Shift|wire.Down, wire.Down, wire.Down)
	before := editor.New(context.Background(), r.conn, nil, nil).View()
	if before.Kind != "effect settings" || before.CursorColumn == nil {
		t.Fatalf("not on the effect settings: %s\n%s", before.Summary(), r.m8.Text())
	}
	time.Sleep(tu.Idle)
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		return ed.SetSong(map[editor.SongCell]*int{{Row: 0x20, Track: 5}: ptrInt(1)})
	})
	if res.Status != OK {
		t.Fatalf("%s", res.Text())
	}
	v := editor.New(context.Background(), r.conn, nil, nil).View()
	if v.Kind != "effect settings" || v.CursorColumn == nil || *v.CursorColumn != *before.CursorColumn {
		t.Fatalf("not put back on %s: %s\n%s", before.Summary(), v.Summary(), r.m8.Text())
	}
}

// TestUserStepsIn checks that the user pressing mid-write stops the action,
// with its receipts and the screen.
func TestUserStepsIn(t *testing.T) {
	r, tu := newRig(t)
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
			return nil, err
		}
		r.m8.Interrupt(4, wire.Down)
		return ed.WritePhrase(map[int]editor.Step{0: {Note: ptrStr("C-4"), Volume: ptrStr("40")}, 1: {Note: ptrStr("D-4")}}, false)
	})
	if res.Status != Stopped {
		t.Fatalf("%s", res.Text())
	}
	text := res.Text()
	if !strings.Contains(text, "written: ") || !strings.Contains(text, "PHRASE 00") {
		t.Fatalf("no receipts or screen: %s", text)
	}
}

// One press of the player's through the web UI or m8c stops a write at
// omm8's next press, even one the screen doesn't show (a lone SHIFT):
// nothing more is written, and the cursor is left to the player, not put
// back over their move.
func TestPlayerPressStopsWrite(t *testing.T) {
	r, tu := newRig(t)
	r.userMoves(wire.Down, wire.Down, wire.Down, wire.Right)
	time.Sleep(tu.Idle)
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		if _, err := ed.SetSong(map[editor.SongCell]*int{{Row: 0x10, Track: 3}: ptrInt(2)}); err != nil {
			return nil, err
		}
		r.conn.SetPlayerButtons(wire.Shift)
		r.conn.SetPlayerButtons(0)
		return ed.SetSong(map[editor.SongCell]*int{{Row: 0x20, Track: 5}: ptrInt(1)})
	})
	if res.Status != Stopped || !strings.Contains(res.Reason, "the user pressed a button") {
		t.Fatalf("%s", res.Text())
	}
	if r.m8.Song[0x10][2] != 2 || r.m8.Song[0x20][4] >= 0 {
		t.Fatalf("song 10 track 3: %d, song 20 track 5: %d", r.m8.Song[0x10][2], r.m8.Song[0x20][4])
	}
	v := editor.New(context.Background(), r.conn, nil, nil).View()
	if v.CursorRow == nil || *v.CursorRow != 0x10 || *v.CursorColumn != "track3" {
		t.Fatalf("the cursor moved after the player's press: %s\n%s", v.Summary(), r.m8.Text())
	}
}

// A press of the player's after omm8's last one, before the cursor goes
// back, leaves it to them: Restore doesn't move it over their move, and
// the answer says so.
func TestPlayerPressBeforeRestore(t *testing.T) {
	r, tu := newRig(t)
	r.userMoves(wire.Down, wire.Down, wire.Down, wire.Right)
	time.Sleep(tu.Idle)
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
			return nil, err
		}
		r.conn.SetPlayerButtons(wire.Shift)
		r.conn.SetPlayerButtons(0)
		return nil, nil
	})
	if res.Status != OK || !strings.Contains(strings.Join(res.Notes, "\n"), "left where they took it") {
		t.Fatalf("%s", res.Text())
	}
	if v := editor.New(context.Background(), r.conn, nil, nil).View(); v.Kind != "phrase" {
		t.Fatalf("the cursor went back after the player's press: %s", v.Summary())
	}
}

// A cursor that could not be put back is noted in the answer, not left
// unsaid (dev-write-12).
func TestRestoreFailureIsNoted(t *testing.T) {
	r, tu := newRig(t)
	r.userMoves(wire.Down, wire.Down, wire.Down, wire.Right)
	time.Sleep(tu.Idle)
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
			return nil, err
		}
		r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Left: 100} })
		return nil, nil
	})
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = nil })
	if res.Status != OK || !strings.Contains(strings.Join(res.Notes, "\n"), "the cursor could not be put back on song row 3 track2") {
		t.Fatalf("%s", res.Text())
	}
}

// ptrInt and ptrStr return pointers to a copy of their argument.
func ptrInt(n int) *int       { return &n }
func ptrStr(s string) *string { return &s }

// The first action on a new connection waits to see what the user does:
// omm8 has no history of them yet.
func TestFirstActionWaits(t *testing.T) {
	_, tu := newRig(t)
	tu.Wait = 0
	res := tu.Do(context.Background(), Options{}, func(*editor.Editor) (any, error) { return nil, nil })
	if res.Status != Busy || !strings.Contains(res.Reason, "omm8 just connected") {
		t.Fatalf("%s", res.Text())
	}
}

// EDIT left held by an m8_press is let go of before a write: held, every
// move of the write would change a value.
func TestHeldEditIsReleased(t *testing.T) {
	r, tu := newRig(t)
	if err := r.conn.Hold(context.Background(), wire.Edit, 0); err != nil {
		t.Fatal(err)
	}
	res := tu.Do(context.Background(), Options{Force: true}, func(ed *editor.Editor) (any, error) {
		if r.conn.Held() != 0 {
			return nil, fmt.Errorf("EDIT still held")
		}
		return ed.SetSong(map[editor.SongCell]*int{{Row: 0x10, Track: 3}: ptrInt(2)})
	})
	if res.Status != OK || r.m8.Song[0x10][2] != 2 {
		t.Fatalf("%s", res.Text())
	}
}

// An open effect picker is never gone through, even forced: letting go of
// EDIT would write whatever it shows.
func TestPickerIsBusy(t *testing.T) {
	r, tu := newRig(t)
	ctx := context.Background()
	res := tu.Do(ctx, Options{Force: true, Restore: new(false)}, func(ed *editor.Editor) (any, error) {
		if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
			return nil, err
		}
		if _, err := ed.WritePhrase(map[int]editor.Step{0: {FX: []*editor.FX{{Command: "ARP", Value: "37"}}}}, false); err != nil {
			return nil, err
		}
		row := 0
		return ed.MoveCursor(&row, "fx1")
	})
	if res.Status != OK {
		t.Fatalf("%s", res.Text())
	}
	if err := r.conn.Hold(ctx, wire.Edit, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.conn.Hold(ctx, wire.Up, 1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	ran := false
	res = tu.Do(ctx, Options{Force: true}, func(*editor.Editor) (any, error) { ran = true; return nil, nil })
	if res.Status != Busy || ran || !strings.Contains(res.Reason, "effect picker") {
		t.Fatalf("ran %v: %s", ran, res.Text())
	}
	r.conn.Release(ctx)
}

// The character picker of a name is never gone through either: letting go
// of EDIT would write a character into the name.
func TestCharPickerIsBusy(t *testing.T) {
	r, tu := newRig(t)
	ctx := context.Background()
	r.m8.Do(func(m *vm8.M8) { m.Naming = true })
	if err := r.conn.Hold(ctx, wire.Edit, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	ran := false
	res := tu.Do(ctx, Options{Force: true}, func(*editor.Editor) (any, error) { ran = true; return nil, nil })
	if res.Status != Busy || ran || !strings.Contains(res.Reason, "character picker") {
		t.Fatalf("ran %v: %s", ran, res.Text())
	}
	r.conn.Release(ctx)
}

// Answers keep '>' as it is: an FM algorithm reads "07[A>B]+[C>D]".
func TestJSONKeepsSymbols(t *testing.T) {
	b, err := JSON(map[string]string{"ALGO": "07[A>B]+[C>D]"}, "")
	if err != nil || string(b) != `{"ALGO":"07[A>B]+[C>D]"}` {
		t.Fatalf("%s %v", b, err)
	}
}

// A failed action puts the cursor back even when the user hasn't used the
// M8 lately: its search may have left the M8 anywhere. A successful one
// leaves it where it ended.
func TestFailurePutsTheCursorBack(t *testing.T) {
	r, tu := newRig(t)
	r.userMoves(wire.Down, wire.Down, wire.Down, wire.Right)
	tu.Recent = 0 // the user's moves are old news
	away := func(ed *editor.Editor) error {
		row := 0x20
		_, err := ed.MoveCursor(&row, "track5")
		return err
	}
	cursor := func() string {
		v := editor.New(context.Background(), r.conn, nil, nil).View()
		return fmt.Sprintf("%d %s", *v.CursorRow, *v.CursorColumn)
	}
	res := tu.Do(context.Background(), Options{Force: true}, func(ed *editor.Editor) (any, error) {
		if err := away(ed); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("found nothing")
	})
	if res.Status != Failed {
		t.Fatalf("%s", res.Text())
	}
	if c := cursor(); c != "3 track2" {
		t.Fatalf("after a failure, the cursor is on %s, not put back on 3 track2\n%s", c, r.m8.Text())
	}
	res = tu.Do(context.Background(), Options{Force: true}, func(ed *editor.Editor) (any, error) { return nil, away(ed) })
	if res.Status != OK {
		t.Fatalf("%s", res.Text())
	}
	if c := cursor(); c != "32 track5" {
		t.Fatalf("after a success, the cursor is on %s, want 32 track5 where it ended", c)
	}
}

// TestClaim checks that a claimed M8 doesn't wait for the user nor put
// their cursor back, and that the user's first move ends the claim.
func TestClaim(t *testing.T) {
	r, tu := newRig(t)
	tu.Wait = 0
	r.userMoves(wire.Down, wire.Down)
	tu.Claim(true) // the user hands the M8 over
	res := tu.Do(context.Background(), Options{}, func(ed *editor.Editor) (any, error) {
		return ed.SetSong(map[editor.SongCell]*int{{Row: 0x20, Track: 5}: ptrInt(1)})
	})
	if res.Status != OK || len(res.Notes) != 0 {
		t.Fatalf("claimed: %s", res.Text())
	}
	v := editor.New(context.Background(), r.conn, nil, nil).View()
	if v.CursorRow == nil || *v.CursorRow != 0x20 {
		t.Fatalf("the cursor was put back on a claimed M8: %s", v.Summary())
	}
	if !tu.Claimed() {
		t.Fatal("omm8's own write ended the claim")
	}
	time.Sleep(r.conn.Profile().Hardware.Waits.OwnMoves) // moves until then are still omm8's
	r.userMoves(wire.Up)                                 // the user is back
	if tu.Claimed() {
		t.Fatal("m8_state says claimed after the user's move, before any write")
	}
	res = tu.Do(context.Background(), Options{}, func(*editor.Editor) (any, error) { return nil, nil })
	if res.Status != Busy || tu.Claimed() || !strings.Contains(res.Text(), "note: the claim on the M8 ended: the user used it") {
		t.Fatalf("after the user's move: claimed %v, %s", tu.Claimed(), res.Text())
	}
}

// While the player holds a button, no action starts, forced or not: the
// M8 would get omm8's presses combined with it.
func TestPlayerHoldingAButton(t *testing.T) {
	r, tu := newRig(t)
	tu.Wait = 0
	r.conn.SetPlayerButtons(wire.Shift)
	ran := false
	res := tu.Do(context.Background(), Options{Force: true}, func(*editor.Editor) (any, error) { ran = true; return nil, nil })
	if res.Status != Busy || ran || !strings.Contains(res.Reason, "holding shift") {
		t.Fatalf("status %s, ran %v: %s", res.Status, ran, res.Text())
	}
	r.conn.SetPlayerButtons(0)
	res = tu.Do(context.Background(), Options{Force: true}, func(*editor.Editor) (any, error) { ran = true; return nil, nil })
	if res.Status != OK || !ran {
		t.Fatalf("after letting go: %s", res.Text())
	}
}
