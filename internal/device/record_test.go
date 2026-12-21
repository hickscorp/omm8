package device

import (
	"errors"
	"strings"
	"testing"
)

// fullDisk takes the first n bytes, then fails, as a full disk does.
type fullDisk struct{ n int }

func (d *fullDisk) Write(b []byte) (int, error) {
	if len(b) > d.n {
		return 0, errors.New("no space left on device")
	}
	d.n -= len(b)
	return len(b), nil
}

// A recording that stopped early is reported when the connection closes:
// its writes are best effort, so nothing said so before.
func TestCloseReportsAStoppedRecording(t *testing.T) {
	c, err := New(newFake(), &fullDisk{n: 8})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Errorf("Close: %v, want the recording's error", err)
	}
}
