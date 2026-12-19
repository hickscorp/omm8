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
	v, err := e.pressUntil(hop.There, func(w view.View) bool { return w.Kind == hop.Kind }, 800*time.Millisecond)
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
	hop := e.prof.Firmware.Nav.Mods
	return e.pressUntil(hop.Back, func(w view.View) bool { return w.Kind == "instrument" }, 800*time.Millisecond)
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
	labels := slices.Sorted(maps.Keys(mods))
	slices.SortStableFunc(labels, func(a, b string) int {
		return boolInt(strings.Contains(a, " ")) - boolInt(strings.Contains(b, " "))
	})
	for _, l := range labels {
		if v, err = e.SetParam(l, mods[l]); err != nil {
			if isEditError(err) { // not when the user took over
				e.closeMods()
			}
			return v, err
		}
	}
	return e.closeMods()
}

// boolInt is 1 for true.
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
