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
// differ, then deletes the ones past its end.
func (e *Editor) setName(label, name string) (view.View, error) {
	v, err := e.MoveToParam(label)
	if err != nil {
		return v, err
	}
	p := e.params()[label]
	before := strings.TrimSpace(p.Value)
	width := len(p.Value)
	if err := e.checkName(label, name, width); err != nil {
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
	// At is where the cursor is on the name: its character's index.
	at := func() int {
		if here, ok := e.cursorAny(); ok && here.row == p.Row {
			return here.col - p.Col
		}
		return -1
	}
	moveTo := func(i int) error {
		for range width + 2 {
			n := at()
			if n < 0 {
				return &Interference{"the cursor left " + label + " while omm8 was typing it: the user is using the M8; stopped"}
			}
			if n == i {
				e.placed(e.View())
				return nil
			}
			chord := "right"
			if n > i {
				chord = "left"
			}
			if _, err := e.Press(chord); err != nil {
				return err
			}
			r.presses++
		}
		return errorf("could not reach character %d of %s", i+1, label)
	}
	// shown is the name as drawn: the view under the picker is redrawn
	// once it closes, so wait for the whole name.
	shown := func() string {
		deadline := time.Now().Add(time.Second)
		s := e.params()[label].Value
		for len(s) != width && time.Now().Before(deadline) {
			if sleep(e.ctx, 20*time.Millisecond) != nil {
				break
			}
			s = e.params()[label].Value
		}
		return s
	}
	for i := range len(name) {
		if s := shown(); i < len(s) && s[i] == name[i] && (name[i] != emptyChar || i < len(nameText(s))) {
			continue
		}
		if err := moveTo(i); err != nil {
			return e.View(), err
		}
		was := shown()
		if err := e.typeChar(name[i]); err != nil {
			// Letting go wrote the character under the picker's cursor: on
			// a place that was empty, delete it again.
			if i >= len(nameText(was)) {
				if now := shown(); i < len(now) && now[i] != emptyChar && e.ctx.Err() == nil && moveTo(i) == nil {
					e.Press("edit+option")
				}
			}
			return e.View(), err
		}
		r.presses++
		// A space typed at the end of the name shows as an empty character
		// until a character follows it.
		if s := shown(); i >= len(s) || s[i] != name[i] && !(name[i] == ' ' && s[i] == emptyChar) {
			return e.View(), &Interference{label + ": omm8 typed " + quote(string(name[i])) + " but the name shows " +
				quote(s) + ": someone else edited it; stopped"}
		}
	}
	// Delete what is left past the end, from its last character back, so
	// each one deleted is the last and becomes empty. A '-' before that
	// character is a real one: only the end of a name is empty.
	s := shown()
	for i := len(nameText(s)) - 1; i >= len(name); i-- {
		if err := moveTo(i); err != nil {
			return e.View(), err
		}
		w, err := e.Press("edit+option")
		if err != nil {
			return w, err
		}
		r.presses++
		if now := shown(); i >= len(now) || now[i] != emptyChar {
			return e.View(), &Interference{label + ": deleting its character " + quote(string(s[i])) +
				" left " + quote(now) + ": someone else edited it; stopped"}
		}
	}
	return e.View(), nil
}

// cursorAny is where the cursor is, on a blank character too.
func (e *Editor) cursorAny() (place, bool) {
	var p place
	found := false
	e.conn.WithScreen(func(s *raster.Screen) {
		if hs := s.Cursor(); len(hs) > 0 {
			p, found = place{hs[0].Row, hs[0].ColStart}, true
		}
	})
	return p, found
}

// typeChar writes c over the name's character under the cursor with the
// character picker, which moves the cursor to the next character.
func (e *Editor) typeChar(c byte) error {
	cp := e.layout().CharPicker
	tr, tc := -1, -1
	for r, keys := range cp.Keys {
		if i := strings.IndexByte(keys, c); i >= 0 {
			tr, tc = r, i
		}
	}
	if tr < 0 {
		return errorf("the character picker has no %q", c)
	}
	// A lone EDIT soon after another is a double tap: let the window pass.
	if err := sleep(e.ctx, e.prof.Firmware.Edit.DoubleTap-time.Since(e.lastEditAny)); err != nil {
		return err
	}
	e.Log = append(e.Log, "edit~ (the character picker)")
	if err := e.conn.Hold(e.ctx, wire.Edit, 0); err != nil {
		return err
	}
	release := func() error {
		err := e.conn.Release(context.WithoutCancel(e.ctx))
		e.lastEditAny, e.lastEditTap = time.Now(), time.Now()
		e.Log = append(e.Log, "(EDIT let go)")
		return err
	}
	if p := e.waitFor(func(w view.View) bool { return w.Kind == "charpicker" }, time.Second); p.Kind != "charpicker" {
		_ = release()
		return errorf("the character picker did not open (%s)", p.Summary())
	}
	err := e.pickChar(cp, tr, tc)
	if rerr := release(); err == nil {
		err = rerr
	}
	if w := e.waitFor(func(w view.View) bool { return w.Kind != "charpicker" }, time.Second); w.Kind == "charpicker" && err == nil {
		err = errorf("the character picker stayed open after EDIT was let go")
	}
	if _, qerr := e.conn.WaitContentQuiet(e.ctx, 40*time.Millisecond, 400*time.Millisecond); qerr != nil && err == nil {
		err = qerr
	}
	return err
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
		for deadline := time.Now().Add(400 * time.Millisecond); ; {
			if here, ok = e.cursorAny(); ok || time.Now().After(deadline) {
				break
			}
			if err := sleep(e.ctx, 20*time.Millisecond); err != nil {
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
		if now, _ := e.cursorAny(); now == here {
			if stuck++; stuck > 2 {
				return errorf("the character picker's cursor doesn't move toward %q", cp.Keys[tr][tc])
			}
		}
	}
	return errorf("could not reach %q in the character picker", cp.Keys[tr][tc])
}
