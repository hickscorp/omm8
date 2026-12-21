package editor

import (
	"testing"

	"omm8/internal/model"
	"omm8/internal/vm8"
)

// A note turned off in a scale shows -- in its OFFSET and CENTS too: the
// scale is recorded before SetScale returns, while the changes are
// omm8's (reading-3).
func TestSetScaleRecordsItsChanges(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	ed := r.editor()
	if _, err := ed.ReadScale(3); err != nil {
		r.fail(t, ed, err)
	}
	r.model.ChangesSince("test")
	if _, err := ed.SetScale(3, map[string]string{"D EN": "OFF"}); err != nil {
		r.fail(t, ed, err)
	}
	for _, l := range []string{"D EN", "D OFFSET", "D CENTS"} {
		if e, _ := r.model.Get(model.ScaleKey(3, l)); e.Value != "--" {
			t.Errorf("model %s %q after SetScale", l, e.Value)
		}
	}
	for _, c := range r.model.ChangesSince("test") {
		if c.Source != "omm8" {
			t.Errorf("omm8's scale change taken for the player's: %+v", c)
		}
	}
}
