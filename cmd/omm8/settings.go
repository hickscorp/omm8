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

// envFlags are, by command, the flags an environment variable gives when
// the command line doesn't: it wins over the settings files, so a client's
// config that sets OMM8_TOOLS gets its tools in any directory.
var envFlags = map[string]map[string]string{"serve": {"tools": "OMM8_TOOLS"}}

// parseWithSettings parses command's flags from args, then gives those the
// command line left out their values from the environment (envFlags), then
// from the settings files, which it returns.
func parseWithSettings(fs *flag.FlagSet, command string, args []string) ([]settings.File, error) {
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for name, env := range envFlags[command] {
		if v := os.Getenv(env); v != "" && !given[name] {
			if err := fs.Set(name, v); err != nil {
				return nil, fmt.Errorf("%s: %w", env, err)
			}
		}
	}
	files, err := settings.Load(settingsFiles())
	if err != nil {
		return nil, err
	}
	applied, err := settings.Apply(fs, command, files)
	// Say what the directory's file chose: it is not the user's own.
	for _, a := range applied {
		if a.Source == "project" {
			logf("omm8: %s sets --%s %s", a.Path, a.Flag, a.Value)
		}
	}
	return files, err
}

// config prints the settings files and what they set, command by command.
func config(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := noArgs(fs, "config"); err != nil {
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
			source := a.Source
			if settings.Trusted(a) != nil {
				source += ", refused: only the user's file or the command line may set it"
			}
			arg := "--" + a.Flag + " " + a.Value
			if settings.IsBool(c, a.Flag) {
				arg = "--" + a.Flag + "=" + a.Value
			}
			fmt.Fprintf(out, "omm8 %s %s\t(%s)\n", c, arg, source)
		}
	}
	recipes := settings.Recipes(files)
	for _, name := range slices.Sorted(maps.Keys(recipes)) {
		fmt.Fprintf(out, "recipe %s\t(%s)\n", name, recipes[name].Source)
	}
	return nil
}

// noArgs refuses arguments left after command's flags: Go's flag package
// takes '--audio false' as --audio and a stray 'false', which would
// otherwise turn the option on without a word.
func noArgs(fs *flag.FlagSet, command string) error {
	if fs.NArg() > 0 {
		return fmt.Errorf("%s takes no arguments, got %q: give a flag's value as --flag=value, such as --audio=false", command, fs.Args())
	}
	return nil
}
