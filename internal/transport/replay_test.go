package transport

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"omm8/internal/recording"
)

// A recording cut short replays what came before the cut, and says so.
func TestReplayTruncated(t *testing.T) {
	b, err := os.ReadFile("../../testdata/recordings/model02/first.bin")
	must(t, err)
	p, err := NewReplay("first", bytes.NewReader(b[:20000]))
	if !errors.Is(err, recording.ErrTruncated) || p == nil || len(p.records) == 0 {
		t.Fatalf("replay %v, error %v: want the records before the cut and ErrTruncated", p, err)
	}
}
