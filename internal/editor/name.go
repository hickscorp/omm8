package editor

import (
	"context"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// A name on screen is a row of characters, '-' for an empty one. EDIT held
// on a character opens the character picker; the arrows (EDIT still held)
// move in it, and letting go writes the character under its cursor and
// moves to the next one. edit+option deletes a character: the last one
// becomes empty, any other a space (Model:02, firmware 6.6.5).

// emptyChar is how a name shows an empty character.
const emptyChar = '-'

// checkName refuses a name the character picker can't type, before
// anything is pressed: width is the name's length on screen, 0 when not
// known yet.
func (e *Editor) checkName(label, name string, width int) error {
	keys := strings.Join(e.layout().CharPicker.Keys, "")
	if keys == "" {
		return errorf("%s is text, which omm8 can't type on this M8: use m8_press (EDIT held shows the character picker)", label)
	}
	if name == "" {
		return errorf("%s can't be emptied: give it a name", label)
	}
	if width > 0 && len(name) > width {
		return errorf("%s holds %d characters, %s has %d", label, width, quote(name), len(name))
	}
	if strings.HasSuffix(name, string(emptyChar)) || strings.HasSuffix(name, " ") {
		return errorf("%s can't end with '-' or a space: they read as empty characters", label)
	}
	for _, c := range name {
		if !strings.ContainsRune(keys, c) {
			return errorf("%s: the M8 can't type %q in a name; it types %s", label, c, quote(strings.TrimSpace(keys)+" and space"))
		}
	}
	return nil
}

// nameText is a name as shown, without its empty characters at the end.
func nameText(shown string) string { return strings.TrimRight(shown, string(emptyChar)) }

// setName types name into the text parameter label: the characters that
// differ, then deletes the ones past its end. A name that changes in a
// way omm8's presses don't explain is an *Interference.
func (e *Editor) setName(label, name string) (view.View, error) {
	v, err := e.MoveToParam(label)
	if err != nil {
		return v, err
	}
	p := e.params()[label]
	before := strings.TrimSpace(p.Value)
	f := nameField{e: e, label: label, row: p.Row, col: p.Col, width: len(p.Value)}
	if err := e.checkName(label, name, f.width); err != nil {
		return v, err
	}
	if nameText(before) == name {
		return v, nil
	}
	key := model.ProjectKey(label)
	if e.model != nil {
		e.model.Expect(key)
	}
	r := e.receiptFor(key, before)
	defer func() {
		r.After = strings.TrimSpace(e.params()[label].Value)
		if e.model != nil {
			e.model.Wrote(key, r.After)
		}
	}()
	for i := range len(name) {
		if s := f.shown(); i < len(s) && s[i] == name[i] && (name[i] != emptyChar || i < len(nameText(s))) {
			continue // already so
		}
		if err := f.moveTo(i); err != nil {
			return e.View(), err
		}
		was := f.shown()
		orig := byte(0) // an empty place has no character to go back to
		if i < len(nameText(was)) {
			orig = was[i]
		}
		if err := e.typeChar(name[i], orig); err != nil {
			// Letting go wrote the character under the picker's cursor: on
			// a place that was empty, delete it again.
			if i >= len(nameText(was)) {
				if now := f.shown(); i < len(now) && now[i] != emptyChar && e.ctx.Err() == nil && f.moveTo(i) == nil {
					e.Press("edit+option")
				}
			}
			return e.View(), err
		}
		// A space typed at the end of the name shows as an empty character
		// until a character follows it.
		if s := f.shown(); i >= len(s) || s[i] != name[i] && !(name[i] == ' ' && s[i] == emptyChar) {
			return e.View(), &Interference{label + ": omm8 typed " + quote(string(name[i])) + " but the name shows " +
				quote(s) + ": someone else edited it; stopped"}
		}
	}
	// Delete what is left past the end, from its last character back, so
	// each one deleted is the last and becomes empty. A '-' before that
	// character is a real one: only the end of a name is empty.
	s := f.shown()
	for i := len(nameText(s)) - 1; i >= len(name); i-- {
		if err := f.moveTo(i); err != nil {
			return e.View(), err
		}
		w, err := e.Press("edit+option")
		if err != nil {
			return w, err
		}
		if now := f.shown(); i >= len(now) || now[i] != emptyChar {
			return e.View(), &Interference{label + ": deleting its character " + quote(string(s[i])) +
				" left " + quote(now) + ": someone else edited it; stopped"}
		}
	}
	return e.View(), nil
}

// nameField is a text parameter being typed: its label, where its first
// character is on screen, and how many characters it holds.
type nameField struct {
	e        *Editor
	label    string
	row, col int
	width    int
}

// at is the index of the character under the cursor, or -1 when the
// cursor is not on the name.
func (f nameField) at() int {
	if here, ok := f.e.cursorAny(); ok && here.row == f.row {
		return here.col - f.col
	}
	return -1
}

// moveTo puts the cursor on character i, and records that place as the
// editor's. A cursor that leaves the name is an *Interference.
func (f nameField) moveTo(i int) error {
	for range f.width + 2 {
		n := f.at()
		if n < 0 {
			return &Interference{"the cursor left " + f.label + " while omm8 was typing it: the user is using the M8; stopped"}
		}
		if n == i {
			f.e.placed(f.e.View())
			return nil
		}
		chord := "right"
		if n > i {
			chord = "left"
		}
		if _, err := f.e.Press(chord); err != nil {
			return err
		}
	}
	return errorf("could not reach character %d of %s", i+1, f.label)
}

// shown is the name as drawn. The view under the character picker is
// redrawn once it closes, so it waits, up to a second, for the whole name.
func (f nameField) shown() string {
	deadline := time.Now().Add(f.e.waits().Picker)
	s := f.e.params()[f.label].Value
	for len(s) != f.width && time.Now().Before(deadline) {
		if sleep(f.e.ctx, f.e.waits().Poll) != nil {
			break
		}
		s = f.e.params()[f.label].Value
	}
	return s
}

// cursorAny is where the cursor is, on a blank character too.
func (e *Editor) cursorAny() (place, bool) {
	return e.cursorFound(func() (place, bool) {
		var p place
		found := false
		e.conn.WithScreen(func(s *raster.Screen) {
			if hs := s.Cursor(); len(hs) > 0 {
				p, found = place{hs[0].Row, hs[0].ColStart}, true
			}
		})
		return p, found
	})
}

// cursorFound reads the cursor with read, and when the screen shows none,
// reads again for up to the picker's wait: the cursor's animation erases
// it for a moment, and a screen drawn anew (after a picker) shows none
// until it is whole.
func (e *Editor) cursorFound(read func() (place, bool)) (place, bool) {
	p, ok := read()
	for deadline := time.Now().Add(e.waits().Picker); !ok && time.Now().Before(deadline); p, ok = read() {
		if sleep(e.ctx, e.waits().Poll) != nil {
			break
		}
	}
	return p, ok
}

// charKey is where c is among the character picker's keys.
func charKey(cp profile.CharPicker, c byte) (row, col int, ok bool) {
	row, col = -1, -1
	for r, keys := range cp.Keys {
		if i := strings.IndexByte(keys, c); i >= 0 {
			row, col = r, i
		}
	}
	return row, col, row >= 0
}

// typeChar writes c over the name's character under the cursor with the
// character picker, which moves the cursor to the next character. orig is
// the character that was there, 0 for an empty place: when the picker
// can't reach c, it goes back to orig before letting go, which writes the
// character under its cursor.
func (e *Editor) typeChar(c, orig byte) error {
	cp := e.layout().CharPicker
	tr, tc, ok := charKey(cp, c)
	if !ok {
		return errorf("the character picker has no %q", c)
	}
	if err := e.holdEdit("the character picker"); err != nil {
		return err
	}
	if p := e.waitFor(func(w view.View) bool { return w.Kind == "charpicker" }, e.waits().Picker); p.Kind != "charpicker" {
		_ = e.releaseEdit()
		return errorf("the character picker did not open (%s)", p.Summary())
	}
	err := e.pickChar(cp, tr, tc)
	if br, bc, ok := charKey(cp, orig); err != nil && ok {
		e.pickCharBack(cp, br, bc)
	}
	if rerr := e.releaseEdit(); err == nil {
		err = rerr
	}
	if w := e.waitFor(func(w view.View) bool { return w.Kind != "charpicker" }, e.waits().Picker); w.Kind == "charpicker" && err == nil {
		err = errorf("the character picker stayed open after EDIT was let go")
	}
	if qerr := e.settle(); qerr != nil && err == nil {
		err = qerr
	}
	return err
}

// pickCharBack moves the open character picker back to row tr, column tc
// of its keys, the character that was there, before EDIT is let go. It
// runs even when the call was cancelled, for a few seconds at most; the
// name read afterwards says whether it got there.
func (e *Editor) pickCharBack(cp profile.CharPicker, tr, tc int) {
	ctx := e.ctx
	defer func() { e.ctx = ctx }()
	var cancel context.CancelFunc
	e.ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), e.waits().PickerBack)
	defer cancel()
	if e.View().Kind == "charpicker" {
		_ = e.pickChar(cp, tr, tc)
	}
}

// pickChar moves the open character picker's cursor to row tr, column tc
// of its keys, rows first.
func (e *Editor) pickChar(cp profile.CharPicker, tr, tc int) error {
	if !strings.Contains(strings.Join(e.lines(), "\n"), cp.KeysLayout) {
		return errorf("the character picker shows another layout than %s: switch it back on the M8", cp.KeysLayout)
	}
	stuck := 0
	for range 30 {
		// The cursor can be caught between two draws: wait for it.
		var here place
		ok := false
		for deadline := time.Now().Add(e.waits().Known); ; {
			if here, ok = e.cursorAny(); ok || time.Now().After(deadline) {
				break
			}
			if err := sleep(e.ctx, e.waits().Poll); err != nil {
				return err
			}
		}
		if !ok {
			return errorf("the character picker's cursor is not on screen")
		}
		r, c := here.row-cp.FirstRow, (here.col-cp.FirstCol)/cp.Stride
		if r == tr && c == tc {
			return nil
		}
		dir := wire.Right
		switch {
		case r < tr:
			dir = wire.Down
		case r > tr:
			dir = wire.Up
		case c > tc:
			dir = wire.Left
		}
		if err := e.heldPress(dir, 1); err != nil {
			return err
		}
		if now, _ := e.cursorAny(); now != here {
			stuck = 0 // only presses dropped in a row mean it can't move
		} else if stuck++; stuck > 2 {
			return errorf("the character picker's cursor doesn't move toward %q", cp.Keys[tr][tc])
		}
	}
	return errorf("could not reach %q in the character picker", cp.Keys[tr][tc])
}
