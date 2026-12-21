package mcpserver

import (
	"testing"
	"time"
)

// eventually waits for ok, which the observer makes true in its own time:
// a fixed sleep is too short on a loaded machine.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 10 s for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
