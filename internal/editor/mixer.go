package editor

import (
	"maps"
	"slices"
	"strings"

	"omm8/internal/view"
)

// GotoMixer opens the mixer view, the way the profile says (shift+down
// from the song view on the Model:02).
func (e *Editor) GotoMixer() (view.View, error) {
	v, _, err := e.reach("mixer", "the mixer")
	return v, err
}

// SetMixer sets mixer levels by name (hex 00-FF), each checked on screen.
// A level the screen shows under another label (SPEAKER VOL for OUTPUT
// VOL) takes either. The mixer's track row is the song view's track
// column: when it moved, it is put back.
func (e *Editor) SetMixer(params map[string]string) (view.View, error) {
	// Every name and value is checked before the first press, so a typo
	// changes nothing.
	var names []string
	for _, c := range e.layout().Placed["mixer"] {
		names = append(names, e.layout().PlacedNames(c.Name)...)
	}
	params = closeNames(params, names)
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
	v, song, err := e.reach("mixer", "the mixer")
	if err != nil {
		return v, err
	}
	shown := e.params()
	set := map[string]string{} // by the label shown
	for _, l := range labels {
		name, ok := e.shownName("mixer", l, shown)
		if !ok {
			return v, errorf("the mixer shows no %s; it shows %s", quote(l), paramNames(shown))
		}
		if _, dup := set[name]; dup {
			return v, errorf("%s is given twice (as %s too)", name, quote(l))
		}
		set[name] = params[l]
	}
	for _, l := range slices.Sorted(maps.Keys(set)) {
		if v, err = e.SetParam(l, set[l]); err != nil {
			break
		}
	}
	e.putTrackBack(song, err)
	return v, err
}

// shownName is the name the screen shows (shown) for the placed value of
// view kind called label, or by another of its names (PlacedNames).
func (e *Editor) shownName(kind, label string, shown map[string]view.Param) (string, bool) {
	if _, ok := shown[label]; ok {
		return label, true
	}
	for _, c := range e.layout().Placed[kind] {
		if names := e.layout().PlacedNames(c.Name); slices.Contains(names, label) {
			for _, n := range names {
				if _, ok := shown[n]; ok {
					return n, true
				}
			}
		}
	}
	return "", false
}

// putTrackBack puts the song's track column back where it was (song)
// before the mixer's track row moved it, after a failure too (err); but
// not when the user took the cursor, nor when the action was cancelled.
func (e *Editor) putTrackBack(song *view.Position, err error) {
	if song != nil && song.Row >= 0 && !IsInterference(err) && e.ctx.Err() == nil {
		w, gerr := e.GotoView("song")
		if gerr == nil && w.CursorColumn != nil && *w.CursorColumn != song.Column {
			row := song.Row
			e.MoveCursor(&row, song.Column)
		}
	}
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
	return strings.Join(slices.Sorted(maps.Keys(params)), ", ")
}

// GotoEffects opens the effect settings view: the mixer, then the hop
// below it.
func (e *Editor) GotoEffects() (view.View, error) {
	hop := e.prof.Firmware.Nav.Effects
	if hop.Kind == "" {
		return e.View(), errorf("omm8 doesn't know how to reach the effect settings on this M8")
	}
	if v := e.knownView(e.waits().Known); v.Kind == hop.Kind {
		return v, nil
	}
	v, err := e.GotoMixer()
	if err != nil {
		return v, err
	}
	for range 2 { // presses are sometimes dropped during playback
		if v, err = e.pressUntil(hop.There, func(w view.View) bool { return w.Kind == hop.Kind }, e.waits().Moved); err != nil {
			return v, err
		}
		if v.Kind == hop.Kind {
			return v, nil
		}
	}
	return v, errorf("%s did not open the effect settings (%s)", hop.There, v.Summary())
}
