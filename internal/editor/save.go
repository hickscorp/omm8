package editor

import (
	"strings"

	"omm8/internal/view"
	"omm8/internal/wire"
)

// Saved is what Save did: the song's path on the SD card, and whether a
// song was there already and saved over.
type Saved struct {
	Path      string `json:"path"`
	Overwrote bool   `json:"overwrote"`
}

// Save is PROJECT > SAVE under the project's NAME, into dir ("/SONGS"):
// the browser goes there from wherever it opens, through directories that
// exist. A song of that name there already is saved over only with
// overwrite: otherwise the M8's question is cancelled and nothing is
// saved.
func (e *Editor) Save(dir string, overwrite bool) (Saved, error) {
	if err := e.measured(); err != nil { // before going anywhere: saving presses EDIT
		return Saved{}, err
	}
	sv := e.layout().Save
	if sv.Title == "" {
		return Saved{}, errorf("this M8's profile doesn't say how saving shows")
	}
	onSave, err := e.gotoProjectItem("PROJECT", "SAVE")
	if err != nil {
		return Saved{}, err
	}
	name := strings.TrimSpace(nameText(e.params()["NAME"].Value))
	if name == "" {
		return Saved{}, errorf("the project has no NAME to save under: set one with m8_project")
	}
	shows := func(text string) func(view.View) bool {
		return func(view.View) bool { return strings.Contains(strings.Join(e.lines(), "\n"), text) }
	}
	// pressUnchecked keeps two EDITs in a row out of the double-tap window.
	edit := func() error { return e.pressUnchecked(wire.Edit) }
	cancel := func() { _ = e.pressUnchecked(wire.Option) }
	// During playback the M8 drops presses, the EDIT on SAVE among them:
	// press again while the cursor is still on SAVE, twice at most. Not
	// once the screen has changed, where a late EDIT would save unchecked;
	// and only after waiting for the browser twice as long as it takes to
	// show, so that a slow one (a full SD card) isn't taken for a drop.
	stillOnSave := func(v view.View) bool {
		return v.Kind == "project" && v.Prompt == nil && v.CursorRow != nil && onSave.CursorRow != nil &&
			*v.CursorRow == *onSave.CursorRow && cursorValue(v) == cursorValue(onSave)
	}
	var v view.View
	for try := 0; try < 3; try++ {
		if err := edit(); err != nil {
			return Saved{}, err
		}
		opened := func(w view.View) bool { return shows(sv.Title)(w) || !stillOnSave(w) }
		if v = e.waitFor(opened, 2*e.waits().SaveOpen); opened(v) {
			break
		}
	}
	if !shows(sv.Title)(v) {
		return Saved{}, errorf("PROJECT > SAVE did not show %s (%s)", quote(sv.Title), v.Summary())
	}
	if v, err = e.saveBrowseTo(dir); err != nil {
		cancel()
		return Saved{}, annotate(err, ": nothing saved")
	}
	here := cursorValue(v)
	offered, ok := strings.CutPrefix(here, sv.Here)
	if !ok {
		cancel()
		return Saved{}, errorf("the save browser's cursor is on %s, not on %s: nothing saved", quote(here), quote(sv.Here+dir))
	}
	if !samePath(offered, dir) {
		cancel()
		return Saved{}, errorf("the save browser is on %s, not %s: nothing saved", offered, dir)
	}
	saved := Saved{Path: strings.TrimRight(offered, "/") + "/" + name + sv.Ext}
	if err := edit(); err != nil {
		return saved, err
	}
	// The M8 asks before saving over a song, or saves and goes back to the
	// project view.
	v = e.waitFor(func(w view.View) bool { return w.Prompt != nil || w.Kind == "project" }, e.waits().Saved)
	if v.Prompt != nil {
		if !strings.Contains(*v.Prompt, sv.Overwrite) {
			cancel()
			return saved, errorf("the M8 asked %q: answered CANCEL, nothing saved", *v.Prompt)
		}
		if !overwrite {
			cancel()
			return saved, errorf("%s is on the SD card already: nothing saved. Save under another NAME, or pass "+
				"overwrite: true if the user asked to replace it", saved.Path)
		}
		if cursorValue(v) != e.layout().Prompt.OK {
			cancel()
			return saved, errorf("expected %s selected on %q: answered CANCEL, nothing saved", e.layout().Prompt.OK, *v.Prompt)
		}
		if err := edit(); err != nil {
			return saved, err
		}
		saved.Overwrote = true
		v = e.waitFor(func(w view.View) bool { return w.Prompt == nil && w.Kind == "project" }, e.waits().Saved)
	}
	if v.Kind != "project" {
		return saved, errorf("after saving, the M8 shows %s, not the project view: check the SD card", v.Summary())
	}
	return saved, nil
}
