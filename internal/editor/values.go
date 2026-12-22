package editor

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"omm8/internal/raster"
	"omm8/internal/view"
)

// explained tells whether presses of nBig steps of big and nSmall of small
// (signed steps) can turn cur into after, some of them dropped or stopped
// by a limit. Anything else was someone else's edit.
func explained(cur, after, big, nBig, small, nSmall int) bool {
	expected := cur + big*nBig + small*nSmall
	if min(cur, expected) <= after && after <= max(cur, expected) {
		return true
	}
	for a := 0; a <= nBig; a++ {
		for b := 0; b <= nSmall; b++ {
			if cur+big*a+small*b == after {
				return true
			}
		}
	}
	return false
}

// reader reads the value under the cursor.
type reader func(view.View) (int, bool)

// readNote reads a note name ("C-4") under the cursor as its number.
func readNote(v view.View) (int, bool) {
	if v.CursorText == nil {
		return 0, false
	}
	return view.NoteNumber(strings.TrimSpace(*v.CursorText))
}

// nudge is one batch of edit+arrow presses that moves a value toward a target.
type nudge struct {
	chords    string // the presses, like "edit+up*2 edit+left*3"
	nBig      int    // how many big steps (edit+up/down)
	bigStep   int    // signed size of one big step
	nSmall    int    // how many small steps (edit+left/right)
	smallStep int    // signed size of one small step: 1 or -1
	expect    int    // the value the presses lead to
}

// planNudge plans the presses from cur toward target: big steps first, then
// small ones. When the remainder is more than half a big step it is cheaper
// to overshoot by one big step and come back, if that stays in 0-top: past
// the column's highest the M8 stops, and the small steps back go wrong.
func planNudge(cur, target, big, top int) nudge {
	d := target - cur
	sign := signedStep(d)
	nBig, remainder := abs(d)/big, abs(d)%big
	smallStep := sign
	nSmall := remainder
	if remainder > big/2 {
		overshoot := cur + (nBig+1)*big*sign
		if overshoot >= 0 && overshoot <= top {
			nBig++
			nSmall = big - remainder
			smallStep = -sign
		}
	}
	up, right, left := "up", "right", "left"
	if sign < 0 {
		up, right, left = "down", "left", "right"
	}
	smallDir := right
	if smallStep != sign {
		smallDir = left
	}
	var moves []string
	if nBig > 0 {
		moves = append(moves, fmt.Sprintf("edit+%s*%d", up, nBig))
	}
	if nSmall > 0 {
		moves = append(moves, fmt.Sprintf("edit+%s*%d", smallDir, nSmall))
	}
	return nudge{
		chords:    strings.Join(moves, " "),
		nBig:      nBig,
		bigStep:   big * sign,
		nSmall:    nSmall,
		smallStep: smallStep,
		expect:    cur + big*sign*nBig + smallStep*nSmall,
	}
}

// twoHex writes a value as the M8 shows a byte: "3F".
func twoHex(n int) string { return fmt.Sprintf("%02X", n) }

// adjust changes the value under the cursor to target with edit+arrows:
// big is the edit+up/down step, top the highest value the column takes
// (or a lower one an overshoot must not pass: the target), and format writes a value for messages as
// the screen shows it (twoHex, a note name, a decimal tempo). Every batch
// of presses is checked: the new value must be one the presses can produce
// (some may be dropped). Anything else means the user changed it
// meanwhile: Interference. A value that does not move (a limit) is an
// *Error.
func (e *Editor) adjust(read reader, target, big, top int, format func(int) string) (view.View, error) {
	v := e.View()
	probed := false
	var err error
	for range 7 {
		cur, ok := read(v)
		if !ok {
			return v, errorf("no value under the cursor (%s)", v.Summary())
		}
		d := target - cur
		if d == 0 {
			return v, nil
		}
		if cur == 0 && !probed && e.prof.Firmware.Edit.ProbeEmptyZero {
			// "00" may be an empty cell (chain and table transposes): there
			// the first press inserts the last value used, plus the step.
			// Any value is the probe's, but one that didn't move is a
			// press dropped: editPress waits for it and presses again.
			probed = true
			moved := func(before, after string) string {
				if after == before {
					return "dropped"
				}
				return ""
			}
			if v, err = e.editPress("edit+right", "setting it to "+format(target), moved); err != nil {
				return v, err
			}
			if now, _ := read(v); now == 0 {
				return v, errorf("value stuck at %s aiming for %s: the M8 dropped edit+right three times", format(0), format(target))
			}
			continue
		}
		p := planNudge(cur, target, big, top)
		before := cur
		chk := func(_, _ string) string {
			got, ok := read(e.View())
			switch {
			case !ok:
				return "the value disappeared"
			case got == p.expect:
				return ""
			case explained(before, got, p.bigStep, p.nBig, p.smallStep, p.nSmall):
				return "dropped"
			case explained(before, got, p.bigStep, 2*p.nBig, p.smallStep, 2*p.nSmall):
				return "twice"
			}
			return fmt.Sprintf("went from %s to %s, omm8's presses lead to %s", format(before), format(got), format(p.expect))
		}
		if v, err = e.editPress(p.chords, "setting it to "+format(target), chk); err != nil {
			return v, err
		}
		if now, _ := read(v); now == before {
			return v, errorf("value stuck at %s (limit?) aiming for %s", format(before), format(target))
		}
	}
	return v, errorf("could not set value to %s (%s)", format(target), v.Summary())
}

// setHex sets the hex cell under the cursor; nil clears it. big is the
// edit+up/down step, 0 for the column's own (16, or 12 on transposes).
func (e *Editor) setHex(value *int, big int) (view.View, error) {
	v := e.View()
	_, has := cursorHex(v)
	var err error
	if value == nil {
		if has {
			return e.editPress("edit+option", "clearing it", nowEmpty)
		}
		return v, nil
	}
	if !has {
		if v, err = e.editPress("edit", "inserting a value", nowFilled); err != nil { // the last value used
			return v, err
		}
	}
	if big == 0 {
		big = e.prof.Firmware.Edit.BigStep
		if v.CursorColumn != nil && *v.CursorColumn == "transpose" {
			big = e.prof.Firmware.Edit.TransposeStep
		}
	}
	top := 0xFF
	if v.CursorColumn != nil && *v.CursorColumn == "volume" && e.prof.Firmware.Edit.MaxVolume > 0 {
		top = e.prof.Firmware.Edit.MaxVolume
	}
	return e.adjust(cursorHex, *value, big, top, twoHex)
}

// hexArg reads an optional hex argument: nil leaves alone, "" clears.
func hexArg(s string) (*int, error) {
	if s == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 16, 0)
	if err != nil {
		return nil, errorf("%q is not hex", s)
	}
	if n < 0 || n > 0xFF {
		return nil, errorf("%q is out of range (00-FF)", s)
	}
	v := int(n)
	return &v, nil
}

// setNote sets the note under the cursor: "C-4", "OFF", or "" to clear.
func (e *Editor) setNote(note string) (view.View, error) {
	v := e.View()
	text := ""
	if v.CursorText != nil {
		text = strings.TrimSpace(*v.CursorText)
	}
	var err error
	if note == "" {
		if text != "" && text != "---" {
			if v, err = e.clearNote(text); err != nil {
				return v, err
			}
			if text == "OFF" { // a note-off brings no volume or instrument to clear
				return v, nil
			}
			return e.stepDrawn(v, false), nil
		}
		return v, nil
	}
	if strings.ToUpper(note) == "OFF" {
		if text == "OFF" {
			return v, nil
		}
		if text != "" && text != "---" {
			if v, err = e.clearNote(text); err != nil {
				return v, err
			}
		}
		// edit+option on an empty note writes a note-off.
		return e.editPress("edit+option", "writing a note-off", func(_, after string) string {
			if after == "OFF" {
				return ""
			}
			return fmt.Sprintf("shows %s, not OFF", quote(after))
		})
	}
	target, ok := view.ParseNote(note)
	if !ok {
		return v, errorf("bad note %q (expected like C-4, C#4, Eb4, OFF)", note)
	}
	if _, ok := view.NoteNumber(text); !ok {
		if text == "OFF" {
			if v, err = e.editPress("edit+option", "clearing it", nowEmpty); err != nil {
				return v, err
			}
		}
		// edit+right inserts without the wait around a lone EDIT.
		insert := "edit"
		if e.prof.Firmware.Edit.NoteInsertStep {
			insert = "edit+right"
		}
		if v, err = e.editPress(insert, "inserting a note", nowFilled); err != nil {
			return v, err
		}
		v = e.stepDrawn(v, true)
	}
	return e.adjustNote(target)
}

// adjustNote steps the note under the cursor to target: by octaves
// (edit+up/down) in one batch, then one edit+left/right at a time, read
// back after each. Those move one note of the project's scale, which may
// be several semitones (seen with scale 02, C minor: edit+left took D-4 to
// C-4, then to A#3), so they can't be planned from semitones. A target the
// scale skips is passed both ways: an *Error that says so.
func (e *Editor) adjustNote(target int) (view.View, error) {
	octave := e.prof.Firmware.Edit.NoteStep
	doing := "setting it to " + view.NoteName(target)
	v := e.View()
	crossed := 0
	for range 4 * octave {
		cur, ok := readNote(v)
		if !ok {
			return v, errorf("no note under the cursor (%s)", v.Summary())
		}
		if cur == target {
			return v, nil
		}
		before := cur
		// The highest note is unmeasured: no overshoot up (top is target).
		if p := planNudge(cur, target, octave, target); p.nBig > 0 {
			chords := fmt.Sprintf("edit+up*%d", p.nBig)
			if p.bigStep < 0 {
				chords = fmt.Sprintf("edit+down*%d", p.nBig)
			}
			expect := cur + p.bigStep*p.nBig
			chk := func(_, _ string) string {
				got, ok := readNote(e.View())
				switch {
				case !ok:
					return "the note disappeared"
				case got == expect:
					return ""
				case explained(before, got, p.bigStep, p.nBig, 0, 0):
					return "dropped"
				case explained(before, got, p.bigStep, 2*p.nBig, 0, 0):
					return "twice"
				}
				return fmt.Sprintf("went from %s to %s, omm8's presses lead to %s", view.NoteName(before), view.NoteName(got), view.NoteName(expect))
			}
			var err error
			if v, err = e.editPress(chords, doing, chk); err != nil {
				return v, err
			}
			if now, _ := readNote(v); now == before {
				return v, errorf("note stuck at %s (limit?) aiming for %s", view.NoteName(before), view.NoteName(target))
			}
			continue
		}
		dir, chord := 1, "edit+right"
		if target < cur {
			dir, chord = -1, "edit+left"
		}
		// One step of the scale: up to an octave the pressed way.
		chk := func(_, _ string) string {
			got, ok := readNote(e.View())
			moved := (got - before) * dir
			switch {
			case !ok:
				return "the note disappeared"
			case moved == 0:
				return "dropped"
			case moved > 0 && moved <= octave:
				return ""
			case moved > 0 && moved <= 2*octave:
				return "twice"
			}
			return fmt.Sprintf("went from %s to %s, while omm8's %s steps one note of the scale", view.NoteName(before), view.NoteName(got), chord)
		}
		var err error
		if v, err = e.editPress(chord, doing, chk); err != nil {
			return v, err
		}
		now, _ := readNote(v)
		if now == before {
			return v, errorf("note stuck at %s (limit?) aiming for %s", view.NoteName(before), view.NoteName(target))
		}
		if (target-now)*dir < 0 {
			if crossed++; crossed > 1 {
				return v, errorf("%s is not a note of the project's scale: edit+left/right step from %s to %s, and the step shows %s. "+
					"Give a note of the scale (m8_scale reads it), or choose another SCALE on the project view",
					view.NoteName(target), view.NoteName(min(before, now)), view.NoteName(max(before, now)), view.NoteName(now))
			}
		}
	}
	return v, errorf("could not set the note to %s (%s)", view.NoteName(target), v.Summary())
}

// clearNote deletes the note under the cursor, which shows text. A
// delete the M8 draws late is pressed again (editPress), and that second
// edit+option writes a note-off on the step the first one emptied: the
// OFF is then omm8's own, and is cleared once more.
func (e *Editor) clearNote(text string) (view.View, error) {
	pressed := len(e.Log)
	retryOff := func(before, after string) string {
		if after == "OFF" && text != "OFF" && len(e.Log) > pressed+1 {
			return ""
		}
		return nowEmpty(before, after)
	}
	v, err := e.editPress("edit+option", "clearing it", retryOff)
	if err != nil || text == "OFF" || cursorValue(v) != "OFF" {
		return v, err
	}
	if v, err = e.editPress("edit+option", "clearing the note-off its press again wrote", nowEmpty); err != nil {
		return v, err
	}
	if key, ok := cellKey(v); ok {
		e.receiptFor(key, text).note("the M8 drew omm8's delete late, and pressing it again wrote a note-off, cleared at once")
	}
	return v, nil
}

// stepDrawn waits, briefly, for the step under the cursor to show the
// volume and instrument that inserting a note fills in (filled) or that
// deleting it clears: the M8 draws them a frame after the note.
func (e *Editor) stepDrawn(v view.View, filled bool) view.View {
	if v.Kind != "phrase" || v.CursorRow == nil {
		return v
	}
	row := *v.CursorRow
	done := func(w view.View) bool {
		for _, r := range w.Rows {
			if r.Row == row {
				_, vol := hex(r.Cells["volume"])
				_, inst := hex(r.Cells["instrument"])
				return vol == filled && inst == filled
			}
		}
		return true
	}
	deadline := time.Now().Add(e.waits().Cell)
	for !done(v) && time.Now().Before(deadline) {
		if sleep(e.ctx, e.waits().Poll) != nil {
			break
		}
		v = e.View()
	}
	return v
}

// hex2 matches a byte in hex, as values are given and shown: "3F".
var hex2 = regexp.MustCompile(`^[0-9A-F]{2}$`)

// leadingHex reads the hex byte at the start of the cursor's text: a
// parameter's value, which a name can follow ("01LOWPASS").
func leadingHex(v view.View) (int, bool) {
	if v.CursorText == nil || len(*v.CursorText) < 2 {
		return 0, false
	}
	return hex((*v.CursorText)[:2])
}

// SetParam sets a parameter of the screen: hex values ("3F") numerically,
// anything else ("WAVSYNTH", "ON") by stepping until the screen shows it.
func (e *Editor) SetParam(label, value string) (view.View, error) {
	// A name is typed character by character with a picker: stepping it
	// like a value would write stray characters.
	if slices.Contains(e.layout().TextParams, label) {
		return e.View(), errorf("%s is text, which omm8 can't type yet: use m8_press (EDIT held shows the character picker)", label)
	}
	if p, ok := e.params()[label]; ok && (view.MultiCell(p.Value) || view.MultiCell(value)) {
		return e.setCells(label, value, p)
	}
	if v, err := e.MoveToParam(label); err != nil {
		return v, err
	}
	target := strings.ToUpper(strings.TrimSpace(value))
	var v view.View
	var err error
	if hex2.MatchString(target) {
		n, _ := hex(target)
		v, err = e.adjust(leadingHex, n, e.prof.Firmware.Edit.BigStep, 0xFF, twoHex)
	} else {
		v, err = e.cycleTo(label, target)
	}
	// The model was told the cursor's text: a named value can show more
	// ("01PHASER" for a cursor on 01). Record the view while the action
	// runs, so the value it shows is omm8's too.
	if err == nil && strings.TrimSpace(e.params()[label].Value) != cursorValue(v) {
		return e.Observe()
	}
	return v, err
}

// multiCellErr refuses a parameter whose value is several cells side by
// side, such as an FM synth's RATIO or LEV/FB (one per operator).
func multiCellErr(label, value string) error {
	return errorf("%s is several cells side by side (%s, such as one per FM operator A B C D), which omm8 "+
		"can't set by label yet; nothing was changed: set them with m8_press (move onto the cell, then "+
		"edit+right/left steps by 1, edit+up/down by 16)", label, quote(value))
}

// numberedName matches a named value that starts with its number in its
// list ("01LOWPASS", "02STEPS").
var numberedName = regexp.MustCompile(`^[0-9A-F]{2}\S`)

// minCutShort is the shortest text taken for a name the screen cuts short
// ("HYPERSYN" for HYPERSYNTH): a shorter prefix would match too much.
const minCutShort = 6

// nameMatches tells whether text, a named value as the screen shows it
// ("01LOWPASS", "03SQUARE SOFT", "HYPERSYN" for HYPERSYNTH cut short), is
// target. Spaces and punctuation don't count, so the manual's LOW-PASS is
// the screen's LOWPASS.
func nameMatches(text, target string) bool {
	name := text
	if numberedName.MatchString(text) {
		name = text[2:]
	}
	name, bare, tgt := letters(name), letters(text), letters(target)
	if tgt == "" {
		return text == target
	}
	return name == tgt || bare == tgt || len(name) >= minCutShort && strings.HasPrefix(tgt, name)
}

// letters keeps the letters and digits of s, in upper case.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return -1
	}, s)
}

// cycleTo steps a named value with edit+right (to the end of the list),
// then edit+left, until it reads target. A target the list doesn't have
// is an error, and the value is stepped back to what it was.
func (e *Editor) cycleTo(label, target string) (view.View, error) {
	matches := func(text string) bool { return nameMatches(text, target) }
	v, seen, found, err := e.cycle(label, "choosing "+target, matches)
	if err != nil || found {
		return v, err
	}
	listed := slices.Clone(seen)
	if !slices.ContainsFunc(listed, func(s string) bool { return !numberedName.MatchString(s) }) {
		slices.Sort(listed) // numbered names, in the order of their list
	}
	err = errorf("%s never showed %q; saw %s", label, target, strings.Join(listed, ", "))
	if len(seen) > 0 {
		was := seen[0]
		if v, _, found, berr := e.cycle(label, "putting back "+was, func(text string) bool { return text == was }); berr != nil || !found {
			return v, errorf("%v; and it could not be put back to %s", err, was)
		}
	}
	return e.View(), err
}

// cycle steps a named value with edit+right (to the end of the list),
// then edit+left, until match takes what it reads. A numbered value
// ("02STEPS") is stepped left first, all the way to 00 if need be: its
// list's names are at its start (00CHAIN LEN, 00DEFAULT), and it is then
// stepped right up to its end, which can be far more than the 40 steps
// tried for other values (a WAVSYNTH's SHAPE goes past 27). seen lists the
// values read, the first being the one it had. doing names the step for
// interference messages.
func (e *Editor) cycle(label, doing string, match func(string) bool) (v view.View, seen []string, found bool, err error) {
	shown := func() string { return strings.ToUpper(e.params()[label].Value) }
	v = e.View()
	dirs := []string{"right", "left"}
	steps := map[string]int{"right": 40, "left": 40}
	if t := shown(); numberedName.MatchString(t) {
		steps["right"] = 256 // to the end of the list, where a step changes nothing
		if !strings.HasPrefix(t, "00") {
			dirs = []string{"left", "right"}
			if n, ok := hex(t[:2]); ok { // all the way down to 00
				steps["left"] = max(n+1, 40)
			}
		}
	}
	for _, dir := range dirs {
		for range steps[dir] {
			text := shown()
			if match(text) {
				return v, seen, true, nil
			}
			if !slices.Contains(seen, text) {
				seen = append(seen, text)
			}
			if v, err = e.editPress("edit+"+dir, doing, nil); err != nil {
				return v, seen, false, err
			}
			v = e.waitFor(func(view.View) bool { return shown() != text }, e.waits().Cell)
			if shown() == text {
				break // the end of the list this way
			}
		}
	}
	// The last step's value: each step above checks only the value it
	// starts from.
	if text := shown(); match(text) {
		return v, seen, true, nil
	} else if !slices.Contains(seen, text) {
		seen = append(seen, text)
	}
	return v, seen, false, nil
}

// setFX sets effect slot 1-3 of a phrase or table row: a command and a hex
// value; command "" clears the slot.
func (e *Editor) setFX(row, slot int, command, value string) (view.View, error) {
	// Check the value before touching the M8, so a typo changes nothing.
	n, perr := hexArg(value)
	if command != "" && (perr != nil || n == nil) {
		return e.View(), errorf("effect value %q is not hex 00-FF", value)
	}
	col := fmt.Sprintf("fx%d", slot)
	v, err := e.MoveCursor(&row, col)
	if err != nil {
		return v, err
	}
	command = strings.ToUpper(strings.TrimSpace(command))
	text := "---"
	if v.CursorText != nil {
		text = *v.CursorText
	}
	if command == "" {
		if text != "---" {
			return e.editPress("edit+option", "clearing it", nowEmpty)
		}
		return v, nil
	}
	// From here, the slot can hold a command and the value the M8 brings
	// with it, the last used, before omm8 sets the value: a stop says so.
	cell := fmt.Sprintf("%s row %X %s", v.Kind, row, col)
	if key, ok := cellKey(v); ok {
		cell = key.Name()
	}
	carried := func(err error) error {
		if err == nil || strings.TrimSpace(text) != "---" {
			return err
		}
		return annotate(err, fmt.Sprintf("; %s may hold a command with the value the M8 brought "+
			"with it (the last used, not %02X): check it with m8_read", cell, *n))
	}
	if text == "---" {
		// EDIT inserts the last command used. When the step's instrument
		// doesn't offer it, nothing is inserted: the picker (which opens on
		// an empty cell too) chooses instead.
		if v, err = e.editPress("edit", "inserting a command", nowFilled); err != nil {
			w := e.View()
			if !IsInterference(err) || e.at == nil || w.Position() != *e.at || w.CursorText == nil ||
				strings.TrimSpace(*w.CursorText) != "---" {
				return v, carried(err)
			}
		}
	}
	if v, err = e.pickCommand(command); err != nil {
		return e.emptyAgain(v, text, err, carried)
	}
	if _, err = e.MoveCursor(&row, col+"_value"); err != nil {
		return v, carried(err)
	}
	w, err := e.adjust(cursorHex, *n, e.prof.Firmware.Edit.BigStep, 0xFF, twoHex)
	return w, carried(err)
}

// emptyAgain answers a command the picker could not choose (err) in a
// slot that showed text before omm8 pressed: an empty slot ("---") holds
// the command EDIT inserted, the last used, which the picker went back to,
// so it is cleared again (dev-write-10), unless the user is using the M8 or
// the cursor moved. carried adds the warning for a slot left so.
func (e *Editor) emptyAgain(v view.View, text string, err error, carried func(error) error) (view.View, error) {
	w := e.View()
	if strings.TrimSpace(text) != "---" || IsInterference(err) || e.at == nil || w.Position() != *e.at || isEmpty(cursorValue(w)) {
		return v, carried(err)
	}
	if c, cerr := e.editPress("edit+option", "clearing the command EDIT inserted", nowEmpty); cerr != nil {
		return c, carried(err)
	} else if !isEmpty(cursorValue(c)) {
		return c, carried(err)
	}
	return e.View(), annotate(err, "; the slot was emptied again")
}

// cellValues splits a value of several cells into the cells' values, as
// the cursor visits them: "38/00 80/00" is 38 00 80 00, "01.00" is 01 00,
// and the chord's "00> 00 04" is 00 00 04. A level and its feedback read
// without the slash between them ("8000") are two cells too.
func cellValues(value string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToUpper(value), func(r rune) bool {
		return r == ' ' || r == '/' || r == '.' || r == '>'
	}) {
		if len(w) == 4 && hex2.MatchString(w[:2]) && hex2.MatchString(w[2:]) {
			out = append(out, w[:2], w[2:])
			continue
		}
		out = append(out, w)
	}
	return out
}

// cursorAt is where the cursor starts on screen (row and column), read
// from the screen itself: on a parameter of several cells the view names
// the parameter, not the cell.
func (e *Editor) cursorAt() (row, col int, ok bool) {
	e.conn.WithScreen(func(s *raster.Screen) {
		for _, h := range s.Cursor() {
			if strings.TrimSpace(h.Text) != "" {
				row, col, ok = h.Row, h.ColStart, true
				return
			}
		}
	})
	return row, col, ok
}

// setCells sets a parameter of several hex cells side by side (an FM
// synth's LEV/FB, a HyperSynth's CHORD): value gives every cell, as the
// screen shows them ("01 00 03 07 0A 00 00"). It walks the cells left to
// right with RIGHT, setting each that differs. RATIO, with its decimal
// fine parts, is refused.
func (e *Editor) setCells(label, value string, shown view.Param) (view.View, error) {
	if strings.Contains(shown.Value, ".") {
		// FM RATIO: a coarse part and a decimal fine part, whose edit
		// presses step differently from hex cells.
		if sameDecimals(value, shown.Value) {
			return e.View(), nil
		}
		return e.View(), errorf("%s (%s) has decimal parts omm8 can't set yet: give it as it shows, or leave it out", label, quote(shown.Value))
	}
	want, have := cellValues(value), cellValues(shown.Value)
	if len(want) != len(have) {
		return e.View(), errorf("%s is %d cells (%s): give all %d, such as %s", label, len(have), quote(shown.Value),
			len(have), quote(shown.Value))
	}
	for i, w := range want {
		if !hex2.MatchString(w) {
			return e.View(), errorf("%s cell %d: %s is not a hex value", label, i+1, quote(w))
		}
		if !hex2.MatchString(have[i]) {
			return e.View(), errorf("%s shows %s: omm8 can only set cells of hex values", label, quote(shown.Value))
		}
	}
	v, err := e.MoveToParam(label)
	if err != nil {
		return v, err
	}
	key, _ := cellKey(v)
	// The cursor keeps its screen column from row to row, so it may be on
	// any of the cells: go left to the first, where the value starts.
	for range len(have) + 2 {
		row, col, ok := e.cursorAt()
		if !ok || col <= shown.Col {
			break
		}
		if v, err = e.pressUntil("left", func(view.View) bool { _, c, ok := e.cursorAt(); return ok && c != col }, e.waits().Moved); err != nil {
			return v, err
		}
		if r, _, _ := e.cursorAt(); r != row {
			return v, errorf("left of %s left its row (%s)", label, v.Summary())
		}
	}
	if _, col, ok := e.cursorAt(); !ok || col != shown.Col {
		return e.View(), errorf("could not reach the first cell of %s (%s)", label, e.View().Summary())
	}
	for i, w := range want {
		if i > 0 {
			row, col, ok := e.cursorAt()
			if !ok {
				return e.View(), errorf("lost the cursor on %s (%s)", label, e.View().Summary())
			}
			moved := func(view.View) bool { r, c, ok := e.cursorAt(); return ok && (r != row || c != col) }
			for range 2 { // presses are sometimes dropped during playback
				if v, err = e.pressUntil("right", moved, e.waits().Moved); err != nil || moved(v) {
					break
				}
			}
			if err != nil {
				return v, err
			}
			if r, _, _ := e.cursorAt(); !moved(v) || r != row {
				return v, errorf("could not reach cell %d of %s (%s)", i+1, label, v.Summary())
			}
		}
		// Compare with the cell as it is now: some cells change with
		// another (a chord number sets the chord's notes).
		n, _ := hex(w)
		if cur, ok := cursorHex(e.View()); ok && cur == n {
			continue
		}
		if v, err = e.adjust(cursorHex, n, e.prof.Firmware.Edit.BigStep, 0xFF, twoHex); err != nil {
			return v, annotate(err, fmt.Sprintf(" (cell %d of %s)", i+1, label))
		}
	}
	v, err = e.Observe()
	if err != nil {
		return v, err
	}
	after := strings.TrimSpace(v.Params[label])
	if e.model != nil {
		e.model.Wrote(key, after)
	}
	if after != strings.TrimSpace(shown.Value) {
		r := e.receiptFor(key, strings.TrimSpace(shown.Value))
		r.Before, r.After = strings.TrimSpace(shown.Value), after
	}
	if got := cellValues(after); !slices.Equal(got, want) {
		return v, errorf("%s shows %s, not %s", label, quote(after), quote(value))
	}
	return v, nil
}
