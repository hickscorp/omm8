package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"omm8/internal/settings"
	"os"

	"omm8/internal/manual"
	"omm8/internal/mcpserver"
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
	audio := fs.Bool("audio", false, "record the M8's audio in the background, for m8_state and m8_listen recent=true")
	manualPath := fs.String("manual", "", manualHelp)
	unverified := fs.Bool("unverified", false, unverifiedHelp)
	files, err := parseWithSettings(fs, "serve", args)
	if err != nil {
		return err
	}
	return mcpserver.Run(ctx, mcpserver.Options{Port: *port, Record: *record, Version: appVersion(), Unverified: *unverified, Audio: *audio, Recipes: settings.Recipes(files), Manual: manual.Options{Path: *manualPath}}, *ui, *pty, logf)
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
	files, err := parseWithSettings(fs, "bridge", args)
	if err != nil {
		return err
	}
	s := mcpserver.New(ctx, mcpserver.Options{Port: *port, Record: *record, Version: appVersion(), Unverified: *unverified, Recipes: settings.Recipes(files)})
	defer s.Close()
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
