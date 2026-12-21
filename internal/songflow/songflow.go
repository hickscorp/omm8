// Package songflow tells how the song plays, from the song cells, chains
// and phrases omm8 has seen: where each track loops, and the phrase
// effects that can change that (SNG, HOPFF; md/protocol-notes.md).
//
// Each track goes down its own column and loops at its first empty cell,
// back to the row after the empty cell above. That is a fact about the
// song rows only: a phrase's SNG or HOPFF, a live cue or the player can
// change where a track plays. Answers say which.
//
// Only fresh cells count: a song cell it needs and hasn't seen makes it
// claim nothing.
package songflow

import (
	"fmt"
	"slices"
	"strings"

	"omm8/internal/model"
)

// Rows is the number of song rows (00-FF).
const Rows = 256

// gridRows is the rows of a chain or a phrase (0-F).
const gridRows = 16

// fxSlots are a phrase step's effect columns.
var fxSlots = []string{"fx1", "fx2", "fx3"}

// Chain is the chain in a song cell, "" when empty; ok is false when the
// cell isn't fresh.
func Chain(m *model.Model, row, track int) (chain string, ok bool) {
	return m.Fresh(model.SongKey(row, track))
}

// Top is the first row of the block holding row r: the row after the
// empty cell above it, or 00.
func Top(m *model.Model, track, r int) (int, bool) {
	for ; r > 0; r-- {
		v, ok := Chain(m, r-1, track)
		if !ok {
			return 0, false
		}
		if v == "" {
			return r, true
		}
	}
	return 0, true
}

// Gap is the first empty row after r, where the track loops; Rows when
// the column is filled down to FF.
func Gap(m *model.Model, track, r int) (int, bool) {
	for r++; r < Rows; r++ {
		v, ok := Chain(m, r, track)
		if !ok {
			return 0, false
		}
		if v == "" {
			return r, true
		}
	}
	return Rows, true
}

// Below is the first row after r holding a chain, among those seen.
func Below(m *model.Model, track, r int) (int, bool) {
	for r++; r < Rows; r++ {
		if v, ok := Chain(m, r, track); ok && v != "" {
			return r, true
		}
	}
	return 0, false
}

// Above is the last row before r holding a chain, -1 when none.
func Above(m *model.Model, track, r int) (int, bool) {
	for r--; r >= 0; r-- {
		v, ok := Chain(m, r, track)
		if !ok {
			return 0, false
		}
		if v != "" {
			return r, true
		}
	}
	return -1, true
}

// Conditions is what can make a track that plays its song rows first to
// last play others: the flow effects in the seen phrases of their chains
// ("flow FX: SNG 04: phrase 1A step 7"), the chains and phrases not seen
// ("flow FX not checked: phrases 1A 1B unseen"), or "flow FX: none"; and
// in live mode (as the model last saw the song view) "unless cued".
func Conditions(m *model.Model, track, first, last int) string {
	live := m.UI().Live
	return ConditionsLive(m, track, first, last, live != nil && *live)
}

// ConditionsLive is Conditions, live telling whether the M8 is in live
// mode: for a caller that read it before an action that may leave it.
func ConditionsLive(m *model.Model, track, first, last int, live bool) string {
	var chains []string
	for r := first; r <= last; r++ {
		if c, ok := Chain(m, r, track); ok && c != "" && !slices.Contains(chains, c) {
			chains = append(chains, c)
		}
	}
	var phrases, unseenChains, finds []string
	for _, c := range chains {
		n := hexNum(c)
		ps, seen := []string{}, true
		for row := range gridRows {
			p, ok := m.Fresh(model.GridKey(model.Chain, n, row, "phrase"))
			if !ok {
				seen = false
				break
			}
			if p != "" {
				ps = append(ps, p)
			}
		}
		if !seen {
			unseenChains = append(unseenChains, c)
			continue
		}
		for _, p := range ps {
			if !slices.Contains(phrases, p) {
				phrases = append(phrases, p)
			}
		}
	}
	var unseen, unseenPhrases []string
	if len(unseenChains) > 0 {
		unseen = append(unseen, "chains "+list(unseenChains, " "))
	}
	for _, p := range phrases {
		f, seen := phraseFX(m, hexNum(p))
		for _, x := range f {
			finds = append(finds, fmt.Sprintf("%s: phrase %s step %s", x.fx, p, x.step))
		}
		if !seen {
			unseenPhrases = append(unseenPhrases, p)
		}
	}
	if len(unseenPhrases) > 0 {
		unseen = append(unseen, "phrases "+list(unseenPhrases, " "))
	}
	var out []string
	if len(finds) > 0 {
		out = append(out, "flow FX: "+list(finds, ", "))
	}
	if len(unseen) > 0 {
		out = append(out, "flow FX not checked: "+strings.Join(unseen, ", ")+" unseen")
	}
	if len(out) == 0 {
		out = append(out, "flow FX: none")
	}
	if live {
		out = append(out, "unless cued")
	}
	return strings.Join(out, "; ")
}

// find is a flow effect on a phrase step.
type find struct{ fx, step string }

// phraseFX are the SNG and HOPFF on phrase n's fresh steps; seen is false
// when a step's effects aren't all fresh.
func phraseFX(m *model.Model, n int) (finds []find, seen bool) {
	seen = true
	for step := range gridRows {
		for _, slot := range fxSlots {
			fx, ok1 := m.Fresh(model.GridKey(model.Phrase, n, step, slot))
			v, ok2 := m.Fresh(model.GridKey(model.Phrase, n, step, slot+"_value"))
			if !ok1 || !ok2 {
				seen = false
				continue
			}
			switch {
			case fx == "SNG":
				finds = append(finds, find{"SNG " + v, fmt.Sprintf("%X", step)})
			case fx == "HOP" && v == "FF":
				finds = append(finds, find{"HOPFF", fmt.Sprintf("%X", step)})
			}
		}
	}
	return finds, seen
}

// maxList is how many items list names.
const maxList = 4

// list joins items with sep, the first maxList of them, then "+N".
func list(items []string, sep string) string {
	if len(items) <= maxList {
		return strings.Join(items, sep)
	}
	return strings.Join(items[:maxList], sep) + fmt.Sprintf("%s+%d", sep, len(items)-maxList)
}

// hexNum is a hex number, -1 when it isn't one.
func hexNum(s string) int {
	var n int
	if _, err := fmt.Sscanf(s, "%X", &n); err != nil {
		return -1
	}
	return n
}

// Span is "03" or "03-05".
func Span(first, last int) string {
	if first == last {
		return fmt.Sprintf("%02X", first)
	}
	return fmt.Sprintf("%02X-%02X", first, last)
}
