package profile

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"omm8/internal/wire"
)

// Firmware describes what a range of firmware versions shows and how it
// behaves. Positions are in character cells, not pixels: the font turns
// them into pixels.
type Firmware struct {
	Name     string
	Versions Range
	Layout   Layout
	Nav      Navigation
	Edit     Editing
	// FX is the global effect commands, in the order edit+left/right steps
	// through them, with the help text shown for value 00. edit+left/right
	// stays within a command's group: the sequencer's (ARP to MTT) or the
	// mixer and effect commands (VMV to OTI).
	FX []FXCommand
	// SongFX are the commands that act on the whole song wherever they
	// play: in a table or phrase the player shares, they change the
	// player's song too.
	SongFX []string
	// TicksPerBeat is how many ticks a beat has: the unit of a groove's
	// steps and of a table's TIC.
	TicksPerBeat int
	// NewGroove is a groove of a new project, in ticks a step.
	NewGroove []int
	Safety    Safety
}

// FXCommand is an effect command and its help text at value 00.
type FXCommand struct{ Name, Help string }

// Layout is where things are on the screen, in character cells.
type Layout struct {
	TitleRow int
	// Titles maps a title, without its number and marks, to its view kind
	// ("INST. MODS" for "INST. MODS 01"). Any other title in capitals is
	// read as its lower-cased self.
	Titles map[string]string
	// LiveTitle starts the title of the song view in live mode.
	LiveTitle string
	// SharedMarks follow a title's number when the item is used elsewhere.
	SharedMarks string

	// GridTop is the screen row of grid row 0; GridRows the number of rows.
	GridTop, GridRows int
	Song              SongLayout
	Chain             Grid
	Phrase            Grid
	Table             Grid
	// Groove is the groove view's grid: ticks per step (PPQ and SWING
	// are worked out from them).
	Groove Grid
	// Lists are the views that list numbered rows, scrolling over them
	// all, by kind: the instrument pool, the MIDI mappings.
	Lists map[string]List
	// PlayMarkerCol holds '>' on the playing row of a chain, phrase or table.
	PlayMarkerCol int

	// ContentCols: text left of this column is the view's own. The track
	// display on the right changes during playback.
	ContentCols  int
	TrackDisplay Area
	// NoTrackDisplay are the views that leave the track display blank:
	// there playback doesn't show.
	NoTrackDisplay []string
	// ViewMap is the map of views at the bottom right (S C P I T as its
	// main row).
	ViewMap Area
	// Message is the help and status text at the bottom.
	Message Area
	// Params is where parameter screens (instrument, project...) put their
	// labels and values.
	Params Area
	// TextParams are the parameters that hold free text (names): EDIT on
	// them types characters, so they are not set like values.
	TextParams []string
	// InstrumentFirst is the parameter an instrument view draws first
	// ("TYPE"): until it shows, the view is still being drawn.
	InstrumentFirst string
	// Project are the project view's settings, by their labels on screen
	// ("LIVE QUANTIZ"): the values m8_project sets and omm8 watches.
	Project []string
	// Placed places the values of views whose labels can't be read as
	// labels, by view kind: the mixer's are below their values or missing
	// (track volumes), the effect settings' repeat in each block, and the
	// scale's are its note names. They are named here, not read. A kind
	// without cells is read like the other parameter screens.
	Placed map[string][]Cell
	// PlacedLabels are the other labels a placed value may show left of
	// it on its row, by its name: the value is then named as shown.
	PlacedLabels map[string][]string
	// PlacedChoices are the names a placed value steps through, in order,
	// by its name, where it shows a name ("MODFX MOD TYPE": 00CHORUS): a
	// name not there is refused before any press.
	PlacedChoices map[string][]string

	// EQTypes and EQModes are the names an EQ band's TYPE and MODE take,
	// in the order the M8 steps through them.
	EQTypes, EQModes []string
	// EQGain is the lowest and the highest GAIN of an EQ band, in dB: a
	// gain past them is refused before any press.
	EQGain [2]float64

	// Blocks are the views laid out in blocks of labels under a head, such
	// as the modulators (MOD1 over DEST, AMT...): there every label is named
	// after its block's head ("MOD1 DEST"), whatever the blocks show.
	Blocks []string

	// Prompt is how a confirmation prompt shows.
	Prompt Prompt
	// Save is how PROJECT > SAVE shows.
	Save Save
	// Load is how PROJECT > LOAD shows.
	Load Load
	// Browser is what the file browsers share.
	Browser Browser
	// Picker is the effect command picker, shown while EDIT is held on an
	// effect command.
	Picker Picker
	// CharPicker is the character picker of names, shown while EDIT is
	// held on a text parameter.
	CharPicker CharPicker

	// CellFormats is what a fully drawn grid cell looks like (a regular
	// expression), by column: "song" for song cells, "fx" for every effect
	// command column, "fx_value" for their values. A row with another text
	// was caught half drawn and is not recorded.
	CellFormats map[string]string
}

// SongLayout is the song view's grid: a song row number, then 8 tracks.
type SongLayout struct {
	RowCol, RowWidth int
	// Track t (0-7) is at TrackCol + t*TrackStride, TrackWidth wide; its
	// play marker '>' is just before it.
	TrackCol, TrackStride, TrackWidth, Tracks int
}

// Grid is a view's columns, in the order the cursor visits them.
type Grid struct {
	Columns []Column
}

// List is a view of numbered rows, each labelled with its number at the
// song view's row column: its columns, how many rows option+up/down moves
// (Jump), and the last row's number.
type List struct {
	Grid
	Jump, Last int
	// Instrument names the instrument's own parameter a column shows, by
	// column, where the list shows it too (the pool's levels and sends
	// are the instrument's DRY, MFX, DEL, REV and EQ [p. 23]).
	Instrument map[string]string
}

// Column is a named grid column.
type Column struct {
	Name       string
	Col, Width int
}

// At returns the column covering screen column col.
func (g Grid) At(col int) (Column, bool) {
	for _, c := range g.Columns {
		if c.Col <= col && col < c.Col+c.Width {
			return c, true
		}
	}
	return Column{}, false
}

// Index returns the position of a column in the cursor's order, or -1.
func (g Grid) Index(name string) int {
	return slices.IndexFunc(g.Columns, func(c Column) bool { return c.Name == name })
}

// PlacedDrawn tells whether a value of a placed view (Placed[kind]), or
// of the project view, is fully drawn: not blank, and in its CellFormats,
// which are by kind and
// the last word of the value's name ("scale EN" for "C# EN"), else by kind
// ("mix eq"). A view caught half drawn shows the one it replaces under
// its title.
func (l *Layout) PlacedDrawn(kind, name, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	format := l.CellFormats[kind]
	if w := strings.Fields(name); len(w) > 0 && l.CellFormats[kind+" "+w[len(w)-1]] != "" {
		format = l.CellFormats[kind+" "+w[len(w)-1]]
	}
	if format == "" {
		return true
	}
	re, ok := formats.Load(format)
	if !ok {
		re, _ = formats.LoadOrStore(format, regexp.MustCompile(`^(?:`+format+`)$`))
	}
	return re.(*regexp.Regexp).MatchString(value)
}

// PlacedNames are the names a placed value may have: its own, then the
// labels the screen may show for it instead (PlacedLabels).
func (l *Layout) PlacedNames(name string) []string {
	return append([]string{name}, l.PlacedLabels[name]...)
}

// formats are the CellFormats compiled, by pattern.
var formats sync.Map

// Cell is a named value at a place on the screen.
type Cell struct {
	Name            string
	Row, Col, Width int
}

// Area is a block of screen rows and columns, both ends included.
type Area struct {
	FirstRow, LastRow int
	FirstCol, LastCol int
}

// Prompt is how a confirmation prompt looks: a line starting with OK that
// holds CANCEL, and a question ending with '?'.
type Prompt struct {
	OK, Cancel string
	// LoseInstrument is the question a TYPE change asks on an edited
	// instrument.
	LoseInstrument string
}

// Save is PROJECT > SAVE: a directory browser titled Title, whose first
// item is Here followed by the directory it is in, and the question
// Overwrite when a song of the project's name is there already. Songs are
// saved as the name plus Ext.
type Save struct {
	Title, Here, Overwrite, Ext string
}

// Load is PROJECT > LOAD: the question Ask first, then a browser titled
// Title that doesn't show which directory it is in, listing its
// subdirectories and then its songs.
type Load struct {
	Title, Ask string
}

// Browser is what the file browsers (Save, Load) share: Up goes to the
// parent directory (missing at the root), and subdirectories are listed as
// DirPrefix and their name.
type Browser struct {
	Up, DirPrefix string
}

// Picker is a list of sections, each a title line starting with
// HeaderMark. The open section shows its commands below its title, in rows
// from FirstCol, Stride columns apart and Width wide. Holding EDIT opens it
// on the command in the cell; letting go writes the one under its cursor.
type Picker struct {
	HeaderMark              string
	FirstCol, Stride, Width int
}

// CharPicker is known by its bottom row: Random and one of Layouts (the
// layout switch) on one line. Holding EDIT opens it; the arrows move in
// it, and letting go writes the character under its cursor.
type CharPicker struct {
	Random  string
	Layouts []string
	// Keys are its characters, a string per row, on screen from FirstRow
	// and FirstCol, Stride columns apart, while its bottom row shows
	// KeysLayout. Empty: omm8 doesn't type names.
	Keys               []string
	KeysLayout         string
	FirstRow, FirstCol int
	Stride             int
}

// Navigation is how views connect.
type Navigation struct {
	// MainRow is the views along shift+left and shift+right.
	MainRow []string
	// BackToMain is the chord that returns from a view off the main row.
	BackToMain map[string]string
	// Reach is the chord that opens a view off the main row from the song
	// view (live: it toggles live mode).
	Reach map[string]string
	// Step moves between numbered instruments and tables: "+1", "-1", "+16"
	// and "-16" to their chords.
	Step map[string]string
	// Last is the highest number of each numbered kind ("instrument",
	// "table"). A table up to the last instrument is that instrument's
	// table; the ones above belong to none, and only the table view's own
	// number reaches them.
	Last map[string]int
	// Mods is how an instrument's modulators open from its view.
	Mods Hop
	// Groove is how the groove view opens from the phrase view.
	Groove Hop
	// Effects is how the effect settings view opens from the mixer.
	Effects Hop
	// Scale is how the scale view opens from the groove view.
	Scale Hop
	// Pool is how the instrument pool opens from the modulators.
	Pool Hop
	// EQ are the buttons that open an EQ editor (EDIT on them; OPTION
	// goes back), by the EQ's name ("MIX", "DELAY").
	EQ map[string]EQButton
	// Mappings is the project view's item whose EDIT opens the MIDI
	// mappings: its row's label and the item.
	Mappings ProjectItem
}

// ProjectItem is an item of the project view, on the row with Label, and
// the kind of view its EDIT opens.
type ProjectItem struct {
	Label, Item, Kind string
}

// EQButton is where an EQ editor opens from: a view, the button's place
// on it, and the kind of the EQ editor it opens.
type EQButton struct {
	View, Kind string
	Row, Col   int
}

// Hop is a view next to another, off the main row: its kind, and the
// chords there and back.
type Hop struct {
	Kind, There, Back string
}

// Editing is how values change.
type Editing struct {
	// DoubleTap: two EDIT presses closer than this make a double tap when
	// one of them is a lone EDIT (it creates chains and phrases).
	DoubleTap time.Duration
	// BigStep is edit+up/down on hex values; TransposeStep on transposes.
	BigStep, TransposeStep int
	// NoteStep is edit+up/down on notes, in semitones: an octave.
	NoteStep int
	// ProbeEmptyZero: an empty transpose shows 00, and the first edit+right
	// inserts the last value used plus one step.
	ProbeEmptyZero bool
	// MaxVolume is the highest volume of a phrase step or a table row.
	MaxVolume int
	// NoteInsertStep: edit+right on an empty note inserts the last note
	// used plus a semitone, with the step's volume and instrument, as a
	// lone EDIT does, but without its double-tap wait.
	NoteInsertStep bool
	// TempoBigStep is the edit+up/down step of the project's TEMPO, whose
	// beats per minute and hundredths are decimal.
	TempoBigStep int
	// GrooveSwing: edit+up/down on a groove's ticks moves the swing (one
	// tick from the next row to this one, or back), not the value by
	// BigStep: a groove's ticks step with edit+left/right only.
	GrooveSwing bool
}

// Safety lists what EDIT must not trigger without the user's consent.
type Safety struct {
	// DangerousProjectItems are cursor texts on the project view.
	DangerousProjectItems []string
	// SafeProjectRows are project rows whose items only open views.
	SafeProjectRows []string
	// SnapshotRecall are the views where SHIFT+EDIT recalls the song
	// snapshot, which replaces the whole song.
	SnapshotRecall []string
	// KeyjazzRecords are the views where a keyjazz note is written into
	// the cell under the cursor instead of only heard: view kind to the
	// column it happens on.
	KeyjazzRecords map[string]string
}

// clone copies the maps and slices, so a patch can change a resolved
// profile without touching the registry. A new map or slice field must be
// added here: TestCloneSharesNothing checks every one.
func (f Firmware) clone() Firmware {
	l := &f.Layout
	l.Titles = maps.Clone(l.Titles)
	l.CellFormats = maps.Clone(l.CellFormats)
	l.Chain.Columns = slices.Clone(l.Chain.Columns)
	l.Phrase.Columns = slices.Clone(l.Phrase.Columns)
	l.Table.Columns = slices.Clone(l.Table.Columns)
	l.Groove.Columns = slices.Clone(l.Groove.Columns)
	l.Lists = maps.Clone(l.Lists)
	for k, list := range l.Lists {
		list.Columns = slices.Clone(list.Columns)
		list.Instrument = maps.Clone(list.Instrument)
		l.Lists[k] = list
	}
	l.EQTypes, l.EQModes = slices.Clone(l.EQTypes), slices.Clone(l.EQModes)
	l.TextParams = slices.Clone(l.TextParams)
	l.Project = slices.Clone(l.Project)
	l.Placed = maps.Clone(l.Placed)
	for k, cells := range l.Placed {
		l.Placed[k] = slices.Clone(cells)
	}
	l.PlacedLabels = maps.Clone(l.PlacedLabels)
	for k, labels := range l.PlacedLabels {
		l.PlacedLabels[k] = slices.Clone(labels)
	}
	l.PlacedChoices = maps.Clone(l.PlacedChoices)
	for k, names := range l.PlacedChoices {
		l.PlacedChoices[k] = slices.Clone(names)
	}
	l.Blocks = slices.Clone(l.Blocks)
	l.NoTrackDisplay = slices.Clone(l.NoTrackDisplay)
	l.CharPicker.Layouts = slices.Clone(l.CharPicker.Layouts)
	l.CharPicker.Keys = slices.Clone(l.CharPicker.Keys)
	f.Nav.MainRow = slices.Clone(f.Nav.MainRow)
	f.Nav.BackToMain = maps.Clone(f.Nav.BackToMain)
	f.Nav.Reach = maps.Clone(f.Nav.Reach)
	f.Nav.Step = maps.Clone(f.Nav.Step)
	f.Nav.Last = maps.Clone(f.Nav.Last)
	f.Nav.EQ = maps.Clone(f.Nav.EQ)
	f.FX = slices.Clone(f.FX)
	f.SongFX = slices.Clone(f.SongFX)
	f.NewGroove = slices.Clone(f.NewGroove)
	f.Safety.DangerousProjectItems = slices.Clone(f.Safety.DangerousProjectItems)
	f.Safety.SafeProjectRows = slices.Clone(f.Safety.SafeProjectRows)
	f.Safety.SnapshotRecall = slices.Clone(f.Safety.SnapshotRecall)
	f.Safety.KeyjazzRecords = maps.Clone(f.Safety.KeyjazzRecords)
	return f
}

// firmware6 was measured on a Model:02 with firmware 6.2.0 and 6.6.5,
// large font. See md/protocol-notes.md.
var firmware6 = Firmware{
	Name: "6.2-6.6",
	// Only what was measured: a later version resolves to this description,
	// unverified, until someone checks it.
	Versions: Range{From: wire.Version{Major: 6, Minor: 2}, To: wire.Version{Major: 6, Minor: 6, Patch: 5}},
	Layout: Layout{
		TitleRow: 3,
		Titles: map[string]string{
			"SONG": "song", "CHAIN": "chain", "PHRASE": "phrase", "INST.": "instrument",
			"TABLE": "table", "GROOVE": "groove", "SCALE": "scale", "PROJECT": "project",
			"MIXER": "mixer", "EFFECTS": "effects", "EFFECT SETTINGS": "effect settings", "EQ": "eq",
			"INSTRUMENT POOL": "instrument pool", "INST. MODS": "inst. mods", "MIDI MAPPING": "midi mapping",
			"MIX EQ": "mix eq", "MODFX EQ": "modfx eq", "DELAY EQ": "delay eq", "REVERB EQ": "reverb eq",
		},
		LiveTitle: "LIVE",
		// The manual marks shared phrases with '*'; 6.6.5 shows '^'.
		SharedMarks: "*^+!",

		GridTop:  6,
		GridRows: 16,
		Song:     SongLayout{RowCol: 1, RowWidth: 2, TrackCol: 4, TrackStride: 3, TrackWidth: 2, Tracks: 8},
		Chain: Grid{Columns: []Column{
			{"phrase", 3, 2}, {"transpose", 6, 2},
		}},
		Phrase: Grid{Columns: []Column{
			{"note", 3, 3}, {"volume", 7, 2}, {"instrument", 10, 2},
			{"fx1", 13, 3}, {"fx1_value", 16, 2},
			{"fx2", 19, 3}, {"fx2_value", 22, 2},
			{"fx3", 25, 3}, {"fx3_value", 28, 2},
		}},
		Table: Grid{Columns: []Column{
			{"transpose", 3, 2}, {"volume", 6, 2},
			{"fx1", 9, 3}, {"fx1_value", 12, 2},
			{"fx2", 15, 3}, {"fx2_value", 18, 2},
			{"fx3", 21, 3}, {"fx3_value", 24, 2},
		}},
		Groove: Grid{Columns: []Column{{"ticks", 3, 2}}},
		// The instrument pool (6.6.5): the name, the level (DRY), the
		// chorus, delay and reverb sends, and the EQ bank. The manual says
		// option+up/down moves 8 instruments [p. 23].
		// The MIDI mappings (6.6.5): the channel, the CC, V (the CC's
		// value, which sets the parameter), the range's two ends and the
		// destination ("I00:CUTOFF"), which the cursor doesn't reach.
		// option+up/down moves 8, as in the pool.
		Lists: map[string]List{
			"instrument pool": {Grid: Grid{Columns: []Column{{"NAME", 4, 12}, {"DRY", 17, 2}, {"MX", 20, 2}, {"DE", 23, 2}, {"RV", 26, 2}, {"EQ", 29, 2}}}, Jump: 8, Last: 0x7F, Instrument: map[string]string{"DRY": "DRY", "MX": "MFX", "DE": "DEL", "RV": "REV", "EQ": "EQ"}},
			"midi mapping":    {Grid: Grid{Columns: []Column{{"CH", 4, 2}, {"CTL", 7, 3}, {"V", 11, 2}, {"MIN", 14, 2}, {"MAX", 17, 2}, {"DEST", 20, 13}}}, Jump: 8, Last: 0x7F},
		},
		PlayMarkerCol: 2,

		ContentCols: 34,
		// "1 C-4" per track: rows 7-14 are tracks 1-8.
		TrackDisplay: Area{FirstRow: 7, LastRow: 14, FirstCol: 34, LastCol: 39},
		// Seen on 6.6.5 (testdata/recordings/model02): the EQ editors and
		// the MIDI mappings leave it blank.
		NoTrackDisplay: []string{"mix eq", "modfx eq", "delay eq", "reverb eq", "midi mapping"},
		// The main row is found, not assumed: the effect settings view puts
		// a row below the mixer's.
		ViewMap:         Area{FirstRow: 18, LastRow: 22, FirstCol: 34, LastCol: 39},
		Message:         Area{FirstRow: 22, LastRow: 23, FirstCol: 0, LastCol: 39},
		Params:          Area{FirstRow: 4, LastRow: 21, FirstCol: 1, LastCol: 33},
		TextParams:      []string{"NAME"},
		InstrumentFirst: "TYPE",
		Project:         []string{"TEMPO", "TRANSPOSE", "GROOVE", "SCALE", "LIVE QUANTIZ", "NAME"},
		// The mixer of the Model:02 with the large font, toured on 6.6.5
		// (md/protocol-notes.md). Left out: EQ (a sub-view) and the second
		// INPUT volume ('--' until dual mono is on).
		Placed: map[string][]Cell{
			"mixer": {
				{"OUTPUT VOL", 5, 13, 2},
				{"TRACK 1", 12, 1, 2}, {"TRACK 2", 12, 4, 2}, {"TRACK 3", 12, 7, 2}, {"TRACK 4", 12, 10, 2},
				{"TRACK 5", 12, 13, 2}, {"TRACK 6", 12, 16, 2}, {"TRACK 7", 12, 19, 2}, {"TRACK 8", 12, 22, 2},
				{"MX", 17, 1, 2}, {"DE", 17, 4, 2}, {"RE", 17, 7, 2},
				{"INPUT", 17, 13, 2}, {"USB", 17, 19, 2},
				{"INPUT MX", 19, 13, 2}, {"INPUT DE", 20, 13, 2}, {"INPUT RE", 21, 13, 2},
				{"USB MX", 19, 19, 2}, {"USB DE", 20, 19, 2}, {"USB RE", 21, 19, 2},
				{"MIX", 17, 28, 2}, {"LIM", 18, 28, 2}, {"DJF", 19, 28, 2}, {"OTT", 20, 28, 2},
			},
			// Seen on 6.6.5: three blocks, named after the manual where
			// the screen cuts a label short (MOD DEPTH:FRQ, TIME L:R).
			// INPUT EQ opens an EQ editor: no value.
			"effect settings": {
				{"MODFX MOD TYPE", 5, 22, 10}, {"MODFX MOD DEPTH", 7, 22, 2}, {"MODFX MOD FREQ", 7, 25, 2},
				{"MODFX STEREO WIDTH", 8, 22, 2}, {"MODFX REVERB SEND", 9, 22, 2},
				{"DELAY TIME L", 12, 22, 2}, {"DELAY TIME R", 12, 25, 2}, {"DELAY FEEDBACK", 13, 22, 2},
				{"DELAY STEREO WIDTH", 14, 22, 2}, {"DELAY REVERB SEND", 15, 22, 2},
				{"REVERB ROOM SIZE", 18, 22, 2}, {"REVERB DECAY", 19, 22, 2}, {"REVERB SHIMMER", 19, 25, 2},
				{"REVERB MOD DEPTH", 20, 22, 2}, {"REVERB MOD FREQ", 20, 25, 2}, {"REVERB STEREO WIDTH", 21, 22, 2},
			},
			// Seen on 6.6.5: KEY, then a row per note from C: EN (ON or
			// --) and OFFSET in semitones and hundredths (-24.00 to
			// +24.00, two cursor stops), TUNE (two stops) and NAME. OFFSET's
			// sign is drawn left of the cursor (C  ON-01.00, the cursor on
			// 01), so its cell starts a column before; TUNE's cursor covers
			// 440. with its dot, the hundredths being TUNE CENTS.
			"scale": {
				{"KEY", 5, 7, 2},
				{"C EN", 7, 4, 2}, {"C OFFSET", 7, 6, 3}, {"C CENTS", 7, 10, 2},
				{"C# EN", 8, 4, 2}, {"C# OFFSET", 8, 6, 3}, {"C# CENTS", 8, 10, 2},
				{"D EN", 9, 4, 2}, {"D OFFSET", 9, 6, 3}, {"D CENTS", 9, 10, 2},
				{"D# EN", 10, 4, 2}, {"D# OFFSET", 10, 6, 3}, {"D# CENTS", 10, 10, 2},
				{"E EN", 11, 4, 2}, {"E OFFSET", 11, 6, 3}, {"E CENTS", 11, 10, 2},
				{"F EN", 12, 4, 2}, {"F OFFSET", 12, 6, 3}, {"F CENTS", 12, 10, 2},
				{"F# EN", 13, 4, 2}, {"F# OFFSET", 13, 6, 3}, {"F# CENTS", 13, 10, 2},
				{"G EN", 14, 4, 2}, {"G OFFSET", 14, 6, 3}, {"G CENTS", 14, 10, 2},
				{"G# EN", 15, 4, 2}, {"G# OFFSET", 15, 6, 3}, {"G# CENTS", 15, 10, 2},
				{"A EN", 16, 4, 2}, {"A OFFSET", 16, 6, 3}, {"A CENTS", 16, 10, 2},
				{"A# EN", 17, 4, 2}, {"A# OFFSET", 17, 6, 3}, {"A# CENTS", 17, 10, 2},
				{"B EN", 18, 4, 2}, {"B OFFSET", 18, 6, 3}, {"B CENTS", 18, 10, 2},
				{"TUNE", 19, 7, 3}, {"TUNE CENTS", 19, 11, 2}, {"NAME", 20, 7, 16},
			},
			// The EQ editors, seen on 6.6.5: the same table on each.
			"mix eq": eqCells(), "modfx eq": eqCells(), "delay eq": eqCells(), "reverb eq": eqCells(),
		},
		// The mixer's output row, on a Model:02 with 6.6.5: OUTPUT VOL, the
		// headphones' level, with a headset in the jack, and SPEAKER VOL, the
		// speaker's, without; two levels, the row showing the one in use.
		PlacedLabels: map[string][]string{"OUTPUT VOL": {"SPEAKER VOL"}},
		// MODFX MOD TYPE stepped through these on 6.6.5 (00CHORUS to 03COMB).
		PlacedChoices: map[string][]string{"MODFX MOD TYPE": {"CHORUS", "PHASER", "FLANGER", "COMB"}},
		// From the manual [p. 32-33], in its order.
		EQTypes: []string{"LOWCUT", "LOWSHELF", "BELL", "BANDPASS", "HI.SHELF", "HI.CUT", "ALLPASS"},
		EQModes: []string{"STEREO", "MID", "SIDE", "LEFT", "RIGHT"},
		// GAIN went from -40.00 to 40.00 on the mix's EQ (6.6.5): -41 and
		// 99 stuck there.
		EQGain:  [2]float64{-40, 40},
		Blocks:  []string{"inst. mods"},
		Prompt:  Prompt{OK: "OK", Cancel: "CANCEL", LoseInstrument: "LOSE CHANGES TO INSTRUMENT?"},
		Save:    Save{Title: "SELECT SAVE DIRECTORY", Here: "SAVE TO ", Overwrite: "OVERWRITE EXISTING SONG?", Ext: ".m8s"},
		Load:    Load{Title: "LOAD PROJECT", Ask: "LOSE CHANGES TO CURRENT SONG?"},
		Browser: Browser{Up: "/..", DirPrefix: "/"},
		Picker:  Picker{HeaderMark: ">", FirstCol: 1, Stride: 4, Width: 3},
		// Model:02, firmware 6.6.5 (md/protocol-notes.md).
		// Seen on 6.6.5: a full grid (the third row ends with a space).
		CharPicker: CharPicker{Random: "RANDOM", Layouts: []string{"ABC>", "QWERTY>"},
			Keys:       []string{"1234567890", "QWERTYUIOP", "ASDFGHJKL ", "ZXCVBNM_-+", "!@#$%^&=()"},
			KeysLayout: "QWERTY>", FirstRow: 9, FirstCol: 9, Stride: 2},
		CellFormats: map[string]string{
			// An EQ editor's values: a GAIN in dB, a FREQ in Hz, a Q, or a
			// TYPE or MODE name; the screen it replaces still shows on its
			// first frame.
			"mix eq": eqFormat, "modfx eq": eqFormat, "delay eq": eqFormat, "reverb eq": eqFormat,
			"song":       `[0-9A-F]{2}|--`,
			"phrase":     `[0-9A-F]{2}|--`,
			"transpose":  `[0-9A-F]{2}`,
			"note":       `[A-G][-#][0-9A-F]|---|[A-Z]{3}`,
			"volume":     `[0-9A-F]{2}|--`,
			"instrument": `[0-9A-F]{2}|--`,
			"fx":         `[A-Z0-9]{3}|---`,
			"fx_value":   `[0-9A-F]{2}`,
			"mixer":      `[0-9A-F]{2}`,
			// A row of a phrase or table, its number then its cells ("8 --- --
			// -- ---00", "F 00 -- ---00"): an instrument view whose title is
			// drawn over the grid it replaces shows such rows as parameters
			// (6.6.5), which are no instrument's.
			"grid row": `[0-9A-F] (?:---|OFF|[A-G][-#][0-9A-F]|[0-9A-F]{2})(?: \S+)+`,

			// A groove's ticks, seen on 6.6.5: 06, or -- past its last step.
			"ticks": `[0-9A-F]{2}|--`,
			// The effect settings' values: hex, MOD TYPE a number and a name
			// (00CHORUS).
			"effect settings": `[0-9A-F]{2}(?:[A-Z][A-Z0-9 .+-]*)?`,
			// The scale's values, by the last word of their names (6.6.5):
			// KEY a note, EN ON or --, OFFSET and CENTS numbers or -- (a note
			// that is off), TUNE 440 (its hundredths are TUNE CENTS), NAME
			// any text (MINOR-----------). An offset below zero shows -01.
			"scale KEY":    `[A-G]#?`,
			"scale EN":     `ON|--`,
			"scale OFFSET": `[-+]?\d{1,2}|--`,
			"scale CENTS":  `\d{2}|--`,
			"scale TUNE":   `\d{3}`,
			"scale NAME":   `\S.*`,
			// The project's settings, by the last word of their labels
			// (6.6.5): TEMPO 120.00, TRANSPOSE hex, GROOVE and SCALE a
			// number and a name (00DEFAULT, 00C CHROMATIC), LIVE QUANTIZ
			// 00CHAIN LEN or a number of steps, NAME its 12 characters
			// (BLANK-------). Drawn over another view, a value is caught
			// cut short (00CHA) or with that view's cells after it.
			"project TEMPO":     `\d{3}\.\d{2}`,
			"project TRANSPOSE": `[0-9A-F]{2}`,
			"project GROOVE":    `[0-9A-F]{2}.*`,
			"project SCALE":     `[0-9A-F]{2}[A-G].*`,
			"project QUANTIZ":   `00CHAIN LEN|(?:0[1-9A-F]|[1-9A-F][0-9A-F])[A-Z][A-Z ]*`,
			"project NAME":      `\S.{10}\S`,
		},
	},
	Nav: Navigation{
		MainRow: []string{"song", "chain", "phrase", "instrument", "table"},
		BackToMain: map[string]string{
			"project": "shift+down", "groove": "shift+down",
			"mixer": "shift+up", "live": "shift+left",
		},
		Reach: map[string]string{"mixer": "shift+down", "project": "shift+up", "live": "shift+left"},
		// Seen on the instrument view: up adds 16, down takes 16 away.
		Step: map[string]string{"+1": "option+right", "-1": "option+left", "+16": "option+up", "-16": "option+down"},
		// Seen on 6.6.5: the instrument view stops at 7F; the table view
		// steps its own number on to FF (tables 80-FF, which phrases and
		// tables play with TBX).
		// Grooves stop at 1F: stepping toward 20 stuck there (6.6.5).
		Last: map[string]int{"instrument": 0x7F, "table": 0xFF, "scale": 0x0F, "groove": 0x1F},
		// The view map puts the modulators (M) above the instrument (I).
		Mods: Hop{Kind: "inst. mods", There: "shift+up", Back: "shift+down"},
		// The view map puts the groove (G) above the phrase (P).
		Groove: Hop{Kind: "groove", There: "shift+up", Back: "shift+down"},
		// The view map puts the effect settings (X) below the mixer (V).
		Effects: Hop{Kind: "effect settings", There: "shift+down", Back: "shift+up"},
		// The view map puts the scale (S) above the groove (G).
		Scale: Hop{Kind: "scale", There: "shift+up", Back: "shift+down"},
		// The view map puts the instrument pool above the modulators (M).
		Pool: Hop{Kind: "instrument pool", There: "shift+up", Back: "shift+down"},
		// PROJECT > MIDI > MAPPINGS; OPTION goes back.
		Mappings: ProjectItem{Label: "MIDI", Item: "MAPPINGS", Kind: "midi mapping"},
		// The mixer's EQ button, and the INPUT EQ of each effect block
		// (6.6.5). An instrument's EQ is a bank number, not a button.
		EQ: map[string]EQButton{
			"MIX":    {View: "mixer", Kind: "mix eq", Row: 16, Col: 28},
			"MODFX":  {View: "effect settings", Kind: "modfx eq", Row: 6, Col: 22},
			"DELAY":  {View: "effect settings", Kind: "delay eq", Row: 11, Col: 22},
			"REVERB": {View: "effect settings", Kind: "reverb eq", Row: 17, Col: 22},
		},
	},
	Edit: Editing{
		DoubleTap:      600 * time.Millisecond,
		BigStep:        16,
		TransposeStep:  12,
		NoteStep:       12,
		ProbeEmptyZero: true,
		MaxVolume:      0x7F, // phrase and table volumes stop there (Model:02, firmware 6.6.5)
		NoteInsertStep: true, // Model:02, firmware 6.6.5
		TempoBigStep:   10,   // the tempo is decimal: edit+up adds 10 (6.6.5)
		// On groove 1E (06 06), edit+up on row 0 made it 07 05 (6.6.5),
		// as the manual says (p. 26): a step of 16 is out of reach.
		GrooveSwing: true,
	},
	FX:           fx6,
	SongFX:       songFX6(),
	TicksPerBeat: 24, // the default groove is 6 ticks a 16th [p. 26]
	NewGroove:    []int{6, 6},
	Safety: Safety{
		DangerousProjectItems: []string{
			"NEW", "LOAD", "SAVE", "USB-DRIVE", "SETTINGS", "UNUSED", "PHRASES", "INST/TBL",
			"RENDER", "BUNDLE",
		},
		SafeProjectRows: []string{"MIDI"},
		// The manual (p. 31, 39): SHIFT+EDIT on these recalls the song
		// snapshot. Whether the M8 asks first is unmeasured.
		SnapshotRecall: []string{"mixer", "project"},
		// The manual: notes are inserted with the cursor on a phrase's note
		// column, previewed elsewhere. Keyjazz too (fw 6.6.5): it wrote the
		// step's volume and instrument, and cleared its note.
		KeyjazzRecords: map[string]string{"phrase": "note"},
	},
}

// eqBands are an EQ editor's bands and the columns of their values;
// eqParams its rows (6.6.5).
var (
	eqBands = []struct {
		name string
		col  int
	}{{"LOW", 7}, {"MID", 18}, {"HIGH", 29}}
	eqParams = []struct {
		name string
		row  int
	}{{"GAIN", 17}, {"FREQ", 18}, {"Q", 19}, {"TYPE", 20}, {"MODE", 21}}
)

// eqCells are the values of an EQ editor: "LOW GAIN", "MID TYPE"... A
// GAIN below zero has its sign drawn left of the cursor (-02.25, the
// cursor on 02.25; 6.6.5), so its cell starts a column before.
func eqCells() []Cell {
	var cells []Cell
	for _, p := range eqParams {
		for _, b := range eqBands {
			if p.name == "GAIN" {
				cells = append(cells, Cell{b.name + " " + p.name, p.row, b.col - 1, 10})
				continue
			}
			cells = append(cells, Cell{b.name + " " + p.name, p.row, b.col, 9})
		}
	}
	return cells
}

// eqFormat is a fully drawn EQ editor value.
const eqFormat = `-?\d{1,2}\.\d{2}|\d{1,5}K?|[A-Z][A-Z.]*[A-Z]`
