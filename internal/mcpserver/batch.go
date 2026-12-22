package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// m8_batch runs a list of tool calls in one call, so an agent says what to
// do once instead of waiting for its own turn between every press, note
// or write. Each step goes through the tool's own handler, in the
// caller's context: it takes turns with the user as its own call would.

const (
	maxBatchSteps = 256
	maxBatchMS    = 600_000 // at_ms and wait_ms: ten minutes
	keptBatches   = 5       // ended background batches kept to be reported
	maxWaitS      = 300     // wait_s: five minutes
)

// m8_state and wait_s show an ended batch once to each reader, for keptFor
// at most, with the first shownFailures steps that didn't succeed: the
// answer stays small over a long session.
const (
	keptFor       = 5 * time.Minute
	shownFailures = 3
)

// BatchStep is one step of m8_batch as agents give it.
type BatchStep struct {
	Tool   string         `json:"tool" jsonschema:"A tool's name, such as m8_press, m8_midi_note or m8_set_phrase (not m8_batch)"`
	Args   map[string]any `json:"args,omitempty" jsonschema:"The tool's arguments, as in a call of its own"`
	AtMS   int            `json:"at_ms,omitempty" jsonschema:"Start no earlier than this many ms after the batch started"`
	WaitMS int            `json:"wait_ms,omitempty" jsonschema:"Start no earlier than this many ms after the step before ended"`
	Expect string         `json:"expect,omitempty" jsonschema:"Text the step's answer must contain, or the batch stops (e.g. 'cursor: row 8')"`
}

// batchIn is m8_batch's input.
type batchIn struct {
	Steps      []BatchStep `json:"steps,omitempty"`
	Background bool        `json:"background,omitempty" jsonschema:"Answer at once and run the steps in the background (m8_state shows them)"`
	KeepGoing  bool        `json:"keep_going,omitempty" jsonschema:"Run every step, even after one did not succeed"`
	Quiet      bool        `json:"quiet,omitempty" jsonschema:"Answer with only the steps that did not succeed, the reads (m8_read, m8_state, m8_screen, m8_docs, m8_manual, m8_instrument_pool, m8_midi_mappings) and the last one: writes' receipts are left out, but for their warnings and the numbers of the chains and phrases they made"`
	Stop       bool        `json:"stop,omitempty" jsonschema:"First stop the batches running in the background"`
	WaitS      int         `json:"wait_s,omitempty" jsonschema:"Wait up to this many seconds (1-300) for the background batches to end, and answer how each did; with steps, run them in the background first"`
}

// batches are the background batches: running, and the last ones to end.
type batches struct {
	mu      sync.Mutex
	next    int
	running map[int]*batchRun
	ended   []batchRun // the last keptBatches, oldest first
	closed  bool       // the server is closing: no new batch
	wg      sync.WaitGroup
}

// batchRun is a background batch, and what it answered once it ended.
type batchRun struct {
	id, steps, done int
	started, ended  time.Time
	stopWaits       context.CancelFunc // ends the batch before its next step
	stopSteps       context.CancelFunc // cancels the step under way too
	finished        chan struct{}
	answer          string
	reported        map[string]bool // the readers m8_state or wait_s showed it to, ended
}

// stepGrace is how long m8_batch stop=true lets a step under way finish
// (a write, which then puts the user's cursor back) before cancelling it.
const stepGrace = 3 * time.Second

// start registers a background batch of n steps. Its steps run in
// stepCtx; it waits for them, and decides to go on, in waitCtx.
func (b *batches) start(ctx context.Context, n int) (r *batchRun, stepCtx, waitCtx context.Context, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, nil, nil, errors.New("omm8 is shutting down")
	}
	if b.running == nil {
		b.running = map[int]*batchRun{}
	}
	b.next++
	stepCtx, stopSteps := context.WithCancel(ctx)
	waitCtx, stopWaits := context.WithCancel(stepCtx)
	r = &batchRun{id: b.next, steps: n, started: time.Now(), stopWaits: stopWaits, stopSteps: stopSteps,
		finished: make(chan struct{}), reported: map[string]bool{}}
	b.running[r.id] = r
	b.wg.Add(1)
	return r, stepCtx, waitCtx, nil
}

// progress records that r has run done steps.
func (b *batches) progress(r *batchRun, done int) {
	b.mu.Lock()
	r.done = done
	b.mu.Unlock()
}

// end records r's answer.
func (b *batches) end(r *batchRun, answer string) {
	b.mu.Lock()
	r.stopSteps()
	r.answer, r.ended = answer, time.Now()
	delete(b.running, r.id)
	b.ended = append(b.ended, *r)
	if len(b.ended) > keptBatches {
		b.ended = b.ended[len(b.ended)-keptBatches:]
	}
	b.prune(r.ended)
	b.mu.Unlock()
	close(r.finished)
	b.wg.Done()
}

// runningRuns is the batches running, oldest first. b.mu is held.
func (b *batches) runningRuns() []*batchRun {
	var runs []*batchRun
	for _, r := range b.running {
		runs = append(runs, r)
	}
	slices.SortFunc(runs, func(x, y *batchRun) int { return x.id - y.id })
	return runs
}

// stopAll stops the running batches and waits for them to end, or for ctx.
// A batch stops before its next step; a step under way gets stepGrace to
// finish, so a write ends cleanly and puts the user's cursor back, and is
// cancelled after that. It answers what it stopped.
func (b *batches) stopAll(ctx context.Context) string {
	b.mu.Lock()
	runs := b.runningRuns()
	for _, r := range runs {
		r.stopWaits()
	}
	b.mu.Unlock()
	if len(runs) == 0 {
		return "no batch was running"
	}
	// One grace period for all of them: once it is over, the step under way
	// in every batch still running is cancelled.
	grace := time.NewTimer(stepGrace)
	defer grace.Stop()
	graceOver := false
	var out []string
	for _, r := range runs {
		if !graceOver {
			select {
			case <-r.finished:
			case <-grace.C:
				graceOver = true
			case <-ctx.Done():
			}
		}
		if graceOver {
			r.stopSteps()
			select {
			case <-r.finished:
			case <-ctx.Done():
			}
		}
		b.mu.Lock()
		line := fmt.Sprintf("batch %d after %d of %d steps", r.id, r.done, r.steps)
		b.mu.Unlock()
		select {
		case <-r.finished:
		default:
			line += " (still ending: m8_state says when it has)"
		}
		out = append(out, line)
	}
	return "stopped " + strings.Join(out, ", ")
}

// wait waits up to d for the background batches running to end, and
// answers how each did, and how the batches did that ended since reader's
// last m8_state or wait_s (a short batch ends before the next call): the
// answer of one that didn't succeed (as m8_state gives it), first, with its
// status; one still running, with its progress.
func (b *batches) wait(ctx context.Context, d time.Duration, reader string) string {
	b.mu.Lock()
	b.prune(time.Now())
	runs := b.runningRuns()
	var ended []batchRun
	for _, r := range b.ended {
		if !r.reported[reader] {
			r.reported[reader] = true // the map is the kept batch's
			ended = append(ended, r)
		}
	}
	b.mu.Unlock()
	if len(runs) == 0 && len(ended) == 0 {
		return "ok: no batch was running"
	}
	var head string
	var out []string
	endedLine := func(r batchRun) {
		if status := batchStatus(r.answer); status != "" && head == "" {
			head = fmt.Sprintf("%s: batch %d did not succeed", status, r.id)
		}
		out = append(out, fmt.Sprintf("batch %d ended: %s", r.id, endedAnswer(r.answer)))
	}
	for _, r := range ended {
		endedLine(r)
	}
	wctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	for _, r := range runs {
		select {
		case <-r.finished:
		case <-wctx.Done():
		}
		b.mu.Lock()
		if r.ended.IsZero() {
			out = append(out, fmt.Sprintf("batch %d still runs after %v: %d of %d steps done", r.id, d, r.done, r.steps))
		} else {
			r.reported[reader] = true
			endedLine(*r)
		}
		b.mu.Unlock()
	}
	if head == "" {
		head = "ok"
	}
	return head + "\n" + strings.Join(out, "\n")
}

// prune lets go of the batches that ended more than keptFor before now.
// b.mu is held.
func (b *batches) prune(now time.Time) {
	b.ended = slices.DeleteFunc(b.ended, func(r batchRun) bool { return now.Sub(r.ended) > keptFor })
}

// close stops every batch for good, cancelling the steps under way, and
// waits for them to end.
func (b *batches) close() {
	b.mu.Lock()
	b.closed = true
	for _, r := range b.running {
		r.stopSteps()
	}
	b.mu.Unlock()
	b.wg.Wait()
}

// report is m8_state's batches for reader: the running ones, and those
// that ended since its last m8_state or wait_s (each shown once), or nil
// when there are none.
func (b *batches) report(now time.Time, reader string) []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(now)
	var out []map[string]any
	for _, r := range b.ended {
		if r.reported[reader] {
			continue
		}
		r.reported[reader] = true
		out = append(out, map[string]any{"id": r.id, "steps": r.steps, "done": r.done, "running": false,
			"answer": endedAnswer(r.answer), "ended_s_ago": roundTenth(now.Sub(r.ended))})
	}
	for _, r := range b.runningRuns() {
		out = append(out, map[string]any{"id": r.id, "steps": r.steps, "done": r.done, "running": true,
			"started_s_ago": roundTenth(now.Sub(r.started))})
	}
	return out
}

// endedAnswer is how m8_state and wait_s show an ended batch's answer: its
// status line when it succeeded, else what went wrong (failedPart),
// without the steps that went well.
func endedAnswer(answer string) string {
	if batchStatus(answer) != "" {
		return failedPart(answer)
	}
	status, _, _ := strings.Cut(answer, "\n")
	return strings.Join(append([]string{status}, madeLines(answer)...), "\n")
}

// keptOf is what a batch keeps of a write whose answer it leaves out
// (quiet, or ended in the background), as lines under the step's number
// and tool: the chains and phrases it made (newNumbers), what m8_clone
// answers (the copy's number, and its phrases by the originals'), and its
// warnings. The M8 chooses those numbers: without them a model read the
// song and every chain back to find them.
func keptOf(step int, tool, answer string) []string {
	var out []string
	if made := newNumbers(answer); made != "" {
		out = append(out, fmt.Sprintf("-- step %d: %s made %s", step, tool, made))
	}
	if tool == "m8_clone" {
		_, value, _ := strings.Cut(answer, "\n")
		value, _, _ = strings.Cut(value, "\nwritten: ")
		var buf bytes.Buffer
		if json.Compact(&buf, []byte(value)) == nil && buf.Len() > 0 {
			out = append(out, fmt.Sprintf("-- step %d: %s made %s", step, tool, buf.String()))
		}
	}
	for _, line := range strings.Split(answer, "\n") {
		if strings.HasPrefix(line, "warning: ") {
			out = append(out, fmt.Sprintf("-- step %d: %s %s", step, tool, line))
		}
	}
	return out
}

// stepName reads a step's number and tool from its block's first line.
var stepName = regexp.MustCompile(`^\n?-- step (\d+): (\S+)`)

// madeLines is what an ended batch's answer keeps of the steps that went
// well, as a quiet batch does: the chains and phrases each write made
// (newNumbers) and its warnings. A model that cloned eight chains in a
// background batch got "ok: 14 steps" and read the song and every chain to
// find the clones.
func madeLines(answer string) []string {
	var out []string
	heads := stepHead.FindAllStringIndex(answer, -1)
	for i, h := range heads {
		end := len(answer)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		name := stepName.FindStringSubmatch(answer[h[0]:h[1]])
		if name == nil {
			continue
		}
		n, _ := strconv.Atoi(name[1])
		out = append(out, keptOf(n, name[2], answer[h[1]:end])...)
	}
	// A quiet batch's answer already holds these lines.
	for _, line := range strings.Split(answer, "\n") {
		if quietLine.MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}

// quietLine is a line a quiet batch keeps of a write it leaves out.
var quietLine = regexp.MustCompile(`^-- step \d+: \S+ (made|warning:) `)

// batchStatus is the status word an answer starts with, or "" for ok.
func batchStatus(answer string) string {
	for _, w := range []string{"FAILED", "BUSY", "STOPPED", "REFUSED"} {
		if strings.HasPrefix(answer, w+":") || strings.HasPrefix(answer, w+"\n") || answer == w {
			return w
		}
	}
	return ""
}

// stepHead starts a step's block in a batch answer (runBatch).
var stepHead = regexp.MustCompile(`\n-- step \d+: \S+ at \d+ ms\n`)

// failedPart is a batch answer (runBatch) cut down for m8_state: its
// status line and the answers of the first shownFailures steps that didn't
// succeed (then how many more), or of the last step to run when none
// failed (a batch stopped or cancelled), each clipped on its own, so that
// the answers of the steps that went well (an instrument's every
// parameter) can't push out why one failed.
func failedPart(answer string) string {
	heads := stepHead.FindAllStringIndex(answer, -1)
	if len(heads) == 0 {
		return clip(answer, 1500)
	}
	out := []string{clip(answer[:heads[0][0]], 500)}
	var blocks []string
	failures := 0
	for i, h := range heads {
		end := len(answer)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		blocks = append(blocks, answer[h[0]+1:end])
		if batchStatus(answer[h[1]:end]) != "" {
			if failures++; failures <= shownFailures {
				out = append(out, clip(blocks[i], 1500))
			}
		}
	}
	if failures > shownFailures {
		out = append(out, fmt.Sprintf("… and %d more steps that did not succeed", failures-shownFailures))
	}
	if len(out) == 1 {
		out = append(out, clip(blocks[len(blocks)-1], 1500))
	}
	return strings.Join(out, "\n")
}

// clip shortens s to n bytes at most.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…"
}

// roundTenth is d in seconds, to a tenth.
func roundTenth(d time.Duration) float64 {
	return float64(d.Round(100*time.Millisecond)) / float64(time.Second)
}

// batchStep is a checked step, ready to run.
type batchStep struct {
	BatchStep
	args json.RawMessage
	run  func(context.Context, json.RawMessage) (*mcp.CallToolResult, error)
}

// checkBatch checks every step before the first one runs.
func checkBatch(handlers map[string]stepHandler, in batchIn) ([]batchStep, error) {
	if len(in.Steps) > maxBatchSteps {
		return nil, fmt.Errorf("at most %d steps, got %d", maxBatchSteps, len(in.Steps))
	}
	var out []batchStep
	for i, st := range in.Steps {
		h, ok := handlers[st.Tool]
		switch {
		case st.Tool == "m8_batch":
			return nil, fmt.Errorf("step %d: a batch can't run m8_batch", i+1)
		case !ok && slices.Contains(allTools(), st.Tool):
			return nil, fmt.Errorf("step %d: %s is %s", i+1, st.Tool, notInSession)
		case !ok:
			return nil, fmt.Errorf("step %d: no tool %s", i+1, quote(st.Tool))
		case in.Background && st.Tool == "m8_state":
			return nil, fmt.Errorf("step %d: m8_state in the background would take the changes away from you: call it yourself", i+1)
		case st.AtMS < 0 || st.AtMS > maxBatchMS:
			return nil, fmt.Errorf("step %d: at_ms must be 0-%d, got %d", i+1, maxBatchMS, st.AtMS)
		case st.WaitMS < 0 || st.WaitMS > maxBatchMS:
			return nil, fmt.Errorf("step %d: wait_ms must be 0-%d, got %d", i+1, maxBatchMS, st.WaitMS)
		}
		if err := h.check(st.Args); err != nil {
			return nil, fmt.Errorf("step %d (%s): %v", i+1, st.Tool, err)
		}
		args, err := json.Marshal(st.Args)
		if err != nil {
			return nil, fmt.Errorf("step %d (%s): %v", i+1, st.Tool, err)
		}
		if st.Args == nil {
			args = []byte("{}")
		}
		out = append(out, batchStep{BatchStep: st, args: args, run: h.run})
	}
	return out, nil
}

// readTools only read: their answer is the point of the call, so a quiet
// batch keeps it. A model that read five chains in a quiet batch got the
// last one only, and read them all again.
var readTools = []string{"m8_docs", "m8_instrument_pool", "m8_manual", "m8_midi_mappings", "m8_read", "m8_screen", "m8_state"}

var (
	songCell  = regexp.MustCompile(`^song row ([0-9A-F]{2}) track ([1-8])$`)
	chainCell = regexp.MustCompile(`^chain ([0-9A-F]{2}) row ([0-9A-F]) phrase$`)
)

// newNumbers says which chains and phrases a write's answer shows it
// made, from its receipts: the song cells and chain rows that were empty
// ("chain 10 at song row 23 track 1, with phrases 2E 2F"). A quiet batch
// keeps that of the receipts it leaves out: the M8 chooses these numbers,
// and a model that wrote eight chains in a quiet batch then read the song
// row by row to find them. "" when it made none.
func newNumbers(answer string) string {
	_, list, ok := strings.Cut("\n"+answer, "\nwritten: ")
	if !ok {
		return ""
	}
	list, _, _ = strings.Cut(list, "\n")
	var receipts []struct{ Cell, Before, After string }
	if json.Unmarshal([]byte(list), &receipts) != nil {
		return ""
	}
	var out []string
	phrases := map[string][]string{}
	var chains []string
	for _, r := range receipts {
		if r.Before != "--" {
			continue
		}
		if g := songCell.FindStringSubmatch(r.Cell); g != nil {
			out = append(out, fmt.Sprintf("chain %s at song row %s track %s", r.After, g[1], g[2]))
		} else if g := chainCell.FindStringSubmatch(r.Cell); g != nil {
			if _, seen := phrases[g[1]]; !seen {
				chains = append(chains, g[1])
			}
			phrases[g[1]] = append(phrases[g[1]], fmt.Sprintf("%s (row %s)", r.After, g[2]))
		}
	}
	for _, c := range chains {
		out = append(out, fmt.Sprintf("in chain %s phrases %s", c, strings.Join(phrases[c], ", ")))
	}
	return strings.Join(out, "; ")
}

// runBatch runs the steps in order, each when it is due, and answers with a
// status line and the steps' answers. The steps run in stepCtx; the batch
// waits for them, and goes on to the next, while waitCtx lasts. progress is
// told how many steps ran.
func runBatch(stepCtx, waitCtx context.Context, steps []batchStep, keepGoing, quiet bool, progress func(int)) string {
	start := time.Now()
	ms := func(t time.Time) int64 { return t.Sub(start).Milliseconds() }
	var blocks, bad []string     // answers shown, steps that didn't succeed
	var stopped, firstBad string // why the batch ended early, the first status
	prev := start
	ran := 0
	for i, st := range steps {
		due := start.Add(time.Duration(st.AtMS) * time.Millisecond)
		if after := prev.Add(time.Duration(st.WaitMS) * time.Millisecond); after.After(due) {
			due = after
		}
		if wait := time.Until(due); wait > 0 {
			select {
			case <-time.After(wait):
			case <-waitCtx.Done():
			}
		}
		if waitCtx.Err() != nil {
			stopped = fmt.Sprintf("STOPPED: cancelled before step %d of %d", i+1, len(steps))
			break
		}
		at := time.Now()
		res, err := st.run(stepCtx, st.args)
		prev = time.Now()
		ran = i + 1
		progress(ran)
		answer := resultText(res, err)
		status := batchStatus(answer)
		if status == "" && st.Expect != "" && !strings.Contains(answer, st.Expect) {
			status = "FAILED"
			answer = fmt.Sprintf("FAILED: the answer doesn't contain %s\n%s", quote(st.Expect), answer)
		}
		// A read's answer is what it was run for, and m8_state took the
		// user's changes for its own: quiet keeps them.
		if status != "" || !quiet || i == len(steps)-1 || slices.Contains(readTools, st.Tool) {
			blocks = append(blocks, fmt.Sprintf("-- step %d: %s at %d ms\n%s", i+1, st.Tool, ms(at), answer))
		} else {
			blocks = append(blocks, keptOf(i+1, st.Tool, answer)...)
		}
		if status == "" {
			continue
		}
		if firstBad == "" {
			firstBad = status
		}
		bad = append(bad, fmt.Sprintf("%d (%s)", i+1, status))
		if !keepGoing && i < len(steps)-1 {
			stopped = fmt.Sprintf("%s: step %d of %d (%s) answered %s", status, i+1, len(steps), st.Tool, status)
			break
		}
	}
	var head string
	switch {
	case stopped != "":
		head = fmt.Sprintf("%s; %d of %d steps not run", stopped, len(steps)-ran, len(steps))
		for i := ran; i < len(steps); i++ {
			if steps[i].Tool == "m8_stop" {
				head += fmt.Sprintf(", among them the m8_stop of step %d: the song may still be playing", i+1)
				break
			}
		}
	case len(bad) > 0:
		head = fmt.Sprintf("%s: %d of %d steps did not succeed: %s", firstBad, len(bad), len(steps), strings.Join(bad, ", "))
	default:
		head = fmt.Sprintf("ok: %s in %d ms", plural(len(steps), "step"), ms(time.Now()))
	}
	return strings.Join(append([]string{head}, blocks...), "\n")
}

// resultText is a tool's answer as text; an error is FAILED.
func resultText(res *mcp.CallToolResult, err error) string {
	if err != nil {
		return "FAILED: " + err.Error()
	}
	text := contentText(res)
	if res != nil && res.IsError && batchStatus(text) == "" {
		text = "FAILED: " + text
	}
	return text
}

// earliestLast is the earliest the last step can start, in ms from the
// start: each step starts after the one before plus its wait_ms, and no
// earlier than its at_ms (steps taking no time).
func earliestLast(steps []batchStep) int {
	t := 0
	for _, st := range steps {
		t = max(t+st.WaitMS, st.AtMS)
	}
	return t
}

// addBatch adds m8_batch, which calls the tools in ts.
func (s *Server) addBatch(ts toolset) {
	tool(ts, "m8_batch", `Run a list of tool calls in one call, with no round trip between them.
steps is a list of {tool, args}, args as in a call of its own (m8_press,
m8_midi_note, m8_midi_cc, m8_set_phrase...). Tools and arguments are
checked against their schemas before the first step; values (hex,
ranges) as each step runs.
- Timing: a step starts when the one before has ended, but no earlier
  than at_ms after the batch started, nor than wait_ms after the step
  before ended. at_ms gives notes or CC moves their rhythm (an
  m8_midi_note step answers at once and ends its note by itself).
- The batch stops at the first step that doesn't succeed (FAILED, BUSY,
  STOPPED, REFUSED, or an answer without the step's expect text) and
  answers with that status; keep_going runs every step anyway. expect
  checks the screen between presses, such as {"tool": "m8_press",
  "args": {"chords": "down"}, "expect": "cursor: row 8"} before an EDIT.
- Each step takes turns with the user as its own call would.
- background=true answers at once and runs the steps on their own;
  m8_state shows the batches running, and once each one that ended.
  wait_s=N waits up to N seconds (1-300) for them to end and answers how
  each did, the ones that ended since your last m8_state or wait_s too,
  with why one failed; with steps, it runs them in the background first
  (a batch longer than N seconds goes on). stop=true stops them before their next
  step (a step under way gets 3 s to finish), and the m8_midi_cc sweeps
  running, then runs steps, if any.
  m8_state can't run in the background.`,
		func(ctx context.Context, in batchIn) (*mcp.CallToolResult, error) {
			steps, err := checkBatch(ts.handlers, in)
			if err != nil {
				return failed("%v. Nothing was run.", err), nil
			}
			if in.WaitS != 0 {
				switch {
				case in.WaitS < 1 || in.WaitS > maxWaitS:
					return failed("wait_s must be 1-%d, got %d. Nothing was run.", maxWaitS, in.WaitS), nil
				case len(steps) == 0 && (in.Stop || in.Background):
					return failed("wait_s goes alone or with steps, not with stop or background only. Nothing was run."), nil
				case len(steps) == 0:
					return text(s.bat.wait(ctx, time.Duration(in.WaitS)*time.Second, s.reader(ctx))), nil
				}
				in.Background = true // the steps run on their own, waited for below
			}
			var stopped string
			if in.Stop {
				stopped = s.bat.stopAll(ctx)
				// The sweeps go on without their batch: stop them too.
				if swept := s.stopSweeps(); swept != "" {
					stopped += "; " + swept
				}
				if len(steps) == 0 {
					return text("ok: " + stopped), nil
				}
				stopped += "\n"
			}
			if len(steps) == 0 {
				return failed("no steps"), nil
			}
			if !in.Background {
				return text(stopped + runBatch(ctx, ctx, steps, in.KeepGoing, in.Quiet, func(int) {})), nil
			}
			answer, err := s.runInBackground(ctx, steps, in)
			if err != nil {
				return nil, err
			}
			if in.WaitS != 0 {
				answer = s.bat.wait(ctx, time.Duration(in.WaitS)*time.Second, s.reader(ctx))
			}
			return text(stopped + answer), nil
		})
}

// runInBackground starts a batch of checked steps on its own, and answers
// how to follow it.
func (s *Server) runInBackground(ctx context.Context, steps []batchStep, in batchIn) (string, error) {
	// The batch lives as long as the server, not the call that started it,
	// and its steps still know who called (Server.reader).
	bctx := context.WithValue(s.ctx, sessionKey{}, ctx.Value(sessionKey{}))
	run, stepCtx, waitCtx, err := s.bat.start(bctx, len(steps))
	if err != nil {
		return "", err
	}
	go func() {
		answer := runBatch(stepCtx, waitCtx, steps, in.KeepGoing, in.Quiet, func(n int) { s.bat.progress(run, n) })
		s.bat.end(run, answer)
	}()
	return fmt.Sprintf("ok: batch %d runs in the background: %s, the last no earlier than %d ms from now. "+
		"m8_state shows how it goes; m8_batch wait_s=N waits for it to end; m8_batch stop=true stops it.",
		run.id, plural(len(steps), "step"), earliestLast(steps)), nil
}

// plural is "1 step" or "2 steps".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
