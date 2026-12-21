package editor

import (
	"strings"

	"omm8/internal/view"
)

// The MIDI mappings: the song's CCs mapped to parameters, up to 128, a row
// each, opened with EDIT on PROJECT > MIDI > MAPPINGS. A row has the
// channel (CH), the CC (CTL), its value (V, which sets the parameter), the
// range (MIN, MAX) and the destination (DEST, "I00:CUTOFF").

// emptyMapping is a row of the mapping list without a mapping.
func emptyMapping(r map[string]string) bool {
	return strings.Trim(r["CTL"], "-") == ""
}

// OpenMappings shows the MIDI mappings, from the project view.
func (e *Editor) OpenMappings() (view.View, error) {
	v, _, err := e.openMappings()
	return v, err
}

// openMappings is OpenMappings, which also returns the project's cursor
// as it found it, before the way to the mappings moved it to their item:
// nil when it didn't move (the mappings were on screen, or the cursor was
// on their item already).
func (e *Editor) openMappings() (view.View, *place, error) {
	item := e.prof.Firmware.Nav.Mappings
	if _, listed := e.layout().Lists[item.Kind]; item.Kind == "" || !listed {
		return e.View(), nil, errorf("omm8 doesn't know how to reach the MIDI mappings on this M8")
	}
	if v := e.knownView(e.waits().Known); v.Kind == item.Kind {
		return v, nil, nil
	}
	v, err := e.GotoProject()
	if err != nil {
		return v, nil, err
	}
	found, ok := e.cursorPlace()
	if v, err = e.gotoProjectItem(item.Label, item.Item); err != nil {
		return v, nil, err
	}
	var from *place
	if at, there := e.cursorPlace(); ok && there && at != found {
		from = &found
	}
	if v, err = e.hopTo("edit", item.Kind); err != nil {
		return v, from, err
	}
	if v.Kind != item.Kind {
		return v, from, errorf("EDIT on %s > %s did not open the MIDI mappings (%s)", item.Label, item.Item, v.Summary())
	}
	e.at = nil
	v, err = e.Observe()
	return v, from, err
}

// ReadMappings reads the song's MIDI mappings, by their number in the
// list ("00"); empty rows are left out. It changes nothing: the list's
// cursor goes back to the row it was on, and the project's to the item it
// was on, which the way to the mappings moved (a player who opens the
// project view and presses EDIT finds the item they left).
func (e *Editor) ReadMappings() (map[string]map[string]string, error) {
	v, from, err := e.openMappings()
	var rows map[string]map[string]string
	if err == nil {
		rows, err = e.readList(v, "CH", emptyMapping)
	}
	e.projectItemBack(from, err)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// projectItemBack puts the project's cursor back on from, after a
// failure too; not when the user took the cursor, nor when the action was
// cancelled. Best effort: the mappings are read.
func (e *Editor) projectItemBack(from *place, err error) {
	if from == nil || IsInterference(err) || e.ctx.Err() != nil {
		return
	}
	if e.View().Kind == e.prof.Firmware.Nav.Mappings.Kind {
		// One step back, as Home takes from a sub-view, rather than
		// GotoProject's way through the song view.
		if _, herr := e.hopTo("option", "project"); IsInterference(herr) {
			return
		}
	}
	if _, gerr := e.GotoProject(); gerr == nil {
		_, _ = e.MoveToPlace("the project's item", from.row, from.col)
	}
}
