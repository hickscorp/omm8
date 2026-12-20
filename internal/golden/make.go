package golden

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"omm8/internal/raster"
	"omm8/internal/recording"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// Quiet is how long the view's text must be still before a frame is taken,
// as the observer waits before it reads the screen.
const Quiet = 80 * time.Millisecond

// Make reads a recording as omm8 does and returns its golden frames: once
// no text was drawn in the view's area (left of 85% of the width) for
// Quiet, as the observer reads, and before each message omm8 sent, as the
// editor reads. A frame identical to the previous one is left out.
func Make(recordingPath string) (*File, error) { return MakeWith(recordingPath, nil) }

// MakeWith is Make with every colour the M8 drew replaced by paint's, as
// if the M8 had another theme. A nil paint keeps the colours.
func MakeWith(recordingPath string, paint func(wire.Color) wire.Color) (*File, error) {
	f, err := os.Open(recordingPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := recording.NewReader(f)
	if err != nil {
		return nil, err
	}
	screen := raster.NewScreen(raster.DefaultConfig())
	var dec wire.SLIPDecoder
	var parser wire.Parser
	out := &File{Recording: filepath.Base(recordingPath), QuietS: Quiet.Seconds(), Frames: []Frame{}}
	snap := func(i int, at time.Duration) error {
		fr, err := frameOf(screen, i, at)
		if err != nil {
			return err
		}
		if n := len(out.Frames); n > 0 && sameFrame(out.Frames[n-1], fr) {
			return nil
		}
		out.Frames = append(out.Frames, fr)
		return nil
	}
	// lastContent: when text was last drawn in the view's area. pending: a
	// frame is due once it has been quiet. drawn: anything was drawn since
	// the last frame.
	var lastContent, lastAt time.Duration
	pending, drawn := false, false
	i := 0
	for ; ; i++ {
		rec, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		lastAt = rec.At
		if pending && rec.At-lastContent >= Quiet {
			if err := snap(i, rec.At); err != nil {
				return nil, err
			}
			pending, drawn = false, false
		}
		if rec.Dir != recording.FromM8 {
			if drawn {
				if err := snap(i, rec.At); err != nil {
					return nil, err
				}
				drawn = false
			}
			continue
		}
		for _, p := range dec.Feed(rec.Data) {
			pkt := parser.Parse(p)
			if paint != nil {
				pkt = repaint(pkt, paint)
			}
			screen.Apply(pkt)
			drawn = true
			if c, ok := pkt.(wire.DrawChar); ok && c.X*100 < screen.Size().X*85 {
				lastContent, pending = rec.At, true
			}
		}
	}
	if pending {
		if err := snap(i, lastAt); err != nil {
			return nil, err
		}
	}
	// The text an agent gets for the last screen (m8_screen), byte for byte.
	out.FinalRender = screen.Render()
	return out, nil
}

// frameOf takes a golden frame of the screen as it is: text, cursor, accent
// and the parsed view.
func frameOf(s *raster.Screen, i int, at time.Duration) (Frame, error) {
	fr := Frame{Record: i, At: roundTo(at.Seconds(), 4), Lines: s.Lines(),
		Cursor: FromRaster(s.Cursor()), Accents: FromRaster(s.Accents())}
	if fr.Lines == nil {
		fr.Lines = []string{}
	}
	if m, ok := s.Metrics(); ok {
		fr.Metrics = []int{m.CW, m.RH, m.X0, m.Y0}
	}
	if c, ok := s.AccentColor(); ok {
		a := c.String()
		fr.Accent = &a
	}
	v, err := json.Marshal(view.Parse(s))
	if err != nil {
		return fr, err
	}
	fr.View = v
	return fr, nil
}

// sameFrame tells whether two frames read the same, ignoring when they
// were taken.
func sameFrame(a, b Frame) bool {
	a.Record, a.At, b.Record, b.At = 0, 0, 0, 0
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// roundTo rounds x to a number of decimal places.
func roundTo(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}

// Write makes the golden file of a recording X.bin, as X.golden.json.
func Write(recordingPath string) (*File, error) {
	g, err := Make(recordingPath)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(g)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSuffix(recordingPath, filepath.Ext(recordingPath)) + ".golden.json"
	return g, os.WriteFile(path, append(b, '\n'), 0o644)
}

// repaint is a drawing packet in other colours.
func repaint(p wire.Packet, paint func(wire.Color) wire.Color) wire.Packet {
	switch d := p.(type) {
	case wire.DrawChar:
		d.FG, d.BG = paint(d.FG), paint(d.BG)
		return d
	case wire.DrawRect:
		d.Color = paint(d.Color)
		return d
	}
	return p
}
