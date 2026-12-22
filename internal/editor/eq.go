package editor

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"omm8/internal/view"
)

// An EQ editor is a table of three bands (LOW, MID, HIGH) by GAIN, FREQ,
// Q, TYPE and MODE. The mix's opens from the mixer's EQ button, each
// effect's from its INPUT EQ button on the effect settings; OPTION goes
// back. GAIN, FREQ and Q are decimal: they are stepped, watching what
// each press does.

// EQNames lists the EQs omm8 can open ("DELAY", "MIX"...), sorted.
func (e *Editor) EQNames() []string {
	return slices.Sorted(maps.Keys(e.prof.Firmware.Nav.EQ))
}

// OpenEQ opens the EQ editor called name: its button's view, the cursor
// on the button, then EDIT. On the way to the mix's, the mixer's track row
// moves the song's track column: ReadEQ puts it back (opened from the
// mixer itself, with the mixer's cursor).
func (e *Editor) OpenEQ(name string) (view.View, error) {
	b, ok := e.prof.Firmware.Nav.EQ[name]
	if !ok {
		return e.View(), errorf("no EQ %s; there are %s", quote(name), strings.Join(e.EQNames(), ", "))
	}
	if v := e.knownView(e.waits().Known); v.Kind == b.Kind {
		return v, nil
	}
	var v view.View
	var err error
	switch b.View {
	case "mixer":
		var song *view.Position
		v, song, err = e.reach("mixer", "the mixer")
		if e.trackWas == nil {
			e.trackWas = song
		}
		// Already on the mixer: no song view showed the track, and the
		// mixer's cursor, on a track, is the song's track column, which
		// the walk to the button may cross.
		if err == nil && song == nil && e.mixerWas == nil {
			if at, ok := e.cursorPlace(); ok && at != (place{b.Row, b.Col}) {
				e.mixerWas = &at
			}
		}
	case e.prof.Firmware.Nav.Effects.Kind:
		v, err = e.GotoEffects()
	default:
		return e.View(), errorf("omm8 doesn't know how to reach the %s view, where the %s EQ is", b.View, name)
	}
	if err != nil {
		return v, err
	}
	if v, err = e.MoveToPlace(name+" EQ", b.Row, b.Col); err != nil {
		return v, err
	}
	// The mixer ignores the first press after it opens, EDIT too (seen on
	// 6.6.5 when the cursor was already on its EQ): hopTo presses again.
	if v, err = e.hopTo("edit", b.Kind); err != nil {
		return v, err
	}
	if v.Kind != b.Kind {
		return v, errorf("EDIT did not open the %s EQ (%s)", name, v.Summary())
	}
	// The values show a frame after the title, and the curve is drawn for
	// a while after, in the cursor's colour: wait for the values and the
	// cursor on one, so the view omm8 leaves is the one that stays, not a
	// move the player seems to make once it is drawn.
	v = e.waitFor(func(w view.View) bool {
		return w.Kind == b.Kind && w.CursorColumn != nil && e.placedDrawn(b.Kind) != nil
	}, e.waits().EQOpen)
	e.at = nil
	return v, nil
}

// ReadEQ returns the values of EQ name, by band and parameter ("LOW
// GAIN"). It ends the EQ's action: the song's track column, which the
// mixer's track row moved on the way, is put back, as SetMixer does; when
// the EQ opened from the mixer itself, the mixer's cursor is.
func (e *Editor) ReadEQ(name string) (map[string]string, error) {
	values, err := e.readEQ(name)
	e.eqTrackBack(err)
	return values, err
}

// readEQ is ReadEQ without the track put back.
func (e *Editor) readEQ(name string) (map[string]string, error) {
	if _, err := e.OpenEQ(name); err != nil {
		return nil, err
	}
	return e.placedValues(e.prof.Firmware.Nav.EQ[name].Kind)
}

// eqTrackBack puts back the song's track column OpenEQ moved (trackWas),
// or the mixer's cursor it found the mixer with (mixerWas), which is the
// track column when on a track. Best effort, after a failure too; not
// when the user took the cursor, nor when the action was cancelled.
func (e *Editor) eqTrackBack(err error) {
	song, mixer := e.trackWas, e.mixerWas
	e.trackWas, e.mixerWas = nil, nil
	e.putTrackBack(song, err)
	if mixer == nil || IsInterference(err) || e.ctx.Err() != nil {
		return
	}
	if _, gerr := e.GotoMixer(); gerr == nil {
		_, _ = e.MoveToPlace("the mixer's cursor", mixer.row, mixer.col)
	}
}

// SetEQ sets values of EQ name by band and parameter: "LOW GAIN": "-3",
// "MID FREQ": "800", "HIGH TYPE": "HI.CUT". Numbers are reached, or the
// nearest the M8 has (past the end of their range, an error; a GAIN past
// the profile's EQGain is refused); TYPE and MODE are names. Everything is
// checked before the first press. It leaves
// the EQ open for ReadEQ, which puts back the song's track column; after
// a failure it puts it back itself.
func (e *Editor) SetEQ(name string, params map[string]string) (view.View, error) {
	v, err := e.setEQ(name, params)
	if err != nil {
		e.eqTrackBack(err)
	}
	return v, err
}

// setEQ is SetEQ without the track put back.
func (e *Editor) setEQ(name string, params map[string]string) (view.View, error) {
	b, ok := e.prof.Firmware.Nav.EQ[name]
	if !ok {
		return e.View(), errorf("no EQ %s; there are %s", quote(name), strings.Join(e.EQNames(), ", "))
	}
	params = closeNames(params, e.placedNames(b.Kind))
	labels, err := e.checkNames(b.Kind, "an EQ", params)
	if err != nil {
		return e.View(), err
	}
	lay := e.layout()
	want := map[string]string{}
	numbers := map[string]float64{}
	for _, l := range labels {
		value := strings.ToUpper(strings.TrimSpace(params[l]))
		switch {
		case strings.HasSuffix(l, " TYPE"):
			if !slices.Contains(lay.EQTypes, value) {
				return e.View(), errorf("%s is one of %s, got %s", l, strings.Join(lay.EQTypes, " "), quote(params[l]))
			}
		case strings.HasSuffix(l, " MODE"):
			if !slices.Contains(lay.EQModes, value) {
				return e.View(), errorf("%s is one of %s, got %s", l, strings.Join(lay.EQModes, " "), quote(params[l]))
			}
		default:
			n, ok := eqNumber(value)
			if !ok {
				return e.View(), errorf("%s is a number, such as \"-3\" or \"800\", got %s", l, quote(params[l]))
			}
			if g := lay.EQGain; strings.HasSuffix(l, " GAIN") && g != [2]float64{} && (n < g[0] || n > g[1]) {
				return e.View(), errorf("%s is %v to %v dB, got %s; nothing was changed", l, g[0], g[1], quote(params[l]))
			}
			numbers[l] = n
		}
		want[l] = value
	}
	v, err := e.OpenEQ(name)
	if err != nil {
		return v, err
	}
	// The EQ's first frames can still lack its cursor (seen 1 in 20 on a
	// busy machine, dev-write-13): read it once more before moving.
	if _, ok := e.cursorPlace(); !ok {
		v = e.waitFor(func(view.View) bool { _, ok := e.cursorPlace(); return ok }, e.waits().EQOpen)
		if _, ok := e.cursorPlace(); !ok {
			return v, errorf("the %s EQ showed no cursor yet (%s); nothing was changed: the same call again works", name, v.Summary())
		}
	}
	for _, l := range labels {
		if v, err = e.MoveToParam(l); err != nil {
			return v, err
		}
		if n, ok := numbers[l]; ok {
			if v, err = e.stepNumberTo(l, n); err != nil {
				return v, err
			}
			continue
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
	return e.View(), nil
}

// eqNumber reads an EQ number as the screen shows it ("-03.00", "1000",
// "2K") or as asked for ("-3", "2.5k").
func eqNumber(s string) (float64, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	mult := 1.0
	if strings.HasSuffix(s, "K") {
		s, mult = strings.TrimSuffix(s, "K"), 1000
	}
	n, err := strconv.ParseFloat(strings.TrimPrefix(s, "+"), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n * mult, true
}

// maxStepPresses bounds the presses stepNumberTo makes.
const maxStepPresses = 200

// stepNumberTo steps the decimal value under the cursor (label) toward
// target: by small steps (edit+left/right) first, which tell which way
// each chord goes; then by large ones (edit+up/down) while one doesn't
// pass the target, and by small ones again to the end. Where the M8 has no
// value equal to target, it stops on the nearest. A value that doesn't
// move for three presses is at the end of its range, or the M8 drops
// them: more than a small step from target, that is an *Error.
func (e *Editor) stepNumberTo(label string, target float64) (view.View, error) {
	read := func() (float64, bool) { return eqNumber(e.params()[label].Value) }
	v := e.View()
	cur, ok := read()
	if !ok {
		return v, errorf("%s shows %s, not a number", label, quote(e.params()[label].Value))
	}
	sign := 1.0 // +1: right and up raise the value
	small, bigStep := 0.0, 0.0
	big := true // large steps may still be taken
	var err error
	// press presses chord, again while the value doesn't move (a press
	// dropped during playback, or drawn late), up to three times, and
	// tells how far the value moved.
	press := func(chord string) (float64, error) {
		was := cur
		moved := func(view.View) bool { n, ok := read(); return ok && n != was }
		for range 3 {
			if v, err = e.editPress(chord, "setting "+label, nil); err != nil {
				return 0, err
			}
			if v = e.waitFor(moved, e.waits().Cell); !moved(v) {
				v = e.waitFor(moved, e.waits().LateCell)
			}
			if cur, ok = read(); !ok {
				return 0, errorf("%s shows %s, not a number", label, quote(e.params()[label].Value))
			}
			if cur != was {
				break
			}
		}
		return cur - was, nil
	}
	for range maxStepPresses {
		d := target - cur
		if math.Abs(d) < 1e-9 {
			return v, nil
		}
		up := d*sign > 0
		chord := map[bool]string{true: "edit+right", false: "edit+left"}[up]
		takeBig := big && small > 0 && (bigStep == 0 && math.Abs(d) > 4*small || bigStep > 0 && math.Abs(d) >= bigStep)
		if takeBig {
			chord = map[bool]string{true: "edit+up", false: "edit+down"}[up]
		} else if small > 0 && bigStep > 0 {
			big = false // by small steps to the end
		}
		was := cur
		moved, err := press(chord)
		if err != nil {
			return v, err
		}
		switch {
		case moved == 0 && takeBig:
			big = false // the end of the range for large steps, or none: go on by one
			continue
		case moved == 0 && (small == 0 || math.Abs(d) > small):
			return v, errorf("%s stuck at %s aiming for %v: the end of its range, or the M8 dropped %s three times",
				label, quote(e.params()[label].Value), target, chord)
		case moved == 0:
			return v, nil // the end of the range, within a step: the nearest there is
		case (moved > 0) != (d > 0):
			sign = -sign // the chords go the other way on this M8
			continue
		}
		if takeBig {
			bigStep = math.Abs(moved)
			continue
		}
		small = math.Abs(moved)
		// A small step that passed the target: keep whichever is nearer.
		if (target-cur)*(target-was) < 0 {
			if math.Abs(target-was) < math.Abs(target-cur) {
				back := map[bool]string{true: "edit+left", false: "edit+right"}[up]
				if _, err := press(back); err != nil {
					return v, err
				}
			}
			return e.View(), nil
		}
	}
	return v, errorf("%s did not reach %v in %d presses (it shows %s)", label, target, maxStepPresses, quote(e.params()[label].Value))
}
