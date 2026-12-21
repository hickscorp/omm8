package editor

import (
	"fmt"
	"path"
	"strings"

	"omm8/internal/view"
	"omm8/internal/wire"
)

// Loaded is what Load did: the song's path on the SD card, as the M8
// spells it, the project's NAME afterwards, and a note when that NAME
// isn't the file's.
type Loaded struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

// browserDepth bounds the directories Load climbs to reach the root.
const browserDepth = 32

// Load is PROJECT > LOAD of the song at file ("/SONGS/JAM.m8s"; the
// extension may be left out). It replaces the song on the M8, saved or
// not: only when the user asked for it. The M8 asks to lose the changes
// first, and omm8 answers OK. The browser doesn't say which directory it
// opens on, so omm8 climbs to the root, then goes down file's directories,
// and presses EDIT only with the cursor on file's own entry. Everything
// omm8 had seen of the old song is forgotten.
func (e *Editor) Load(file string) (Loaded, error) {
	if err := e.measured(); err != nil { // before going anywhere: loading presses EDIT
		return Loaded{}, err
	}
	ld, b, prompt := e.layout().Load, e.layout().Browser, e.layout().Prompt
	if ld.Title == "" {
		return Loaded{}, errorf("this M8's profile doesn't say how loading shows")
	}
	names := splitPath(file)
	if len(names) == 0 {
		return Loaded{}, errorf("no song in %q: give its path, such as /SONGS/JAM.m8s", file)
	}
	song := names[len(names)-1]
	if path.Ext(song) == "" {
		song += e.layout().Save.Ext
	}
	dirs := names[:len(names)-1]

	onLoad, err := e.gotoProjectItem("PROJECT", "LOAD")
	if err != nil {
		return Loaded{}, err
	}
	shows := func(text string) bool { return strings.Contains(strings.Join(e.lines(), "\n"), text) }
	cancel := func() { _ = e.pressUnchecked(wire.Option) }
	if _, _, err := e.editChecked(func(v view.View) error {
		if !sameCursor(v, onLoad) {
			return errorf("the cursor left PROJECT > LOAD (%s): nothing loaded", v.Summary())
		}
		return nil
	}); err != nil {
		return Loaded{}, err
	}
	v := e.waitFor(func(view.View) bool { return shows(ld.Ask) || shows(ld.Title) }, e.waits().SaveOpen)
	if shows(ld.Ask) {
		if _, pressed, err := e.editChecked(func(v view.View) error {
			if !shows(ld.Ask) {
				return errorf("%q went away before omm8 answered it (%s): nothing loaded", ld.Ask, v.Summary())
			}
			if cursorValue(v) != prompt.OK {
				return errorf("expected %s selected on %q: answered CANCEL, nothing loaded", prompt.OK, ld.Ask)
			}
			return nil
		}); err != nil {
			if !pressed && shows(ld.Ask) {
				cancel()
			}
			return Loaded{}, err
		}
		// The browser reads the SD card first.
		v = e.waitFor(func(view.View) bool { return shows(ld.Title) }, 2*e.waits().SaveOpen)
	}
	if !shows(ld.Title) {
		if v.Prompt != nil {
			cancel()
		}
		return Loaded{}, errorf("PROJECT > LOAD did not show %s (%s)", quote(ld.Title), v.Summary())
	}
	fail := func(err error) (Loaded, error) {
		cancel()
		return Loaded{}, annotate(err, ": nothing loaded")
	}

	// Up to the root: the directory with no "/..".
	for depth := 0; ; depth++ {
		if depth == browserDepth {
			return fail(errorf("still not at the SD card's root after %d directories up", browserDepth))
		}
		_, _, found, err := e.findEntry(b.Up)
		if err != nil {
			return fail(err)
		}
		if !found {
			break
		}
		if _, err := e.openEntry(b.Up, func(w view.View) bool { return cursorValue(w) != b.Up }); err != nil {
			return fail(err)
		}
	}
	// Down to the song's directory: each opens on "/..".
	at := []string{}
	for _, name := range dirs {
		w, seen, found, err := e.findEntry(b.DirPrefix + name)
		if err != nil {
			return fail(err)
		}
		if !found {
			return fail(errorf("no directory %s in %s (it has: %s)", name, joinPath(at), e.dirsSeen(seen)))
		}
		name = strings.TrimPrefix(cursorValue(w), b.DirPrefix) // the M8's own spelling
		if _, err := e.openEntry(b.DirPrefix+name, func(w view.View) bool { return cursorValue(w) == b.Up }); err != nil {
			return fail(err)
		}
		if cursorValue(e.View()) != b.Up {
			return fail(errorf("%s did not open (%s)", b.DirPrefix+name, e.View().Summary()))
		}
		at = append(at, name)
	}
	v, seen, found, err := e.findEntry(song)
	if err != nil {
		return fail(err)
	}
	if !found {
		return fail(errorf("no song %s in %s (it has: %s)", song, joinPath(at), songsSeen(seen, b.DirPrefix)))
	}
	// The one press that loads: the cursor is on the song's own entry,
	// read again right before the press.
	v, pressed, err := e.editChecked(func(v view.View) error {
		if !strings.EqualFold(cursorValue(v), song) {
			return errorf("the browser's cursor moved to %s, off %s (the M8 is in use?)", quote(cursorValue(v)), quote(song))
		}
		return nil
	})
	loaded := Loaded{Path: joinPath(append(at, cursorValue(v)))}
	if err != nil {
		if !pressed {
			return fail(err)
		}
		return loaded, err
	}
	if e.model != nil {
		e.model.MarkStale()
	}
	v = e.waitFor(func(view.View) bool { return !shows(ld.Title) && !e.promptOpen() }, e.waits().Loaded)
	if shows(ld.Title) || e.promptOpen() {
		return loaded, errorf("the M8 still shows %s after EDIT on %s: check the M8", v.Summary(), song)
	}
	if _, err := e.GotoProject(); err != nil {
		return loaded, err
	}
	loaded.Name = strings.TrimSpace(nameText(e.params()["NAME"].Value))
	// The NAME is saved in the song, and is the file's name unless the file
	// was renamed or saved under another NAME: a note, not an error, as
	// the song is loaded either way.
	if stem := strings.TrimSuffix(song, path.Ext(song)); !strings.EqualFold(loaded.Name, stem) {
		loaded.Note = fmt.Sprintf("the project's NAME is %s, not %s: check with m8_project that this is the song "+
			"asked for (another one loads when the player moves the browser's cursor)", quote(loaded.Name), quote(strings.ToUpper(stem)))
	}
	return loaded, nil
}

// songsSeen keeps the songs among a load browser's entries, for an error.
func songsSeen(seen []string, dirPrefix string) string {
	var out []string
	for _, s := range seen {
		if s != "" && !strings.HasPrefix(s, dirPrefix) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return "no songs"
	}
	return strings.Join(out, ", ")
}
