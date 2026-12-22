// Package turns runs editor actions on an M8 the user shares, taking turns
// on its one cursor.
//
// An action waits until the user has left the buttons alone for a moment,
// or answers BUSY. If the user acts during it, the editor stops (STOPPED)
// with the receipts so far and leaves the cursor to them. Otherwise the
// user's cursor is put back where it was. Every result reports what the
// user changed meanwhile.
package turns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"omm8/internal/device"
	"omm8/internal/editor"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/raster"
	"omm8/internal/safety"
	"omm8/internal/view"
)

// Defaults for Turns.
const (
	UserIdle        = 4 * time.Second         // edit only after the user left the M8 alone this long
	WaitForUser     = 6500 * time.Millisecond // how long to wait for that before BUSY
	RestoreIfActive = 120 * time.Second       // put the cursor back if the user used the M8 lately
	ConnectWatch    = time.Second             // after connecting, watch this long for the user before the first write
)

// Device is the M8 an action runs on, connected on demand.
type Device interface {
	Conn(ctx context.Context) (*device.Conn, *observer.Observer, error)
}

// Turns serializes actions on one M8.
type Turns struct {
	mu    sync.Mutex // held for a whole action: one cursor
	dev   Device
	model *model.Model
	now   func() time.Time    // the clock, replaceable in tests
	sleep func(time.Duration) // waits, replaceable in tests

	Idle   time.Duration // see UserIdle
	Wait   time.Duration // see WaitForUser
	Recent time.Duration // see RestoreIfActive

	conn *device.Conn // the connection of the last action, under mu

	lastMu sync.Mutex // guards last and lastAt, which Last reads while an action runs
	last   Result
	lastAt time.Time

	claimMu   sync.Mutex // guards claimed and claimedAt, which Claimed reads while an action runs
	claimed   bool       // the agent has the M8 to itself: see Claim
	claimedAt time.Time
}

// Claim gives the M8 to the agent (on) or back to the player. While it
// is claimed, actions don't wait for the player to leave the M8 alone,
// and don't put their cursor back: the player said they aren't using it.
// Anything the player does from then on ends the claim, and actions take
// turns again.
func (t *Turns) Claim(on bool) {
	t.claimMu.Lock()
	defer t.claimMu.Unlock()
	t.claimed, t.claimedAt = on, t.now()
}

// Claimed reports whether the agent has the M8 to itself (Claim): not
// once the player has used it since, even before the next action ends the
// claim and says so (checkClaim).
func (t *Turns) Claimed() bool {
	t.claimMu.Lock()
	defer t.claimMu.Unlock()
	if !t.claimed {
		return false
	}
	at, _ := t.model.UserActive()
	return !at.After(t.claimedAt)
}

// checkClaim is whether the M8 is still claimed: the player's first move
// since the claim ends it, and released then says what they did.
func (t *Turns) checkClaim() (claimed bool, released string) {
	t.claimMu.Lock()
	defer t.claimMu.Unlock()
	if !t.claimed {
		return false, ""
	}
	if at, what := t.model.UserActive(); at.After(t.claimedAt) {
		t.claimed = false
		return false, fmt.Sprintf("the claim on the M8 ended: the user used it (%s); omm8 takes turns with them again", what)
	}
	return true, ""
}

// Last is the last action's result, and when it ended.
func (t *Turns) Last() (Result, time.Time) {
	t.lastMu.Lock()
	defer t.lastMu.Unlock()
	return t.last, t.lastAt
}

// New returns turns on dev, recording into m.
func New(dev Device, m *model.Model) *Turns {
	return &Turns{dev: dev, model: m, now: time.Now, sleep: time.Sleep, Idle: UserIdle, Wait: WaitForUser, Recent: RestoreIfActive}
}

// Options of one action.
type Options struct {
	// Force runs it even if the user is using the M8 (they asked for it now).
	Force bool
	// Restore puts the cursor back: nil decides by how recently the user
	// used the M8, and puts it back after a failure in any case.
	Restore *bool
	// ShowScreen adds the screen to the result even when all went well.
	ShowScreen bool
}

// Status of an action.
const (
	OK      = "ok"
	Busy    = "BUSY"
	Stopped = "STOPPED"
	Failed  = "FAILED"
)

// Result is what an action did.
type Result struct {
	Status string // OK, Busy, Stopped or Failed
	Reason string // why, unless OK
	Value  any    // what the action returned
	// Receipts are the cells written: before and after.
	Receipts []editor.Receipt
	// UserChanges are the cells the user changed meanwhile.
	UserChanges []map[string]any
	// Notes are what the agent should know besides the status.
	Notes []string
	// Screen is the M8's screen when not OK, or asked for.
	Screen string
}

// Text is the result for an agent: a status line ("ok", "FAILED: ...",
// "STOPPED: ...", "BUSY: ..."), the value, "written: [receipts]", "the
// user changed meanwhile: [...]", and the screen.
func (r Result) Text() string {
	status := r.Status
	if r.Reason != "" {
		status += ": " + r.Reason
	}
	out := []string{status}
	for _, n := range r.Notes {
		out = append(out, "note: "+n)
	}
	switch v := r.Value.(type) {
	case nil:
	case string:
		out = append(out, v)
	default:
		b, err := JSON(v, " ")
		if err != nil {
			b = []byte(fmt.Sprint(v))
		}
		out = append(out, string(b))
	}
	if len(r.Receipts) > 0 {
		b, _ := JSON(r.Receipts, "")
		out = append(out, "written: "+string(b))
	}
	if len(r.UserChanges) > 0 {
		b, _ := JSON(r.UserChanges, "")
		out = append(out, "the user changed meanwhile: "+string(b))
	}
	if r.Screen != "" {
		out = append(out, r.Screen)
	}
	return strings.Join(out, "\n")
}

// userBusy waits until the user has left the M8 alone for t.Idle, at most
// t.Wait; it returns what they are doing if they have not.
func (t *Turns) userBusy(ctx context.Context) string {
	deadline := t.now().Add(t.Wait)
	for {
		at, what := t.model.UserActive()
		ago := t.now().Sub(at)
		if ago >= t.Idle {
			return ""
		}
		if !t.now().Before(deadline) || ctx.Err() != nil {
			return fmt.Sprintf("the user is using the M8 (%s, %.1f s ago)", what, ago.Seconds())
		}
		t.sleep(100 * time.Millisecond) // polls the model, not the M8: no M8 timing
	}
}

// Do runs action under the device lock, taking turns with the user.
func (t *Turns) Do(ctx context.Context, opt Options, action func(*editor.Editor) (any, error)) Result {
	t.mu.Lock()
	defer t.mu.Unlock()
	conn, obs, err := t.dev.Conn(ctx)
	if err != nil {
		return Result{Status: Failed, Reason: err.Error()}
	}
	claimed, released := t.checkClaim()
	if conn != t.conn {
		// A new connection has no history of what the user did: count
		// them as active, so the first write watches the screen for
		// ConnectWatch (a move then makes it wait for the user). Waiting
		// the whole Idle made every session's first write take 4 s more.
		// A claim says the user isn't there.
		t.conn = conn
		if !claimed {
			t.model.PlayerActiveAt("unknown: omm8 just connected", t.now().Add(-max(0, t.Idle-ConnectWatch)))
		}
	}
	if !opt.Force && !claimed {
		if busy := t.userBusy(ctx); busy != "" {
			return Result{Status: Busy, Notes: notes(released), Reason: busy + ". Nothing was changed. " +
				"Retry in a moment, or pass force=true if the user asked for this now."}
		}
	}
	// Never forced: the M8 gets the union of both hands' buttons, so a
	// SHIFT the player holds would turn omm8's DOWN into SHIFT+DOWN.
	if held := conn.PlayerHeld(); held != 0 {
		return Result{Status: Busy, Notes: notes(released), Reason: fmt.Sprintf("the user is holding %s on the M8, "+
			"and omm8's presses would combine with it. Nothing was changed. Retry once they let go", held)}
	}
	if busy := t.inTheMiddle(conn, opt.Force); busy != "" {
		return Result{Status: Busy, Notes: notes(released), Reason: busy + ". Nothing was changed.", Screen: conn.Render()}
	}
	// Modifiers an m8_press left held would turn every move into a change.
	if conn.Held() != 0 {
		if err := conn.Release(ctx); err != nil {
			return Result{Status: Failed, Notes: notes(released), Reason: err.Error()}
		}
	}
	restore, onFailure := t.shouldRestore(opt, claimed)
	start := t.model.Seq() // report only what happens from here
	ed := editor.New(ctx, conn, t.model, obs)
	res := t.run(ctx, conn, ed, restore, onFailure, action)
	if res.Status != OK {
		res.Value = nil
	}
	res.Notes = append(notes(released), res.Notes...)
	res.Receipts = ed.Receipts()
	res.UserChanges = t.userChanges(start)
	if res.Status != OK || opt.ShowScreen {
		res.Screen = conn.Render()
	}
	t.lastMu.Lock()
	t.last, t.lastAt = res, t.now()
	t.lastMu.Unlock()
	return res
}

// notes is note as Result.Notes: none when it is "".
func notes(note string) []string {
	if note == "" {
		return nil
	}
	return []string{note}
}

// inTheMiddle says what the M8 is in the middle of, when an action would
// have to undo it to get to its view: a prompt (going home answers it), the
// effect picker (letting go of EDIT writes its choice), or a view omm8
// doesn't know, such as a file browser. "" when there is nothing.
func (t *Turns) inTheMiddle(conn *device.Conn, force bool) string {
	lay := conn.Profile().Firmware.Layout
	var v view.View
	conn.WithScreen(func(s *raster.Screen) { v = view.ParseWith(s, &lay) })
	switch {
	case v.Kind == "picker":
		// Never forced: letting go would write whatever the picker shows.
		return "the effect picker is open (EDIT held): finish it first (m8_press 'edit' lets go and writes its choice)"
	case v.Kind == "charpicker":
		// Never forced either: letting go would write a character into the name.
		return "the character picker of a name is open (EDIT held): finish it first " +
			"(m8_press 'edit' lets go and writes the character under its cursor)"
	case force:
		return ""
	case v.Prompt != nil:
		return fmt.Sprintf("the M8 asks %s: answer it (or ask the user to), or pass force=true to cancel it",
			raster.Quote(*v.Prompt))
	case !safety.Known(v.Kind, &lay):
		return fmt.Sprintf("the M8 shows a view omm8 doesn't know (%s), such as a file browser or settings: "+
			"leave it first, or pass force=true if the user asked for this now", v.Summary())
	}
	return ""
}

// shouldRestore decides whether to put the user's cursor back afterwards:
// as asked, or when they used the M8 recently enough to care. Unless asked
// not to, a failed action puts it back anyway (onFailure): it changed
// nothing worth showing, and its search may have left the M8 anywhere. A
// claimed M8 (Claim) has no player to care.
func (t *Turns) shouldRestore(opt Options, claimed bool) (restore, onFailure bool) {
	switch {
	case opt.Restore != nil:
		return *opt.Restore, *opt.Restore
	case claimed:
		return false, true
	}
	at, _ := t.model.UserActive()
	return t.now().Sub(at) < t.Recent, true
}

// run does the action as a marked action on the connection (so the observer
// tells omm8's own moves from the user's), maps its error to a status, then
// puts the cursor back (see shouldRestore) and records the final screen.
func (t *Turns) run(ctx context.Context, conn *device.Conn, ed *editor.Editor, restore, onFailure bool,
	action func(*editor.Editor) (any, error)) Result {
	end := conn.BeginAction()
	defer func() {
		t.model.EndAction(conn.Profile().Hardware.Waits.OwnMoves)
		end()
	}()
	wasLive := t.model.UI().Live
	blind := conn.Profile().Firmware.Layout.NoTrackDisplay
	wasPlaying, _ := t.model.UI().Plays(blind)
	var place *view.Position
	if restore || onFailure {
		p := ed.Where()
		place = &p
	}
	res := Result{Status: OK}
	var err error
	res.Value, err = action(ed)
	// Nothing omm8 holds outlives the action, cancelled or not: a button
	// left down would combine with the player's presses.
	if conn.Held() != 0 {
		_ = conn.Release(context.WithoutCancel(ctx))
	}
	switch {
	case err == nil:
		if !restore {
			place = nil
		}
	case editor.IsInterference(err):
		res.Status, res.Reason = Stopped, err.Error()
		// The user took the cursor: a retry waits for them to leave it.
		t.model.PlayerPressed("took the cursor during a write")
		place = nil // the user has the cursor: leave it to them
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		res.Status, res.Reason = Stopped, "cancelled"
		place = nil
	default:
		res.Status, res.Reason = Failed, err.Error()
	}
	if ctx.Err() == nil {
		live := wasLive != nil && *wasLive && res.Status != Stopped
		if live && place != nil && place.Kind != "song" && place.Kind != "live" {
			// Going back to a chain or phrase passes through the song view,
			// which leaves live mode: live mode matters more (bug 45).
			place = nil
		}
		if place != nil {
			if err := ed.Restore(*place); err != nil {
				res.Notes = append(res.Notes, err.Error())
			}
		}
		ed.Observe() // the final screen, as omm8 left it
		if now := t.model.UI().Live; live && (now == nil || !*now) {
			// Writes leave live mode to edit the song; outside it a cue
			// starts or stops playback instead of queueing.
			ed.EnterLive()
			ed.Observe()
		}
		if ui := t.model.UI(); wasPlaying && !ed.Stopped() && (ui.Kind == "song" || ui.Kind == "live") {
			if plays, known := ui.Plays(blind); known && !plays {
				res.Notes = append(res.Notes, "the song played when this began, and the song view shows it stopped now: "+
					"m8_play restarts it, if it should play (m8_listen hears whether it does)")
			}
		}
	}
	return res
}

// Raw runs f on the device under the lock, without an editor and without
// waiting for the user: reading the screen, raw presses, keyjazz.
func (t *Turns) Raw(ctx context.Context, f func(*device.Conn, *observer.Observer) error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	conn, obs, err := t.dev.Conn(ctx)
	if err != nil {
		return err
	}
	return f(conn, obs)
}

// JSON writes v for agents to read: '>', '<' and '&' as they are (an FM
// algorithm reads "07[A>B]+[C>D]"), not escaped for HTML as json.Marshal
// does. indent "" writes one line.
func JSON(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// userChanges reports the changes the user made after the model's bookmark
// start (from Seq).
func (t *Turns) userChanges(start int) []map[string]any {
	now := t.now()
	var out []map[string]any
	for _, c := range t.model.ChangesAfter(start) {
		if c.Source == "user" {
			out = append(out, c.Report(now))
		}
	}
	return out
}
