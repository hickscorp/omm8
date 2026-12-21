// Command omm8 lets an AI agent program and play a Dirtywave M8 over USB,
// while a person plays the same M8.
//
// The commands are described in md/cli.md, the code in md/architecture.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

// version is set at build time with -ldflags "-X main.version=...", from
// git describe (see the Makefile). "dev" marks a binary built without the
// Makefile, such as by go run. omm8 reports it as a semantic version: see
// appVersion.
var version = "dev"

const usage = `usage: omm8 COMMAND [ARGS]

commands:
  detect        list USB serial devices, marking the M8
  screen [--port P]
                the M8's screen as text
  press [--each] [--force] [--unverified] [--record F] [--port P] CHORDS...
                press chords ('shift+right down*4 edit+up~'), with the safety
                guard, then print the screen (after each chord with --each)
  serve [--port P] [--record F] [--ui ADDR] [--pty LINK] [--audio] [--clock]
        [--manual F] [--tools T] [--unverified]
                the MCP server on stdin and stdout (tools: md/mcp-tools.md);
                it connects to the M8 on the first tool call. --ui also
                serves the web UI (such as 127.0.0.1:8008), --pty gives m8c
                a pseudo-terminal that behaves like the M8, linked from LINK;
                --audio records the M8's audio and --clock reads its MIDI
                clock in the background, for m8_state and the web UI.
                --tools gives the agent only some tools: those of roles
                (perform,conduct) or by name; default $OMM8_TOOLS, then the
                settings files
  bridge [--listen ADDR] [--pty LINK] [--audio] [--clock] [--manual F]
         [--port P] [--record F] [--unverified]
                the player's way in without an agent: the web UI (default
                http://127.0.0.1:8008) and, with --pty, m8c
  call TOOL JSON [TOOL JSON]... | call - | call --fifo F
                MCP tool calls through omm8 serve (or OMM8_SERVER) in one
                session: those given, or one "TOOL JSON" line at a time from
                stdin, or from the FIFO F until "quit"
  replay [--steps] [-v] FILE
                what a recording shows: the M8, its profile, the screen at
                the end (or before each press with --steps), and its packets
  manual [--manual F] [--page N] [WORDS...]
                look in the M8 manual, as m8_manual does: the sections with
                WORDS, page N whole, or the contents. The first use
                downloads it to the user's cache; --manual F reads a copy
  skills [show NAME [FILE] | install [--force] DIR [NAME...]]
                the agent skills omm8 comes with (m8-compose, m8-autopilot,
                m8-perform, m8-conductor):
                list them, print one, or write them into an agent's skill
                folder, such as ~/.claude/skills or .agents/skills
  prompt ROLE...
                a system prompt for roles (compose, autopilot, perform,
                conduct), from their skills, for agents that take one
  config        the settings files and what they set
  version       the version, as "omm8 X.Y.Z"

Settings files give the flags of screen, press, serve, bridge and manual their
defaults: ~/.config/omm8/config.json, then .omm8/config.json in the
current directory; a flag given on the command line wins (md/cli.md).

--unverified allows EDIT on an M8 omm8 has not measured (another model,
firmware or font).
`

// main runs the command named by the first argument.
func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop, out := startContext()
	defer stop()
	args := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "detect":
		err = detect(ctx, args, out)
	case "screen":
		err = screen(ctx, args, out)
	case "press":
		err = press(ctx, args, out)
	case "serve":
		err = serve(ctx, args)
	case "bridge":
		err = bridge(ctx, args)
	case "call":
		err = call(ctx, args, out)
	case "replay":
		err = replay(args, out)
	case "manual":
		err = readManual(ctx, args, out)
	case "skills":
		err = skillsCmd(args, out)
	case "prompt":
		err = prompt(args, out)
	case "config":
		err = config(args, out)
	case "version", "--version":
		fmt.Fprintln(out, "omm8", appVersion())
		return
	case "-h", "--help", "help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "omm8: unknown command %q\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	// -h: the flag package printed the command's flags, as asked.
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "omm8:", err)
		stop()
		os.Exit(1)
	}
}

// unverifiedHelp is the help of the --unverified flag of press, serve and
// bridge.
const unverifiedHelp = "allow EDIT on an M8 omm8 has not measured (another model, firmware or font)"

// startContext is the commands' context and stdout. The context ends on
// Ctrl+C, SIGTERM and SIGHUP, and when a write to stdout fails (its reader
// gone, as with omm8 press --each ... | head -1): presses then stop between
// two chords and the buttons are released on the way out. Without the
// SIGPIPE handler, that write would end omm8 at once, its buttons still
// held; with it, a SIGPIPE from elsewhere (a web page closed mid-stream)
// only fails its write, as before.
func startContext() (context.Context, context.CancelFunc, io.Writer) {
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	ctx, cancel := context.WithCancel(ctx)
	return ctx, func() { cancel(); stop() }, cancelOnError{os.Stdout, cancel}
}

// cancelOnError is a writer that cancels when a write fails.
type cancelOnError struct {
	w      io.Writer
	cancel context.CancelFunc
}

func (c cancelOnError) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	if err != nil {
		c.cancel()
	}
	return n, err
}
