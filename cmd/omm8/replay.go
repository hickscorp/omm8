package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math/bits"
	"os"
	"sort"
	"strings"

	"omm8/internal/raster"
	"omm8/internal/recording"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// replay prints what a recording shows: the screen at its end (or before
// each press), the profile and a count of the packets.
func replay(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	steps := fs.Bool("steps", false, "show the screen before each press")
	verbose := fs.Bool("v", false, "list the system info and unknown packets as they come")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("replay needs one recording")
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := recording.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s: %w", fs.Arg(0), err)
	}

	screen := raster.NewScreen(raster.DefaultConfig())
	var dec wire.SLIPDecoder
	var parser wire.Parser
	counts := map[string]int{}
	var held wire.Buttons
	step := 0
	show := func(label string) {
		fmt.Fprintf(out, "===== %s =====\n%s\n", label, screen.Render())
	}
	// A step runs from the first button down to the last one up: its
	// screen is the one before it, shown once the whole chord is known.
	var before string
	var at float64
	var c chord
	endStep := func() {
		step++
		fmt.Fprintf(out, "===== before press #%d (%s) @ %.2fs =====\n%s\n", step, c, at, before)
	}
	truncated := false
	for {
		rec, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, recording.ErrTruncated) {
			truncated = true
			break
		}
		if err != nil {
			return err
		}
		if rec.Dir == recording.ToM8 {
			counts["sent"]++
			if len(rec.Data) == 2 && rec.Data[0] == 'C' {
				b := wire.Buttons(rec.Data[1])
				if *steps {
					if b != 0 && held == 0 {
						before, at, c = screen.Render(), rec.At.Seconds(), chord{}
					}
					c.add(held, b)
					if b == 0 && held != 0 {
						endStep()
					}
				}
				held = b
			}
			continue
		}
		for _, p := range dec.Feed(rec.Data) {
			pkt := parser.Parse(p)
			counts[fmt.Sprintf("%T", pkt)[len("wire."):]]++
			switch pkt.(type) {
			case wire.SystemInfo, wire.Unknown:
				if *verbose {
					fmt.Fprintf(out, "%+v\n", pkt)
				}
			}
			screen.Apply(pkt)
		}
	}
	if *steps && held != 0 { // the recording ends with buttons down
		endStep()
	}

	show("final")
	if truncated {
		fmt.Fprintln(out, "the recording ends in a cut record (omm8 stopped mid-write, or the disk filled): this is what came before it")
	}
	if screen.Profile == nil {
		fmt.Fprintln(out, "no system info (the recording starts after the handshake): assuming", raster.FallbackName())
	} else {
		fmt.Fprintln(out, screen.Profile)
		for _, n := range screen.Profile.Notes {
			fmt.Fprintln(out, "  guess:", n)
		}
	}
	fmt.Fprintln(out, "view:", view.Parse(screen).Summary())
	names := make([]string, 0, len(counts))
	for n := range counts {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(out, "%-10s %d\n", n, counts[n])
	}
	return nil
}

// chord is the buttons of one step: every button held in it, and how many
// times each other than SHIFT, EDIT and OPTION went down, so that
// edit+left*2 reads as such rather than as its first button.
type chord struct {
	held    wire.Buttons
	presses [8]int
}

// add notes the buttons going from prev to now.
func (c *chord) add(prev, now wire.Buttons) {
	c.held |= now
	for i := range c.presses {
		if b := wire.Buttons(1) << i; now&b != 0 && prev&b == 0 && b&wire.Modifiers == 0 {
			c.presses[i]++
		}
	}
}

// String names the chord as press takes it: "edit+left*2".
func (c chord) String() string {
	var parts []string
	if m := c.held & wire.Modifiers; m != 0 {
		parts = append(parts, m.String())
	}
	for _, b := range []wire.Buttons{wire.Play, wire.Up, wire.Down, wire.Left, wire.Right} {
		i := bits.TrailingZeros8(uint8(b))
		switch n := c.presses[i]; {
		case n == 1:
			parts = append(parts, b.String())
		case n > 1:
			parts = append(parts, fmt.Sprintf("%s*%d", b, n))
		}
	}
	return strings.Join(parts, "+")
}
