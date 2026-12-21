package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"omm8/internal/settings"
	"os"
	"strings"

	"omm8/internal/manual"
	"omm8/internal/mcpserver"
	"omm8/skills"
)

// The background flags of serve and bridge.
const (
	audioHelp = "record the M8's audio in the background, for m8_state, m8_listen recent=true and the web UI's levels"
	clockHelp = "read the M8's MIDI clock in the background (SYNC OUT on), for m8_state and the web UI's tempo and position; no other program can read the M8's MIDI meanwhile"
)

// logf logs to stderr: stdout belongs to MCP in serve.
func logf(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }

// serve runs the MCP server on stdin and stdout.
func serve(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.String("port", "", "serial device (default: find the M8)")
	record := fs.String("record", "", "record the session to this file")
	ui := fs.String("ui", "", "also serve the web UI on this address, such as 127.0.0.1:8008")
	pty := fs.String("pty", "", "also give m8c a pseudo-terminal, linked from this path")
	audio := fs.Bool("audio", false, audioHelp)
	clock := fs.Bool("clock", false, clockHelp)
	manualPath := fs.String("manual", "", manualHelp)
	unverified := fs.Bool("unverified", false, unverifiedHelp)
	tools := fs.String("tools", "", toolsHelp)
	files, err := parseWithSettings(fs, "serve", args)
	if err != nil {
		return err
	}
	if err := noArgs(fs, "serve"); err != nil {
		return err
	}
	only, err := toolSet(*tools)
	if err != nil {
		return err
	}
	return mcpserver.Run(ctx, mcpserver.Options{Port: *port, Record: *record, Version: appVersion(), Unverified: *unverified, Audio: *audio, Clock: *clock, Recipes: settings.Recipes(files), Manual: manual.Options{Path: *manualPath}, Tools: only}, *ui, *pty, logf)
}

// toolsHelp is the help of serve's --tools.
const toolsHelp = "give the agent only the tools of these roles (perform, conduct) or these tools (m8_state,...), comma-separated; default: $OMM8_TOOLS, else a settings file's, else every tool"

// toolSet resolves serve's --tools (which parseWithSettings took from the
// command line, else $OMM8_TOOLS, else the settings files): roles become
// the tools their skills use, and nil means every tool.
func toolSet(value string) ([]string, error) {
	var only, roles []string
	for _, n := range splitList([]string{value}) {
		if strings.HasPrefix(n, "m8_") {
			only = append(only, n)
		} else {
			roles = append(roles, n)
		}
	}
	if len(roles) > 0 {
		tools, err := skills.Tools(roles)
		if err != nil || tools == nil {
			return nil, err // a role that writes the song has every tool
		}
		only = append(only, tools...)
	}
	return only, nil
}

// bridge serves the web UI only: the player's screen and buttons, and
// omm8's side.
func bridge(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bridge", flag.ContinueOnError)
	port := fs.String("port", "", "serial device (default: find the M8)")
	record := fs.String("record", "", "record the session to this file")
	listen := fs.String("listen", "127.0.0.1:8008", "address of the web UI; empty for none")
	pty := fs.String("pty", "", "also give m8c a pseudo-terminal, linked from this path")
	unverified := fs.Bool("unverified", false, unverifiedHelp)
	audio := fs.Bool("audio", false, audioHelp)
	clock := fs.Bool("clock", false, clockHelp)
	manualPath := fs.String("manual", "", manualHelp)
	files, err := parseWithSettings(fs, "bridge", args)
	if err != nil {
		return err
	}
	if err := noArgs(fs, "bridge"); err != nil {
		return err
	}
	s := mcpserver.New(ctx, mcpserver.Options{Port: *port, Record: *record, Logf: logf, Version: appVersion(), Unverified: *unverified, Audio: *audio, Clock: *clock, Recipes: settings.Recipes(files), Manual: manual.Options{Path: *manualPath}})
	defer s.Close()
	s.StartBackground(ctx)
	if _, err := s.Connect(ctx); err != nil {
		return err
	}
	if *pty != "" {
		if *listen == "" {
			return s.ServePTY(ctx, *pty, logf)
		}
		go func() {
			if err := s.ServePTY(ctx, *pty, logf); err != nil {
				logf("omm8: pty: %v", err)
			}
		}()
	}
	if *listen == "" {
		return errors.New("nothing to serve: give --listen or --pty")
	}
	return s.ServeUI(ctx, *listen, func(addr string) { logf("omm8: UI on http://%s (Ctrl+C stops)", addr) })
}
