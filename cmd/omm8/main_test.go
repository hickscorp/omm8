package main

import (
	"bufio"
	"fmt"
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
