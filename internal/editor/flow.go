package editor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"omm8/internal/model"
	"omm8/internal/songflow"
)

// empty tells whether a song cell's text is empty ("--", "").
func empty(cell string) bool { return strings.Trim(cell, "-") == "" }

// songReceipts are the song cells the action changed, by track, each
// track's by row: receipt indexes.
func (e *Editor) songReceipts() (keys []model.Key, byTrack map[int][]int) {
	keys = make([]model.Key, len(e.receipts))
	for k, i := range e.receiptIdx {
		keys[i] = k
	}
	byTrack = map[int][]int{}
	for i, k := range keys {
		if r := e.receipts[i]; k.Kind == model.Song && r.Before != r.After {
			byTrack[k.Track] = append(byTrack[k.Track], i)
		}
	}
	for _, idx := range byTrack {
		slices.SortFunc(idx, func(a, b int) int { return cmp.Compare(keys[a].Row, keys[b].Row) })
	}
	return keys, byTrack
}

// flowNotes are notes for the song receipts, by receipt index, from the
// fresh song cells: a playing track's chains put outside the rows it
// loops on (the play row's block, as the last song view of this action
// showed it), and an emptied cell that ends a block with chains below.
// Each says what can change it (songflow.Conditions).
func (e *Editor) flowNotes() map[int][]string {
	if e.model == nil {
		return nil
	}
	m := e.model
	keys, byTrack := e.songReceipts()
	sv, ok := m.LastSongView()
	if ok && sv.Seen.Before(e.started) {
		ok = false
	}
	notes := map[int][]string{}
	for _, t := range slices.Sorted(maps.Keys(byTrack)) {
		idx := byTrack[t]
		if p, playing := sv.Rows[t]; ok && playing {
			if first, gap, loop := loopAt(m, t, p); loop {
				var rows []int
				at := -1
				for _, i := range idx {
					if r := keys[i].Row; !empty(e.receipts[i].After) && (r < first || r >= gap) {
						rows = append(rows, r)
						if at < 0 {
							at = i
						}
					}
				}
				if at >= 0 {
					notes[at] = append(notes[at], fmt.Sprintf("track %d: chains on rows %s outside its loop, rows %s (song rows); %s",
						t, model.Spans(rows), songflow.Span(first, gap-1), songflow.Conditions(m, t, first, gap-1)))
				}
			}
		}
		for _, i := range idx {
			r := keys[i].Row
			if empty(e.receipts[i].Before) || !empty(e.receipts[i].After) || r == 0 {
				continue
			}
			if c, ok := songflow.Chain(m, r-1, t); !ok || c == "" {
				continue
			}
			next := nextChain(m, t, r)
			first, ok := songflow.Top(m, t, r-1)
			if next < 0 || !ok {
				continue
			}
			notes[i] = append(notes[i], fmt.Sprintf("track %d: empty row %02X ends rows %s, chains from row %02X not played from them (song rows); %s",
				t, r, songflow.Span(first, r-1), next, songflow.Conditions(m, t, first, r-1)))
		}
	}
	return notes
}

// loopAt is the block a track loops on when it plays row p: first to
// gap-1. ok is false when p is empty or a cell is unseen.
func loopAt(m *model.Model, track, p int) (first, gap int, ok bool) {
	if c, seen := songflow.Chain(m, p, track); !seen || c == "" {
		return 0, 0, false
	}
	first, ok1 := songflow.Top(m, track, p)
	gap, ok2 := songflow.Gap(m, track, p)
	return first, gap, ok1 && ok2
}

// nextChain is the first row after r holding a chain, every cell between
// seen; -1 when there is none, or a cell between is unseen.
func nextChain(m *model.Model, track, r int) int {
	for r++; r < songflow.Rows; r++ {
		c, ok := songflow.Chain(m, r, track)
		if !ok {
			return -1
		}
		if c != "" {
			return r
		}
	}
	return -1
}

// recordChains tells the model the chains the action put in song cells
// (model.WroteChain), for m8_state to list until they play. A chain that
// only moved within its track (another of its cells held it before, as
// rows inserted above push it down) is not new.
func (e *Editor) recordChains() {
	if e.model == nil {
		return
	}
	keys, byTrack := e.songReceipts()
	for _, idx := range byTrack {
		before := map[string]bool{}
		for _, i := range idx {
			before[strings.TrimSpace(e.receipts[i].Before)] = true
		}
		for _, i := range idx {
			if after := strings.TrimSpace(e.receipts[i].After); !empty(after) && !before[after] {
				e.model.WroteChain(keys[i], after)
			}
		}
	}
}
