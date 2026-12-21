package mcpserver

import (
	"context"
	"encoding/json"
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
