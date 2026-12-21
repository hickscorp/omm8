package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// call runs MCP tool calls through a real MCP client, as an agent does,
// in one session: one connection to the M8, and omm8's model of the song
// kept between calls. The server is this binary's serve command, or the
// command in OMM8_SERVER.
func call(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("call", flag.ContinueOnError)
	fifo := fs.String("fifo", "", "read calls from this FIFO (made if missing), reopened after each writer, until 'quit'")
	if err := fs.Parse(args); err != nil {
		return err
	}
	args = fs.Args()
	var lines func(yield func(string) bool)
	var linesErr error // why the lines ended early, if they did
	switch {
	case *fifo != "":
		if len(args) > 0 {
			return errors.New("call: --fifo takes no calls")
		}
		if err := syscall.Mkfifo(*fifo, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if err := isFIFO(*fifo); err != nil {
			return err
		}
		lines = fifoLines(ctx, *fifo, &linesErr)
	case len(args) == 1 && args[0] == "-":
		lines = contextLines(ctx, os.Stdin)
	case len(args) > 0 && len(args)%2 == 0:
		lines = func(yield func(string) bool) {
			for i := 0; i < len(args); i += 2 {
				if !yield(args[i] + " " + args[i+1]) {
					return
				}
			}
		}
	default:
		return errors.New("call: want TOOL JSON pairs, '-' or --fifo F")
	}
	cmd, err := serverCommand(ctx)
	if err != nil {
		return err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "omm8-call"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return fmt.Errorf("starting %s: %w", strings.Join(cmd.Args, " "), err)
	}
	defer cs.Close()
	fmt.Fprintln(out, "=== ready")
	err = runCalls(ctx, cs, lines, out)
	if linesErr != nil {
		return linesErr
	}
	return err
}

// isFIFO refuses a path that is not a named pipe. A regular file there
// (made by 'echo CALL > F' before omm8 made the FIFO) would be read again
// at each end of file, its calls repeated without end.
func isFIFO(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeNamedPipe == 0 {
		return fmt.Errorf("call: %s is not a FIFO: remove it and start again, or give a file's calls with 'omm8 call - < %s'", path, path)
	}
	return nil
}

// serverCommand is the MCP server to start: OMM8_SERVER, or this binary's
// serve command. It ends with ctx.
func serverCommand(ctx context.Context) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	if s := strings.Fields(os.Getenv("OMM8_SERVER")); len(s) > 0 {
		cmd = exec.CommandContext(ctx, s[0], s[1:]...)
	} else {
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cmd = exec.CommandContext(ctx, self, "serve")
	}
	// On Ctrl+C, ask the server to stop, so it lets go of the M8's buttons
	// and ends its session; kill it only if it hangs.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	// Its errors and log (a settings file it refused, the UI's address) are
	// the user's to see.
	cmd.Stderr = os.Stderr
	return cmd, nil
}

// runCalls runs each line, 'TOOL JSON' (the JSON may be left out), and
// prints its result between '=== TOOL JSON (time)' and '=== end'.
func runCalls(ctx context.Context, cs *mcp.ClientSession, lines func(func(string) bool), out io.Writer) error {
	for line := range lines {
		line = strings.TrimSpace(line)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if line == "" {
			continue
		}
		if line == "quit" {
			break
		}
		name, raw, _ := strings.Cut(line, " ")
		start := time.Now()
		text, err := callTool(ctx, cs, name, raw)
		if err != nil {
			text = "call error: " + err.Error()
		}
		fmt.Fprintf(out, "=== %s (%.1fs)\n%s\n=== end\n", line, time.Since(start).Seconds(), text)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return ctx.Err() // the lines end early when ctx does
}

// callTool calls tool name with raw, its arguments as a JSON object (or
// nothing), and returns the answer's text, marked when the tool failed.
func callTool(ctx context.Context, cs *mcp.ClientSession, name, raw string) (string, error) {
	var args map[string]any
	if raw = strings.TrimSpace(raw); raw != "" {
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			return "", fmt.Errorf("arguments: %w", err)
		}
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	text := strings.Join(parts, "\n")
	if res.IsError {
		text = "tool error: " + text
	}
	return text, nil
}

// readerLines reads r's lines, up to 1 MiB each.
func readerLines(r io.Reader) func(func(string) bool) {
	return func(yield func(string) bool) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if !yield(sc.Text()) {
				return
			}
		}
	}
}

// fifoLines reads a FIFO's lines until ctx ends; opening it waits for a
// writer, and a writer closing it ends one batch, not the stream. When the
// path can't be opened, or is no longer a FIFO, the lines end and *failed
// says why.
func fifoLines(ctx context.Context, path string, failed *error) func(func(string) bool) {
	return func(yield func(string) bool) {
		done := make(chan struct{})
		defer close(done)
		go unblockFIFO(ctx, path, done)
		for ctx.Err() == nil {
			f, err := os.Open(path)
			if err != nil {
				if ctx.Err() == nil {
					*failed = err
				}
				return
			}
			// Checked at each open: the FIFO may have been replaced since.
			if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
				f.Close()
				if *failed = err; err == nil {
					*failed = fmt.Errorf("call: %s is no longer a FIFO: stopped rather than read it again and again", path)
				}
				return
			}
			// A FIFO's reads go through Go's poller: closing f ends one
			// waiting for a line.
			unwait := context.AfterFunc(ctx, func() { f.Close() })
			stop := false
			for line := range readerLines(f) {
				if !yield(line) {
					stop = true
					break
				}
			}
			unwait()
			f.Close()
			if stop {
				return
			}
		}
	}
}

// unblockFIFO lets an open of the FIFO at path that waits for a writer
// return once ctx ends, until done closes. That open blocks in the kernel,
// out of reach of ctx: opening the FIFO for writing ends it. It tries
// again every 100 ms, in case ctx ended just before an open began.
func unblockFIFO(ctx context.Context, path string, done <-chan struct{}) {
	select {
	case <-done:
		return
	case <-ctx.Done():
	}
	for {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		select {
		case <-done:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// contextLines reads r's lines, as readerLines does, and ends with ctx even
// while a read waits: a read of stdin can't be stopped, so the reads go on
// in a goroutine, left waiting when ctx ends (omm8 exits soon after).
func contextLines(ctx context.Context, r io.Reader) func(func(string) bool) {
	return func(yield func(string) bool) {
		lines := make(chan string)
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			defer close(lines)
			for line := range readerLines(r) {
				select {
				case lines <- line:
				case <-stop:
					return
				}
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case line, ok := <-lines:
				if !ok || !yield(line) {
					return
				}
			}
		}
	}
}
