package vm8

import (
	"path"
	"slices"
	"strings"

	"omm8/internal/wire"
)

// The SD card's file browsers, as seen on a Model:02 with firmware 6.6.5.
//
// PROJECT > SAVE opens a browser on the directory it was last in. Its
// first entry is "SAVE TO " and that directory, which saves there under
// the project's name; then "/.." (but at the root), the subdirectories,
// and "(CREATE DIRECTORY)". A song of that name already there is
// overwritten only after OK on a prompt.
//
// PROJECT > LOAD asks "LOSE CHANGES TO CURRENT SONG?" first, then opens a
// browser titled "LOAD PROJECT" on the directory it was last in, without
// saying which: "/.." (but at the root), the subdirectories, then the
// songs. LEFT and RIGHT go to the first and last entry. EDIT on a song
// loads it.
//
// In both, EDIT on "/.." goes up with the cursor on the directory left,
// EDIT on a subdirectory enters it with the cursor on the first entry,
// and OPTION leaves, back on the project view.

// The file screens (saving, loading): none, a browser, or a question.
const (
	saveNone = iota
	saveBrowsing
	saveAsking
)

// files is where the browsers are: the directory each shows (the last
// one it showed, as on the M8) and the entry under its cursor. The card
// itself is Songs and Dirs.
type files struct {
	saveDir, loadDir string // the directory each browser shows
	saveAt, loadAt   int    // the entry under each browser's cursor
	loadCancel       bool   // the load question's cursor is on CANCEL
}

// dirsIn lists the subdirectories of dir, sorted.
func (m *M8) dirsIn(dir string) []string {
	set := map[string]bool{}
	add := func(p string) {
		for p != "/" && p != "." {
			if parent := path.Dir(p); parent == dir {
				set[path.Base(p)] = true
				return
			} else {
				p = parent
			}
		}
	}
	for p := range m.Songs {
		add(path.Dir(p))
	}
	for p := range m.Dirs {
		add(p)
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// songsIn lists the songs of dir, as the browser shows them (upper case).
func (m *M8) songsIn(dir string) []string {
	var out []string
	for p := range m.Songs {
		if path.Dir(p) == dir {
			out = append(out, strings.ToUpper(path.Base(p)))
		}
	}
	slices.Sort(out)
	return out
}

// saveEntries are the save browser's entries.
func (m *M8) saveEntries() []string {
	b := m.lay.Browser
	out := []string{m.lay.Save.Here + m.saveDir}
	if m.saveDir != "/" {
		out = append(out, b.Up)
	}
	for _, d := range m.dirsIn(m.saveDir) {
		out = append(out, b.DirPrefix+d)
	}
	return append(out, "(CREATE DIRECTORY)")
}

// loadEntries are the load browser's entries.
func (m *M8) loadEntries() []string {
	b := m.lay.Browser
	var out []string
	if m.loadDir != "/" {
		out = append(out, b.Up)
	}
	for _, d := range m.dirsIn(m.loadDir) {
		out = append(out, b.DirPrefix+d)
	}
	return append(out, m.songsIn(m.loadDir)...)
}

// browse is EDIT on a browser's entry that is "/.." or a subdirectory:
// it moves dir and at, and tells whether entry was one.
func (m *M8) browse(entry string, dir *string, at *int, entries func() []string) bool {
	b := m.lay.Browser
	switch {
	case entry == b.Up:
		left := b.DirPrefix + path.Base(*dir)
		*dir = path.Dir(*dir)
		*at = max(0, slices.Index(entries(), left))
		return true
	case strings.HasPrefix(entry, b.DirPrefix) && slices.Contains(m.dirsIn(*dir), strings.TrimPrefix(entry, b.DirPrefix)):
		*dir = path.Join(*dir, strings.TrimPrefix(entry, b.DirPrefix))
		*at = 0
		return true
	}
	return false
}

// fileKey handles a press while a file screen shows, and tells whether
// one did. editTap is a lone EDIT let go.
func (m *M8) fileKey(down wire.Buttons, editTap bool) bool {
	switch {
	case m.saving != saveNone:
		m.saveKey(down, editTap)
	case m.loading != saveNone:
		m.loadKey(down, editTap)
	default:
		return false
	}
	return true
}

// saveKey is a press on the save screens.
func (m *M8) saveKey(down wire.Buttons, editTap bool) {
	entries := m.saveEntries()
	switch {
	case down == wire.Option:
		m.saving = saveNone
	case m.saving == saveAsking:
		if editTap {
			m.Saves++
			m.saving = saveNone
		}
	case down == wire.Up:
		m.saveAt = max(0, m.saveAt-1)
	case down == wire.Down:
		m.saveAt = min(len(entries)-1, m.saveAt+1)
	case editTap && m.saveAt == 0:
		p := path.Join(m.saveDir, m.songName()+m.lay.Save.Ext)
		if m.Songs[p] {
			m.saving = saveAsking
			return
		}
		m.Songs[p], m.saving = true, saveNone
	case editTap:
		m.browse(entries[m.saveAt], &m.saveDir, &m.saveAt, m.saveEntries)
	}
}

// loadKey is a press on the load screens.
func (m *M8) loadKey(down wire.Buttons, editTap bool) {
	if m.loading == saveAsking {
		switch {
		case down == wire.Option:
			m.loading = saveNone
		case down == wire.Left || down == wire.Right:
			m.loadCancel = !m.loadCancel
		case editTap && m.loadCancel:
			m.loading = saveNone
		case editTap:
			m.loading, m.loadAt = saveBrowsing, 0
		}
		return
	}
	entries := m.loadEntries()
	last := max(0, len(entries)-1)
	switch {
	case down == wire.Option:
		m.loading = saveNone
	case down == wire.Up:
		m.loadAt = max(0, m.loadAt-1)
	case down == wire.Down:
		m.loadAt = min(last, m.loadAt+1)
	case down == wire.Left:
		m.loadAt = 0
	case down == wire.Right:
		m.loadAt = last
	case editTap && len(entries) > 0:
		entry := entries[m.loadAt]
		if m.browse(entry, &m.loadDir, &m.loadAt, m.loadEntries) {
			return
		}
		for p := range m.Songs {
			if path.Dir(p) == m.loadDir && strings.EqualFold(path.Base(p), entry) {
				m.Loads = append(m.Loads, p)
				name := strings.ToUpper(strings.TrimSuffix(path.Base(p), path.Ext(p)))
				m.Project.Name = [12]byte{}
				copy(m.Project.Name[:], name)
				m.loading, m.kind = saveNone, "song"
				return
			}
		}
	}
}

// loadTap opens the load question: a lone EDIT on PROJECT > LOAD. It
// tells whether it did.
func (m *M8) loadTap() bool {
	if m.kind != "project" || projectCells[m.projRow][m.projCol] != "load" {
		return false
	}
	m.loading, m.loadCancel = saveAsking, false
	return true
}

// drawFiles draws the file screens, and returns the cursor: the question
// with the cursor on OK or CANCEL, or a browser from row 5, scrolled to
// keep the cursor among the 16 rows it shows.
func (m *M8) drawFiles(put putFunc) (curRow, curCol, curW int) {
	prompt := m.lay.Prompt
	ask := func(question string, cancel bool) (int, int, int) {
		put(10, 2, question, accent, black)
		put(12, 2, prompt.OK+" "+prompt.Cancel, white, black)
		if cancel {
			return 12, 3 + len(prompt.OK), len(prompt.Cancel)
		}
		return 12, 2, len(prompt.OK)
	}
	list := func(title string, entries []string, at int) (int, int, int) {
		put(3, 1, title, accent, black)
		first := max(0, at-15)
		for i := first; i < len(entries) && i < first+16; i++ {
			put(5+i-first, 1, entries[i], white, black)
		}
		if len(entries) == 0 {
			return 5, 1, 0
		}
		return 5 + at - first, 1, len(entries[at])
	}
	switch {
	case m.saving == saveAsking:
		return ask(m.lay.Save.Overwrite, false)
	case m.saving == saveBrowsing:
		return list(m.lay.Save.Title, m.saveEntries(), m.saveAt)
	case m.loading == saveAsking:
		return ask(m.lay.Load.Ask, m.loadCancel)
	default:
		return list(m.lay.Load.Title, m.loadEntries(), m.loadAt)
	}
}

// BrowserEntry is the entry under the cursor of the file browser shown,
// "" when none shows. For hooks (AfterPress), which hold the lock.
func (m *M8) BrowserEntry() string {
	var entries []string
	at := 0
	switch {
	case m.saving == saveBrowsing:
		entries, at = m.saveEntries(), m.saveAt
	case m.loading == saveBrowsing:
		entries, at = m.loadEntries(), m.loadAt
	}
	if at < 0 || at >= len(entries) {
		return ""
	}
	return entries[at]
}
