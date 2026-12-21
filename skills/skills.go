// Package skills holds the agent skills that come with omm8: one folder each,
// with its SKILL.md (a YAML front matter with name and description, then the
// instructions) and the files it refers to. omm8 embeds them, so that
// "omm8 skills" can show them and install them into an agent's skill folder
// from a release binary, without a checkout.
package skills

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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
	Updated   Status = "updated"   // it was there as an earlier install wrote it, and was updated
	Replaced  Status = "replaced"  // it was there, edited, and force replaced it
	Kept      Status = "kept"      // it was there, edited since omm8 wrote it, and was left as it was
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
// dir/NAME/SKILL.md. A file an earlier install wrote, untouched since, is
// updated; one edited since (or there before any install) is kept, unless
// force. Files of the folder that aren't the skill's are left alone. Each
// folder gets a list of what omm8 wrote (.omm8-skill), to tell the two apart.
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
		folder := filepath.Join(dir, s.Name)
		sums, err := readSums(folder)
		if err != nil {
			return res, err
		}
		for _, f := range s.Files {
			data, err := files.ReadFile(path.Join(s.Name, f))
			if err != nil {
				return res, err
			}
			to := filepath.Join(folder, filepath.FromSlash(f))
			st, err := write(to, data, sums[f], force)
			if err != nil {
				return res, err
			}
			if st != Kept {
				sums[f] = sum(data)
			}
			res = append(res, Result{Path: to, Status: st})
		}
		if err := writeSums(folder, sums); err != nil {
			return res, err
		}
	}
	return res, nil
}

// sumsFile, in a skill's installed folder, holds the SHA-256 of each file as
// omm8 last wrote it: a file that still matches is omm8's to update, one that
// doesn't was edited.
const sumsFile = ".omm8-skill"

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// readSums reads a folder's sumsFile; a folder without one has none.
func readSums(folder string) (map[string]string, error) {
	sums := map[string]string{}
	data, err := os.ReadFile(filepath.Join(folder, sumsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return sums, nil
	}
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(string(data), "\n") {
		if h, f, ok := strings.Cut(l, "  "); ok {
			sums[f] = h
		}
	}
	return sums, nil
}

func writeSums(folder string, sums map[string]string) error {
	var b strings.Builder
	b.WriteString("# SHA-256 of each file as omm8 skills install last wrote it: a file that\n# differs was edited, and a new install keeps it (unless --force).\n")
	for _, f := range slices.Sorted(maps.Keys(sums)) {
		fmt.Fprintf(&b, "%s  %s\n", sums[f], f)
	}
	return os.WriteFile(filepath.Join(folder, sumsFile), []byte(b.String()), 0o644)
}

// write writes data to the file to, unless it holds something omm8 didn't
// write there (its sum isn't was) and force is false.
func write(to string, data []byte, was string, force bool) (Status, error) {
	st := Written
	switch old, err := os.ReadFile(to); {
	case err == nil && bytes.Equal(old, data):
		return Unchanged, nil
	case err == nil && was != "" && sum(old) == was:
		st = Updated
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
