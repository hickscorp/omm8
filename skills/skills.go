// Package skills holds the agent skills that come with omm8: one folder each,
// with its SKILL.md (a YAML front matter with name and description, then the
// instructions) and the files it refers to. omm8 embeds them, so that
// "omm8 skills" can show them and install them into an agent's skill folder
// from a release binary, without a checkout.
package skills

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Every skill folder is named here; TestEmbedsEveryFolder checks that none
// is left out.
//
//go:embed m8-autopilot m8-compose m8-conductor m8-perform
var files embed.FS

// Skill is one skill.
type Skill struct {
	Name        string   // its folder, and the name in its front matter
	Description string   // from its front matter: when an agent uses it
	Files       []string // its files, relative to its folder, SKILL.md first
}

// All returns the skills, sorted by name.
func All() ([]Skill, error) {
	dirs, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	var all []Skill
	for _, d := range dirs {
		s, err := load(d.Name())
		if err != nil {
			return nil, err
		}
		all = append(all, s)
	}
	return all, nil
}

// Get returns the skill named name.
func Get(name string) (Skill, error) {
	all, err := All()
	if err != nil {
		return Skill{}, err
	}
	for _, s := range all {
		if s.Name == name {
			return s, nil
		}
	}
	return Skill{}, fmt.Errorf("no skill %q (the skills: %s)", name, strings.Join(names(all), ", "))
}

// File returns a file of a skill, by its path in the skill's folder.
func File(name, file string) ([]byte, error) {
	s, err := Get(name)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.Files, file) {
		return nil, fmt.Errorf("skill %s has no file %q (its files: %s)", name, file, strings.Join(s.Files, ", "))
	}
	return files.ReadFile(path.Join(name, file))
}

// load reads a skill's front matter and lists its files.
func load(name string) (Skill, error) {
	s := Skill{Name: name}
	md, err := files.ReadFile(path.Join(name, "SKILL.md"))
	if err != nil {
		return s, fmt.Errorf("skill %s: %w", name, err)
	}
	front, err := frontMatter(md)
	if err != nil {
		return s, fmt.Errorf("skill %s: %w", name, err)
	}
	if front["name"] != name {
		return s, fmt.Errorf("skill %s: its front matter names it %q", name, front["name"])
	}
	if s.Description = front["description"]; s.Description == "" {
		return s, fmt.Errorf("skill %s: no description in its front matter", name)
	}
	err = fs.WalkDir(files, name, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			s.Files = append(s.Files, strings.TrimPrefix(p, name+"/"))
		}
		return err
	})
	slices.SortFunc(s.Files, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == "SKILL.md":
			return -1
		case b == "SKILL.md":
			return 1
		}
		return strings.Compare(a, b)
	})
	return s, err
}

// frontMatter reads the one-line keys of the front matter that starts md.
func frontMatter(md []byte) (map[string]string, error) {
	lines := strings.Split(string(md), "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return nil, errors.New("SKILL.md doesn't start with a front matter (---)")
	}
	keys := map[string]string{}
	for _, l := range lines[1:] {
		if l == "---" {
			return keys, nil
		}
		if k, v, ok := strings.Cut(l, ":"); ok {
			keys[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return nil, errors.New("SKILL.md's front matter has no end (---)")
}

// Status says what Install did with a file.
type Status string

const (
	Written   Status = "written"   // it wasn't there
	Unchanged Status = "unchanged" // it was there, the same
	Replaced  Status = "replaced"  // it was there, different, and force replaced it
	Kept      Status = "kept"      // it was there, different, and was left as it was
)

// Result is what Install did with one file.
type Result struct {
	Path   string // where the file is
	Status Status
}

// sibling finds the other skills a SKILL.md refers to.
var sibling = regexp.MustCompile(`\.\./([a-z0-9-]+)/`)

// Install writes the skills named (all of them when none is), and those
// they refer to, into dir, one folder each, as agents look for them:
// dir/NAME/SKILL.md. A file already
// there that differs is someone's edit: it is kept, unless force. Files of
// the folder that aren't the skill's are left alone.
func Install(dir string, names []string, force bool) ([]Result, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	var chosen []Skill
	if len(names) == 0 {
		chosen = all
	}
	for i := 0; i < len(names); i++ {
		s, err := Get(names[i])
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(chosen, func(c Skill) bool { return c.Name == s.Name }) {
			continue
		}
		chosen = append(chosen, s)
		// A skill that refers to another (../m8-compose/SKILL.md) brings
		// it along, so that the path leads somewhere.
		md, err := files.ReadFile(path.Join(s.Name, "SKILL.md"))
		if err != nil {
			return nil, err
		}
		for _, m := range sibling.FindAllStringSubmatch(string(md), -1) {
			names = append(names, m[1])
		}
	}
	var res []Result
	for _, s := range chosen {
		for _, f := range s.Files {
			data, err := files.ReadFile(path.Join(s.Name, f))
			if err != nil {
				return res, err
			}
			to := filepath.Join(dir, s.Name, filepath.FromSlash(f))
			st, err := write(to, data, force)
			if err != nil {
				return res, err
			}
			res = append(res, Result{Path: to, Status: st})
		}
	}
	return res, nil
}

// write writes data to the file to, unless it holds something else and
// force is false.
func write(to string, data []byte, force bool) (Status, error) {
	st := Written
	switch old, err := os.ReadFile(to); {
	case err == nil && bytes.Equal(old, data):
		return Unchanged, nil
	case err == nil && !force:
		return Kept, nil
	case err == nil:
		st = Replaced
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	return st, os.WriteFile(to, data, 0o644)
}

func names(all []Skill) []string {
	var n []string
	for _, s := range all {
		n = append(n, s.Name)
	}
	return n
}
