package editor

import (
	"slices"
	"strings"

	"omm8/internal/view"
)

// placedNames lists the names the profile places on a view kind, sorted.
func (e *Editor) placedNames(kind string) []string {
	var names []string
	for _, c := range e.layout().Placed[kind] {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	return names
}

// checkNames refuses a name the profile doesn't place on a view kind, so
// a typo changes nothing; it returns the names asked for, sorted.
func (e *Editor) checkNames(kind, what string, params map[string]string) ([]string, error) {
	names := e.placedNames(kind)
	labels := make([]string, 0, len(params))
	for l := range params {
		if len(names) > 0 && !slices.Contains(names, l) {
			return nil, errorf("no %s in %s; there are %s", quote(l), what, strings.Join(names, ", "))
		}
		labels = append(labels, l)
	}
	slices.Sort(labels) // maps have no order: set them in a stable one
	return labels, nil
}

// splitPairs splits a pair of values side by side on a row, given as one
// ("DELAY TIME L:R": "30:30", the first cell's name, a colon and the
// second's last word), into its two cells.
func (e *Editor) splitPairs(kind string, params map[string]string) (map[string]string, error) {
	cells := e.layout().Placed[kind]
	out := make(map[string]string, len(params))
	for l, value := range params {
		pair := false
		for i := 0; i+1 < len(cells); i++ {
			a, b := cells[i], cells[i+1]
			words := strings.Fields(b.Name)
			if a.Row != b.Row || len(words) == 0 || l != a.Name+":"+words[len(words)-1] {
				continue
			}
			first, second, ok := strings.Cut(value, ":")
			if !ok {
				return nil, errorf("%s is two values, such as \"30:30\", got %s", l, quote(value))
			}
			for _, kv := range [][2]string{{a.Name, first}, {b.Name, second}} {
				if _, dup := params[kv[0]]; dup {
					return nil, errorf("%s is given twice (in %s)", kv[0], l)
				}
				out[kv[0]] = kv[1]
			}
			pair = true
			break
		}
		if !pair {
			out[l] = value
		}
	}
	return out, nil
}

// SetEffects sets the effect settings by label ("DELAY FEEDBACK"): hex
// 00-FF, or a name for a named value ("PHASER" for MODFX MOD TYPE), each
// checked on screen.
func (e *Editor) SetEffects(params map[string]string) (view.View, error) {
	params, err := e.splitPairs("effect settings", params)
	if err != nil {
		return e.View(), err
	}
	params = closeNames(params, e.placedNames("effect settings"))
	labels, err := e.checkNames("effect settings", "the effect settings", params)
	if err != nil {
		return e.View(), err
	}
	for _, l := range labels {
		target := strings.ToUpper(strings.TrimSpace(params[l]))
		if target == "" {
			return e.View(), errorf("%s needs a value", l)
		}
		// A name the value doesn't take would be stepped through every
		// one of the song's settings and back (dev-write-14).
		if names := e.layout().PlacedChoices[l]; len(names) > 0 && !hex2.MatchString(target) &&
			!slices.ContainsFunc(names, func(n string) bool {
				return nameMatches(n, target) || numberedName.MatchString(target) && nameMatches(n, target[2:])
			}) {
			return e.View(), errorf("%s is one of %s (or its number, 00-%02X), got %s", l,
				strings.Join(names, ", "), len(names)-1, quote(params[l]))
		}
	}
	v, err := e.GotoEffects()
	if err != nil {
		return v, err
	}
	shown := e.params()
	for _, l := range labels {
		p, ok := shown[l]
		if !ok {
			return v, errorf("the effect settings show no %s; they show %s", quote(l), paramNames(shown))
		}
		// A name for a value the screen shows as hex would be stepped
		// through the whole range: refuse it before the first press.
		target := strings.ToUpper(strings.TrimSpace(params[l]))
		if !hex2.MatchString(target) && hex2.MatchString(strings.TrimSpace(p.Value)) {
			return v, errorf("%s is hex 00-FF, got %s", l, quote(params[l]))
		}
	}
	for _, l := range labels {
		if v, err = e.SetParam(l, params[l]); err != nil {
			break
		}
	}
	return v, err
}

// ReadEffects returns the effect settings by label.
func (e *Editor) ReadEffects() (map[string]string, error) {
	if _, err := e.GotoEffects(); err != nil {
		return nil, err
	}
	return e.placedValues("effect settings")
}

// placedValues reads the values the profile places on the current view,
// once all of them are drawn: the title changes a frame before the values,
// and the view it replaces shows under it meanwhile. The view is recorded
// in the model too.
func (e *Editor) placedValues(kind string) (map[string]string, error) {
	var out map[string]string
	drawn := func(view.View) bool {
		out = e.placedDrawn(kind)
		return out != nil
	}
	if v := e.waitFor(drawn, e.waits().Known); !drawn(v) {
		return nil, errorf("the %s were not fully drawn (%s): read them again", kind, v.Summary())
	}
	if _, err := e.Observe(); err != nil {
		return nil, err
	}
	return out, nil
}

// placedDrawn reads the values the profile places on view kind, nil
// while any is not fully drawn (Layout.PlacedDrawn).
func (e *Editor) placedDrawn(kind string) map[string]string {
	params := e.params()
	out := map[string]string{}
	for _, n := range e.placedNames(kind) {
		name, _ := e.shownName(kind, n, params)
		p, ok := params[name]
		if !ok || !e.layout().PlacedDrawn(kind, n, p.Value) {
			return nil
		}
		out[name] = strings.TrimSpace(p.Value)
	}
	return out
}

// OpenScale opens the scale editor on scale number: the phrase view, the
// groove view above it, then the scale view above that (it shows the
// project's scale), then steps to the number.
func (e *Editor) OpenScale(number int) (view.View, error) {
	hop := e.prof.Firmware.Nav.Scale
	if hop.Kind == "" {
		return e.View(), errorf("omm8 doesn't know how to reach the scale editor on this M8")
	}
	if top := e.prof.Firmware.Nav.Last[hop.Kind]; number < 0 || top > 0 && number > top {
		return e.View(), errorf("scales are 00-%02X, not %02X", top, number)
	}
	v := e.knownView(e.waits().Known)
	if v.Kind != hop.Kind {
		var err error
		if v, err = e.reachGroove(); err != nil {
			return v, annotate(err, "; the scale editor opens from the groove view")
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
			return v, errorf("%s did not open the scale editor (%s)", hop.There, v.Summary())
		}
	}
	e.at = nil
	return e.stepTo(v, hop.Kind, number)
}

// scaleKeys are the keys a scale can start on, as the scale editor shows
// them.
var scaleKeys = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// SetScale sets which notes of a scale are on ("C EN": "ON" or "--") and
// the KEY ("F#"), each checked on screen. A scale is the project's (manual
// p. 28): every part of the song that uses it changes. KEY is the
// project's key, which every scale shows: its receipt is the project's
// (model.ScaleKey). Offsets, TUNE and NAME are read only for now.
func (e *Editor) SetScale(number int, params map[string]string) (view.View, error) {
	params = closeNames(params, e.placedNames("scale"))
	labels, err := e.checkNames("scale", "a scale", params)
	if err != nil {
		return e.View(), err
	}
	want := map[string]string{}
	for _, l := range labels {
		value := strings.ToUpper(strings.TrimSpace(params[l]))
		switch {
		case l == "KEY":
			if !slices.Contains(scaleKeys, value) {
				return e.View(), errorf("KEY is one of %s, got %s", strings.Join(scaleKeys, " "), quote(params[l]))
			}
		case strings.HasSuffix(l, " EN"):
			switch value {
			case "ON", "TRUE", "YES":
				value = "ON"
			case "--", "OFF", "FALSE", "NO", "":
				value = "--"
			default:
				return e.View(), errorf("%s is ON or OFF, got %s", l, quote(params[l]))
			}
		default:
			return e.View(), errorf("omm8 can't set a scale's %s yet (only KEY and the notes' EN): "+
				"use m8_press on the scale editor", l)
		}
		want[l] = value
	}
	v, err := e.OpenScale(number)
	if err != nil {
		return v, err
	}
	for _, l := range labels {
		if v, err = e.MoveToParam(l); err != nil {
			return v, err
		}
		target := want[l]
		if v, _, found, cerr := e.cycle(l, "setting "+l+" to "+target, func(text string) bool {
			return strings.TrimSpace(text) == target
		}); cerr != nil {
			return v, cerr
		} else if !found {
			return v, errorf("%s never showed %s", l, target)
		}
	}
	// Record the scale while the action runs: a note turned off shows --
	// in its OFFSET and CENTS too, omm8's doing as much as its EN.
	return e.Observe()
}

// ReadScale returns scale number's values by label.
func (e *Editor) ReadScale(number int) (map[string]string, error) {
	if _, err := e.OpenScale(number); err != nil {
		return nil, err
	}
	return e.placedValues("scale")
}
