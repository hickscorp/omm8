package safety

import (
	"testing"

	"omm8/internal/profile"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// TestNewerViews checks EDIT on the scale, the EQ editors and the MIDI
// mappings, which the guard knows by their titles: a lone EDIT and
// edit+arrows change a value, as anywhere; edit+option, which deletes a
// mapping, and a repeated EDIT are refused, but on a name, where
// edit+option deletes a character.
func TestNewerViews(t *testing.T) {
	fw := profile.Fallback().Firmware
	views := []view.View{
		{Kind: "scale", CursorColumn: ptr("KEY"), CursorText: ptr("C")},
		{Kind: "scale", CursorColumn: ptr("A# EN"), CursorText: ptr("ON")},
		{Kind: "mix eq", CursorColumn: ptr("LOW GAIN"), CursorText: ptr("00.00")},
		{Kind: "delay eq", CursorColumn: ptr("LOW TYPE"), CursorText: ptr("LOWSHELF")},
		{Kind: "midi mapping", CursorColumn: ptr("V"), CursorText: ptr("7F")},
		{Kind: "midi mapping", CursorColumn: ptr("CH"), CursorText: ptr("16")},
	}
	for _, v := range views {
		if !Known(v.Kind, &fw.Layout) {
			t.Errorf("%s: not a view the guard knows", v.Kind)
		}
		for _, b := range []wire.Buttons{wire.Edit, wire.Edit | wire.Right, wire.Edit | wire.Down} {
			if err := Check(v, b, 1, &fw); err != nil {
				t.Errorf("%s on %s refused: %v", b, v.Summary(), err)
			}
		}
		if Check(v, wire.Edit|wire.Option, 1, &fw) == nil {
			t.Errorf("edit+option allowed on %s", v.Summary())
		}
		if Check(v, wire.Edit, 2, &fw) == nil {
			t.Errorf("edit*2 allowed on %s", v.Summary())
		}
	}
	name := view.View{Kind: "scale", CursorColumn: ptr("NAME"), CursorText: ptr("M")}
	if err := Check(name, wire.Edit|wire.Option, 1, &fw); err != nil {
		t.Errorf("edit+option refused on the scale's name: %v", err)
	}
}
