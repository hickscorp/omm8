package mcpserver

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"omm8/internal/model"
)

func TestChangeReport(t *testing.T) {
	now := time.Now()
	at := func(s int) time.Time { return now.Add(time.Duration(s-100) * time.Second) }
	changes := []model.Change{
		// omm8 steps a shape through every value: its own receipts said so.
		{At: at(1), Cell: "instrument 06 SHAPE", Before: "SAW", After: "PULSE 12%", Source: "omm8"},
		{At: at(2), Cell: "instrument 06 SHAPE", Before: "PULSE 12%", After: "PULSE 25%", Source: "omm8"},
		// The user does the same: one change, from the first value to the last.
		{At: at(3), Cell: "instrument 01 CUTOFF", Before: "40", After: "41", Source: "user"},
		{At: at(4), Cell: "phrase 00 row 0 note", Before: "---", After: "C-4", Source: "user"},
		{At: at(5), Cell: "instrument 01 CUTOFF", Before: "41", After: "48", Source: "user"},
		// Put back as it was: no change.
		{At: at(6), Cell: "song row 01 track 1", Before: "00", After: "01", Source: "user"},
		{At: at(7), Cell: "song row 01 track 1", Before: "01", After: "00", Source: "user"},
	}
	list, older, ours := changeReport(changes, now)
	b, _ := json.Marshal(list)
	want := `[{"after":"C-4","ago_s":96,"before":"---","cell":"phrase 00 row 0 note","source":"user"},` +
		`{"after":"48","ago_s":95,"before":"40","cell":"instrument 01 CUTOFF","source":"user"}]`
	if string(b) != want || older != 0 || ours != 1 {
		t.Fatalf("got %s, %d older, %d ours\nwant %s", b, older, ours, want)
	}

	// Only the latest are listed.
	changes = nil
	for i := range maxStateChanges + 5 {
		changes = append(changes, model.Change{At: at(i), Cell: "phrase 00 row " + string(rune('A'+i)), Before: "a", After: "b", Source: "user"})
	}
	if list, older, _ := changeReport(changes, now); len(list) != maxStateChanges || older != 5 || list[0]["cell"] != "phrase 00 row F" {
		t.Fatalf("%d listed, %d older, first %v", len(list), older, list[0])
	}
	if list, _, _ := changeReport(nil, now); list == nil {
		t.Fatal("no changes must be [], not null")
	}
}

func TestKnownReport(t *testing.T) {
	got := knownReport([]string{"chain 00", "chain 01", "chain 02", "chain 07", "phrase 1A", "instrument 7F", "instrument 7E"})
	want := map[string]string{"chain": "00-02 07", "phrase": "1A", "instrument": "7E-7F"}
	if b, w := mustJSON(got), mustJSON(want); b != w {
		t.Fatalf("got %s want %s", b, w)
	}
}

func TestCompactJSON(t *testing.T) {
	out := compactJSON(map[string]any{"view": "song", "changes": []map[string]any{{"cell": "a"}, {"cell": "b"}}, "known": map[string]string{}})
	want := "{\n \"changes\": [\n  {\"cell\":\"a\"},\n  {\"cell\":\"b\"}\n ],\n \"known\": {},\n \"view\": \"song\"\n}"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || !strings.Contains(out, "\"view\"") {
		t.Fatalf("not JSON: %v", err)
	}
}

// mustJSON is v as JSON.
func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A value JSON can't hold (NaN) leaves the answer JSON, saying so.
func TestCompactJSONNaN(t *testing.T) {
	out := compactJSON(map[string]any{"bands": []float64{math.NaN()}, "timeline": []map[string]any{{"rms": math.NaN()}}})
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || !strings.Contains(out, "not encoded") {
		t.Fatalf("%v: %s", err, out)
	}
}
