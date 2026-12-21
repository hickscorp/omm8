package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"omm8/internal/device"
	"omm8/internal/profile"
	"omm8/internal/safety"
	"omm8/internal/transport"
)

// detect lists the USB serial devices and marks the M8, and says when
// another program has it; it fails if there is none.
func detect(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("detect", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noArgs(fs, "detect"); err != nil {
		return err
	}
	ids := profile.Default.USBIDs()
	found := ""
	for _, c := range transport.Candidates() {
		id, mark := "no USB ID", ""
		if c.HasID {
			id = c.USB.String()
		}
		if c.IsM8(ids) {
			mark = "  <- M8"
			if transport.Busy(c.Path) {
				mark += " (in use: m8c or another omm8 has it)"
			}
			if found == "" {
				found = c.Path
			}
		}
		fmt.Fprintf(out, "%s %s%s\n", c.Path, id, mark)
	}
	if found == "" {
		return errors.New("no M8 found")
	}
	return nil
}

// connect opens the M8 and waits for the first screen to settle.
func connect(ctx context.Context, port, record string) (*device.Conn, error) {
	c, err := device.Open(ctx, device.Options{Port: port, Record: record})
	if err != nil {
		return nil, err
	}
	c.WaitSettled(ctx, 150*time.Millisecond, 2*time.Second)
	return c, nil
}

// header says which M8 and profile are connected, with the profile's guesses.
func header(c *device.Conn) string {
	p := c.Profile()
	s := fmt.Sprintf("[%s on %s]", p, c.Name())
	for _, n := range p.Notes {
		s += "\nguess: " + n
	}
	return s
}

// screen prints the M8's screen as text.
func screen(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("screen", flag.ContinueOnError)
	port := fs.String("port", "", "serial device (default: find the M8)")
	if _, err := parseWithSettings(fs, "screen", args); err != nil {
		return err
	}
	if err := noArgs(fs, "screen"); err != nil {
		return err
	}
	c, err := connect(ctx, *port, "")
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Fprintf(out, "%s\n%s\n", header(c), c.Render())
	return nil
}

// press presses chords with the safety guard, then prints the screen.
func press(ctx context.Context, args []string, out io.Writer) (err error) {
	fs := flag.NewFlagSet("press", flag.ContinueOnError)
	port := fs.String("port", "", "serial device (default: find the M8)")
	each := fs.Bool("each", false, "print the screen after every chord")
	force := fs.Bool("force", false, "allow EDIT on dangerous items and prompts")
	unverified := fs.Bool("unverified", false, unverifiedHelp)
	record := fs.String("record", "", "record the session to this file")
	if _, err := parseWithSettings(fs, "press", args); err != nil {
		return err
	}
	tokens, err := device.ParseSequence(strings.Join(fs.Args(), " "))
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return errors.New("press needs chords, such as 'shift+right down*4'")
	}
	c, err := connect(ctx, *port, *record)
	if err != nil {
		return err
	}
	defer closeConn(c, &err)
	c.SetUnverified(*unverified)
	fmt.Fprintln(out, header(c))
	for _, t := range tokens {
		if err := safety.Press(ctx, c, t.Text, *force); err != nil {
			return err
		}
		if *each {
			c.WaitSettled(ctx, 100*time.Millisecond, time.Second)
			fmt.Fprintf(out, "===== after %s =====\n%s\n", t.Text, c.Render())
		}
	}
	// A sequence ending in 'chord~' still holds buttons: let go before
	// leaving, as the M8 would otherwise keep them down.
	if tokens[len(tokens)-1].Hold {
		if err := c.Release(ctx); err != nil {
			return err
		}
		if *each {
			c.WaitSettled(ctx, 100*time.Millisecond, time.Second)
			fmt.Fprintf(out, "===== after letting go =====\n%s\n", c.Render())
		}
	}
	if !*each {
		c.WaitSettled(ctx, 100*time.Millisecond, time.Second)
		fmt.Fprintln(out, c.Render())
	}
	return nil
}

// closeConn closes c, which lets go of the buttons, and keeps its error (a
// recording that stopped early) when the command had none.
func closeConn(c *device.Conn, err *error) {
	if cerr := c.Close(); *err == nil {
		*err = cerr
	}
}
