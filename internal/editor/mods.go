package editor

import (
	"maps"
	"slices"
	"strings"
	"time"

	"omm8/internal/view"
)

// The modulators of an instrument are a view of their own, above the
// instrument's. Their labels repeat in each modulator's block, so they are
// read as "MOD1 DEST", "MOD2 AMT"... (view.ParamLayout), next to the
// block's head "MOD1" (the modulator's type).

// openMods shows the modulators of the instrument on screen.
func (e *Editor) openMods() (view.View, error) {
	hop := e.prof.Firmware.Nav.Mods
	if hop.Kind == "" {
		return e.View(), errorf("omm8 doesn't know how to reach the modulators on this M8")
	}
	was := e.View()
	if was.Kind != "instrument" || was.Number == nil {
		return was, errorf("not on an instrument (%s)", was.Summary())
	}
	v, err := e.hopTo(hop.There, hop.Kind)
	if err != nil {
		return v, err
	}
	if v.Kind != hop.Kind || v.Number == nil || *v.Number != *was.Number {
		return v, errorf("the modulators of instrument %02X did not open (%s)", *was.Number, v.Summary())
	}
	return e.Observe()
}

// closeMods goes back from the modulators to their instrument.
func (e *Editor) closeMods() (view.View, error) {
	return e.hopTo(e.prof.Firmware.Nav.Mods.Back, "instrument")
}

// hopTo presses chord until the M8 shows a view of kind, three times at
// most: a press can be dropped during playback, and the view then stays.
func (e *Editor) hopTo(chord, kind string) (view.View, error) {
	v := e.View()
	for range 3 {
		if v.Kind == kind {
			return v, nil
		}
		was := v.Kind
		var err error
		if v, err = e.pressUntil(chord, func(w view.View) bool { return w.Kind == kind }, 800*time.Millisecond); err != nil {
			return v, err
		}
		if v.Kind != kind {
			v = e.knownView(400 * time.Millisecond) // not caught mid-redraw
		}
		if v.Kind != kind && v.Kind != was {
			return v, nil // somewhere else: not a dropped press
		}
	}
	return v, nil
}

// ReadMods reads the modulators of instrument number.
func (e *Editor) ReadMods(number int) (map[string]string, error) {
	if _, err := e.GotoNumbered("instrument", number); err != nil {
		return nil, err
	}
	v, err := e.openMods()
	if err != nil {
		return nil, err
	}
	if _, err := e.closeMods(); err != nil {
		return nil, err
	}
	return v.Params, nil
}

// checkMods checks modulator settings against the modulators on screen:
// every label must be there, and none may be several cells. A modulator
// given another type has other labels (an LFO has FREQ, no DEC): those of
// its block are checked as they are set, once it has its new type.
func checkMods(v view.View, mods map[string]string) error {
	for _, l := range slices.Sorted(maps.Keys(mods)) {
		if head, _, ok := strings.Cut(l, " "); ok {
			if typ, set := mods[head]; set && !strings.EqualFold(strings.TrimSpace(typ), strings.TrimSpace(v.Params[head])) {
				continue
			}
		}
		shown, ok := v.Params[l]
		if !ok {
			return errorf("no modulator parameter %q; have: %s", l, strings.Join(slices.Sorted(maps.Keys(v.Params)), ", "))
		}
		if view.MultiCell(shown) {
			return multiCellErr(l, shown)
		}
	}
	return nil
}

// setMods sets the modulators of the instrument on screen, in a stable
// order: each modulator's type (MOD1...) before its other parameters,
// which depend on it. It goes back to the instrument, even when a
// modulator can't be set (unless the user took over).
func (e *Editor) setMods(mods map[string]string) (view.View, error) {
	v, err := e.openMods()
	if err != nil {
		return v, err
	}
	if err := checkMods(v, mods); err != nil {
		e.closeMods()
		return v, err
	}
	// The modulators' types first, as a type decides the labels; then
	// their parameters, named values before hex ones (paramOrder).
	types, params := map[string]string{}, map[string]string{}
	for l, value := range mods {
		if strings.Contains(l, " ") {
			params[l] = value
		} else {
			types[l] = value
		}
	}
	fail := func(v view.View, err error) (view.View, error) {
		if isEditError(err) { // not when the user took over
			e.closeMods()
		}
		return v, err
	}
	for _, l := range slices.Sorted(maps.Keys(types)) {
		if v, err = e.SetParam(l, types[l]); err != nil {
			return fail(v, err)
		}
	}
	labels, shown := paramOrder(params), e.params()
	for i, l := range labels {
		if v, err = e.SetParam(l, params[l]); err != nil {
			return fail(e.putBack(labels[:i], shown, "", err))
		}
	}
	return e.closeMods()
}
