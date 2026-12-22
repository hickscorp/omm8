package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// logs collects what untilGone logs.
type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// A tool call that ignores its cancellation keeps the SDK's session open:
// once the client is gone, omm8 waits for it only a grace period.
func TestUntilGoneDoesNotWaitForever(t *testing.T) {
	t.Parallel()
	gone := make(chan string, 1)
	var l logs
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	done := make(chan error, 1)
	go func() {
		done <- untilGone(context.Background(), func(context.Context) error { <-stuck; return nil }, gone, 50*time.Millisecond, l.logf)
	}()
	gone <- "the client closed stdin"
	select {
	case err := <-done:
		if err != nil || !strings.Contains(l.String(), "the client closed stdin, and a tool call still runs 50ms later: exiting anyway") {
			t.Fatalf("err %v, log %q", err, l.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("untilGone waited for the stuck call")
	}
}

// A session that ends by itself, or heeds the cancellation, ends untilGone
// at once, with its error.
func TestUntilGoneReturnsWhatServeReturns(t *testing.T) {
	t.Parallel()
	var l logs
	boom := errors.New("boom")
	if err := untilGone(context.Background(), func(context.Context) error { return boom }, nil, time.Hour, l.logf); err != boom {
		t.Fatalf("err %v", err)
	}
	gone := make(chan string, 1)
	gone <- "the program that started omm8 (pid 42) ended"
	start := time.Now()
	// The cancellation that follows is not an error: the client left.
	err := untilGone(context.Background(), func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, gone, time.Hour, l.logf)
	if err != nil || time.Since(start) > 5*time.Second || l.String() != "" {
		t.Fatalf("err %v after %v, log %q", err, time.Since(start), l.String())
	}
	// A signal (ctx) counts as the client leaving.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stuck := make(chan struct{})
	defer close(stuck)
	if err := untilGone(ctx, func(context.Context) error { <-stuck; return nil }, nil, 10*time.Millisecond, l.logf); err != nil ||
		!strings.Contains(l.String(), "stopped, and a tool call still runs") {
		t.Fatalf("err %v, log %q", err, l.String())
	}
}

// The program that started omm8 ending is noticed, by the change of
// parent; a server started by init watches nothing.
func TestWatchParent(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	ppid := func() int {
		if calls.Add(1) > 3 {
			return 1
		}
		return 4242
	}
	gone := make(chan string, 1)
	go watchParent(context.Background(), ppid, time.Millisecond, gone)
	select {
	case why := <-gone:
		if why != "the program that started omm8 (pid 4242) ended" {
			t.Fatal(why)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the parent's end went unnoticed")
	}
	done := make(chan struct{})
	go func() {
		watchParent(context.Background(), func() int { return 1 }, time.Millisecond, gone)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("watching init's child")
	}
}

// stdin ending says the client left, once.
func TestWatchedStdin(t *testing.T) {
	t.Parallel()
	gone := make(chan string, 2)
	in := &watchedStdin{ReadCloser: io.NopCloser(strings.NewReader("{}\n")), gone: gone}
	if b, err := io.ReadAll(in); err != nil || string(b) != "{}\n" {
		t.Fatalf("read %q, %v", b, err)
	}
	if _, err := in.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
	if len(gone) != 1 || <-gone != "the client closed stdin" {
		t.Fatal("stdin's end said other than once")
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()
	if within(time.Hour, func() {}) {
		t.Fatal("late for a quick call")
	}
	stuck := make(chan struct{})
	defer close(stuck)
	if !within(10*time.Millisecond, func() { <-stuck }) {
		t.Fatal("not late for a stuck call")
	}
}
