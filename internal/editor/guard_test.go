package editor

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/profile"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// newUnmeasuredRig is a rig on an M8 whose firmware omm8 never measured,
// started without --unverified.
func newUnmeasuredRig(t *testing.T) *rig {
	t.Helper()
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	p := profile.Fallback()
	p.Firmware.Versions.To = wire.Version{Major: 9, Minor: 9, Patch: 9}
	m8 := vm8.New(p)
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	if conn.Profile().Verified() {
		t.Fatal("firmware 9.9.9 gave a verified profile")
	}
	lay := conn.Profile().Firmware.Layout
	m := model.New(&lay)
	return &rig{m8: m8, conn: conn, model: m, obs: observer.Start(ctx, conn, m), ctx: ctx}
}

// Saving, loading and typing a name press EDIT past the guard's screen
// checks; on an M8 omm8 never measured they are refused all the same, as
// the screen may be misread.
func TestUnmeasuredRefusesSaveLoadAndNames(t *testing.T) {
	r := newUnmeasuredRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "8")
		m.Songs["/SONGS/OTHER.m8s"] = true
	})
	ed := r.editor()
	if _, err := ed.Save("/SONGS", false); err == nil || !strings.Contains(err.Error(), "--unverified") {
		t.Fatalf("saved on an unmeasured M8: %v", err)
	}
	if _, err := ed.Load("/SONGS/OTHER"); err == nil || !strings.Contains(err.Error(), "--unverified") {
		t.Fatalf("loaded on an unmeasured M8: %v", err)
	}
	if _, err := ed.SetProject(map[string]string{"NAME": "AB"}); err == nil || !strings.Contains(err.Error(), "--unverified") {
		t.Fatalf("typed a name on an unmeasured M8: %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if len(m.Songs) != 1 || len(m.Loads) != 0 || m.Project.Name[0] != '8' || m.Project.Name[1] == 'B' {
			t.Errorf("songs %v, loads %v, name %q", m.Songs, m.Loads, m.Project.Name)
		}
	})
	if r.conn.Held() != 0 {
		t.Fatalf("left %s held", r.conn.Held())
	}
}

// cancelOnEdit is a virtual M8 whose context is cancelled once omm8 puts
// EDIT down alone, as a stop landing just after EDIT went down for a
// picker. It keeps the button states it receives.
type cancelOnEdit struct {
	*vm8.M8
	mu     sync.Mutex
	cancel context.CancelFunc
	sent   []wire.Buttons
}

// Write passes b to the virtual M8, cancelling on a lone EDIT.
func (p *cancelOnEdit) Write(b []byte) (int, error) {
	if len(b) == 2 && b[0] == 'C' {
		p.mu.Lock()
		p.sent = append(p.sent, wire.Buttons(b[1]))
		if wire.Buttons(b[1]) == wire.Edit && p.cancel != nil {
			p.cancel()
		}
		p.mu.Unlock()
	}
	return p.M8.Write(b)
}

// A cancel just as EDIT goes down for a picker lets go of it: held, the
// player's arrows would change values.
func TestHoldEditCancelledLetsGo(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	port := &cancelOnEdit{M8: vm8.New(profile.Fallback())}
	conn, err := device.New(port, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	actx, stop := context.WithCancel(ctx)
	port.mu.Lock()
	port.cancel = stop
	port.mu.Unlock()
	ed := New(actx, conn, nil, nil)
	if err := ed.holdEdit("the effect picker"); err == nil {
		t.Fatal("no error from a cancelled hold")
	}
	port.mu.Lock()
	sent := slices.Clone(port.sent)
	port.mu.Unlock()
	if conn.Held() != 0 || len(sent) == 0 || sent[len(sent)-1] != 0 {
		t.Fatalf("held %s, sent %v", conn.Held(), sent)
	}
}

// projectName is the project's NAME on the virtual M8.
func projectName(r *rig) (name string) {
	r.m8.Do(func(m *vm8.M8) { name = strings.TrimRight(string(m.Project.Name[:]), "\x00") })
	return name
}

// A character picker that can't reach its character goes back to the one
// that was there before letting go of EDIT, which writes the character
// under its cursor: the name stays as it was.
func TestCharPickerStoppedGoesBack(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "QQQQ")
		m.DropPresses = map[wire.Buttons]int{wire.Edit | wire.Right: 3}
	})
	ed := r.editor()
	_, err := ed.SetProject(map[string]string{"NAME": "MQQQ"})
	if err == nil || !strings.Contains(err.Error(), "doesn't move") {
		r.fail(t, ed, err)
	}
	if name := projectName(r); name != "QQQQ" {
		t.Fatalf("name %q, want QQQQ as it was", name)
	}
	if r.conn.Held() != 0 {
		t.Fatalf("left %s held", r.conn.Held())
	}
}

// Presses dropped here and there in a walk through the character picker
// don't end it: only presses dropped in a row mean it is stuck.
func TestCharPickerDropsApart(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "QQQQ")
		m.DropPresses = map[wire.Buttons]int{wire.Edit | wire.Down: 1, wire.Edit | wire.Right: 2}
	})
	ed := r.editor()
	if _, err := ed.SetProject(map[string]string{"NAME": "MQQQ"}); err != nil {
		r.fail(t, ed, err)
	}
	if name := projectName(r); name != "MQQQ" {
		t.Fatalf("name %q, want MQQQ", name)
	}
}
