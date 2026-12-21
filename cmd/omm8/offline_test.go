package main

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"omm8/skills"
)

// The commands that work without an M8: serve's --tools resolution,
// prompt, skills and replay.

// TestToolSet checks serve's --tools against $OMM8_TOOLS: the flag wins,
// given empty too (every tool); tool names are kept, roles become their
// tools, and a role that writes the song gives every tool.
func TestToolSet(t *testing.T) {
	perform, err := skills.Tools([]string{"perform"})
	if err != nil || len(perform) == 0 {
		t.Fatalf("perform's tools: %v %v", perform, err)
	}
	cases := []struct {
		name string
		args []string // serve's command line
		env  string
		want []string // nil: every tool
		err  string
	}{
		{"nothing", nil, "", nil, ""},
		{"the environment", nil, "m8_state, m8_screen", []string{"m8_state", "m8_screen"}, ""},
		{"the flag wins", []string{"--tools", "m8_press"}, "perform", []string{"m8_press"}, ""},
		{"an empty flag wins", []string{"--tools", ""}, "m8_state", nil, ""},
		{"a role", []string{"--tools", "perform"}, "", perform, ""},
		{"a tool and a role", []string{"--tools", "m8_screen,perform"}, "", append([]string{"m8_screen"}, perform...), ""},
		{"a role that writes the song", nil, "compose,m8_state", nil, ""},
		{"an unknown role", []string{"--tools", "dance"}, "", nil, "dance"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("OMM8_TOOLS", c.env)
			fs := flag.NewFlagSet("serve", flag.ContinueOnError)
			tools := fs.String("tools", "", toolsHelp)
			if err := fs.Parse(c.args); err != nil {
				t.Fatal(err)
			}
			got, err := toolSet(fs, *tools)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("error %v, want one naming %q", err, c.err)
				}
				return
			}
			if err != nil || !slices.Equal(got, c.want) || (got == nil) != (c.want == nil) {
				t.Fatalf("%v %v, want %v", got, err, c.want)
			}
		})
	}
}

// TestPrompt checks omm8 prompt: the usage without a role (an error) or
// with --help, and the roles' prompt, given apart or comma-separated.
func TestPrompt(t *testing.T) {
	var out strings.Builder
	if err := prompt(nil, &out); err == nil || !strings.Contains(err.Error(), "usage: omm8 prompt") {
		t.Fatalf("no role: %v", err)
	}
	if err := prompt([]string{"--help"}, &out); err != nil || !strings.Contains(out.String(), "perform") {
		t.Fatalf("--help: %v\n%s", err, out.String())
	}
	want, err := skills.Prompt([]string{"perform", "conduct"})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"perform", "conduct"}, {"perform,conduct"}, {" perform, ", "conduct"}} {
		out.Reset()
		if err := prompt(args, &out); err != nil || out.String() != want {
			t.Fatalf("%q: %v, %d bytes, want %d", args, err, out.Len(), len(want))
		}
	}
	if err := prompt([]string{"dance"}, &out); err == nil {
		t.Fatal("an unknown role printed a prompt")
	}
}

// TestSkillsCmd checks omm8 skills: the list, show, install (twice: the
// second changes nothing), and the errors.
func TestSkillsCmd(t *testing.T) {
	all, err := skills.All()
	if err != nil || len(all) == 0 {
		t.Fatalf("skills: %v", err)
	}
	var out strings.Builder
	if err := skillsCmd(nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		if !strings.Contains(out.String(), s.Name+"\n") {
			t.Errorf("the list has no %s:\n%s", s.Name, out.String())
		}
	}
	name := all[0].Name
	out.Reset()
	if err := skillsCmd([]string{"show", name}, &out); err != nil || !strings.HasPrefix(out.String(), "---") {
		t.Fatalf("show %s: %v\n%.200s", name, err, out.String())
	}
	for _, args := range [][]string{{"show"}, {"show", "no-such-skill"}, {"dance"}, {"install"}} {
		if err := skillsCmd(args, &out); err == nil {
			t.Errorf("%q: no error", args)
		}
	}

	dir := t.TempDir()
	out.Reset()
	if err := skillsCmd([]string{"install", dir, name}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), string(skills.Written)) {
		t.Fatalf("install: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, name, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := skillsCmd([]string{"install", dir, name}, &out); err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if !strings.HasPrefix(l, string(skills.Unchanged)) {
			t.Errorf("installed again: %s", l)
		}
	}
	// A file edited since is kept, and said so, unless --force.
	skill := filepath.Join(dir, name, "SKILL.md")
	if err := os.WriteFile(skill, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := skillsCmd([]string{"install", dir, name}, &out); err != nil || !strings.Contains(out.String(), "--force replaces them") {
		t.Fatalf("an edited file: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := skillsCmd([]string{"install", "--force", dir, name}, &out); err != nil || !strings.Contains(out.String(), string(skills.Replaced)) {
		t.Fatalf("--force: %v\n%s", err, out.String())
	}
}

// TestReplay checks omm8 replay on a recording: the last screen, the
// model and firmware, and with --steps the screen before each press.
func TestReplay(t *testing.T) {
	rec := "../../testdata/recordings/model02/dialog.bin"
	var out strings.Builder
	if err := replay([]string{rec}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"===== final =====", "M8 Model:02, firmware 6.6.5", "view: "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "before press") {
		t.Error("presses shown without --steps")
	}
	out.Reset()
	if err := replay([]string{"--steps", rec}, &out); err != nil || !strings.Contains(out.String(), "===== before press #1 (") {
		t.Fatalf("--steps: %v\n%.300s", err, out.String())
	}
	if err := replay(nil, &out); err == nil {
		t.Error("no recording: no error")
	}
	if err := replay([]string{filepath.Join(t.TempDir(), "none.bin")}, &out); err == nil {
		t.Error("a missing recording: no error")
	}
	notRec := filepath.Join(t.TempDir(), "not.bin")
	if err := os.WriteFile(notRec, []byte("not a recording"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replay([]string{notRec}, &out); err == nil || !strings.Contains(err.Error(), notRec) {
		t.Errorf("not a recording: %v", err)
	}
}
