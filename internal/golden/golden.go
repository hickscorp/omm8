// Package golden keeps what omm8 reads from real sessions, to test the
// screen reading against it. Each recording X.bin in testdata/recordings
// has a golden file X.golden.json: the frames where omm8 reads the screen,
// with the text, cursor, accent and parsed View, and the final render.
//
// Rewrite them after a deliberate change to the reading, once the
// failures are checked: go test ./internal/golden -update (make golden).
//
// It is for tests.
package golden

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"omm8/internal/raster"
	"omm8/internal/recording"
	"omm8/internal/wire"
)

// File is one recording's golden frames.
type File struct {
	Recording string  `json:"recording"`
	QuietS    float64 `json:"quiet_s"`
	Frames    []Frame `json:"frames"`
	// FinalRender is the render of the last screen (m8_screen).
	FinalRender string `json:"final_render"`
}

// Frame is the reading of the screen before record Record.
type Frame struct {
	Record  int             `json:"record"`
	At      float64         `json:"at"`
	Metrics []int           `json:"metrics"`
	Lines   []string        `json:"lines"`
	Cursor  []Highlight     `json:"cursor"`
	Accent  *string         `json:"accent"`
	Accents []Highlight     `json:"accents"`
	View    json.RawMessage `json:"view"`
}

// Highlight is [row, first column, last column, text].
type Highlight struct {
	Row, ColStart, ColEnd int
	Text                  string
}

// MarshalJSON writes [row, first column, last column, text].
func (h Highlight) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{h.Row, h.ColStart, h.ColEnd, h.Text})
}

// UnmarshalJSON reads [row, first column, last column, text].
func (h *Highlight) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != 4 {
		return fmt.Errorf("highlight %s: want [row, start, end, text]", b)
	}
	for i, dst := range []any{&h.Row, &h.ColStart, &h.ColEnd, &h.Text} {
		if err := json.Unmarshal(raw[i], dst); err != nil {
			return err
		}
	}
	return nil
}

// FromRaster converts the screen's highlights for comparison.
func FromRaster(hs []raster.Highlight) []Highlight {
	out := make([]Highlight, 0, len(hs))
	for _, h := range hs {
		out = append(out, Highlight{h.Row, h.ColStart, h.ColEnd, h.Text})
	}
	return out
}

// Recordings lists the recordings that have golden files, under dir.
func Recordings(dir string) ([]string, error) {
	return filepath.Glob(filepath.Join(dir, "*", "*.golden.json"))
}

// Load reads a golden file.
func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &f, nil
}

// RecordingOf returns the recording a golden file was made from.
func RecordingOf(goldenPath string) string {
	return strings.TrimSuffix(goldenPath, ".golden.json") + ".bin"
}

// Replay applies the recording's display stream to a new screen, and calls
// check at each golden frame, with the screen as it was then. It returns
// the golden file and the screen at the end of the recording.
func Replay(goldenPath string, check func(Frame, *raster.Screen)) (*File, *raster.Screen, error) {
	g, err := Load(goldenPath)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(RecordingOf(goldenPath))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	r, err := recording.NewReader(f)
	if err != nil {
		return nil, nil, err
	}
	screen := raster.NewScreen(raster.DefaultConfig())
	var dec wire.SLIPDecoder
	var parser wire.Parser
	next := 0
	for i := 0; ; i++ {
		for next < len(g.Frames) && g.Frames[next].Record == i {
			check(g.Frames[next], screen)
			next++
		}
		rec, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if rec.Dir != recording.FromM8 {
			continue
		}
		for _, p := range dec.Feed(rec.Data) {
			screen.Apply(parser.Parse(p))
		}
	}
	if next != len(g.Frames) {
		return nil, nil, fmt.Errorf("%d golden frames past the end of the recording", len(g.Frames)-next)
	}
	return g, screen, nil
}
