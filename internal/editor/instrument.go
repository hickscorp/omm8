package editor

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"omm8/internal/view"
)

// SetInstrument shows instrument number and sets its type, its
// parameters, and the parameters of its modulators (mods, by their names
// on the modulators' view: "MOD1", "MOD1 DEST"...).
func (e *Editor) SetInstrument(number int, typ string, params, mods map[string]string) (view.View, error) {
	// Refuse a text or multi-cell parameter before pressing anything, so
	// nothing is half done.
	for l, value := range params {
		if slices.Contains(e.layout().TextParams, l) {
			return e.View(), errorf("%s is text, which omm8 can't type yet: use m8_press (EDIT held shows the character picker)", l)
		}
		if view.MultiCell(value) {
			return e.View(), multiCellErr(l, value)
		}
	}
	for l, value := range mods {
		if view.MultiCell(value) {
			return e.View(), multiCellErr(l, value)
		}
	}
	v, err := e.GotoNumbered("instrument", number)
	if err != nil {
		return v, err
	}
	// The modulators' names are checked on their view before anything
	// changes, so a typo changes nothing. An instrument of type NONE has
	// no modulators until it has a type: then setMods checks them.
	none := strings.TrimSpace(v.Params["TYPE"]) == "NONE"
	if len(mods) > 0 && none && typ == "" {
		return v, errorf("instrument %02X has no type (NONE), so no modulators: give it a type too", number)
	}
	if len(mods) > 0 && !none {
		m, err := e.openMods()
		if err != nil {
			return m, err
		}
		if err := checkMods(m, mods); err != nil {
			e.closeMods()
			return m, err
		}
		if v, err = e.closeMods(); err != nil {
			return v, err
		}
	}
	if typ != "" {
		if v, err = e.SetParam("TYPE", typ); err != nil {
			return v, err
		}
		// From NONE, the instrument's settings are omm8's work: a later
		// TYPE change may lose them (LOSE CHANGES TO INSTRUMENT?).
		if none && e.model != nil && strings.TrimSpace(e.params()["TYPE"].Value) != "NONE" {
			e.model.SetUp(number)
		}
	}
	labels := paramOrder(params)
	// Before the first value changes: a label whose value is several cells
	// on screen (an FM synth's RATIO, LEV/FB) is refused.
	shown := e.params()
	for _, l := range labels {
		if p, ok := shown[l]; ok && view.MultiCell(p.Value) {
			return v, multiCellErr(l, p.Value)
		}
	}
	for i, l := range labels {
		if v, err = e.SetParam(l, params[l]); err != nil {
			return e.putBack(labels[:i], shown, typ, err)
		}
	}
	if len(mods) > 0 {
		return e.setMods(mods)
	}
	return v, nil
}

// paramOrder is the order SetInstrument sets params in: the named values
// first, which may turn out not to be in their list, so that a bad name
// fails before the hex values have changed; each kind sorted, as maps
// have no order.
func paramOrder(params map[string]string) []string {
	labels := slices.Sorted(maps.Keys(params))
	slices.SortStableFunc(labels, func(a, b string) int {
		ha := hex2.MatchString(strings.ToUpper(strings.TrimSpace(params[a])))
		hb := hex2.MatchString(strings.ToUpper(strings.TrimSpace(params[b])))
		switch {
		case ha == hb:
			return 0
		case hb:
			return -1
		}
		return 1
	})
	return labels
}

// putBack sets the parameters labels, already set by a call that then
// failed with err, back to their values in was, so that a failed call
// leaves them as they were. Only after an edit that could not be done:
// when the user is using the M8, omm8 presses nothing more. A TYPE the
// call changed stays: changing it back would lose what the M8 carried
// over to the new type.
func (e *Editor) putBack(labels []string, was map[string]view.Param, typ string, err error) (view.View, error) {
	var ee *Error
	if !errors.As(err, &ee) {
		return e.View(), err
	}
	var back, stuck []string
	for _, l := range labels {
		before := strings.TrimSpace(was[l].Value)
		if _, berr := e.SetParam(l, before); berr != nil {
			stuck = append(stuck, l)
			continue
		}
		back = append(back, l+" "+before)
	}
	more := ""
	if len(back) > 0 {
		more += "; put back what this call had set: " + strings.Join(back, ", ")
	}
	if len(stuck) > 0 {
		more += "; could not put back " + strings.Join(stuck, ", ") + ", which keep the values asked for"
	}
	if typ != "" {
		more += "; TYPE stays " + strings.TrimSpace(e.params()["TYPE"].Value)
	}
	return e.View(), annotate(err, more)
}

// OpenTable shows the table of instrument number.
func (e *Editor) OpenTable(instrument int) (view.View, error) {
	if _, err := e.GotoNumbered("instrument", instrument); err != nil {
		return view.View{}, err
	}
	return e.GotoView("table")
}

// ReadInstrument reads an instrument's parameters.
// Its modulators are under "mods" (an instrument of type NONE has none).
func (e *Editor) ReadInstrument(number int) (map[string]any, error) {
	if _, err := e.GotoNumbered("instrument", number); err != nil {
		return nil, err
	}
	v, err := e.Observe()
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, p := range v.Params {
		out[k] = p
	}
	if v.Params["TYPE"] == "NONE" || e.prof.Firmware.Nav.Mods.Kind == "" {
		return out, nil
	}
	m, err := e.openMods()
	if err != nil {
		return out, err
	}
	out["mods"] = m.Params
	_, err = e.closeMods()
	return out, err
}
