package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// How long omm8 serve outlives its client. A server left running holds
// the M8 (the serial port is opened exclusively): the next session can't
// open it, and the servers pile up.

// shutdownGrace is how long omm8 serve waits, once its client is gone,
// for the tool calls still running, then again for letting go of the M8,
// before it exits anyway.
const shutdownGrace = 5 * time.Second

// parentPoll is how often omm8 serve checks that the program that started
// it still runs.
const parentPoll = 2 * time.Second

// watchedStdin is the client's end of the session: it says on gone when
// reading fails, as when the client closes it (EOF).
type watchedStdin struct {
	io.ReadCloser
	gone chan<- string
	once sync.Once
}

func (w *watchedStdin) Read(p []byte) (int, error) {
	n, err := w.ReadCloser.Read(p)
	if err != nil {
		w.once.Do(func() {
			select {
			case w.gone <- "the client closed stdin":
			default:
			}
		})
	}
	return n, err
}

// nopWriteCloser is stdout, which the session doesn't close.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// watchParent says on gone when the process that started omm8 has ended:
// Linux and macOS give an orphan another parent. A client that dies
// leaves stdin open when another process holds the pipe (a child it
// started, a daemon). It watches nothing when started by init (ppid 1);
// on Windows the parent's id never changes.
func watchParent(ctx context.Context, ppid func() int, every time.Duration, gone chan<- string) {
	first := ppid()
	if first <= 1 {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if ppid() != first {
				select {
				case gone <- fmt.Sprintf("the program that started omm8 (pid %d) ended", first):
				default:
				}
				return
			}
		}
	}
}

// untilGone runs serve until it returns. Once gone says the client left,
// or ctx ends (a signal), it cancels serve's context and waits at most
// grace more: a tool call that doesn't heed its cancellation (the SDK
// waits for every call before it closes the session) or a write to a
// client that reads nothing keeps serve from returning.
func untilGone(ctx context.Context, serve func(context.Context) error, gone <-chan string, grace time.Duration,
	logf func(string, ...any)) error {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serve(sctx) }()
	var why string
	select {
	case err := <-done:
		return err
	case why = <-gone:
	case <-ctx.Done():
		why = "stopped"
	}
	cancel()
	t := time.NewTimer(grace)
	defer t.Stop()
	select {
	case err := <-done:
		if errors.Is(err, context.Canceled) && ctx.Err() == nil {
			return nil // cancelled here, because the client left: not a failure
		}
		return err
	case <-t.C:
		logf("omm8: %s, and a tool call still runs %v later: exiting anyway", why, grace)
		return nil
	}
}

// within runs f, and returns once it has, or after d (true then): f goes
// on, until the process exits.
func within(d time.Duration, f func()) (late bool) {
	done := make(chan struct{})
	go func() {
		f()
		close(done)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return false
	case <-t.C:
		return true
	}
}
