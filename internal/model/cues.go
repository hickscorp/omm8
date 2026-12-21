package model

import (
	"maps"
	"slices"
	"time"

	"omm8/internal/view"
)

// cue is a song row cued on a track in live mode, and when its marker was
// last seen.
type cue struct {
	row  int
	seen time.Time
}

// cueLasts is how long a cued row stays known after its marker was last
// seen: the marker blinks about four times a second (md/protocol-notes.md),
// and the observer may miss a few of its frames.
const cueLasts = time.Second

// recentSong is how old the last song view can be for its play rows to
// tell a track's playing marker from its cued one.
const recentSong = 2 * time.Second

// cueMarks reads a song view's play markers: each track's playing row, and
// the rows cued in live mode. A cued row's marker blinks beside the
// playing one, drawn alike, until the cue starts at the next quantize
// point; one screen can't tell them apart (view.SongMarks). Of a track's
// markers, the playing one is the row it was seen playing just before,
// or the one left when the row known cued is set aside. A track whose
// playing marker can't be told is left out of the play rows. The caller
// holds the lock.
func (m *Model) cueMarks(v view.View, now time.Time) (rows, cued map[int]int) {
	rows = maps.Clone(v.SongPlayRows)
	var prev map[int]int
	if s := m.songView; !s.Seen.Before(m.staleBefore) && now.Sub(s.Seen) <= recentSong {
		prev = s.Rows
	}
	for t, marks := range v.SongMarks {
		play := -1
		if p, ok := prev[t]; ok && slices.Contains(marks, p) {
			play = p
		} else if c, ok := m.cues[t]; ok && slices.Contains(marks, c.row) && len(marks) == 2 {
			play = marks[0]
			if play == c.row {
				play = marks[1]
			}
		}
		if play < 0 {
			continue
		}
		if rows == nil {
			rows = map[int]int{}
		}
		rows[t] = play
		for _, r := range marks {
			if r != play {
				if m.cues == nil {
					m.cues = map[int]cue{}
				}
				m.cues[t] = cue{r, now}
				break
			}
		}
	}
	for t, c := range m.cues {
		// A cue ends when its track plays the row, or its marker is gone.
		if r, ok := rows[t]; (ok && r == c.row) || now.Sub(c.seen) > cueLasts || len(v.PlayingTracks) == 0 {
			delete(m.cues, t)
			continue
		}
		if cued == nil {
			cued = map[int]int{}
		}
		cued[t] = c.row
	}
	return rows, cued
}
