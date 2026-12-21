// Package settings reads omm8's settings files, which give the commands'
// flags their defaults: one per user (~/.config/omm8/config.json) and one
// per project (.omm8/config.json in the directory omm8 runs in). A flag on
// the command line wins over both, and the project's file over the user's.
//
// A file is a JSON object. A key at the top names a flag for every command
// that has it; a command's name holds flags for that command only, and wins
// over the top:
//
//	{"port": "/dev/ttyACM0", "serve": {"ui": "127.0.0.1:8008"}}
//
// Only settings that stay the same from run to run can be set. The flags
// that lift the safety guard (--force, --unverified) and those of a single
// run (--record, --each...) stay on the command line. A project's file may
// not choose the manual, nor open the web UI beyond this machine (Trusted).
//
// "recipes" at the top adds table recipes (internal/recipe), by name.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"omm8/internal/recipe"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// kind is the JSON type of a setting.
type kind int

const (
	text kind = iota
	boolean
)

// Settable is, by command, the flags a settings file may set, and their
// kinds.
var Settable = map[string]map[string]kind{
	"screen": {"port": text},
	"press":  {"port": text},
	"serve":  {"port": text, "pty": text, "ui": text, "audio": boolean, "clock": boolean, "manual": text, "tools": text},
	"manual": {"manual": text},
	"bridge": {"port": text, "pty": text, "listen": text, "audio": boolean, "clock": boolean, "manual": text},
}

// File is one settings file, as read.
type File struct {
	// Path is where it was read from; Source names it in messages ("user",
	// "project").
	Path, Source string
	// Values are the flags' values as on a command line, by command ("" for
	// the top), then flag.
	Values map[string]map[string]string
	// Recipes are the table recipes it adds, by name (m8_table_recipe).
	Recipes map[string]recipe.Recipe
}

// UserPath is the user's settings file: config.json in omm8's directory of
// the user's configuration (~/.config/omm8 on Linux). Empty when the system
// has none.
func UserPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "omm8", "config.json")
}

// ProjectPath is the project's settings file, in directory dir.
func ProjectPath(dir string) string { return filepath.Join(dir, ".omm8", "config.json") }

// Load reads the user's and the project's files, in that order (the later
// wins). A missing file is left out; empty paths are skipped.
func Load(userPath, projectPath string) ([]File, error) {
	var files []File
	for _, f := range []struct{ path, source string }{{userPath, "user"}, {projectPath, "project"}} {
		if f.path == "" {
			continue
		}
		b, err := os.ReadFile(f.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		values, recipes, err := parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.path, err)
		}
		for name, r := range recipes {
			r.Source = f.source
			recipes[name] = r
		}
		files = append(files, File{Path: f.path, Source: f.source, Values: values, Recipes: recipes})
	}
	return files, nil
}

// parse reads a settings file's JSON, refusing what no command can take.
func parse(b []byte) (map[string]map[string]string, map[string]recipe.Recipe, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return nil, nil, err
	}
	out := map[string]map[string]string{}
	var recipes map[string]recipe.Recipe
	for _, key := range slices.Sorted(maps.Keys(top)) {
		raw := top[key]
		if key == "recipes" {
			var err error
			if recipes, err = parseRecipes(raw); err != nil {
				return nil, nil, err
			}
			continue
		}
		// "manual" names a command and a flag: an object is the command's
		// section, anything else the flag.
		_, isFlag := topKind(key)
		if flags, ok := Settable[key]; ok && (isObject(raw) || !isFlag) {
			var section map[string]json.RawMessage
			if err := json.Unmarshal(raw, &section); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", key, err)
			}
			for _, name := range slices.Sorted(maps.Keys(section)) {
				k, ok := flags[name]
				if !ok {
					return nil, nil, fmt.Errorf("%s: no setting %q (%s takes %s)", key, name, key, strings.Join(slices.Sorted(maps.Keys(flags)), ", "))
				}
				v, err := value(section[name], k)
				if err != nil {
					return nil, nil, fmt.Errorf("%s.%s: %w", key, name, err)
				}
				set(out, key, name, v)
			}
			continue
		}
		k, ok := topKind(key)
		if !ok {
			return nil, nil, fmt.Errorf("no setting %q (settings: %s)", key, strings.Join(names(), ", "))
		}
		v, err := value(raw, k)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", key, err)
		}
		set(out, "", key, v)
	}
	return out, recipes, nil
}

// isObject tells whether raw is a JSON object.
func isObject(raw json.RawMessage) bool {
	if b := bytes.TrimSpace(raw); len(b) > 0 {
		return b[0] == '{'
	}
	return false
}

// set records value v of flag name for command.
func set(m map[string]map[string]string, command, name, v string) {
	if m[command] == nil {
		m[command] = map[string]string{}
	}
	m[command][name] = v
}

// topKind is the kind of a flag some command takes.
func topKind(name string) (kind, bool) {
	for _, flags := range Settable {
		if k, ok := flags[name]; ok {
			return k, true
		}
	}
	return 0, false
}

// names lists what a file may hold at its top: the flags and the commands.
func names() []string {
	set := map[string]bool{"recipes": true}
	for c, flags := range Settable {
		set[c+".*"] = true
		for f := range flags {
			set[f] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// value reads a JSON scalar of kind k as a command line's text.
func value(raw json.RawMessage, k kind) (string, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return "", err
	}
	switch x := v.(type) {
	case string:
		if k == text {
			return x, nil
		}
	case bool:
		if k == boolean {
			return strconv.FormatBool(x), nil
		}
	}
	if k == boolean {
		return "", errors.New("must be true or false")
	}
	return "", errors.New("must be a string")
}

// Applied is a flag a settings file set.
type Applied struct {
	Flag, Value, Source, Path string
}

// Apply gives fs's flags that the command line left out their values from
// files, the later file winning, and a command's own section winning over
// the top. It returns what it set. It refuses what only the user may
// choose (Trusted) from a project's file.
func Apply(fs *flag.FlagSet, command string, files []File) ([]Applied, error) {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	var out []Applied
	for _, a := range Effective(command, files) {
		if given[a.Flag] || fs.Lookup(a.Flag) == nil {
			continue
		}
		if err := Trusted(a); err != nil {
			return nil, err
		}
		if err := fs.Set(a.Flag, a.Value); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", a.Path, a.Flag, err)
		}
		out = append(out, a)
	}
	return out, nil
}

// Trusted refuses a setting only the user may choose when a project's file
// sets it: the folder an agent starts in is not the user's to trust. The
// manual is given to the agent as the M8's own, and an address off this
// machine opens the web UI, and its buttons and tools, to the network.
func Trusted(a Applied) error {
	if a.Source != "project" {
		return nil
	}
	switch {
	case a.Flag == "manual":
		return fmt.Errorf("%s: manual: a project's settings file can't choose the M8 manual; set it in the user's file (%s) or with --manual", a.Path, UserPath())
	case (a.Flag == "ui" || a.Flag == "listen") && a.Value != "" && !isLoopback(a.Value):
		return fmt.Errorf("%s: %s %q: a project's settings file can't open the web UI beyond this machine; set it in the user's file (%s) or with --%s", a.Path, a.Flag, a.Value, UserPath(), a.Flag)
	}
	return nil
}

// isLoopback tells whether addr (host:port) listens on this machine only.
func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Effective is what the files set for command, flag by flag in order of
// name: the later file wins, and in a file the command's section wins over
// the top.
func Effective(command string, files []File) []Applied {
	flags := Settable[command]
	got := map[string]Applied{}
	for _, f := range files {
		for _, section := range []string{"", command} {
			for name, v := range f.Values[section] {
				if _, ok := flags[name]; ok {
					got[name] = Applied{Flag: name, Value: v, Source: f.Source, Path: f.Path}
				}
			}
		}
	}
	out := make([]Applied, 0, len(got))
	for _, name := range slices.Sorted(maps.Keys(got)) {
		out = append(out, got[name])
	}
	return out
}

// recipeName is a recipe's name: lower case, digits, - and _.
var recipeName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// parseRecipes reads a file's "recipes": name -> recipe.
func parseRecipes(raw json.RawMessage) (map[string]recipe.Recipe, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("recipes: %w", err)
	}
	out := map[string]recipe.Recipe{}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if !recipeName.MatchString(name) {
			return nil, fmt.Errorf("recipes: %q is not a name: lower case letters, digits, - and _", name)
		}
		r, err := recipe.Parse(all[name])
		if err != nil {
			return nil, fmt.Errorf("recipes.%s: %w", name, err)
		}
		out[name] = r
	}
	return out, nil
}

// Recipes are the table recipes: omm8's own, then the user's, then the
// project's; a later one replaces an earlier one of the same name.
func Recipes(files []File) map[string]recipe.Recipe {
	out := recipe.BuiltIn()
	for _, f := range files {
		maps.Copy(out, f.Recipes)
	}
	return out
}

// IsBool tells whether command's flag name is true or false: such a flag
// is given as --name=false, since --name false turns it on.
func IsBool(command, name string) bool { return Settable[command][name] == boolean }
