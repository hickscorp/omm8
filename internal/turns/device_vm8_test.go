package turns

import (
	"context"
	"fmt"
	"runtime"
	"slices"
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

// failT stands in for TestDevice's testing.T, so a failing step can be
// watched: FailNow and Fatal end the goroutine as testing.T's do, and
// errors are kept rather than failing the test.
type failT struct {
	testing.TB
	mu     sync.Mutex
	failed bool
	errs   []string
}

func (f *failT) Helper() {}
func (f *failT) Errorf(format string, a ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs = append(f.errs, fmt.Sprintf(format, a...))
	f.TB.Logf("(expected) "+format, a...)
}
func (f *failT) FailNow() {
	f.mu.Lock()
	f.failed = true
	f.mu.Unlock()
	runtime.Goexit()
}
func (f *failT) Fatal(a ...any)            { f.TB.Log(a...); f.FailNow() }
func (f *failT) Fatalf(s string, a ...any) { f.TB.Logf(s, a...); f.FailNow() }
func (f *failT) Skip(a ...any)             { f.TB.Log(a...); runtime.Goexit() }

// runOnVM8 runs make device's steps on the virtual M8, in a song with a
// chain (the M8 opens tables only from a phrase), with hook before each
// step. It returns what they reported, and what the song held before and
// after.
func runOnVM8(t *testing.T, hook func(r *rig, tu *Turns, step string)) (ft *failT, before, after []string) {
	r, tu := longRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][1] = 0x10
		m.Chains[0x10][0].Phrase = 0x10
		m.Phrases[0x10][0].Note = 48
		m.Pool[0].Name, m.Pool[0].Dry = "SYNTH", 0xC0
		m.Instruments[0].Type = 1
	})
	time.Sleep(2 * tu.Idle) // not the player's doing
	before = songLeft(r.m8)
	ft = &failT{TB: t}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runDevice(ctx, ft, tu, func(step string) { hook(r, tu, step) })
	}()
	<-done
	return ft, before, songLeft(r.m8)
}

// songLeft lists what the virtual M8's song, chains, phrases and table FF
// hold.
func songLeft(m *vm8.M8) []string {
	var left []string
	m.Do(func(m *vm8.M8) {
		for r := range m.Song {
			for t, c := range m.Song[r] {
				if c >= 0 {
					left = append(left, fmt.Sprintf("song row %02X track %d: %02X", r, t+1, c))
				}
			}
		}
		for c := range m.Chains {
			for r, row := range m.Chains[c] {
				if row.Phrase >= 0 {
					left = append(left, fmt.Sprintf("chain %02X row %X: %02X", c, r, row.Phrase))
				}
			}
		}
		for p := range m.Phrases {
			for r, s := range m.Phrases[p] {
				if s.Note >= 0 || s.Volume >= 0 || s.Instrument >= 0 || s.FX[0].Command >= 0 {
					left = append(left, fmt.Sprintf("phrase %02X row %X", p, r))
				}
			}
		}
		for r, row := range m.Tables[0xFF] {
			if row.Volume >= 0 || row.Transpose != 0 || slices.ContainsFunc(row.FX[:], func(fx vm8.FX) bool { return fx.Command >= 0 }) {
				left = append(left, fmt.Sprintf("table FF row %X", r))
			}
		}
	})
	return left
}

// TestDeviceUndo runs make device's steps on the virtual M8, with the
// player pressing a button before one of them, which then answers BUSY:
// what the steps before it wrote is emptied all the same. The steps before
// the last one, the new views among them, must pass.
func TestDeviceUndo(t *testing.T) {
	for _, step := range []string{"read phrase", "empty table FF"} {
		t.Run(step, func(t *testing.T) {
			var last string
			ft, before, after := runOnVM8(t, func(r *rig, tu *Turns, s string) {
				last = s
				if s == step {
					tu.Wait, tu.Idle = 0, 3*time.Second // BUSY at once
					// Not so soon that omm8 takes it for its own moves.
					time.Sleep(r.conn.Profile().Hardware.Waits.OwnMoves + 100*time.Millisecond)
					// One of them moves the cursor, at either end of a list.
					for _, b := range []wire.Buttons{wire.Down, wire.Up} {
						r.m8.UserPress(b)
						time.Sleep(300 * time.Millisecond) // the observer sees it
					}
				}
			})
			if !ft.failed || last != step {
				t.Fatalf("%q did not fail (the last step was %q)", step, last)
			}
			if len(ft.errs) > 0 {
				t.Fatalf("errors: %v", ft.errs)
			}
			if !slices.Equal(before, after) {
				t.Fatalf("the song held %v, and after %q failed %v", before, step, after)
			}
		})
	}
}

// longRig is newRig for make device's steps, which outlast its minute:
// its observer would stop seeing the player.
func longRig(t *testing.T) (*rig, *Turns) {
	t.Helper()
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	r := &rig{m8: vm8.New(profile.Fallback())}
	var err error
	if r.conn, err = device.New(r.m8, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.conn.Close() })
	if err := r.conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	p := r.conn.Profile()
	r.model = model.New(&p.Firmware.Layout)
	r.obs = observer.Start(ctx, r.conn, r.model)
	for r.model.UI().Seen.IsZero() {
		if ctx.Err() != nil {
			t.Fatal("the observer never read the screen")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tu := New(r, r.model)
	tu.Idle, tu.Wait = 300*time.Millisecond, 400*time.Millisecond
	return r, tu
}
