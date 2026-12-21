package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/device"
	"omm8/internal/profile"
	"omm8/internal/vm8"
)

// slowClear is the virtual M8 drawing a full redraw as the M8 does: the
// first character about 0.1 s after the clear.
type slowClear struct {
	*vm8.M8
	in chan []byte
}

func newSlowClear(m *vm8.M8) *slowClear {
	x := &slowClear{M8: m, in: make(chan []byte)}
	go func() {
		defer close(x.in)
		for {
			buf := make([]byte, 1<<16)
			n, err := m.Read(buf)
			if err != nil {
				return
			}
			x.in <- buf[:n]
			if buf[0] == 0xFE { // vm8 sends a rectangle only to clear
				time.Sleep(95 * time.Millisecond)
			}
		}
	}()
	return x
}

func (x *slowClear) Read(b []byte) (int, error) {
	d, ok := <-x.in
	if !ok {
		return 0, context.Canceled
	}
	return copy(b, d), nil
}

// The redraw the bridge asks for m8c takes omm8's turn: m8_state called
// meanwhile waits for it, and reads the view, not the blank screen the
// redraw starts with.
func TestRedrawForM8cTakesATurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	m8 := newSlowClear(vm8.New(profile.Fallback()))
	s := New(ctx, Options{Open: func(ctx context.Context) (*device.Conn, error) {
		c, err := device.New(m8, nil)
		if err != nil {
			return nil, err
		}
		return c, c.Handshake(ctx)
	}})
	defer s.Close()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.MCP().Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call(t, cs, "m8_state", nil)

	done := make(chan error, 1)
	go func() { done <- s.redrawForM8c(ctx) }()
	time.Sleep(30 * time.Millisecond) // cleared, nothing drawn yet
	var r struct {
		View string `json:"view"`
	}
	if err := json.Unmarshal([]byte(call(t, cs, "m8_state", nil)), &r); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r.View != "song" {
		t.Fatalf("m8_state during the redraw read view %q", r.View)
	}
	if _, what := s.model.UserActive(); what != "" {
		t.Fatalf("the redraw read as the player's: %q", what)
	}
}

// serve --record: each connection, the reconnections too, records to its
// own file (F, F.1, F.2), so the recording of what led to a lost connection
// is kept; a failed open's file goes to the next connection.
func TestRecordEachConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var logged []string
	s := New(ctx, Options{Record: "F", Logf: func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }})
	defer s.Close()
	var records []string
	var m8 *vm8.M8
	fail := false
	s.openM8 = func(ctx context.Context, o device.Options) (*device.Conn, error) {
		records = append(records, o.Record)
		if fail {
			return nil, errors.New("no handshake")
		}
		m8 = vm8.New(profile.Fallback())
		c, err := device.New(m8, nil)
		if err != nil {
			return nil, err
		}
		return c, c.Handshake(ctx)
	}
	connect := func() {
		t.Helper()
		if _, err := s.Connect(ctx); err != nil {
			t.Fatal(err)
		}
	}
	connect()
	m8.Close() // the M8 is gone
	time.Sleep(50 * time.Millisecond)
	fail = true
	if _, err := s.Connect(ctx); err == nil {
		t.Fatal("connected with a failing open")
	}
	fail = false
	connect()
	m8.Close()
	time.Sleep(50 * time.Millisecond)
	connect()
	if got := strings.Join(records, " "); got != "F F.1 F.1 F.2" {
		t.Fatalf("recorded to %s, want F F.1 F.1 F.2", got)
	}
	if got := strings.Join(logged, "\n"); !strings.Contains(got, "recording this connection to F.2") {
		t.Fatalf("logged:\n%s", got)
	}
}
