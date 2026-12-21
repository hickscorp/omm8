package mcpserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"omm8/internal/bridge"
	"omm8/internal/device"
	"omm8/internal/profile"
	"omm8/internal/vm8"
)

// A second server that can't have the M8 (its port is exclusive) neither
// takes the first's --pty link nor removes it when it ends; the first
// removes it.
func TestServePTYKeepsAnotherServersLink(t *testing.T) {
	if pty, err := bridge.OpenPTY(); err != nil {
		t.Skipf("no pty here: %v", err)
	} else {
		pty.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	link := filepath.Join(t.TempDir(), "m8")
	m8 := vm8.New(profile.Fallback())
	first := New(ctx, Options{Open: func(ctx context.Context) (*device.Conn, error) {
		c, err := device.New(m8, nil)
		if err != nil {
			return nil, err
		}
		return c, c.Handshake(ctx)
	}})
	defer first.Close()
	second := New(ctx, Options{Open: func(context.Context) (*device.Conn, error) {
		return nil, errors.New("exclusive access: the M8 is in use")
	}})
	defer second.Close()
	logf := func(string, ...any) {}
	serve := func(s *Server) (stop func()) {
		ctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { s.ServePTY(ctx, link, logf); close(done) }()
		return func() { cancel(); <-done }
	}
	stopFirst := serve(first)
	var target string
	for deadline := time.Now().Add(10 * time.Second); target == ""; {
		target, _ = os.Readlink(link)
		if time.Now().After(deadline) {
			t.Fatal("the first server made no link")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopSecond := serve(second)
	time.Sleep(300 * time.Millisecond)
	if got, err := os.Readlink(link); got != target {
		t.Errorf("with a second server, the link points to %q (%v), want the first's %q", got, err, target)
	}
	stopSecond()
	if got, err := os.Readlink(link); got != target {
		t.Errorf("after the second server, the link points to %q (%v), want the first's %q", got, err, target)
	}
	stopFirst()
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after the first server, the link is still there: %v", err)
	}
}
