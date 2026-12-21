package main

import (
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"omm8/internal/settings"
)

// settingsFiles are the user's and the project's settings files: the
// project is the directory omm8 runs in.
func settingsFiles() (user, project string) {
	if dir, err := os.Getwd(); err == nil {
		project = settings.ProjectPath(dir)
	}
	return settings.UserPath(), project
}

// parseWithSettings parses command's flags from args, then gives those the
// command line left out their values from the settings files.
func parseWithSettings(fs *flag.FlagSet, command string, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	files, err := settings.Load(settingsFiles())
	if err != nil {
		return err
	}
	_, err = settings.Apply(fs, command, files)
	return err
}

// config prints the settings files and what they set, command by command.
func config(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	user, project := settingsFiles()
	files, err := settings.Load(user, project)
	if err != nil {
		return err
	}
	read := map[string]bool{}
	for _, f := range files {
		read[f.Path] = true
	}
	for _, f := range []struct{ name, path string }{{"user", user}, {"project", project}} {
		state := "none"
		if read[f.path] {
			state = "read"
		}
		if f.path == "" {
			f.path, state = "-", "none"
		}
		fmt.Fprintf(out, "%-8s %s (%s)\n", f.name+":", f.path, state)
	}
	for _, c := range slices.Sorted(maps.Keys(settings.Settable)) {
		for _, a := range settings.Effective(c, files) {
			fmt.Fprintf(out, "omm8 %s --%s %s\t(%s)\n", c, a.Flag, a.Value, a.Source)
		}
	}
	return nil
}
