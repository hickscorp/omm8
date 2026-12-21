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
		{"instruments", "notes C-1 to C-2", "a WavSynth sounds two octaves below its note names: C-1 to C-2 is under 20 Hz"},
		{"tables", "Good on bass at C-1/C-2", "a WavSynth bass there is under 20 Hz"},
		{"tables", "(e.g. C-1 or C-2)", "a WavSynth note there is under 20 Hz"},
		{"instruments", "SWARM ~30", "SWARM 28 is out of tune"},
		{"instruments", "note = tune) at C-1/C-2", "a MacroSynth KICK there is about 22 Hz or lower (seen on the M8): C-3 is about 38 Hz"},
		{"overview", "How instrument-table numbers map onto the 256 numbers is NOT stated", "tables 00-7F are the instruments', 80-FF free (seen on the M8)"},
		{"overview", "its map position is not stated", "the scale view is above the groove view (seen on the M8)"},
		{"overview", "Presumably the same 80-FF", "80-FF are negative (seen on the M8)"},
		{"overview", "Phrase asterisk:", "firmware 6.6.5 marks a shared phrase with ^"},
		{"live-performance", "the `*` after the phrase number", "firmware 6.6.5 marks a shared phrase with ^"},
		{"tables", "RND randomizes the previous command", "RND re-rolls the command above it in its column, RNL the one to its left (generative)"},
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
