package editor

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"omm8/internal/view"
)

// SetInstrument shows instrument number and sets its type, its
// parameters, and the parameters of its modulators (mods, by their names
// on the modulators' view: "MOD1", "MOD1 DEST"...).
func (e *Editor) SetInstrument(number int, typ string, params, mods map[string]string) (view.View, error) {
	params, mods = splitMods(params, mods)
	// Refuse a text parameter before pressing anything, so nothing is half
	// done.
	for l := range params {
		if slices.Contains(e.layout().TextParams, l) {
			return e.View(), errorf("%s is text, which omm8 can't type yet: use m8_press (EDIT held shows the character picker)", l)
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
		mods = closeNames(mods, slices.Collect(maps.Keys(m.Params)))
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
	shown := e.params()
	// A name close to one on screen is taken for it ("TRANSP" for
	// "TRANSP."): the type decides the names, so only now.
	params = closeNames(params, slices.Collect(maps.Keys(shown)))
	for l := range params {
		if slices.Contains(e.layout().TextParams, l) {
			return v, errorf("%s is text, which omm8 can't type yet: use m8_press (EDIT held shows the character picker)", l)
		}
	}
	// Before the first value changes: RATIO (decimal fine parts) is refused,
	// unless it is given as it shows, which needs no write.
	for l, value := range params {
		p, ok := shown[l]
		if !ok || !strings.Contains(p.Value, ".") {
			continue
		}
		if sameDecimals(value, p.Value) {
			delete(params, l)
			continue
		}
		return v, errorf("%s (%s) has decimal parts omm8 can't set yet, so nothing was set: give it as it shows, "+
			"or leave it out to set the rest", l, quote(p.Value))
	}
	labels := paramOrder(params)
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

// splitMods moves the modulators' settings a caller put in params
// ("MOD1 DEST") to mods, where they belong, and names a modulator's type
// as the M8 does ("MOD1 TYPE" is MOD1). What mods already sets stays.
func splitMods(params, mods map[string]string) (map[string]string, map[string]string) {
	p, m := map[string]string{}, map[string]string{}
	for l, value := range mods {
		if g := modType.FindStringSubmatch(l); g != nil {
			l = strings.ToUpper(g[1])
		}
		m[l] = value
	}
	for l, value := range params {
		if !modName.MatchString(l) {
			p[l] = value
			continue
		}
		if g := modType.FindStringSubmatch(l); g != nil {
			l = strings.ToUpper(g[1])
		}
		if _, given := m[l]; !given {
			m[l] = value
		}
	}
	return p, m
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

// OpenTable shows table number. Up to the last instrument it is that
// instrument's table, opened from the instrument's view. The tables above
// belong to no instrument (phrases and tables play them with TBX): the
// table view steps its own number there.
func (e *Editor) OpenTable(number int) (view.View, error) {
	last := e.prof.Firmware.Nav.Last
	if t, ok := last["table"]; ok && number > t {
		return e.View(), errorf("tables go up to %02X, not %02X", t, number)
	}
	if i, ok := last["instrument"]; ok && number > i {
		return e.openAuxTable(number, i)
	}
	if _, err := e.GotoNumbered("instrument", number); err != nil {
		return view.View{}, err
	}
	return e.GotoView("table")
}

// openAuxTable shows table number, above lastInstrument: the table view
// opens on the current instrument's table and steps its number there. On
// the M8 (6.6.5) each table it passes up to lastInstrument makes that
// instrument the current one; Restore puts the first one back (trail).
func (e *Editor) openAuxTable(number, lastInstrument int) (view.View, error) {
	v, err := e.gotoNumberedView("table")
	if err != nil {
		return v, err
	}
	return e.stepTo(v, "table", number)
}

// HasInstrument tells whether table number is an instrument's table,
// which has the instrument's TBL.TIC as its speed.
func (e *Editor) HasInstrument(table int) bool {
	i, ok := e.prof.Firmware.Nav.Last["instrument"]
	return !ok || table <= i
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

// sameDecimals tells whether value gives the numbers shown ("1 1 3.5 2"
// for "01.00 01.00 03.50 02.00"), in as many cells.
func sameDecimals(value, shown string) bool {
	want, have := strings.Fields(value), strings.Fields(shown)
	if len(want) != len(have) {
		return false
	}
	for i := range want {
		w, err := strconv.ParseFloat(want[i], 64)
		h, herr := strconv.ParseFloat(have[i], 64)
		if err != nil || herr != nil || w != h {
			return false
		}
	}
	return true
}
