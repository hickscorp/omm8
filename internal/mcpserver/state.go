package mcpserver

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/turns"
)

// m8_state is called often over a long session: its answer stays small.

// maxStateChanges is how many of the user's changes m8_state lists.
const maxStateChanges = 40

// changeReport is m8_state's changes: the user's, one per cell (from its
// first value to its last), the latest maxStateChanges of them, and how
// many were left out; then how many cells omm8 was seen changing on screen
// (not every cell it wrote: one written and left at once may not be seen;
// its answers' receipts list them all). Stepping one parameter from SAW to
// PULSE shows each value in between: that is one change.
func changeReport(changes []model.Change, now time.Time) (list []map[string]any, older, ours int) {
	user := map[string]*model.Change{}
	omm8 := map[string]bool{}
	for _, c := range changes {
		if c.Source != "user" {
			omm8[c.Cell] = true
			continue
		}
		if u, ok := user[c.Cell]; ok {
			u.After, u.At = c.After, c.At
			continue
		}
		user[c.Cell] = &c
	}
	var kept []*model.Change
	for _, c := range user {
		if c.Before != c.After { // put back as it was: no change
			kept = append(kept, c)
		}
	}
	slices.SortFunc(kept, func(a, b *model.Change) int { return a.At.Compare(b.At) })
	if len(kept) > maxStateChanges {
		older = len(kept) - maxStateChanges
		kept = kept[older:]
	}
	list = []map[string]any{}
	for _, c := range kept {
		list = append(list, c.Report(now))
	}
	return list, older, len(omm8)
}

// knownReport is what omm8 has seen, as number ranges by kind, such as
// {"phrase": "00-0F 1A"}, from model.Known's "phrase 1A".
func knownReport(known []string) map[string]string {
	byKind := map[string][]int{}
	for _, k := range known {
		kind, num, _ := strings.Cut(k, " ")
		n, err := strconv.ParseInt(num, 16, 32)
		if err != nil {
			continue
		}
		byKind[kind] = append(byKind[kind], int(n))
	}
	out := map[string]string{}
	for kind, nums := range byKind {
		slices.Sort(nums)
		var parts []string
		for i := 0; i < len(nums); {
			j := i
			for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
				j++
			}
			if j > i {
				parts = append(parts, fmt.Sprintf("%02X-%02X", nums[i], nums[j]))
			} else {
				parts = append(parts, fmt.Sprintf("%02X", nums[i]))
			}
			i = j + 1
		}
		out[kind] = strings.Join(parts, " ")
	}
	return out
}

// compactJSON is v, an object, with one key per line and each value on
// its line: easy to read, and much shorter than fully indented.
func compactJSON(v map[string]any) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		val, err := turns.JSON(v[k], "")
		if err != nil { // NaN, say: the answer stays JSON, and says so
			val, _ = turns.JSON("not encoded: "+err.Error(), "")
		}
		key, _ := turns.JSON(k, "")
		if list, ok := v[k].([]map[string]any); ok && len(list) > 0 {
			// A list of objects: one per line.
			var items []string
			for _, item := range list {
				line, err := turns.JSON(item, "")
				if err != nil {
					line, _ = turns.JSON("not encoded: "+err.Error(), "")
				}
				items = append(items, "  "+string(line))
			}
			val = []byte("[\n" + strings.Join(items, ",\n") + "\n ]")
		}
		sep := ","
		if i == len(keys)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "\n %s: %s%s", key, val, sep)
	}
	b.WriteString("\n}")
	return b.String()
}

// state is m8_state's answer, with the changes since reader's last call.
func (s *Server) state(reader string) string {
	now := time.Now()
	ui := s.model.UI()
	changes, older, ours := changeReport(s.model.ChangesSince(reader), now)
	var number any
	if ui.Number != nil {
		number = fmt.Sprintf("%02X", *ui.Number)
	}
	active, what := s.model.UserActive()
	var ago, last any
	if !active.IsZero() {
		ago = math.Round(now.Sub(active).Seconds()*10) / 10
	}
	if what != "" {
		last = what
	}
	var message any
	if ui.Message != "" {
		message = ui.Message
	}
	isPlaying, playing := playback(ui, s.profile().Firmware.Layout.NoTrackDisplay)
	var notes any = ui.NowPlaying
	if isPlaying == nil { // the track display doesn't show
		notes = nil
	}
	maps := s.midiMapsReport() // the CCs omm8 knows mapped, or null when there are none
	state := map[string]any{
		"view": ui.Kind, "number": number, "live": ui.Live, "claimed": s.turns.Claimed(),
		"cursor":            s.cursorReport(ui),
		"playing":           isPlaying,
		"playing_tracks":    playing,
		"play_row":          ui.PlayRow,
		"song_play_rows":    songPlayRows(ui.SongPlayRows),
		"song_cued_rows":    songPlayRows(ui.SongCued),
		"track_notes":       notes,
		"prompt":            ui.Prompt,
		"message":           message,
		"user_active_s_ago": ago,
		"user_last_action":  last,
		"changes":           changes,
		"older_changes":     older,
		"omm8_changes":      ours,
		"known":             knownReport(s.model.Known()),
		"midi_maps":         maps,
		"sweeps":            s.sweepsReport(now),
		"batches":           s.bat.report(now, reader),
		"unplayed":          s.model.Unplayed(),
	}
	if u := s.uiStatus.Load(); u != nil { // only with --ui
		state["ui"] = *u
	}
	if a := s.hearingState(); a != nil { // only with --audio
		state["audio"] = a
	}
	if c := s.clockState(); c != nil { // only with --clock
		state["clock"] = c
	}
	return compactJSON(state)
}

// playback is m8_state's playing and playing_tracks. Playback shows in the
// track display, which a prompt covers and some views (blind) leave blank:
// there whether the song plays is unknown (null), not false.
func playback(ui model.UI, blind []string) (playing, tracks any) {
	if ui.Prompt != nil || slices.Contains(blind, ui.Kind) {
		return nil, nil
	}
	if len(ui.Playing) > 0 {
		tracks = ui.Playing
	}
	return len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0, tracks
}

// songPlayRows writes the song row of each playing track in hex, as the
// M8 shows it: {"1": "00", "5": "01"}. null when none shows.
func songPlayRows(rows map[int]int) map[string]string {
	if len(rows) == 0 {
		return nil
	}
	out := map[string]string{}
	for t, r := range rows {
		out[fmt.Sprint(t)] = fmt.Sprintf("%02X", r)
	}
	return out
}

// cursorReport is m8_state's cursor. row is decimal, as it always was: on
// the grid and list views row_hex is the same row in hex, as the other
// tools take it ("10" for song row 16, "F" for a phrase's last step);
// elsewhere row is the screen line, and there is no row_hex.
func (s *Server) cursorReport(ui model.UI) map[string]any {
	out := map[string]any{"row": ui.CursorRow, "column": ui.CursorColumn, "text": ui.CursorText}
	if ui.CursorRow == nil {
		return out
	}
	_, list := s.profile().Firmware.Layout.Lists[ui.Kind]
	switch {
	case ui.Kind == "chain" || ui.Kind == "phrase" || ui.Kind == "table" || ui.Kind == "groove":
		out["row_hex"] = fmt.Sprintf("%X", *ui.CursorRow)
	case ui.Kind == "song" || ui.Kind == "live" || list:
		out["row_hex"] = fmt.Sprintf("%02X", *ui.CursorRow)
	}
	return out
}
