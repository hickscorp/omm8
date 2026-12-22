package editor

import (
	"path"
	"slices"
	"strings"

	"omm8/internal/view"
	"omm8/internal/wire"
)

// The SD card's file browsers (PROJECT > SAVE and LOAD) list one entry per
// row. They are no view omm8 reads cells from: the editor finds its way by
// the text under the cursor after each press, and never assumes which
// directories a card has or in what order the M8 lists them.

// browserLimit bounds the presses spent looking for an entry in one
// direction: more than a directory of songs holds.
const browserLimit = 512

// splitPath splits an absolute path into its names: "/SONGS/OLD" is
// SONGS, OLD; "/" is none.
func splitPath(p string) []string {
	p = path.Clean("/" + strings.TrimSpace(p))
	if p == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(p, "/"), "/")
}

// joinPath is splitPath's inverse.
func joinPath(names []string) string { return "/" + strings.Join(names, "/") }

// samePath compares paths the way the SD card does: without case.
func samePath(a, b string) bool { return strings.EqualFold(path.Clean("/"+a), path.Clean("/"+b)) }

// findEntry moves the browser's cursor onto the entry want (without case),
// down from where it is, then up. An entry that doesn't change after two
// presses is the end of the list in that direction. seen lists the
// entries passed, for the error when want isn't there.
func (e *Editor) findEntry(want string) (v view.View, seen []string, found bool, err error) {
	v = e.View()
	for _, chord := range []string{"down", "up"} {
		stuck := 0
		for range browserLimit {
			at := cursorValue(v)
			if strings.EqualFold(at, want) {
				return v, seen, true, nil
			}
			if !slices.Contains(seen, at) {
				seen = append(seen, at)
			}
			if v, err = e.Press(chord); err != nil {
				return v, seen, false, err
			}
			if cursorValue(v) != at {
				stuck = 0
			} else if stuck++; stuck == 2 {
				break
			}
		}
	}
	return v, seen, false, nil
}

// openEntry presses EDIT on the entry under the cursor, which must be
// want, and waits for the browser to show done.
func (e *Editor) openEntry(want string, done func(view.View) bool) (view.View, error) {
	v, _, err := e.editChecked(func(v view.View) error {
		if !strings.EqualFold(cursorValue(v), want) {
			return errorf("the browser's cursor is on %s, not %s", quote(cursorValue(v)), quote(want))
		}
		return nil
	})
	if err != nil {
		return v, err
	}
	return e.waitFor(done, e.waits().SaveOpen), nil
}

// sameCursor tells whether v's cursor is where at's was, on the same
// text, with no prompt open: still on the item an EDIT is meant for.
func sameCursor(v, at view.View) bool {
	return v.Kind == at.Kind && v.Prompt == nil && v.CursorRow != nil && at.CursorRow != nil &&
		*v.CursorRow == *at.CursorRow && cursorValue(v) == cursorValue(at)
}

// editChecked presses EDIT once, without the safety guard, when check
// passes on the screen read just before the press. The double-tap window
// is waited out before that read, not after it: a player's move during
// the wait would send the EDIT to another entry (another song loaded).
// It tells whether EDIT was pressed: not when check fails, with check's
// error.
func (e *Editor) editChecked(check func(view.View) error) (v view.View, pressed bool, err error) {
	if err := e.waitDoubleTap(wire.Edit); err != nil {
		return e.View(), false, err
	}
	v = e.View()
	if err := check(v); err != nil {
		return v, false, err
	}
	return v, true, e.pressUnchecked(wire.Edit)
}

// dirsSeen keeps the directories among a browser's entries, without
// their prefix, for an error.
func (e *Editor) dirsSeen(seen []string) string {
	b := e.layout().Browser
	var out []string
	for _, s := range seen {
		if s != b.Up && strings.HasPrefix(s, b.DirPrefix) {
			out = append(out, strings.TrimPrefix(s, b.DirPrefix))
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

// saveHere is the directory the save browser is in, from its first entry
// ("SAVE TO /SONGS"); false when no row shows it.
func (e *Editor) saveHere() (string, bool) {
	sv := e.layout().Save
	for _, l := range e.lines() {
		if dir, ok := strings.CutPrefix(strings.TrimSpace(l), sv.Here); ok && strings.HasPrefix(dir, "/") {
			return dir, true
		}
	}
	return "", false
}

// saveBrowseTo walks the save browser from the directory it shows to dir,
// up through "/.." and down through subdirectories, and leaves the cursor
// on the entry that saves there. It creates no directory: one that isn't
// there is an error.
func (e *Editor) saveBrowseTo(dir string) (view.View, error) {
	sv, b := e.layout().Save, e.layout().Browser
	// The browser's title shows before its entries, later still while the
	// song plays: a save then found "SAVE TO" with no directory yet.
	e.waitFor(func(view.View) bool { _, ok := e.saveHere(); return ok }, 2*e.waits().SaveOpen)
	here, ok := e.saveHere()
	if !ok {
		return e.View(), errorf("the save browser doesn't show its directory (%s)", e.View().Summary())
	}
	cur, want := splitPath(here), splitPath(dir)
	common := 0
	for common < len(cur) && common < len(want) && strings.EqualFold(cur[common], want[common]) {
		common++
	}
	for len(cur) > common {
		parent := joinPath(cur[:len(cur)-1])
		if _, _, found, err := e.findEntry(b.Up); err != nil || !found {
			return e.View(), orErr(err, errorf("no %s in the save browser at %s", b.Up, joinPath(cur)))
		}
		if _, err := e.openEntry(b.Up, func(view.View) bool { h, ok := e.saveHere(); return ok && samePath(h, parent) }); err != nil {
			return e.View(), err
		}
		if h, _ := e.saveHere(); !samePath(h, parent) {
			return e.View(), errorf("%s in %s did not go up to %s (shows %s)", b.Up, joinPath(cur), parent, quote(h))
		}
		cur = cur[:len(cur)-1]
	}
	for _, name := range want[common:] {
		into := joinPath(append(slices.Clone(cur), name))
		_, seen, found, err := e.findEntry(b.DirPrefix + name)
		if err != nil {
			return e.View(), err
		}
		if !found {
			return e.View(), errorf("no directory %s in %s (it has: %s): omm8 creates none, make it on the M8 first",
				name, joinPath(cur), e.dirsSeen(seen))
		}
		if _, err := e.openEntry(b.DirPrefix+name, func(view.View) bool { h, ok := e.saveHere(); return ok && samePath(h, into) }); err != nil {
			return e.View(), err
		}
		h, _ := e.saveHere()
		if !samePath(h, into) {
			return e.View(), errorf("%s did not open %s (shows %s)", b.DirPrefix+name, into, quote(h))
		}
		cur = splitPath(h) // the M8's own spelling
	}
	v, _, found, err := e.findEntry(sv.Here + joinPath(cur))
	if err != nil {
		return v, err
	}
	if !found {
		return v, errorf("no %s entry in the save browser (%s)", quote(sv.Here+joinPath(cur)), v.Summary())
	}
	return v, nil
}

// orErr is err, or else alt.
func orErr(err, alt error) error {
	if err != nil {
		return err
	}
	return alt
}
