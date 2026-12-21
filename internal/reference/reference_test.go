package reference

import (
	"strings"
	"testing"
)

// Every topic is listed and readable.
func TestTopics(t *testing.T) {
	if got := strings.Join(Topics(), ","); got != "effects,generative,instruments,live-performance,modulation,overview,shortcuts,tables" {
		t.Fatalf("topics %s", got)
	}
	if text, ok := Topic(" Tables "); !ok || !strings.Contains(text, "TIC") {
		t.Fatalf("tables: %v %.60q", ok, text)
	}
	if _, ok := Topic("../reference"); ok {
		t.Fatal("a path was read")
	}
}
