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
	item := e.prof.Firmware.Nav.Mappings
	if _, listed := e.layout().Lists[item.Kind]; item.Kind == "" || !listed {
		return e.View(), errorf("omm8 doesn't know how to reach the MIDI mappings on this M8")
	}
	if v := e.knownView(e.waits().Known); v.Kind == item.Kind {
		return v, nil
	}
	v, err := e.gotoProjectItem(item.Label, item.Item)
	if err != nil {
		return v, err
	}
	if v, err = e.hopTo("edit", item.Kind); err != nil {
		return v, err
	}
	if v.Kind != item.Kind {
		return v, errorf("EDIT on %s > %s did not open the MIDI mappings (%s)", item.Label, item.Item, v.Summary())
	}
	e.at = nil
	return e.Observe()
}

// ReadMappings reads the song's MIDI mappings, by their number in the
// list ("00"); empty rows are left out. It changes nothing.
func (e *Editor) ReadMappings() (map[string]map[string]string, error) {
	v, err := e.OpenMappings()
	if err != nil {
		return nil, err
	}
	return e.readList(v, "CH", emptyMapping)
}
