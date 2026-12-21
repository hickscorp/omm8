package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/mcpserver"
)

func TestRunCalls(t *testing.T) {
	ctx := context.Background()
	s := mcpserver.New(ctx, mcpserver.Options{})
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
	var out strings.Builder
	in := "m8_docs {\"topic\": \"tables\"}\n\nm8_docs\nm8_docs {bad\nquit\nm8_docs\n"
	if err := runCalls(ctx, cs, readerLines(strings.NewReader(in)), &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if n := strings.Count(got, "=== end\n"); n != 3 {
		t.Errorf("%d results, want 3 (blank skipped, stops at quit):\n%s", n, got)
	}
	for _, want := range []string{"=== m8_docs {\"topic\": \"tables\"} (", "Topics: ", "call error: arguments:"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

// Ctrl+C ends call --fifo, whether it waits for a writer or for a line.
func TestFIFOLinesEndWithTheContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, withWriter := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan []string)
		go func() {
			var got []string
			for line := range fifoLines(ctx, path, new(error)) {
				got = append(got, line)
			}
			ended <- got
		}()
		if withWriter {
			// A writer that sends a line and stays open.
			w, err := os.OpenFile(path, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			if _, err := w.WriteString("m8_state\n"); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(100 * time.Millisecond)
		cancel()
		select {
		case got := <-ended:
			if withWriter && (len(got) != 1 || got[0] != "m8_state") {
				t.Errorf("lines %q, want the one written", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("writer %v: fifoLines did not end with its context", withWriter)
		}
	}
}

// A regular file at the FIFO's path (echo CALL > F before omm8 made F) is
// refused: read at each end of file, its calls would repeat without end.
func TestFIFORefusesARegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls")
	if err := os.WriteFile(path, []byte("m8_press {\"chords\": \"down\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := call(context.Background(), []string{"--fifo", path}, &out); err == nil || !strings.Contains(err.Error(), "not a FIFO") {
		t.Errorf("call --fifo on a regular file: %v, want 'not a FIFO'", err)
	}
	// The FIFO replaced by a file while omm8 reads: the lines stop.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var failed error
	n := 0
	for range fifoLines(ctx, path, &failed) {
		n++
	}
	if n != 0 || failed == nil || ctx.Err() != nil {
		t.Errorf("fifoLines on a regular file: %d lines, error %v, context %v; want none, an error, before the timeout", n, failed, ctx.Err())
	}
}

// call - ends on Ctrl+C even while stdin stays open without a line.
func TestStdinLinesEndWithTheContext(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if _, err := w.WriteString("m8_state\n"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan []string)
	go func() {
		var got []string
		for line := range contextLines(ctx, r) {
			got = append(got, line)
		}
		ended <- got
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case got := <-ended:
		if len(got) != 1 || got[0] != "m8_state" {
			t.Errorf("lines %q, want the one written", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the lines did not end with their context")
	}
}

// The server's errors reach the user: a server that stops at startup
// says why.
func TestServerStderrIsShown(t *testing.T) {
	cmd, err := serverCommand(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Stderr != os.Stderr {
		t.Errorf("the server's stderr goes to %v, want omm8's", cmd.Stderr)
	}
}
