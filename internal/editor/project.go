package editor

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"omm8/internal/model"
	"omm8/internal/view"
)

// GotoProject opens the project view, the way the profile says (shift+up
// from the song view on the Model:02).
func (e *Editor) GotoProject() (view.View, error) {
	v, _, err := e.reach("project", "the project view")
	return v, err
}

// GotoProjectItem puts the cursor on item of the project view's row label
// ("PROJECT", "LOAD"), read on screen. It only moves the cursor.
func (e *Editor) GotoProjectItem(label, item string) (view.View, error) {
	return e.gotoProjectItem(label, item)
}

// ProjectLabel is the label of the project setting name means: the label
// itself, or a label the screen cuts short ("LIVE QUANTIZE" is "LIVE
// QUANTIZ"). It is "" when the project has no such setting.
func (e *Editor) ProjectLabel(name string) string {
	name = strings.ToUpper(strings.Join(strings.Fields(name), " "))
	for _, l := range e.layout().Project {
		if name == l || len(l) >= minCutShort && strings.HasPrefix(name, l) {
			return l
		}
	}
	return ""
}

// tempoArg is a tempo: "120", "120.5", "120.50".
var tempoArg = regexp.MustCompile(`^(\d{1,3})(?:\.(\d{1,2}))?$`)

// parseTempo reads a tempo as beats per minute and hundredths.
func parseTempo(s string) (whole, hundredths int, ok bool) {
	m := tempoArg.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, 0, false
	}
	whole, _ = strconv.Atoi(m[1])
	if m[2] != "" {
		frac := m[2]
		if len(frac) == 1 {
			frac += "0" // "120.5" is 120.50
		}
		hundredths, _ = strconv.Atoi(frac)
	}
	return whole, hundredths, true
}

// SetProject sets project settings by their labels (TEMPO "120.50",
// TRANSPOSE "00", GROOVE, SCALE, LIVE QUANTIZ: a hex number or a name
// shown; NAME, typed in capitals), each checked on screen. Labels and values are checked before the
// first press, so a typo changes nothing.
func (e *Editor) SetProject(given map[string]string) (view.View, error) {
	given = closeNames(given, e.layout().Project)
	settings := map[string]string{}
	for l, value := range given {
		if slices.Contains(e.layout().TextParams, l) {
			value = strings.ToUpper(value) // names are capitals only
		}
		settings[l] = value
	}
	labels := make([]string, 0, len(settings))
	for l, value := range settings {
		if !slices.Contains(e.layout().Project, l) {
			return e.View(), errorf("the project has no setting %s; it has %s", quote(l),
				strings.Join(e.layout().Project, ", "))
		}
		switch {
		case slices.Contains(e.layout().TextParams, l):
			if err := e.checkName(l, value, 0); err != nil {
				return e.View(), err
			}
		case l == "TEMPO":
			if _, _, ok := parseTempo(value); !ok {
				return e.View(), errorf("TEMPO must be beats per minute, such as \"120\" or \"92.50\"; got %s", quote(value))
			}
		case l == "TRANSPOSE":
			if !hex2.MatchString(strings.ToUpper(strings.TrimSpace(value))) {
				return e.View(), errorf("TRANSPOSE must be hex 00-FF (FF is -1), got %s", quote(value))
			}
		case strings.TrimSpace(value) == "":
			return e.View(), errorf("%s must be a hex number or a name it shows, got \"\"", l)
		}
		labels = append(labels, l)
	}
	slices.Sort(labels) // maps have no order: set them in a stable one
	v, err := e.GotoProject()
	if err != nil {
		return v, err
	}
	shown := e.params()
	for _, l := range labels {
		if _, ok := shown[l]; !ok {
			return v, errorf("the project view shows no %s; it shows %s", quote(l), paramNames(shown))
		}
	}
	for _, l := range labels {
		switch {
		case l == "TEMPO":
			v, err = e.setTempo(settings[l])
		case slices.Contains(e.layout().TextParams, l):
			v, err = e.setName(l, settings[l])
		case l == "SCALE":
			v, err = e.SetParam(l, scaleWithKey(settings[l], shown[l].Value))
		default:
			v, err = e.SetParam(l, settings[l])
		}
		e.wholeReceipt(l, shown[l].Value)
		if err != nil {
			return v, err
		}
	}
	return v, nil
}

// wholeReceipt gives the receipt of setting l, and the model, its whole
// value ("092.50", "01C MAJOR"): the cursor is on one cell of it, the
// tempo's beats per minute or a number before its name.
func (e *Editor) wholeReceipt(l, before string) {
	key := model.ProjectKey(l)
	i, ok := e.receiptIdx[key]
	if !ok {
		return
	}
	after := strings.TrimSpace(e.params()[l].Value)
	e.receipts[i].Before, e.receipts[i].After = strings.TrimSpace(before), after
	if e.model != nil {
		e.model.Wrote(key, after)
	}
}

// readDecimal reads the decimal number under the cursor ("090", "50").
func readDecimal(v view.View) (int, bool) {
	if v.CursorText == nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(*v.CursorText))
	return n, err == nil
}

// setTempo sets TEMPO: its beats per minute, then the hundredths in the
// cell to their right. edit+up/down steps both by 10.
func (e *Editor) setTempo(value string) (view.View, error) {
	whole, hundredths, _ := parseTempo(value)
	v, err := e.MoveToParam("TEMPO")
	if err != nil {
		return v, err
	}
	// The cursor can be on any of TEMPO's cells: go to its first, the
	// beats per minute.
	first := e.params()["TEMPO"]
	for range 3 {
		if here, ok := e.cursorPlace(); !ok || here == (place{first.Row, first.Col}) {
			break
		}
		if v, err = e.Press("left"); err != nil {
			return v, err
		}
	}
	if here, ok := e.cursorPlace(); !ok || here != (place{first.Row, first.Col}) {
		return v, errorf("could not put the cursor on TEMPO's beats per minute (%s)", v.Summary())
	}
	e.placed(v)
	big := e.prof.Firmware.Edit.TempoBigStep
	// The highest tempo is unmeasured: no overshoot up (top = whole).
	if v, err = e.adjust(readDecimal, whole, big, whole, func(n int) string { return fmt.Sprintf("%03d", n) }); err != nil {
		return v, err
	}
	// A RIGHT can be dropped: press again while the cursor stays on the
	// beats per minute, three times at most.
	onFirst := func(view.View) bool {
		here, ok := e.cursorPlace()
		return ok && here == (place{first.Row, first.Col})
	}
	for range 3 {
		if v, err = e.pressUntil("right", func(w view.View) bool { return !onFirst(w) }, e.waits().Moved); err != nil {
			return v, err
		}
		if !onFirst(v) {
			break
		}
	}
	row := v.CursorRow
	if p, ok := e.params()["TEMPO"]; !ok || row == nil || *row != p.Row || v.CursorText == nil || len(strings.TrimSpace(*v.CursorText)) != 2 {
		return v, errorf("expected TEMPO's hundredths right of its beats per minute (%s)", v.Summary())
	}
	return e.adjust(readDecimal, hundredths, big, 99, func(n int) string { return fmt.Sprintf(".%02d", n) })
}

// ReadProject returns the project's settings by label.
func (e *Editor) ReadProject() (map[string]string, error) {
	if _, err := e.GotoProject(); err != nil {
		return nil, err
	}
	v, err := e.Observe()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, l := range e.layout().Project {
		if value, ok := v.Params[l]; ok {
			out[l] = strings.TrimSpace(value)
		}
	}
	return out, nil
}

// promptOpen tells whether a prompt is on screen.
func (e *Editor) promptOpen() bool {
	return view.PromptText(e.lines(), e.layout().Prompt) != nil
}

// scaleWithKey is the SCALE to write for value: the cell holds the
// project's key in its high digit and the scale in its low one ("51F
// MAJOR" is scale 1 in F), so a scale number alone (0-F) keeps the key
// shown. Anything else (a whole value, a name) is written as given.
func scaleWithKey(value, shown string) string {
	n, err := strconv.ParseUint(strings.TrimSpace(value), 16, 8)
	if err != nil || n > 0x0F || len(shown) < 2 {
		return value
	}
	key, err := strconv.ParseUint(shown[:1], 16, 8)
	if err != nil {
		return value
	}
	return fmt.Sprintf("%X%X", key, n)
}
