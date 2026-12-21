package editor

import (
	"fmt"
	"strings"

	"omm8/internal/view"
)

// grooveRows is how many steps a groove can have.
const grooveRows = 16

// OpenGroove shows groove number: from a phrase view, the hop to the groove
// view (it shows a groove: the phrase's, or the last one), then steps to
// the number. The groove view opens only from a phrase, so the song needs
// one.
func (e *Editor) OpenGroove(number int) (view.View, error) {
	v, err := e.reachGroove()
	if err != nil {
		return v, err
	}
	return e.stepTo(v, e.prof.Firmware.Nav.Groove.Kind, number)
}

// reachGroove opens the groove view on whichever groove it shows.
func (e *Editor) reachGroove() (view.View, error) {
	hop := e.prof.Firmware.Nav.Groove
	if hop.Kind == "" {
		return e.View(), errorf("omm8 doesn't know how to reach the groove view on this M8")
	}
	v := e.knownView(e.waits().Known)
	if v.Kind != hop.Kind {
		var err error
		if v, err = e.GotoView("phrase"); err != nil {
			// The M8 doesn't go right from an empty song cell or chain
			// row: go through cells that hold something.
			if v, err = e.reachInstruments(); err != nil {
				return v, annotate(err, "; the groove view opens from a phrase view, so the song needs one")
			}
		}
		for range 2 { // presses are sometimes dropped during playback
			if v, err = e.pressUntil(hop.There, func(w view.View) bool { return w.Kind == hop.Kind }, e.waits().Moved); err != nil {
				return v, err
			}
			if v.Kind == hop.Kind {
				break
			}
		}
		if v.Kind != hop.Kind {
			return v, errorf("%s did not open the groove view (%s)", hop.There, v.Summary())
		}
	}
	e.at = nil
	return v, nil
}

// SetGroove makes groove number exactly ticks: one value per step (00
// skips a step), the rows after them emptied, which ends the groove there.
func (e *Editor) SetGroove(number int, ticks []int) (view.View, error) {
	if len(ticks) == 0 || len(ticks) > grooveRows {
		return e.View(), errorf("a groove has 1 to %d steps, not %d (a new project's are 06 06)", grooveRows, len(ticks))
	}
	for i, t := range ticks {
		if t < 0 || t > 0xFF {
			return e.View(), errorf("step %d: ticks must be 00-FF", i)
		}
	}
	v, err := e.OpenGroove(number)
	if err != nil {
		return v, err
	}
	for r := range grooveRows {
		var want *int
		if r < len(ticks) {
			want = &ticks[r]
		}
		have := ""
		if r < len(v.Rows) {
			have = strings.TrimSpace(v.Rows[r].Cells["ticks"])
		}
		if n, ok := hex(have); want == nil && !ok || want != nil && ok && n == *want {
			continue
		}
		row := r
		if v, err = e.MoveCursor(&row, "ticks"); err != nil {
			return v, err
		}
		if v, err = e.setHex(want, 0); err != nil {
			return v, err
		}
	}
	if v, err = e.Observe(); err != nil {
		return v, err
	}
	var problems []string
	for r := range min(grooveRows, len(v.Rows)) {
		got := strings.TrimSpace(v.Rows[r].Cells["ticks"])
		want := "--"
		if r < len(ticks) {
			want = fmt.Sprintf("%02X", ticks[r])
		}
		if got != want {
			problems = append(problems, fmt.Sprintf("step %X shows %s, not %s", r, quote(got), want))
		}
	}
	if problems != nil {
		return v, errorf("groove %02X check failed: %s", number, strings.Join(problems, "; "))
	}
	return v, nil
}
