// Command presstime reads omm8 recordings and says where the time between
// presses goes: per pair of chords, how long from one press to the next,
// how long the M8 drew after a press, and how long omm8 waited once it stopped.
// With -runs, it prints each recording's presses as runs of the same chord
// ("down×15"), a line per pause over 300 ms.
//
//	go run ./tools/dev/presstime [-runs] [-top N] FILE.bin...
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"omm8/internal/recording"
	"omm8/internal/wire"
)

// apart is a pause that separates two actions: gaps longer than this are
// not counted as time between the presses of one action.
const apart = 3 * time.Second

func main() {
	runs := flag.Bool("runs", false, "print the presses as runs of the same chord")
	top := flag.Int("top", 14, "how many chord pairs to list")
	flag.Parse()
	var gap, draw, idle []time.Duration
	by := map[string][]time.Duration{}
	for _, f := range flag.Args() {
		recs, err := read(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, "presstime:", err)
			os.Exit(1)
		}
		presses := pressesOf(recs)
		var total time.Duration
		for k := 0; k+1 < len(presses); k++ {
			a, b := presses[k], presses[k+1]
			g := recs[b].At - recs[a].At
			if g > apart {
				continue
			}
			total += g
			gap = append(gap, g)
			pair := chord(recs[a]) + " -> " + chord(recs[b])
			by[pair] = append(by[pair], g)
			last := time.Duration(-1)
			for i := a + 1; i < b; i++ {
				if recs[i].Dir == recording.FromM8 {
					last = recs[i].At
				}
			}
			if last >= 0 {
				draw = append(draw, last-recs[a].At)
				idle = append(idle, recs[b].At-last)
			}
		}
		fmt.Printf("%s: %d presses, %.1f s between them\n", f, len(presses), total.Seconds())
		if *runs {
			printRuns(recs, presses)
		}
	}
	pairs := make([]string, 0, len(by))
	for k := range by {
		pairs = append(pairs, k)
	}
	sort.Slice(pairs, func(i, j int) bool { return sum(by[pairs[i]]) > sum(by[pairs[j]]) })
	for _, k := range pairs[:min(len(pairs), *top)] {
		stats(k, by[k])
	}
	stats("press to next press", gap)
	stats("press to last draw", draw)
	stats("last draw to next press", idle)
}

// read reads every record of a recording.
func read(path string) ([]recording.Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := recording.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var recs []recording.Record
	for {
		rec, err := r.Next()
		if err == io.EOF {
			return recs, nil
		}
		if err != nil {
			return recs, fmt.Errorf("%s: %w", path, err)
		}
		recs = append(recs, rec)
	}
}

// pressesOf returns the records where omm8 pressed buttons: a controller
// message with any button down.
func pressesOf(recs []recording.Record) (out []int) {
	for i, rec := range recs {
		if rec.Dir == recording.ToM8 && len(rec.Data) >= 2 && rec.Data[0] == 'C' && rec.Data[1] != 0 {
			out = append(out, i)
		}
	}
	return out
}

func chord(rec recording.Record) string { return wire.Buttons(rec.Data[1]).String() }

// printRuns prints the presses as runs of the same chord, leaving out a
// modifier going down on its own for the chord after it.
func printRuns(recs []recording.Record, presses []int) {
	var line []string
	name, n := "", 0
	var start, prev time.Duration = -1, 0
	emit := func() {
		switch {
		case n > 1:
			line = append(line, fmt.Sprintf("%s×%d", name, n))
		case n == 1:
			line = append(line, name)
		}
		name, n = "", 0
	}
	flush := func() {
		if len(line) > 0 {
			fmt.Printf("%8.2fs %6.2fs  %s\n", start.Seconds(), (prev - start).Seconds(), strings.Join(line, " "))
		}
		line = nil
	}
	for _, i := range presses {
		b := wire.Buttons(recs[i].Data[1])
		if b&^wire.Modifiers == 0 && b != wire.Edit {
			continue
		}
		at := recs[i].At
		if start < 0 || at-prev > 300*time.Millisecond {
			emit()
			flush()
			start = at
		}
		if c := b.String(); c == name {
			n++
		} else {
			emit()
			name, n = c, 1
		}
		prev = at
	}
	emit()
	flush()
}

func sum(d []time.Duration) (s time.Duration) {
	for _, x := range d {
		s += x
	}
	return s
}

// stats prints the count, the sum and the 10th, 50th and 90th percentiles.
func stats(name string, d []time.Duration) {
	if len(d) == 0 {
		return
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	q := func(f float64) time.Duration { return d[int(f*float64(len(d)-1))].Round(time.Millisecond) }
	fmt.Printf("%-28s n=%5d sum=%6.1fs p10=%v p50=%v p90=%v\n", name, len(d), sum(d).Seconds(), q(.1), q(.5), q(.9))
}
