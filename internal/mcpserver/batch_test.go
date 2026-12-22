package mcpserver

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"omm8/internal/vm8"
)

func TestBatch(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_batch", map[string]any{"steps": []map[string]any{
		{"tool": "m8_press", "args": map[string]any{"chords": "down*2"}, "expect": "cursor: row 8"},
		{"tool": "m8_write_phrase", "args": map[string]any{"track": 1, "song_row": "00", "chain_row": "0",
			"steps": []map[string]any{{"row": "0", "note": "C-4"}}}},
		{"tool": "m8_docs"},
	}})
	if !strings.HasPrefix(out, "ok: 3 steps in ") || !strings.Contains(out, "-- step 1: m8_press at ") ||
		!strings.Contains(out, "-- step 2: m8_write_phrase at ") || !strings.Contains(out, "\nok\nwritten: [") ||
		!strings.Contains(out, "-- step 3: m8_docs at ") || !strings.Contains(out, "Topics: effects") {
		t.Fatalf("batch:\n%s", out)
	}
	if m8.Phrases[0][0].Note != 48 {
		t.Fatalf("phrase 00 row 0 note %d", m8.Phrases[0][0].Note)
	}

	// quiet leaves out a write's receipts, and keeps reads and the last
	// answer.
	out = call(t, cs, "m8_batch", map[string]any{"quiet": true, "steps": []map[string]any{
		{"tool": "m8_docs"},
		{"tool": "m8_write_phrase", "args": map[string]any{"track": 1, "song_row": "00", "chain_row": "0",
			"steps": []map[string]any{{"row": "1", "note": "D-4"}}}},
		{"tool": "m8_docs", "args": map[string]any{"topic": "nope"}},
	}})
	if !strings.Contains(out, "-- step 1: m8_docs") || strings.Contains(out, "step 2") || !strings.Contains(out, "-- step 3: m8_docs") {
		t.Fatalf("quiet:\n%s", out)
	}

	// quiet still names the chains and phrases a write made: the M8 chose
	// their numbers.
	out = call(t, cs, "m8_batch", map[string]any{"quiet": true, "steps": []map[string]any{
		{"tool": "m8_write_chain", "args": map[string]any{"track": 2, "song_row": "03", "phrases": []map[string]any{
			{"chain_row": "0", "steps": []map[string]any{{"row": "0", "note": "C-4"}}},
			{"chain_row": "1", "steps": []map[string]any{{"row": "0", "note": "E-4"}}}}}},
		{"tool": "m8_docs"},
	}})
	if !regexp.MustCompile(`-- step 1: m8_write_chain made chain [0-9A-F]{2} at song row 03 track 2; in chain [0-9A-F]{2} phrases [0-9A-F]{2} \(row 0\), [0-9A-F]{2} \(row 1\)\n`).MatchString(out) ||
		strings.Contains(out, "written: [") {
		t.Fatalf("quiet, new chain:\n%s", out)
	}

	// quiet keeps a write's warning: here, a phrase under an empty chain row.
	out = call(t, cs, "m8_batch", map[string]any{"quiet": true, "steps": []map[string]any{
		{"tool": "m8_write_phrase", "args": map[string]any{"track": 4, "song_row": "00", "chain_row": "2",
			"steps": []map[string]any{{"row": "0", "note": "C-4"}}}},
		{"tool": "m8_docs"},
	}})
	if !strings.Contains(out, "-- step 1: m8_write_phrase warning: chain ") {
		t.Fatalf("quiet, warning:\n%s", out)
	}

	// A step that doesn't succeed stops the batch, with its status.
	out = call(t, cs, "m8_batch", map[string]any{"steps": []map[string]any{
		{"tool": "m8_press", "args": map[string]any{"chords": "up"}, "expect": "cursor: row 2"},
		{"tool": "m8_press", "args": map[string]any{"chords": "edit"}},
	}})
	if !strings.HasPrefix(out, "FAILED: step 1 of 2 (m8_press) answered FAILED; 1 of 2 steps not run\n") ||
		!strings.Contains(out, "FAILED: the answer doesn't contain 'cursor: row 2'") || strings.Contains(out, "step 2") {
		t.Fatalf("expect:\n%s", out)
	}
	// A stop left out is pointed out: the song may still be playing.
	out = call(t, cs, "m8_batch", map[string]any{"steps": []map[string]any{
		{"tool": "m8_docs", "expect": "no such text"},
		{"tool": "m8_docs"},
		{"tool": "m8_stop"},
	}})
	if !strings.Contains(out, "2 of 3 steps not run, among them the m8_stop of step 3: the song may still be playing\n") {
		t.Fatalf("stop not run:\n%s", out)
	}
	out = call(t, cs, "m8_batch", map[string]any{"keep_going": true, "steps": []map[string]any{
		{"tool": "m8_midi_note", "args": map[string]any{"note": 200}},
		{"tool": "m8_docs"},
	}})
	if !strings.HasPrefix(out, "FAILED: 1 of 2 steps did not succeed: 1 (FAILED)\n") || !strings.Contains(out, "-- step 2: m8_docs") {
		t.Fatalf("keep_going:\n%s", out)
	}

	// Every step is checked before the first one runs.
	for _, c := range []struct {
		step map[string]any
		want string
	}{
		{map[string]any{"tool": "m8_nope"}, "step 2: no tool 'm8_nope'"},
		{map[string]any{"tool": "m8_batch"}, "step 2: a batch can't run m8_batch"},
		{map[string]any{"tool": "m8_press", "args": map[string]any{"chord": "up"}}, "step 2 (m8_press): "},
		{map[string]any{"tool": "m8_midi_note", "args": map[string]any{"note": "C-4"}}, "step 2 (m8_midi_note): "},
		{map[string]any{"tool": "m8_docs", "at_ms": -1}, "step 2: at_ms must be 0-600000"},
	} {
		out := call(t, cs, "m8_batch", map[string]any{"steps": []map[string]any{
			{"tool": "m8_press", "args": map[string]any{"chords": "down"}}, c.step,
		}})
		if !strings.HasPrefix(out, "FAILED: "+c.want) || !strings.HasSuffix(out, "Nothing was run.") {
			t.Errorf("%v: %s", c.step, out)
		}
	}
}

func TestBatchTiming(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	start := time.Now()
	out := call(t, cs, "m8_batch", map[string]any{"steps": []map[string]any{
		{"tool": "m8_docs"},
		{"tool": "m8_docs", "at_ms": 150},
		{"tool": "m8_docs", "wait_ms": 100},
	}})
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Fatalf("took %v", took)
	}
	at := regexp.MustCompile(`step (\d): m8_docs at (\d+) ms`).FindAllStringSubmatch(out, -1)
	if len(at) != 3 {
		t.Fatalf("batch:\n%s", out)
	}
	for i, lo := range []int{0, 150, 250} {
		var ms int
		json.Unmarshal([]byte(at[i][2]), &ms)
		if ms < lo || ms > lo+100 {
			t.Errorf("step %d at %d ms, want %d", i+1, ms, lo)
		}
	}
}

func TestBatchBackground(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	if out := call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{{"tool": "m8_state"}}}); !strings.Contains(out,
		"FAILED: step 1: m8_state in the background") {
		t.Fatalf("state: %s", out)
	}
	out := call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_docs"}, {"tool": "m8_docs", "at_ms": 1500},
	}})
	if !strings.HasPrefix(out, "ok: batch 1 runs in the background: 2 steps, the last no earlier than 1500 ms from now.") {
		t.Fatalf("start: %s", out)
	}
	type report struct {
		Batches []struct {
			ID, Steps, Done int
			Running         bool
			Answer          string
		}
	}
	state := func() report {
		var r report
		if err := json.Unmarshal([]byte(call(t, cs, "m8_state", nil)), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := state(); len(r.Batches) != 1 || !r.Batches[0].Running || r.Batches[0].Done != 1 {
		t.Fatalf("running: %+v", r)
	}
	time.Sleep(1600 * time.Millisecond)
	if r := state(); len(r.Batches) != 1 || r.Batches[0].Running || r.Batches[0].Done != 2 ||
		!strings.HasPrefix(r.Batches[0].Answer, "ok: 2 steps in ") || strings.Contains(r.Batches[0].Answer, "\n") {
		t.Fatalf("ended: %+v", r)
	}

	// stop=true stops a batch waiting for its next step, then runs the new
	// steps.
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_docs"}, {"tool": "m8_docs", "at_ms": 60_000},
	}})
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	out = call(t, cs, "m8_batch", map[string]any{"stop": true, "steps": []map[string]any{{"tool": "m8_docs"}}})
	if time.Since(start) > 2*time.Second || !strings.HasPrefix(out, "stopped batch 2 after 1 of 2 steps\nok: 1 step in ") {
		t.Fatalf("stop: %s", out)
	}
	r := state()
	if last := r.Batches[len(r.Batches)-1]; last.ID != 2 || last.Running ||
		!strings.HasPrefix(last.Answer, "STOPPED: cancelled before step 2 of 2; 1 of 2 steps not run") {
		t.Fatalf("stopped: %+v", r)
	}
	if out := call(t, cs, "m8_batch", map[string]any{"stop": true}); out != "ok: no batch was running" {
		t.Fatalf("stop again: %s", out)
	}
}

// stop=true lets the step under way finish (a write then puts the user's
// cursor back), and ends the batch before its next step.
func TestBatchStopLetsTheStepFinish(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) { m.KeyjazzTrack = 1 })
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_keyjazz", "args": map[string]any{"note": 60, "duration_ms": 700}},
		{"tool": "m8_docs"},
	}})
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	out := call(t, cs, "m8_batch", map[string]any{"stop": true})
	if took := time.Since(start); took < 300*time.Millisecond || took > 2*time.Second ||
		out != "ok: stopped batch 1 after 1 of 2 steps" {
		t.Fatalf("stop after %v: %s", took, out)
	}
	var r struct {
		Batches []struct{ Answer string }
	}
	if err := json.Unmarshal([]byte(call(t, cs, "m8_state", nil)), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Batches) != 1 || !strings.HasPrefix(r.Batches[0].Answer, "STOPPED: cancelled before step 2 of 2; 1 of 2 steps not run") ||
		!strings.Contains(r.Batches[0].Answer, "-- step 1: m8_keyjazz at 0 ms\nok") {
		t.Fatalf("state: %+v", r)
	}
}

// The earliest the last step starts counts wait_ms as well as at_ms.
func TestEarliestLast(t *testing.T) {
	var steps []batchStep
	for _, st := range []BatchStep{{}, {WaitMS: 300}, {WaitMS: 300}, {WaitMS: 3000}, {AtMS: 1000}, {WaitMS: 3000}} {
		steps = append(steps, batchStep{BatchStep: st})
	}
	if got := earliestLast(steps); got != 6600 {
		t.Fatalf("got %d, want 6600", got)
	}
}

// m8_state keeps why a step failed, however long the answers of the steps
// that went well before it.
func TestFailedPartKeepsTheReason(t *testing.T) {
	long := strings.Repeat(`"CUTOFF": "C0", `, 300)
	answer := "FAILED: step 2 of 2 (m8_instrument) answered FAILED\n" +
		"-- step 1: m8_instrument at 0 ms\nok\n{" + long + "}\n" +
		"-- step 2: m8_instrument at 900 ms\nFAILED: the modulators of instrument 08 did not open (INSTRUMENT 08)\n" + long
	got := failedPart(answer)
	if !strings.HasPrefix(got, "FAILED: step 2 of 2") || strings.Contains(got, "-- step 1:") {
		t.Errorf("not the status line and the failed step only:\n%.300s", got)
	}
	if !strings.Contains(got, "-- step 2: m8_instrument at 900 ms\nFAILED: the modulators of instrument 08 did not open") {
		t.Errorf("the reason is lost:\n%.300s", got)
	}
	if len(got) > 1700 {
		t.Errorf("%d bytes: the failed step isn't clipped", len(got))
	}
}

// A step's answer that quotes a step header isn't taken for a step.
func TestFailedPartQuotedHeader(t *testing.T) {
	answer := "FAILED: step 2 of 2 (m8_docs) answered FAILED\n" +
		"-- step 1: m8_docs at 0 ms\nok\n-- step 9 of a recipe\nFAILED: not really\n" +
		"-- step 2: m8_docs at 5 ms\nFAILED: no topic"
	got := failedPart(answer)
	if strings.Contains(got, "not really") || !strings.HasSuffix(got, "-- step 2: m8_docs at 5 ms\nFAILED: no topic") {
		t.Errorf("failedPart:\n%s", got)
	}
}

// wait_s waits for the background batches, and gives why one failed.
func TestBatchWait(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	if out := call(t, cs, "m8_batch", map[string]any{"wait_s": 1}); out != "ok: no batch was running" {
		t.Fatalf("nothing running: %s", out)
	}
	if out := call(t, cs, "m8_batch", map[string]any{"wait_s": 1, "stop": true}); !strings.HasPrefix(out, "FAILED: wait_s goes alone or with steps") {
		t.Fatalf("with stop: %s", out)
	}
	// With steps, wait_s runs them in the background and waits for them.
	if out := call(t, cs, "m8_batch", map[string]any{"wait_s": 10, "steps": []map[string]any{{"tool": "m8_docs"}}}); !strings.HasPrefix(out, "ok") ||
		!strings.Contains(out, "batch 1 ended: ok") {
		t.Fatalf("steps and wait_s: %s", out)
	}
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_docs"},
		{"tool": "m8_docs", "expect": "no such text zzz", "wait_ms": 300},
		{"tool": "m8_docs"},
	}})
	start := time.Now()
	out := call(t, cs, "m8_batch", map[string]any{"wait_s": 10})
	if time.Since(start) > 5*time.Second {
		t.Fatalf("waited %v", time.Since(start))
	}
	if !strings.HasPrefix(out, "FAILED: batch 2 did not succeed\nbatch 2 ended: FAILED: step 2 of 3 (m8_docs)") ||
		!strings.Contains(out, "-- step 2: m8_docs at ") {
		t.Fatalf("wait: %s", out)
	}
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_docs", "wait_ms": 3000},
	}})
	if out := call(t, cs, "m8_batch", map[string]any{"wait_s": 1}); out != "ok\nbatch 3 still runs after 1s: 0 of 1 steps done" {
		t.Fatalf("still running: %s", out)
	}
}

// stop=true cancels the steps of every batch still running after the
// grace period, not only the first one's.
func TestBatchStopCancelsEveryStep(t *testing.T) {
	t.Parallel()
	var b batches
	for range 2 {
		r, stepCtx, _, err := b.start(context.Background(), 2)
		if err != nil {
			t.Fatal(err)
		}
		go func() { <-stepCtx.Done(); b.end(r, "STOPPED") }() // a step that ends only when cancelled
	}
	ctx, cancel := context.WithTimeout(context.Background(), stepGrace+3*time.Second)
	defer cancel()
	start := time.Now()
	out := b.stopAll(ctx)
	if took := time.Since(start); took > stepGrace+time.Second || out != "stopped batch 1 after 0 of 2 steps, batch 2 after 0 of 2 steps" {
		t.Fatalf("after %v: %s", took, out)
	}
}

// wait_s answers how a batch did that ended before it was called, even
// failed, and only once.
func TestBatchWaitEnded(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_docs", "expect": "no such text zzz"}, {"tool": "m8_docs"},
	}})
	time.Sleep(300 * time.Millisecond)
	if out := call(t, cs, "m8_batch", map[string]any{"wait_s": 5}); !strings.HasPrefix(out,
		"FAILED: batch 1 did not succeed\nbatch 1 ended: FAILED: step 1 of 2 (m8_docs)") {
		t.Fatalf("ended before wait_s: %s", out)
	}
	if out := call(t, cs, "m8_batch", map[string]any{"wait_s": 5}); out != "ok: no batch was running" {
		t.Fatalf("again: %s", out)
	}
}

// m8_state shows an ended batch once, with its first failed steps only.
func TestBatchStateEndedOnce(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	var steps []map[string]any
	for range 20 {
		steps = append(steps, map[string]any{"tool": "m8_docs", "expect": "no such text zzz"})
	}
	call(t, cs, "m8_batch", map[string]any{"background": true, "keep_going": true, "steps": steps})
	out := call(t, cs, "m8_batch", map[string]any{"wait_s": 30})
	if n := strings.Count(out, "-- step "); n != shownFailures || !strings.Contains(out, "… and 17 more steps that did not succeed") {
		t.Fatalf("%d steps shown:\n%s", n, out)
	}
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_docs", "expect": "no such text zzz"},
	}})
	time.Sleep(300 * time.Millisecond)
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"id":2`) || strings.Contains(out, `"id":1`) {
		t.Fatalf("first m8_state: %s", out)
	}
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"batches": null`) {
		t.Fatalf("second m8_state: %s", out)
	}
}

// An ended batch is dropped after keptFor, reported or not.
func TestBatchEndedExpires(t *testing.T) {
	var b batches
	r, _, _, err := b.start(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	b.end(r, "FAILED: step 1 of 1")
	if got := b.report(time.Now().Add(keptFor+time.Second), "agent"); got != nil {
		t.Errorf("kept: %v", got)
	}
}

// A quiet batch keeps m8_state's answer: it took the user's changes.
func TestBatchQuietKeepsState(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	out := call(t, cs, "m8_batch", map[string]any{"quiet": true, "steps": []map[string]any{
		{"tool": "m8_state"}, {"tool": "m8_docs"},
	}})
	if !strings.Contains(out, "-- step 1: m8_state at ") || !strings.Contains(out, `"changes"`) {
		t.Fatalf("quiet:\n%s", out)
	}
}
