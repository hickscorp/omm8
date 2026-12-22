// Package model is what omm8 knows about the project, kept up to date from
// the screen.
//
// The M8 does not report button presses, but it draws every change,
// whoever made it. The observer reads each settled screen and records what
// it shows: the model is a set of snapshots (cell -> value, when it was
// seen), never a replay of events, so the order in which edits arrive
// cannot corrupt it. A newer observation of a cell replaces the older one.
//
// Each change is attributed:
//   - "omm8" when the cell is one the editor said it would edit (or in the
//     same row or instrument: inserting a command also writes its value),
//     or one omm8's MIDI moved since it was last seen (Moved);
//   - "user" otherwise. Values only change through edits, so a change to a
//     cell omm8 was not editing is the user's, even during an omm8 action.
//     Cursor and view moves count as the user's only when omm8 has not
//     pressed anything for a moment.
//
// What the model has not seen is unknown. What it saw before something that
// can change cells off screen (a prompt: new or loaded project, clearing
// unused items...; an unknown view: the file browser) is marked stale.
package model

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"omm8/internal/profile"
	"omm8/internal/view"
)

// Kinds of cells.
const (
	Song       = "song"
	Chain      = "chain"
	Phrase     = "phrase"
	Table      = "table"
	Groove     = "groove"
	Mods       = "inst. mods"
	Instrument = "instrument"
	Mixer      = "mixer"
	Effects    = "effect settings"
	Scale      = "scale"
	Pool       = "instrument pool"
	Project    = "project"
)

// Key names one cell: a song cell (Row, Track), a grid cell of a chain,
// phrase or table (Number, Row, Column), or an instrument parameter
// (Number, Column), or a mixer or project setting (Column).
type Key struct {
	Kind   string
	Number int
	Row    int
	Track  int
	Column string
}

// SongKey is the song cell at a song row and track (1-8).
func SongKey(row, track int) Key { return Key{Kind: Song, Row: row, Track: track} }

// GridKey is a cell of chain, phrase or table number.
func GridKey(kind string, number, row int, column string) Key {
	return Key{Kind: kind, Number: number, Row: row, Column: column}
}

// MixerKey is a parameter of the mixer.
func MixerKey(label string) Key { return Key{Kind: Mixer, Column: label} }

// EffectsKey is a value of the effect settings ("DELAY FEEDBACK").
func EffectsKey(label string) Key { return Key{Kind: Effects, Column: label} }

// ScaleKey is a value of a scale ("C EN"). The scale editor's KEY is no
// scale's own: it is the project's key, which every scale shows (manual
// p. 28), so it is ProjectKey(ProjectKeyLabel).
func ScaleKey(number int, label string) Key {
	if label == ProjectKeyLabel {
		return ProjectKey(label)
	}
	return Key{Kind: Scale, Number: number, Column: label}
}

// ProjectKeyLabel is the label of the project's key on the scale editor.
// The project view shows the key in its SCALE too (ProjectScaleLabel):
// SCALE 02 became 12 when KEY went from C to C# (6.6.5).
const (
	ProjectKeyLabel   = "KEY"
	ProjectScaleLabel = "SCALE"
)

// IsEQ tells whether a view kind is an EQ editor ("mix eq", "delay
// eq"), whose values are kept like the mixer's.
func IsEQ(kind string) bool { return strings.HasSuffix(kind, " eq") }

// PoolKey is a cell of the instrument pool: an instrument's NAME, DRY,
// MX, DE, RV or EQ there.
func PoolKey(instrument int, column string) Key {
	return Key{Kind: Pool, Number: instrument, Column: column}
}

// ProjectKey is a setting of the project view ("TEMPO").
func ProjectKey(label string) Key { return Key{Kind: Project, Column: label} }

// InstrumentKey is a parameter of an instrument.
func InstrumentKey(number int, label string) Key {
	return Key{Kind: Instrument, Number: number, Column: label}
}

// ModsKey is a parameter of an instrument's modulators ("MOD1 DEST").
func ModsKey(number int, label string) Key {
	return Key{Kind: Mods, Number: number, Column: label}
}

// Name is how people and agents read a key: "phrase 0A row 3 note".
func (k Key) Name() string {
	switch k.Kind {
	case Song:
		return fmt.Sprintf("song row %02X track %d", k.Row, k.Track)
	case Instrument:
		return fmt.Sprintf("instrument %02X %s", k.Number, k.Column)
	case Mods:
		return fmt.Sprintf("instrument %02X mods %s", k.Number, k.Column)
	case Mixer:
		return "mixer " + k.Column
	case Effects:
		return "effects " + k.Column
	case Scale:
		return fmt.Sprintf("scale %02X %s", k.Number, k.Column)
	case Pool:
		return fmt.Sprintf("pool %02X %s", k.Number, k.Column)
	case Project:
		return "project " + k.Column
	}
	if IsEQ(k.Kind) {
		return k.Kind + " " + k.Column // "mix eq LOW GAIN"
	}
	return fmt.Sprintf("%s %02X row %X %s", k.Kind, k.Number, k.Row, k.Column)
}

// group is what an edit of k may also change: its row, its instrument, or
// the mixer, the project.
func (k Key) group() Key {
	switch k.Kind {
	case Instrument, Mods, Mixer, Effects, Scale, Pool, Project:
		return Key{Kind: k.Kind, Number: k.Number}
	case Song:
		return k
	}
	return Key{Kind: k.Kind, Number: k.Number, Row: k.Row}
}

// Normalize turns screen text into a stored value: "" for empty cells
// ("--", "---").
func Normalize(text string) string {
	t := strings.TrimSpace(text)
	if strings.Trim(t, "-") == "" {
		return ""
	}
	return t
}

// value is screen text as the model keeps it for k: song and grid cells
// as Normalize has them ("" when empty), other values trimmed ("--" stays:
// a scale's note that is off).
func (k Key) value(text string) string {
	switch k.Kind {
	case Song, Chain, Phrase, Table, Groove:
		return Normalize(text)
	}
	return strings.TrimSpace(text)
}

// twin is the other key of a value two views show: a column of the
// instrument pool and the instrument's own parameter (DRY, MFX...), or the
// project's key and its SCALE, which shows the key in its own way (same is
// false: a write of one tells no value of the other). The caller holds the
// lock.
func (m *Model) twin(k Key) (t Key, same, ok bool) {
	if k.Kind == Project {
		switch k.Column {
		case ProjectKeyLabel:
			return ProjectKey(ProjectScaleLabel), false, true
		case ProjectScaleLabel:
			return ProjectKey(ProjectKeyLabel), false, true
		}
	}
	switch k.Kind {
	case Pool:
		if l, ok := m.poolInst[k.Column]; ok {
			return InstrumentKey(k.Number, l), true, true
		}
	case Instrument:
		for c, l := range m.poolInst {
			if l == k.Column {
				return PoolKey(k.Number, c), true, true
			}
		}
	}
	return Key{}, false, false
}

// Change is a cell seen with a new value.
// Entries are kept in order by seq, which ChangesSince and ChangesAfter use
// as a bookmark.
type Change struct {
	At     time.Time
	Cell   string
	Before string
	After  string
	Source string // "omm8" or "user"
	seq    int
}

// Report is a change for an agent, with its age in seconds.
func (c Change) Report(now time.Time) map[string]any {
	return map[string]any{
		"cell": c.Cell, "before": c.Before, "after": c.After, "source": c.Source,
		"ago_s": math.Round(now.Sub(c.At).Seconds()*10) / 10,
	}
}

// Entry is a cell's value and when it was seen.
type Entry struct {
	Value string
	Seen  time.Time
}

// UI is where the M8 is: view, cursor, playback, prompt.
type UI struct {
	Kind         string
	Number       *int
	CursorRow    *int
	CursorColumn *string
	CursorText   *string
	Playing      []int
	SongPlayRows map[int]int
	// SongCued is the song row cued on each track in live mode, until the
	// cue starts: its marker blinks beside the playing one (cueMarks).
	SongCued   map[int]int
	PlayRow    *int
	NowPlaying map[int]string
	// Held are the notes of NowPlaying that a keyjazz omm8 played left
	// shown: they no longer sound (HoldNotes).
	Held    map[int]string
	Prompt  *string
	Message string
	Seen    time.Time
	// Live tells whether the last song view seen was in live mode (titled
	// LIVE): nil until a song view is seen. Live mode lasts while other
	// views show, until SHIFT+LEFT in the song view ends it.
	Live *bool
}

// Model is the project as omm8 has seen it. It is safe for concurrent use.
type Model struct {
	mu       sync.Mutex
	now      func() time.Time
	formats  map[string]*regexp.Regexp
	columns  map[string][]string // grid columns in order, by kind
	gridRows int                 // rows a whole grid view shows (the layout's GridRows)
	placed   map[string][]string // the names of the placed views' cells, by kind (the layout's Placed)
	project  []string            // the project's settings (the layout's Project)
	first    string              // what an instrument draws first (the layout's InstrumentFirst)
	poolInst map[string]string   // the instrument parameter of each pool column (the layout's Lists[Pool].Instrument)
	layout   *profile.Layout     // for the placed views' formats (PlacedDrawn)

	cells       map[Key]Entry
	ui          UI
	changes     []Change
	staleBefore time.Time
	userActive  time.Time
	userWhat    string
	targets     map[Key]time.Time // cells the editor is editing, until when (forever while it runs)
	windows     map[Key]time.Time // cells a sweep moves (ExpectFor), until when: apart, so no action shortens them
	moved       map[Key]time.Time // cells omm8's MIDI moved (Moved), when its last move of each ended
	setUp       map[int]bool      // instruments omm8 set up (SetUp)
	rawUntil    time.Time         // raw presses can edit any cell: omm8's until then
	written     map[Key]string    // values omm8 wrote, until seen again
	seq         int
	marks       map[string]int    // per reader: the last seq ChangesSince returned
	songView    SongView          // the last song view seen
	unplayed    map[Key]*unplayed // chains omm8 put in the song, until played (WroteChain)
	cues        map[int]cue       // each track's cued song row in live mode, while its marker blinks (cueMarks)
	shared      map[Key]Entry     // a chain's or phrase's shared mark ("^" or ""), by Key{Kind, Number}, as last seen
	noteHolds   map[int]noteHold  // MIDI notes omm8 sent, by track, until the track display shows them (ExpectNote)
	unsure      map[Key]string    // project values a screen still being drawn showed, until another reading agrees (ObserveDrawing)
}

// noteHold is a MIDI note omm8 sent to a track: the note the track display
// shows there next, other than before, until until, is held.
type noteHold struct {
	before string
	until  time.Time
}

// SongView is where the tracks played when a song view last showed.
type SongView struct {
	// Rows is each playing track's song row, for the markers on screen.
	Rows map[int]int
	// Playing are the tracks with a play marker on screen.
	Playing []int
	Seen    time.Time
}

// unplayed is a chain omm8 put in a song cell, and what its track played
// since (WroteChain).
type unplayed struct {
	chain  string
	last   int   // the track's play row last seen, -1 unknown
	rows   []int // the rows the track was seen playing since
	passes int   // times through them: 1, then one more per jump back
	seen   bool  // a song view showed since
}

// anyValue is a value omm8 wrote whose text it can't tell (Wrote): the
// next change seen of the cell is omm8's.
const anyValue = "\x00any"

// maxChanges bounds the changes kept.
const maxChanges = 500

// forever is a target's expiry while its action runs.
var forever = time.Unix(1<<40, 0)

// New returns an empty model for the given layout.
func New(lay *profile.Layout) *Model {
	m := &Model{now: time.Now, cells: map[Key]Entry{}, targets: map[Key]time.Time{}, windows: map[Key]time.Time{}, written: map[Key]string{}, marks: map[string]int{}, shared: map[Key]Entry{}}
	m.SetLayout(lay)
	return m
}

// SetLayout changes the layout (the M8 reported a new profile).
func (m *Model) SetLayout(lay *profile.Layout) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gridRows = lay.GridRows
	m.placed = map[string][]string{}
	for kind, cells := range lay.Placed {
		for _, c := range cells {
			m.placed[kind] = append(m.placed[kind], c.Name)
		}
	}
	m.project = slices.Clone(lay.Project)
	m.first = lay.InstrumentFirst
	m.poolInst = maps.Clone(lay.Lists[Pool].Instrument)
	l := *lay // a copy: the caller may reuse its own
	m.layout = &l
	m.formats = map[string]*regexp.Regexp{}
	for k, f := range lay.CellFormats {
		m.formats[k] = regexp.MustCompile(`^(?:` + f + `)$`)
	}
	m.columns = map[string][]string{}
	for kind, g := range map[string]profile.Grid{Chain: lay.Chain, Phrase: lay.Phrase, Table: lay.Table, Groove: lay.Groove} {
		for _, c := range g.Columns {
			m.columns[kind] = append(m.columns[kind], c.Name)
		}
	}
}

// wellFormed tells whether a cell is fully drawn.
func (m *Model) wellFormed(column, text string) bool {
	family := column
	switch {
	case strings.HasSuffix(column, "_value"):
		family = "fx_value"
	case strings.HasPrefix(column, "fx"):
		family = "fx"
	}
	re, ok := m.formats[family]
	return !ok || re.MatchString(strings.TrimSpace(text))
}

// -- attribution ---------------------------------------------------------------

// Expect says the editor will edit k: its change is omm8's until EndAction.
func (m *Model) Expect(k Key) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.targets[k] = forever
}

// ExpectFor makes k omm8's for d from now (a CC sweep). A longer window
// already there is kept, and an action that edits k too (Expect, then
// EndAction) doesn't shorten it.
func (m *Model) ExpectFor(k Key, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	until := m.now().Add(d)
	if until.After(m.windows[k]) {
		m.windows[k] = until
	}
}

// Moved says omm8's MIDI moves k (a CC mapped to it) from now, for lasts
// (a sweep; 0 for one CC): a change of k seen until settle after it ends
// is omm8's (as with ExpectFor), and so is the next change seen of k when
// k was last seen before the move ended. The M8 sets a mapped value
// wherever its view is: the move changed it out of sight, and seen later,
// when omm8 or the player opens its view, the change is omm8's still.
func (m *Model) Moved(k Key, lasts, settle time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	end := m.now().Add(lasts)
	if until := end.Add(settle); until.After(m.windows[k]) {
		m.windows[k] = until
	}
	if m.moved == nil {
		m.moved = map[Key]time.Time{}
	}
	if end.After(m.moved[k]) {
		m.moved[k] = end
	}
}

// movedUnseen tells whether omm8's MIDI moved k, or the same value in
// another view (the pool's DRY is the instrument's), after k was last
// seen, at seen (Moved). The caller holds the lock.
func (m *Model) movedUnseen(k Key, seen time.Time) bool {
	if seen.Before(m.moved[k]) {
		return true
	}
	t, same, ok := m.twin(k)
	return ok && same && seen.Before(m.moved[t])
}

// EndAction ends the editor's action: its cells (the targets Expect set)
// stay omm8's for grace more, for the observer to see their last redraw.
// Windows set by ExpectFor, such as a sweep still running, are kept apart.
func (m *Model) EndAction(grace time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	until := m.now().Add(grace)
	for k, t := range m.targets {
		if t.Equal(forever) {
			m.targets[k] = until
		}
	}
}

// Wrote records that omm8 wrote value into k (seen later, the change is
// omm8's). Grid cells take the value at once: it was checked on screen.
// A value another view shows too (the pool's DRY is the instrument's) is
// omm8's there as well. The project's KEY and SCALE show one value
// each in their own way: the next change seen of the other is omm8's,
// whatever its text.
func (m *Model) Wrote(k Key, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.written[k] = k.value(value)
	if k.Kind != Instrument {
		m.cells[k] = Entry{k.value(value), m.now()}
	}
	if t, same, ok := m.twin(k); ok {
		m.written[t] = anyValue
		if same {
			m.written[t] = t.value(value)
		}
	}
}

// RawPresses says omm8 is pressing buttons without saying which cells they
// edit: changes are omm8's for d.
func (m *Model) RawPresses(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rawUntil = m.now().Add(d)
}

// source says who changed cell k at time now: "omm8" when raw presses are
// on, or when k (or its row or instrument, or its twin in another view)
// is a target of the editor's current action; "user" otherwise. The
// caller holds the lock.
func (m *Model) source(k Key, now time.Time) string {
	if !now.After(m.rawUntil) {
		return "omm8"
	}
	g := k.group()
	twin, _, hasTwin := m.twin(k)
	for _, set := range []map[Key]time.Time{m.targets, m.windows} {
		for t, until := range set {
			if !until.Before(now) && (t == k || t.group() == g || hasTwin && t == twin) {
				return "omm8"
			}
		}
	}
	return "user"
}

// MarkStale says everything seen until now may have changed off screen
// (a new connection): what the screen showed is forgotten too.
func (m *Model) MarkStale() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.staleBefore = m.now()
	m.setUp = nil // the user may have changed them meanwhile
	m.ui = UI{}   // the screen, and whether live mode is on, are read again
}

// StaleSince is when the model last went stale: a new connection, a load,
// a prompt or a view omm8 doesn't know. What omm8 learned of the song
// before then may no longer hold.
func (m *Model) StaleSince() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.staleBefore
}

// SetUp records that omm8 gave instrument n its type, from NONE: the
// instrument is omm8's own until the user changes any of its cells or
// omm8 reconnects.
func (m *Model) SetUp(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setUp == nil {
		m.setUp = map[int]bool{}
	}
	m.setUp[n] = true
}

// OwnInstrument tells whether instrument n is one omm8 set up (SetUp), so
// that losing its settings loses only omm8's work.
func (m *Model) OwnInstrument(n int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.setUp[n]
}

// -- observations ----------------------------------------------------------------

// put records one observation of cell k. When the value differs from the
// last one seen (and that one was not stale), it adds a Change, and
// returns its source ("" without one). The caller holds the lock.
func (m *Model) put(k Key, value string, now time.Time) (source string) {
	old, had := m.cells[k]
	m.cells[k] = Entry{value, now}
	if had && old.Seen.Before(m.staleBefore) {
		had = false // seen before a prompt or reconnect: not a basis for changes
	}
	mine, wrote := m.written[k]
	delete(m.written, k)
	if had && old.Value != value {
		src := m.source(k, now)
		if wrote && (mine == value || mine == anyValue) || m.movedUnseen(k, old.Seen) {
			src = "omm8"
		}
		m.seq++
		m.changes = append(m.changes, Change{now, k.Name(), old.Value, value, src, m.seq})
		if len(m.changes) > maxChanges {
			m.changes = m.changes[len(m.changes)-maxChanges:]
		}
		if src == "user" {
			m.userActive = now
			m.userWhat = "changed " + k.Name()
			if k.Kind == Instrument || k.Kind == Mods {
				delete(m.setUp, k.Number) // no longer only omm8's work
			}
		}
		return src
	}
	return ""
}

// staleSong marks the song cells of the rows off tells as stale, as if
// seen before the last stale mark: they may have changed unseen. The
// caller holds the lock.
func (m *Model) staleSong(off func(row int) bool) {
	for k, e := range m.cells {
		if k.Kind == Song && off(k.Row) {
			m.cells[k] = Entry{e.Value, m.staleBefore.Add(-time.Nanosecond)}
		}
	}
}

// drawing tells whether a parameter's new value only finishes drawing the
// one known. A value is read whole with its name words (view.ParamLayout),
// but a row of several cells side by side (an FM synth's MOD, one per
// operator) can be caught half drawn ("----- -" before
// "----- ----- ----- -----"). Such a value keeps its number of cells when
// it changes, so one that extends the known value is the screen being
// drawn. Other values are whole: a longer one is a change.
func (m *Model) drawing(k Key, value string) bool {
	old, had := m.cells[k]
	return had && old.Value != value && strings.HasPrefix(value, old.Value) && view.MultiCell(value)
}

// cut tells whether a parameter of several cells side by side (an FM
// synth's RATIO or MOD, one per operator) was caught with only its first
// cells drawn ("----" for "----- ----- ----- -----"). Such a value keeps
// its number of cells when it changes, so a value that is the start of
// the one known is the screen being drawn, and the one known stays.
func (m *Model) cut(k Key, value string) bool {
	old, had := m.cells[k]
	return had && value != old.Value && strings.HasPrefix(old.Value, value) && view.MultiCell(old.Value)
}

// eqPtr compares two optional values: equal when both are nil, or both set
// to the same value.
func eqPtr[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Observe records a settled screen. omm8Moving: omm8 pressed buttons just
// now, so a cursor or view move is its own.
func (m *Model) Observe(v view.View, now time.Time, omm8Moving bool) {
	m.observe(v, now, omm8Moving, true)
}

// ObserveDrawing records a screen the M8 may still be drawing: it drew
// text a moment before it was read. A project value it shows other than
// the one known is caught half drawn as often as not ("00CHA" for
// "00CHAIN LEN", whose format it fits): it is recorded only once another
// reading of the view shows it too, or a settled one does.
func (m *Model) ObserveDrawing(v view.View, now time.Time, omm8Moving bool) {
	m.observe(v, now, omm8Moving, false)
}

// observe is Observe, or ObserveDrawing when the screen is not settled.
func (m *Model) observe(v view.View, now time.Time, omm8Moving, settled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v.Kind != Project || v.Prompt != nil {
		// The next reading of the project view is of another drawing of
		// it, which may stop at the same place (the M8 draws it alike).
		m.unsure = nil
	}
	for _, set := range []map[Key]time.Time{m.targets, m.windows} {
		for k, t := range set {
			if t.Before(now) {
				delete(set, k)
			}
		}
	}
	if !omm8Moving {
		m.noteUserMove(v, now)
	}
	// A view omm8 doesn't know (a file browser...) or a prompt may change any
	// cell. A blank screen between two views is neither: marking it would
	// forget everything seen at each change of view.
	if v.Prompt != nil || v.Kind == "unknown" && !v.Blank {
		m.staleBefore = now
	}
	m.updateUI(v, now)
	if v.Prompt != nil {
		return // the prompt covers part of the view
	}
	m.observeCells(v, now, settled)
}

// noteUserMove records the user as active when the screen moved since the
// last one seen, omm8 not pressing: another view or cursor place, or a
// prompt opening or closing. The caller holds the lock.
func (m *Model) noteUserMove(v view.View, now time.Time) {
	ui := &m.ui
	if ui.Seen.IsZero() {
		return // the first screen seen: there is nothing to have moved from
	}
	moved := v.Kind != ui.Kind || !eqPtr(v.Number, ui.Number) || !eqPtr(v.CursorRow, ui.CursorRow) ||
		!eqPtr(v.CursorColumn, ui.CursorColumn)
	// A move counts only where the cursor was read (the pickers have no
	// cursor row): without it the screen may be half drawn. A prompt
	// opening or closing is the user's doing too, cursor or not.
	cursorShown := v.CursorRow != nil || v.Kind == "picker" || v.Kind == "charpicker"
	prompted := (v.Prompt == nil) != (ui.Prompt == nil)
	if !(moved && cursorShown || prompted) {
		return
	}
	m.userActive = now
	m.userWhat = "moved to " + v.Summary()
	if prompted && v.Prompt != nil {
		m.userWhat = "opened the prompt " + *v.Prompt
	}
}

// updateUI records where the M8 is: view and cursor (kept from the last
// screen that showed a cursor row, unless the view changed), playback and
// prompt. The caller holds the lock.
func (m *Model) updateUI(v view.View, now time.Time) {
	ui := &m.ui
	if v.CursorRow != nil || v.Kind != ui.Kind {
		ui.Kind, ui.Number, ui.CursorRow, ui.CursorColumn = v.Kind, v.Number, v.CursorRow, v.CursorColumn
		ui.CursorText = nil
		if v.CursorText != nil {
			if t := strings.TrimSpace(*v.CursorText); t != "" {
				ui.CursorText = &t
			}
		}
	}
	// Copy the playback maps: the view's belong to the caller.
	song := v.Kind == "song" || v.Kind == "live"
	ui.Playing = append([]int(nil), v.PlayingTracks...)
	ui.SongPlayRows, ui.SongCued = maps.Clone(v.SongPlayRows), nil
	if song {
		ui.SongPlayRows, ui.SongCued = m.cueMarks(v, now)
	}
	ui.NowPlaying = map[int]string{}
	maps.Copy(ui.NowPlaying, v.NowPlaying)
	ui.PlayRow, ui.Prompt, ui.Message, ui.Seen = v.PlayRow, v.Prompt, v.Message, now
	if song {
		live := v.Kind == "live"
		ui.Live = &live
		if v.Prompt == nil {
			m.songView = SongView{maps.Clone(ui.SongPlayRows), slices.Clone(v.PlayingTracks), now}
			m.notePlayed(ui.SongPlayRows)
		}
	}
	if v.Prompt == nil { // a prompt hides the track display
		// A held note stops being held once the track shows another one,
		// or playback starts (see HoldNotes).
		for t, n := range ui.Held {
			if v.NowPlaying[t] != n || len(v.PlayingTracks) > 0 || v.PlayRow != nil {
				delete(ui.Held, t)
			}
		}
		m.holdExpected(v, now)
	}
}

// observeCells records the cells a view shows: song cells, grid cells, or
// instrument parameters. Rows that are only partly drawn are skipped, so a
// half-finished redraw never shows up as a change. settled: the M8 had
// stopped drawing when the screen was read. The caller holds the lock.
func (m *Model) observeCells(v view.View, now time.Time, settled bool) {
	switch {
	case v.Kind == "song" || v.Kind == "live":
		if len(v.Rows) != m.gridRows {
			return
		}
		first, last := v.Rows[0].Row, v.Rows[len(v.Rows)-1].Row
		userAt := map[int]bool{} // rows with a cell the user changed
		for _, r := range v.Rows {
			ok := true
			for _, t := range r.Tracks {
				ok = ok && m.wellFormed("song", t)
			}
			if !ok {
				continue
			}
			for i, t := range r.Tracks {
				if m.put(SongKey(r.Row, i+1), Normalize(t), now) == "user" {
					userAt[r.Row] = true
				}
			}
		}
		// The user's paste or cut of a selection taller than the screen
		// changes rows off it too: a change on the screen's edge may go on
		// past it, so the cells seen beyond it are no longer known.
		if userAt[last] {
			m.staleSong(func(row int) bool { return row > last })
		}
		if userAt[first] {
			m.staleSong(func(row int) bool { return row < first })
		}
	case m.columns[v.Kind] != nil && v.Number != nil:
		if len(v.Rows) != m.gridRows {
			return
		}
		cols := m.columns[v.Kind]
		for _, r := range v.Rows {
			ok := true
			for _, c := range cols {
				ok = ok && m.wellFormed(c, r.Cells[c])
			}
			if !ok {
				continue
			}
			for _, c := range cols {
				m.put(GridKey(v.Kind, *v.Number, r.Row, c), Normalize(r.Cells[c]), now)
			}
		}
		if v.Kind == Chain || v.Kind == Phrase {
			mark := ""
			if v.Shared {
				mark = "^"
			}
			m.shared[Key{Kind: v.Kind, Number: *v.Number}] = Entry{mark, now}
		}
	case (v.Kind == Instrument || v.Kind == Mods) && v.Number != nil:
		m.observeInstrument(v, now)
	case v.Kind == Pool:
	rows:
		for _, r := range v.Rows {
			for c, text := range r.Cells { // a row caught half drawn is left out
				if c != "NAME" && !poolValue.MatchString(strings.TrimSpace(text)) {
					continue rows
				}
			}
			for _, c := range slices.Sorted(maps.Keys(r.Cells)) {
				m.put(PoolKey(r.Row, c), strings.TrimSpace(r.Cells[c]), now)
			}
		}
	case (v.Kind == Mixer || v.Kind == Effects || IsEQ(v.Kind) || v.Kind == Scale && v.Number != nil) && len(m.placed[v.Kind]) > 0:
		var names []string // as shown: a value may show another label (SPEAKER VOL)
		for _, l := range m.placed[v.Kind] {
			name := l
			for _, n := range m.layout.PlacedNames(l) {
				if _, ok := v.Params[n]; ok {
					name = n
				}
			}
			if value, ok := v.Params[name]; !ok || !m.layout.PlacedDrawn(v.Kind, l, value) {
				return // half drawn
			}
			names = append(names, name)
		}
		for _, l := range names {
			k := Key{Kind: v.Kind, Column: l}
			if v.Kind == Scale {
				k = ScaleKey(*v.Number, l) // its KEY is the project's
			}
			m.put(k, strings.TrimSpace(v.Params[l]), now)
		}
	case v.Kind == Project:
		for _, l := range m.project {
			value, ok := v.Params[l]
			value = strings.TrimSpace(value)
			// Drawn over another view, a value is caught cut short or
			// followed by that view's cells: left out until whole.
			if !ok || !m.layout.PlacedDrawn(Project, l, value) {
				continue
			}
			if k := ProjectKey(l); settled || m.stands(k, value) {
				delete(m.unsure, k)
				m.put(k, value, now)
			}
		}
	}
}

// stands tells whether a project value read on a screen still being
// drawn may be recorded: it is the value known, or the one the last
// reading showed. Otherwise it is kept for the next reading to agree
// with. The caller holds the lock.
func (m *Model) stands(k Key, value string) bool {
	if e, ok := m.cells[k]; ok && e.Value == value || m.unsure[k] == value {
		return true
	}
	if m.unsure == nil {
		m.unsure = map[Key]string{}
	}
	m.unsure[k] = value
	return false
}

// observeInstrument records the parameters of an instrument or its
// modulators (v.Kind), and forgets those it no longer shows. The caller
// holds the lock.
func (m *Model) observeInstrument(v view.View, now time.Time) {
	// An instrument shows its TYPE first (the layout's InstrumentFirst);
	// its modulators show nothing until drawn.
	if _, ok := v.Params[m.first]; v.Kind == Instrument && !ok || len(v.Params) == 0 {
		return
	}
	// Under a title drawn already, the grid the view replaces can still
	// show: its rows read as parameters (dev-write-4).
	if row := m.formats["grid row"]; row != nil {
		for l, value := range v.Params {
			if row.MatchString(l + " " + strings.TrimSpace(value)) {
				return
			}
		}
	}
	// In order, so changes are recorded the same way every time.
	for _, l := range slices.Sorted(maps.Keys(v.Params)) {
		k := Key{Kind: v.Kind, Number: *v.Number, Column: l}
		value := strings.TrimSpace(v.Params[l])
		if m.drawing(k, value) {
			m.cells[k] = Entry{value, now}
			continue
		}
		if m.cut(k, value) {
			continue
		}
		m.put(k, value, now)
	}
	// Another type has other parameters: forget those of the old one
	// (an LFO has no DEC).
	for k := range m.cells {
		if k.Kind == v.Kind && k.Number == *v.Number {
			if _, ok := v.Params[k.Column]; !ok {
				delete(m.cells, k)
			}
		}
	}
}

// -- queries -----------------------------------------------------------------------

// Get returns a cell's entry, stale or not.
func (m *Model) Get(k Key) (Entry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.cells[k]
	return e, ok
}

// Fresh returns a cell's value if it was seen since the last stale mark.
func (m *Model) Fresh(k Key) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.cells[k]
	if !ok || e.Seen.Before(m.staleBefore) {
		return "", false
	}
	return e.Value, true
}

// FindSongCell returns the first song cell (row, track) holding chain.
func (m *Model) FindSongCell(chain int) (row, track int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cells := m.songCells(chain); len(cells) > 0 {
		return cells[0].Row, cells[0].Track, true
	}
	return 0, 0, false
}

// SongCells returns the fresh song cells holding chain, by row then track.
func (m *Model) SongCells(chain int) []Key {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.songCells(chain)
}

// songCells is SongCells for a caller that holds the lock.
func (m *Model) songCells(chain int) []Key {
	want := fmt.Sprintf("%02X", chain)
	var out []Key
	for k, e := range m.cells {
		if k.Kind == Song && e.Value == want && !e.Seen.Before(m.staleBefore) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b Key) int { return cmp.Or(a.Row-b.Row, a.Track-b.Track) })
	return out
}

// SongChains returns the chains in song rows 0 to rows-1, with how many
// song cells hold each, when every cell of those rows (tracks 1 to
// tracks) and every phrase cell of each of those chains was seen since the
// model last went stale; ok is false while any is unknown.
func (m *Model) SongChains(rows, tracks int) (cells map[int]int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fresh := func(k Key) (string, bool) {
		e, ok := m.cells[k]
		return e.Value, ok && !e.Seen.Before(m.staleBefore)
	}
	cells = map[int]int{}
	for r := range rows {
		for t := 1; t <= tracks; t++ {
			v, ok := fresh(SongKey(r, t))
			if !ok {
				return nil, false
			}
			if n, err := strconv.ParseUint(v, 16, 8); err == nil {
				cells[int(n)]++
			}
		}
	}
	for c := range cells {
		for r := range m.gridRows {
			if _, ok := fresh(GridKey(Chain, c, r, "phrase")); !ok {
				return nil, false
			}
		}
	}
	return cells, true
}

// FindChainRow returns a chain row (chain, row) holding phrase, whose chain
// is in the song as far as the model knows: the lowest chain, then the
// lowest row, so the answer is stable.
func (m *Model) FindChainRow(phrase int) (chain, row int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range m.chainRows(phrase) {
		if len(m.songCells(k.Number)) > 0 {
			return k.Number, k.Row, true
		}
	}
	return 0, 0, false
}

// ChainRows returns the fresh chain rows holding phrase, by chain then row.
func (m *Model) ChainRows(phrase int) []Key {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chainRows(phrase)
}

// chainRows is ChainRows for a caller that holds the lock.
func (m *Model) chainRows(phrase int) []Key {
	want := fmt.Sprintf("%02X", phrase)
	var out []Key
	for k, e := range m.cells {
		if k.Kind == Chain && k.Column == "phrase" && e.Value == want && !e.Seen.Before(m.staleBefore) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b Key) int { return cmp.Or(a.Number-b.Number, a.Row-b.Row) })
	return out
}

// GridSnapshot is the known rows of a chain, phrase or table.
type GridSnapshot struct {
	Rows map[int]map[string]string
	// Seen is the oldest time any of its cells was seen.
	Seen  time.Time
	Stale bool
	// Shared is a chain's or phrase's shared mark (its title's ^) when its
	// view last showed, since omm8 last marked everything stale; nil when
	// unknown.
	Shared *bool
}

// Grid returns what is known of a chain, phrase or table.
func (m *Model) Grid(kind string, number int) (GridSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := GridSnapshot{Rows: map[int]map[string]string{}}
	for k, e := range m.cells {
		if k.Kind != kind || k.Number != number {
			continue
		}
		if g.Rows[k.Row] == nil {
			g.Rows[k.Row] = map[string]string{}
		}
		g.Rows[k.Row][k.Column] = e.Value
		if g.Seen.IsZero() || e.Seen.Before(g.Seen) {
			g.Seen = e.Seen
		}
	}
	if len(g.Rows) == 0 {
		return g, false
	}
	g.Stale = g.Seen.Before(m.staleBefore)
	if e, ok := m.shared[Key{Kind: kind, Number: number}]; ok && !e.Seen.Before(m.staleBefore) {
		g.Shared = new(e.Value == "^")
	}
	return g, true
}

// Instrument returns the known parameters of an instrument.
func (m *Model) Instrument(number int) map[string]Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Entry{}
	for k, e := range m.cells {
		if k.Kind == Instrument && k.Number == number {
			out[k.Column] = e
		}
	}
	return out
}

// ChangesSince returns the changes that no earlier call by the same reader
// returned. Each reader (the agent, the web UI) has its own bookmark, so
// one doesn't take changes away from the other.
func (m *Model) ChangesSince(reader string) []Change {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.changesAfter(m.marks[reader])
	m.marks[reader] = m.seq
	return out
}

// Seq is the bookmark of the latest change, for ChangesAfter.
func (m *Model) Seq() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seq
}

// ChangesAfter returns the changes made after the bookmark seq (from Seq),
// without moving any reader's bookmark.
func (m *Model) ChangesAfter(seq int) []Change {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.changesAfter(seq)
}

// changesAfter is ChangesAfter with m.mu held. Changes older than the
// ones kept (maxChanges) are gone.
func (m *Model) changesAfter(seq int) []Change {
	var out []Change
	for _, c := range m.changes {
		if c.seq > seq {
			out = append(out, c)
		}
	}
	return out
}

// Recent returns the last n changes, newest last, without marking them
// read.
func (m *Model) Recent(n int) []Change {
	m.mu.Lock()
	defer m.mu.Unlock()
	n = max(0, min(n, len(m.changes))) // a negative or huge n must not panic
	return append([]Change(nil), m.changes[len(m.changes)-n:]...)
}

// PlayerPressed records a press the player made through omm8 (the
// bridge): it is seen, not inferred from the screen.
func (m *Model) PlayerPressed(what string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.userActive, m.userWhat = m.now(), what
}

// PlayerActiveAt records the player as active at a given time: a new
// connection, which knows nothing of what the player did, dates its
// "unknown" a little in the past (turns.ConnectWatch). It only moves the
// player's last activity forward: a press seen since is newer, and stays.
func (m *Model) PlayerActiveAt(what string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if at.After(m.userActive) {
		m.userActive, m.userWhat = at, what
	}
}

// UI returns where the M8 is.
func (m *Model) UI() UI {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Copy the slice and the map, so the caller can't change the model's.
	ui := m.ui
	ui.Playing = slices.Clone(m.ui.Playing)
	ui.SongPlayRows = maps.Clone(m.ui.SongPlayRows)
	ui.SongCued = maps.Clone(m.ui.SongCued)
	ui.NowPlaying = maps.Clone(m.ui.NowPlaying)
	ui.Held = maps.Clone(m.ui.Held)
	return ui
}

// HoldNotes records that the notes the track display shows now, and did not
// show before (the UI before a keyjazz), no longer sound: on the M8 a
// keyjazz note stays shown after it ends, until playback starts or stops,
// or the track plays another note. Nothing is held when anything sounded
// before (the song may play out of sight), or while a play marker shows.
func (m *Model) HoldNotes(before UI) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ui := &m.ui
	if before.Prompt != nil || len(before.Playing) > 0 || before.PlayRow != nil || len(before.Sounding()) > 0 ||
		ui.Prompt != nil || len(ui.Playing) > 0 || ui.PlayRow != nil {
		return
	}
	for t, n := range ui.NowPlaying {
		if before.NowPlaying[t] != n {
			if ui.Held == nil {
				ui.Held = map[int]string{}
			}
			ui.Held[t] = n
		}
	}
}

// ExpectNote records that omm8 sends a MIDI note to track now: the note the
// track display shows next on that track, until until, is held as
// HoldNotes holds a keyjazz note's (it is no song playing), until the
// track shows another note or playback starts. Nothing is held when
// anything sounds now (the song may play out of sight), or once a play
// marker shows.
func (m *Model) ExpectNote(track int, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ui := m.ui
	if ui.Prompt != nil || len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0 {
		return
	}
	if m.noteHolds == nil {
		m.noteHolds = map[int]noteHold{}
	}
	m.noteHolds[track] = noteHold{before: ui.NowPlaying[track], until: until}
}

// holdExpected holds the notes ExpectNote waits for that v shows. The
// caller holds the lock; v has no prompt.
func (m *Model) holdExpected(v view.View, now time.Time) {
	for t, h := range m.noteHolds {
		n := v.NowPlaying[t]
		switch {
		case now.After(h.until) || len(v.PlayingTracks) > 0 || v.PlayRow != nil:
			delete(m.noteHolds, t)
		case n != "" && n != h.before:
			if m.ui.Held == nil {
				m.ui.Held = map[int]string{}
			}
			m.ui.Held[t] = n
			delete(m.noteHolds, t)
		}
	}
}

// Sounding is NowPlaying without the held notes: the notes that may sound.
func (ui UI) Sounding() map[int]string {
	out := map[int]string{}
	for t, n := range ui.NowPlaying {
		if ui.Held[t] != n {
			out[t] = n
		}
	}
	return out
}

// Plays tells whether the screen shows the song playing: play markers,
// a play row, notes in the track display. known is false under a prompt
// and in the views without a track display (blind): there it can't tell.
func (ui UI) Plays(blind []string) (plays, known bool) {
	if ui.Prompt != nil || slices.Contains(blind, ui.Kind) {
		return false, false
	}
	return len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0, true
}

// UserActive is when the user was last seen acting, and what they did.
func (m *Model) UserActive() (time.Time, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.userActive, m.userWhat
}

// Known lists the chains, phrases, tables and instruments omm8 has seen
// cells of: "phrase 03", sorted.
func (m *Model) Known() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := map[string]bool{}
	for k := range m.cells {
		if k.Kind != Song && k.Kind != Mixer && k.Kind != Effects && k.Kind != Pool && k.Kind != Project && !IsEQ(k.Kind) { // not items
			set[fmt.Sprintf("%s %02X", k.Kind, k.Number)] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// Cells returns the known cells of a kind (stale or not): key -> value.
func (m *Model) Cells(kind string) map[Key]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[Key]string{}
	for k, e := range m.cells {
		if k.Kind == kind {
			out[k] = e.Value
		}
	}
	return out
}

// poolValue is a fully drawn value of the instrument pool: hex, or "--"
// on an empty slot.
var poolValue = regexp.MustCompile(`^([0-9A-F]{2}|--)$`)
