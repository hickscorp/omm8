package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"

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
	for {
		rec, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if rec.Dir == recording.ToM8 {
			counts["sent"]++
			if len(rec.Data) == 2 && rec.Data[0] == 'C' {
				b := wire.Buttons(rec.Data[1])
				if *steps && b != 0 && held == 0 { // the screen right before each new chord
					step++
					show(fmt.Sprintf("before press #%d (%s) @ %.2fs", step, b, rec.At.Seconds()))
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

	show("final")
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
