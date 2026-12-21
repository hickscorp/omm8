package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A closed stdout (omm8 ... | head -1) ends omm8's context, so the
// deferred calls that let go of the M8 still run, rather than SIGPIPE
// killing it. A broken pipe elsewhere only fails its write.
func TestClosedStdoutEndsTheContext(t *testing.T) {
	if os.Getenv("OMM8_TEST_SIGPIPE") == "1" {
		ctx, stop, out := startContext()
		defer stop()
		r, w, err := os.Pipe()
		if err != nil {
			panic(err)
		}
		r.Close()
		_, err = w.Write([]byte("x"))
		time.Sleep(50 * time.Millisecond)
		fmt.Fprintln(os.Stderr, "other pipe:", err != nil, ctx.Err())
		for i := 0; ctx.Err() == nil && i < 500; i++ {
			fmt.Fprintln(out, "line")
			time.Sleep(10 * time.Millisecond)
		}
		fmt.Fprintln(os.Stderr, "released:", ctx.Err())
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestClosedStdoutEndsTheContext$")
	cmd.Env = append(os.Environ(), "OMM8_TEST_SIGPIPE=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	out.Close() // as head does after its line
	err = cmd.Wait()
	if want := "other pipe: true <nil>\nreleased: context canceled\n"; err != nil || stderr.String() != want {
		t.Errorf("after stdout closed: %v, stderr %q; want %q and a clean exit", err, stderr.String(), want)
	}
}

// omm8 COMMAND -h prints the command's flags and exits 0.
func TestHelpExitsZero(t *testing.T) {
	if os.Getenv("OMM8_TEST_MAIN") != "" {
		os.Args = []string{"omm8", os.Getenv("OMM8_TEST_MAIN"), "-h"}
		main()
		os.Exit(0)
	}
	for _, c := range []string{"manual", "serve", "call"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelpExitsZero$")
		cmd.Env = append(os.Environ(), "OMM8_TEST_MAIN="+c)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "Usage of "+c) {
			t.Errorf("omm8 %s -h: %v\n%s", c, err, out)
		}
	}
}

// Arguments left after the flags are refused: '--audio false' would
// otherwise be audio on and a stray 'false'.
func TestStrayArguments(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	ctx := context.Background()
	for name, run := range map[string]func() error{
		"serve":  func() error { return serve(ctx, []string{"--audio", "false"}) },
		"bridge": func() error { return bridge(ctx, []string{"--clock", "false"}) },
		"screen": func() error { return screen(ctx, []string{"x"}, io.Discard) },
		"config": func() error { return config([]string{"x"}, io.Discard) },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "takes no arguments") {
			t.Errorf("%s: %v, want 'takes no arguments'", name, err)
		}
	}
}
