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

// Advice the topics once gave and must not give again: each was wrong on
// the M8 or harmful to the player sharing it.
func TestRetractedAdvice(t *testing.T) {
	for _, c := range []struct{ topic, text, why string }{
		{"live-performance", "Before a risky edit, snapshot", "recall replaces the whole song, the player's edits included"},
		{"live-performance", "Take one before experimenting", "recall replaces the whole song, the player's edits included"},
	} {
		text, ok := Topic(c.topic)
		if !ok {
			t.Fatalf("no topic %s", c.topic)
		}
		if strings.Contains(text, c.text) {
			t.Errorf("%s says %q: %s", c.topic, c.text, c.why)
		}
	}
}
