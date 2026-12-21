package skills

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEmbedsEveryFolder(t *testing.T) {
	t.Parallel()
	dirs, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for _, d := range dirs {
		if d.IsDir() {
			onDisk = append(onDisk, d.Name())
		}
	}
	if got, want := strings.Join(names(all), " "), strings.Join(onDisk, " "); got != want {
		t.Fatalf("embedded skills %q, folders %q: name every folder in the go:embed line", got, want)
	}
	for _, s := range all {
		if s.Files[0] != "SKILL.md" {
			t.Errorf("%s: files %v, SKILL.md not first", s.Name, s.Files)
		}
		// Claude Code takes up to 1024 characters of description.
		if len(s.Description) > 1024 {
			t.Errorf("%s: description of %d characters, over 1024", s.Name, len(s.Description))
		}
	}
}

// The files a skill names by a relative path (references/producer.md,
// ../m8-compose/SKILL.md) are there once installed.
func TestRelativePathsResolve(t *testing.T) {
	t.Parallel()
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	ref := regexp.MustCompile("`((?:\\.\\./[a-z0-9-]+/|references/)[A-Za-z0-9_./-]+\\.md)`")
	for _, s := range all {
		for _, f := range s.Files {
			data, err := File(s.Name, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range ref.FindAllStringSubmatch(string(data), -1) {
				p := path.Clean(path.Join(s.Name, m[1]))
				if _, err := files.ReadFile(p); err != nil {
					t.Errorf("%s/%s names %s, which isn't there (%s)", s.Name, f, m[1], p)
				}
			}
		}
	}
}

func TestInstall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res, err := Install(dir, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Status != Written {
			t.Fatalf("first install: %v", res)
		}
	}
	compose := filepath.Join(dir, "m8-compose", "SKILL.md")
	producer := filepath.Join(dir, "m8-autopilot", "references", "producer.md")
	if _, err := os.Stat(producer); err != nil {
		t.Fatal(err)
	}
	// The user's own edit and own file survive a second install.
	if err := os.WriteFile(compose, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(dir, "m8-compose", "notes.md")
	if err := os.WriteFile(own, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Install(dir, []string{"m8-compose"}, false)
	if err != nil || res[0].Path != compose || res[0].Status != Kept {
		t.Fatalf("second install: %v %v", res, err)
	}
	if b, _ := os.ReadFile(compose); string(b) != "mine" {
		t.Fatalf("the edit was replaced: %q", b)
	}
	res, err = Install(dir, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		want := Unchanged
		if r.Path == compose {
			want = Replaced
		}
		if r.Status != want {
			t.Errorf("forced install: %s %s, want %s", r.Path, r.Status, want)
		}
	}
	if _, err := os.Stat(own); err != nil {
		t.Fatalf("the user's own file is gone: %v", err)
	}
	// A file as an earlier omm8 wrote it is updated without force: the
	// folder's sums say it wasn't edited.
	sums, err := readSums(filepath.Join(dir, "m8-compose"))
	if err != nil || sums["SKILL.md"] == "" {
		t.Fatalf("sums: %v %v", sums, err)
	}
	older := []byte("an older omm8's SKILL.md")
	sums["SKILL.md"] = sum(older)
	if err := writeSums(filepath.Join(dir, "m8-compose"), sums); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(compose, older, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Install(dir, []string{"m8-compose"}, false)
	if err != nil || res[0].Path != compose || res[0].Status != Updated {
		t.Fatalf("update: %v %v", res, err)
	}

	// m8-autopilot refers to m8-compose, which comes along.
	other := t.TempDir()
	if _, err := Install(other, []string{"m8-autopilot"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other, "m8-compose", "SKILL.md")); err != nil {
		t.Fatalf("m8-autopilot without m8-compose: %v", err)
	}
	if _, err := Install(dir, []string{"nope"}, false); err == nil || !strings.Contains(err.Error(), "m8-compose") {
		t.Fatalf("unknown skill: %v", err)
	}
}
