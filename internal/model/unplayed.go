package model

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// LastSongView is where the tracks played when a song view last showed;
// ok is false when none showed since the last stale mark.
func (m *Model) LastSongView() (SongView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.songView
	if v.Seen.IsZero() || v.Seen.Before(m.staleBefore) {
		return SongView{}, false
	}
	v.Rows, v.Playing = maps.Clone(v.Rows), slices.Clone(v.Playing)
	return v, true
}

// WroteChain records that omm8 put chain into song cell k: Unplayed lists
// it until the track's play marker is seen arriving on it, or the cell
// holds something else. Recording the same chain again keeps what was
// seen since.
func (m *Model) WroteChain(k Key, chain string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.unplayed[k]; ok && u.chain == chain {
		return
	}
	if m.unplayed == nil {
		m.unplayed = map[Key]*unplayed{}
	}
	last := -1
	if r, ok := m.songView.Rows[k.Track]; ok && !m.songView.Seen.Before(m.staleBefore) {
		last = r
	}
	m.unplayed[k] = &unplayed{chain: chain, last: last}
}

// notePlayed follows the unplayed chains' tracks in a song view's play
// markers (track -> song row). A marker arriving on the chain's row plays
// it. The caller holds the lock.
func (m *Model) notePlayed(rows map[int]int) {
	for k, u := range m.unplayed {
		if !m.holds(k, u.chain) {
			delete(m.unplayed, k)
			continue
		}
		u.seen = true
		r, ok := rows[k.Track]
		if !ok {
			continue
		}
		if r == k.Row && u.last != k.Row {
			delete(m.unplayed, k)
			continue
		}
		switch {
		case len(u.rows) == 0:
			u.passes = 1
		case r < u.last:
			u.passes++
		}
		if !slices.Contains(u.rows, r) {
			u.rows = append(u.rows, r)
		}
		u.last = r
	}
}

// holds tells whether song cell k still holds chain, fresh. The caller
// holds the lock.
func (m *Model) holds(k Key, chain string) bool {
	e, ok := m.cells[k]
	return ok && !e.Seen.Before(m.staleBefore) && e.Value == chain
}

// maxUnplayed is how many unplayed chains Unplayed lists.
const maxUnplayed = 8

// Unplayed lists the chains omm8 put in the song that their track hasn't
// played since, by row then track: "row 04 track 2: not played; played
// 00-01 x3 since", or "not observed" when no song view showed since. It
// forgets those overwritten. nil when there are none.
func (m *Model) Unplayed() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []Key
	for k, u := range m.unplayed {
		if !m.holds(k, u.chain) {
			delete(m.unplayed, k)
			continue
		}
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b Key) int { return cmp.Or(a.Row-b.Row, a.Track-b.Track) })
	var out []string
	for i, k := range keys {
		if i == maxUnplayed {
			out = append(out, fmt.Sprintf("+%d more", len(keys)-maxUnplayed))
			break
		}
		u := m.unplayed[k]
		s := fmt.Sprintf("row %02X track %d: ", k.Row, k.Track)
		switch {
		case !u.seen:
			s += "not observed (no song view since)"
		case len(u.rows) == 0:
			s += "not played; track not seen playing since"
		default:
			s += "not played; played " + Spans(u.rows)
			if u.passes > 1 {
				s += fmt.Sprintf(" x%d", u.passes)
			}
			s += " since"
		}
		out = append(out, s)
	}
	return out
}

// Spans writes rows as hex ranges: "00-01 04".
func Spans(rows []int) string {
	rows = slices.Clone(rows)
	slices.Sort(rows)
	var parts []string
	for i := 0; i < len(rows); {
		j := i
		for j+1 < len(rows) && rows[j+1] == rows[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%02X-%02X", rows[i], rows[j]))
		} else {
			parts = append(parts, fmt.Sprintf("%02X", rows[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, " ")
}
