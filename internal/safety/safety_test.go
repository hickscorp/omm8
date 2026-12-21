package safety

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// ptr returns a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }

// TestCheck checks which chords Check refuses on which views.
func TestCheck(t *testing.T) {
	fw := profile.Fallback().Firmware
	check := func(v view.View, b wire.Buttons) error { return Check(v, b, 1, &fw) }

	usb := view.View{Kind: "project", CursorText: ptr("USB-DRIVE"), CursorColumn: ptr("SYSTEM")}
	if check(usb, wire.Edit) == nil {
		t.Error("EDIT on USB-DRIVE allowed")
	}
	if check(usb, wire.Down) != nil {
		t.Error("a move is refused")
	}
	save := view.View{Kind: "project", CursorText: ptr("SAVE"), CursorColumn: ptr("PROJECT")}
	if check(save, wire.Edit) == nil {
		t.Error("EDIT on SAVE allowed: it overwrites the saved song")
	}
	midi := view.View{Kind: "project", CursorText: ptr("SETTINGS"), CursorColumn: ptr("MIDI")}
	if check(midi, wire.Edit) != nil {
		t.Error("MIDI SETTINGS only opens a view")
	}
	if check(view.View{Kind: "project"}, wire.Edit) == nil {
		t.Error("EDIT allowed on the project view with no cursor read")
	}
	prompt := view.View{Kind: "unknown", Prompt: ptr("SWITCH TO USB-DRIVE MODE?"), CursorText: ptr("OK")}
	if check(prompt, wire.Edit) == nil {
		t.Error("EDIT on OK allowed")
	}
	prompt.CursorText = ptr("CANCEL")
	if check(prompt, wire.Edit) != nil {
		t.Error("EDIT on CANCEL refused")
	}
	if check(prompt, wire.Edit|wire.Option) == nil || Check(prompt, wire.Edit, 2, &fw) == nil {
		t.Error("only a lone EDIT on CANCEL is allowed on a prompt")
	}
	note := view.View{Kind: "phrase", CursorText: ptr("C-4")}
	if check(note, wire.Edit) != nil || check(note, wire.Edit|wire.Option) != nil || Check(note, wire.Edit, 2, &fw) != nil {
		t.Error("EDIT, edit+option or a double tap refused on a phrase")
	}
}

// Views omm8 doesn't know (a file browser, system settings) refuse every
// chord with EDIT: there it loads, deletes or changes settings.
func TestUnknownViews(t *testing.T) {
	fw := profile.Fallback().Firmware
	browser := view.View{Kind: "unknown", CursorText: ptr("SONG.M8S")}
	settings := view.View{Kind: "system", CursorText: ptr("ON")}
	for _, v := range []view.View{browser, settings} {
		for _, b := range []wire.Buttons{wire.Edit, wire.Edit | wire.Option, wire.Edit | wire.Right} {
			if Check(v, b, 1, &fw) == nil {
				t.Errorf("%s allowed on %s", b, v.Kind)
			}
		}
		if Check(v, wire.Down, 1, &fw) != nil {
			t.Errorf("a move refused on %s", v.Kind)
		}
	}
}

// edit+option deletes on grid views only, and a repeated lone EDIT (which
// could confirm what the first opened) is for grids only.
func TestOptionAndRepeats(t *testing.T) {
	fw := profile.Fallback().Firmware
	pool := view.View{Kind: "instrument pool", CursorText: ptr("00")}
	if Check(pool, wire.Edit|wire.Option, 1, &fw) == nil {
		t.Error("edit+option allowed on the instrument pool")
	}
	project := view.View{Kind: "project", CursorText: ptr("TEMPO"), CursorColumn: ptr("PROJECT")}
	if Check(project, wire.Edit, 2, &fw) == nil {
		t.Error("edit*2 allowed on the project view")
	}
	if Check(project, wire.Edit|wire.Right, 3, &fw) != nil {
		t.Error("edit+right*3 refused on the project view")
	}
	picker := view.View{Kind: "picker", CursorText: ptr("ARP")}
	if Check(picker, wire.Edit|wire.Right, 1, &fw) != nil {
		t.Error("moving in the picker with EDIT held refused")
	}
}

// In the character picker of a name EDIT is held: the arrows move, and
// letting go writes the character. edit+option and a repeated EDIT are not
// for it.
func TestCharPicker(t *testing.T) {
	fw := profile.Fallback().Firmware
	keys := view.View{Kind: "charpicker", CursorText: ptr("8")}
	for _, b := range []wire.Buttons{wire.Edit, wire.Edit | wire.Down, wire.Edit | wire.Right} {
		if Check(keys, b, 1, &fw) != nil {
			t.Errorf("%s refused in the character picker", b)
		}
	}
	if Check(keys, wire.Edit|wire.Option, 1, &fw) == nil || Check(keys, wire.Edit, 2, &fw) == nil {
		t.Error("edit+option or edit*2 allowed in the character picker")
	}
}

// Names are typed as the docs say: 'edit~' opens the character picker, the
// arrows move with EDIT held, 'edit' lets go. A chord refused in the picker
// keeps EDIT held: letting go would write a character nobody chose.
func TestPressInCharPicker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m := vm8.New(profile.Fallback())
	c, err := device.New(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	m.Do(func(m *vm8.M8) { m.Naming = true })
	if err := Press(ctx, c, "edit~ down~ down~ right~", false); err != nil {
		t.Fatalf("moving in the character picker: %v", err)
	}
	err = Press(ctx, c, "edit+option", false)
	var refused *Error
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "EDIT is still held") {
		t.Fatalf("edit+option in the character picker: %v", err)
	}
	if c.Held()&wire.Edit == 0 {
		t.Fatal("the refusal let go of EDIT")
	}
	if err := Press(ctx, c, "edit", false); err != nil || c.Held() != 0 {
		t.Fatalf("letting go: %v, held %s", err, c.Held())
	}
}

// On a name, edit+option deletes the character under the cursor: the only
// way to shorten it. Elsewhere on the project view it stays refused.
func TestDeleteInName(t *testing.T) {
	fw := profile.Fallback().Firmware
	name := view.View{Kind: "project", CursorText: ptr("A"), CursorColumn: ptr("NAME")}
	if err := Check(name, wire.Edit|wire.Option, 1, &fw); err != nil {
		t.Errorf("edit+option refused on NAME: %v", err)
	}
	if Check(name, wire.Edit|wire.Option|wire.Up, 1, &fw) == nil {
		t.Error("edit+option+up allowed on NAME")
	}
	blank := view.View{Kind: "project", CursorText: ptr(""), CursorColumn: ptr("NAME")}
	if err := Check(blank, wire.Edit|wire.Option, 1, &fw); err != nil || Check(blank, wire.Edit, 1, &fw) != nil {
		t.Errorf("EDIT refused on a blank character of NAME: %v", err)
	}
	tempo := view.View{Kind: "project", CursorText: ptr("090.00"), CursorColumn: ptr("TEMPO")}
	if Check(tempo, wire.Edit|wire.Option, 1, &fw) == nil {
		t.Error("edit+option allowed on TEMPO")
	}
}

// Keyjazz is refused on a phrase's note column, where the M8 writes it,
// and where the cursor can't be read; elsewhere it is only heard.
func TestKeyjazz(t *testing.T) {
	fw := profile.Fallback().Firmware
	for _, c := range []struct {
		v  view.View
		ok bool
	}{
		{view.View{Kind: "phrase", CursorColumn: ptr("note")}, false},
		{view.View{Kind: "phrase"}, false},
		{view.View{Kind: "phrase", CursorColumn: ptr("volume")}, true},
		{view.View{Kind: "instrument", CursorColumn: ptr("CUTOFF")}, true},
		{view.View{Kind: "song", CursorColumn: ptr("track1")}, true},
	} {
		if err := CheckKeyjazz(c.v, &fw); (err == nil) != c.ok {
			t.Errorf("%s on %s: %v", c.v.Kind, *or(c.v.CursorColumn, "none"), err)
		}
	}
}

// or is p, or a pointer to s when p is nil.
func or(p *string, s string) *string {
	if p == nil {
		return &s
	}
	return p
}

// On an M8 omm8 never measured, EDIT is refused unless --unverified allows
// it; moving still works.
func TestUnmeasuredRefusesEdit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p := profile.Fallback()
	p.Firmware.Versions.To = wire.Version{Major: 9, Minor: 9, Patch: 9}
	m := vm8.New(p)
	c, err := device.New(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	if c.Profile().Verified() {
		t.Fatal("firmware 9.9.9 gave a verified profile")
	}
	if err := Press(ctx, c, "down", false); err != nil {
		t.Fatalf("moving: %v", err)
	}
	err = Press(ctx, c, "edit", false)
	var refused *Error
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "--unverified") || !strings.Contains(err.Error(), "9.9.9") {
		t.Fatalf("EDIT on an unmeasured M8: %v", err)
	}
	if err := Press(ctx, c, "edit", true); !errors.As(err, &refused) {
		t.Fatalf("EDIT with allow_dangerous on an unmeasured M8: %v", err)
	}
	c.SetUnverified(true)
	if err := Press(ctx, c, "edit", false); err != nil {
		t.Fatalf("EDIT with --unverified: %v", err)
	}
}

// The effect settings view (below the mixer) is known, as the mixer is:
// EDIT changes its values, and on INPUT EQ opens the EQ editor.
func TestEffectSettings(t *testing.T) {
	p := profile.Fallback()
	s := raster.NewScreen(raster.ConfigFor(p))
	cell := p.Hardware.Fonts[0].Cell
	label, value := wire.Color{R: 0x60, G: 0x60, B: 0xFF}, wire.Color{R: 0xFF, G: 0xFF, B: 0xFF}
	draw := func(row, col int, text string, fg wire.Color) {
		for i, ch := range []byte(text) {
			s.Apply(wire.DrawChar{Char: ch, X: (col + i) * cell.X, Y: row * cell.Y, FG: fg})
		}
	}
	draw(3, 1, "EFFECT SETTINGS", value)
	draw(12, 1, "DELAY  TIME L:R", label)
	draw(12, 22, "30:30", value)
	v := view.ParseWith(s, &p.Firmware.Layout)
	if v.Kind != "effect settings" {
		t.Fatalf("read as %s", v.Summary())
	}
	for _, b := range []wire.Buttons{wire.Edit, wire.Edit | wire.Up} {
		if err := Check(v, b, 1, &p.Firmware); err != nil {
			t.Errorf("%s refused: %v", b, err)
		}
	}
	if Check(v, wire.Edit|wire.Option, 1, &p.Firmware) == nil {
		t.Error("edit+option allowed: it deletes on grids only")
	}
}

// The player's buttons reach the M8 with omm8's, so the guard counts them:
// DOWN while the player holds EDIT is an EDIT chord.
func TestCheckConnCountsThePlayer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p := profile.Fallback()
	p.Firmware.Versions.To = wire.Version{Major: 9, Minor: 9, Patch: 9}
	c, err := device.New(vm8.New(p), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	fw := c.Profile().Firmware
	if err := CheckConn(ctx, c, wire.Down, 1, &fw); err != nil {
		t.Fatalf("down alone: %v", err)
	}
	c.SetPlayerButtons(wire.Edit)
	if err := CheckConn(ctx, c, wire.Down, 1, &fw); err == nil {
		t.Fatal("down with the player's EDIT passed on an unmeasured M8")
	}
}

// SHIFT+EDIT on the mixer and the project view recalls the song snapshot,
// which replaces the whole song (manual p. 31, 39): refused. On a phrase
// it pastes, as before.
func TestSnapshotRecall(t *testing.T) {
	fw := profile.Fallback().Firmware
	for _, v := range []view.View{
		{Kind: "mixer", CursorText: ptr("E0"), CursorColumn: ptr("MIX")},
		{Kind: "project", CursorText: ptr("120.00"), CursorColumn: ptr("TEMPO")},
		{Kind: "project", CursorText: ptr("A"), CursorColumn: ptr("NAME")},
	} {
		if err := Check(v, wire.Shift|wire.Edit, 1, &fw); err == nil || !strings.Contains(err.Error(), "snapshot") {
			t.Errorf("shift+edit on %s %s: %v", v.Kind, *v.CursorColumn, err)
		}
		if err := Check(v, wire.Edit|wire.Up, 1, &fw); err != nil && v.Kind == "mixer" {
			t.Errorf("edit+up on the mixer: %v", err)
		}
	}
	phrase := view.View{Kind: "phrase", CursorText: ptr("C-4"), CursorColumn: ptr("note")}
	if err := Check(phrase, wire.Shift|wire.Edit, 1, &fw); err != nil {
		t.Errorf("shift+edit on a phrase: %v", err)
	}
}
