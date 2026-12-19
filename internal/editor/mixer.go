package editor

import (
	"slices"
	"strings"
	"time"

	"omm8/internal/view"
)

// GotoMixer opens the mixer view, the way the profile says (shift+down
// from the song view on the Model:02).
func (e *Editor) GotoMixer() (view.View, error) {
	v, _, err := e.gotoMixer()
	return v, err
}

// gotoMixer is GotoMixer, and the song view's cursor on the way, when it
// went through the song view.
func (e *Editor) gotoMixer() (view.View, *view.Position, error) {
	v := e.knownView(400 * time.Millisecond)
	if v.Kind == "mixer" {
		return v, nil, nil
	}
	chord, ok := e.prof.Firmware.Nav.Reach["mixer"]
	if !ok {
		return v, nil, errorf("this M8's profile doesn't say how to reach the mixer")
	}
	v, err := e.GotoView("song")
	if err != nil {
		return v, nil, err
	}
	song := v.Position()
	e.at = nil
	if v, err = e.pressUntil(chord, func(w view.View) bool { return w.Kind == "mixer" }, 500*time.Millisecond); err != nil {
		return v, nil, err
	}
	if v.Kind != "mixer" {
		return v, nil, errorf("could not open the mixer (%s)", v.Summary())
	}
	return v, &song, nil
}

// SetMixer sets mixer levels by name (hex 00-FF), each checked on screen.
// The mixer's track row is the song view's track column: when it moved,
// it is put back.
func (e *Editor) SetMixer(params map[string]string) (view.View, error) {
	// Every name and value is checked before the first press, so a typo
	// changes nothing.
	var names []string
	for _, c := range e.layout().Mixer {
		names = append(names, c.Name)
	}
	labels := make([]string, 0, len(params))
	for l, value := range params {
		if len(names) > 0 && !slices.Contains(names, l) {
			slices.Sort(names)
			return e.View(), errorf("the mixer has no %s; it has %s", quote(l), strings.Join(names, ", "))
		}
		if !hex2.MatchString(strings.ToUpper(strings.TrimSpace(value))) {
			return e.View(), errorf("%s must be hex 00-FF, got %s", l, quote(value))
		}
		labels = append(labels, l)
	}
	slices.Sort(labels) // maps have no order: set them in a stable one
	v, song, err := e.gotoMixer()
	if err != nil {
		return v, err
	}
	shown := e.params()
	for _, l := range labels {
		if _, ok := shown[l]; !ok {
			return v, errorf("the mixer shows no %s; it shows %s", quote(l), paramNames(shown))
		}
	}
	for _, l := range labels {
		if v, err = e.SetParam(l, params[l]); err != nil {
			break
		}
	}
	// Put the song's track column back, after a failure too; but not when
	// the user took the cursor, nor when the action was cancelled.
	if song != nil && song.Row >= 0 && !IsInterference(err) && e.ctx.Err() == nil {
		w, gerr := e.GotoView("song")
		if gerr == nil && w.CursorColumn != nil && *w.CursorColumn != song.Column {
			row := song.Row
			e.MoveCursor(&row, song.Column)
		}
	}
	return v, err
}

// ReadMixer returns the mixer's parameters by label.
func (e *Editor) ReadMixer() (map[string]string, error) {
	if _, err := e.GotoMixer(); err != nil {
		return nil, err
	}
	v, err := e.Observe()
	if err != nil {
		return nil, err
	}
	return v.Params, nil
}

// paramNames lists the labels of a parameter screen, sorted.
func paramNames(params map[string]view.Param) string {
	names := make([]string, 0, len(params))
	for k := range params {
		names = append(names, k)
	}
	slices.Sort(names)
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}
