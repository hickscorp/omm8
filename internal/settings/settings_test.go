package settings

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// write writes a settings file and returns its path.
func write(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// serveFlags is serve's settable flags, as cmd/omm8 declares them.
func serveFlags() (*flag.FlagSet, *string, *string, *string, *bool) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.String("port", "", "")
	ui := fs.String("ui", "", "")
	pty := fs.String("pty", "", "")
	audio := fs.Bool("audio", false, "")
	fs.Bool("unverified", false, "")
	return fs, port, ui, pty, audio
}

// The project's file wins over the user's, a command's section over the
// top, and the command line over both.
func TestLayers(t *testing.T) {
	user := write(t, "user.json", `{"port": "/dev/user", "pty": "/tmp/user", "serve": {"audio": true}}`)
	project := write(t, "project.json", `{"port": "/dev/project", "serve": {"port": "/dev/project-serve", "ui": "127.0.0.1:9000"}}`)
	files, err := Load(user, project)
	if err != nil {
		t.Fatal(err)
	}
	fs, port, ui, pty, audio := serveFlags()
	if err := fs.Parse([]string{"--pty", "/tmp/flag"}); err != nil {
		t.Fatal(err)
	}
	applied, err := Apply(fs, "serve", files)
	if err != nil {
		t.Fatal(err)
	}
	if *port != "/dev/project-serve" || *ui != "127.0.0.1:9000" || *pty != "/tmp/flag" || !*audio {
		t.Errorf("port %q ui %q pty %q audio %v", *port, *ui, *pty, *audio)
	}
	var got []string
	for _, a := range applied {
		got = append(got, a.Flag+"="+a.Value+" ("+a.Source+")")
	}
	want := "audio=true (user), port=/dev/project-serve (project), ui=127.0.0.1:9000 (project)"
	if strings.Join(got, ", ") != want {
		t.Errorf("applied %s, want %s", strings.Join(got, ", "), want)
	}
	// bridge has no ui: the serve section doesn't reach it.
	for _, a := range Effective("bridge", files) {
		if a.Flag == "ui" || a.Flag == "audio" || a.Flag == "port" && a.Value != "/dev/project" {
			t.Errorf("bridge gets %v", a)
		}
	}
}

// What can't be set is refused with the file's name, so a typo isn't
// silently ignored.
func TestRefused(t *testing.T) {
	for _, c := range []struct{ content, want string }{
		{`{"prot": "/dev/x"}`, `no setting "prot"`},
		{`{"unverified": true}`, `no setting "unverified"`},
		{`{"force": true}`, `no setting "force"`},
		{`{"record": "x.bin"}`, `no setting "record"`},
		{`{"serve": {"listen": "x"}}`, `serve: no setting "listen" (serve takes audio, clock, manual, port, pty, tools, ui)`},
		{`{"port": 3}`, `port: must be a string`},
		{`{"serve": {"audio": "yes"}}`, `serve.audio: must be true or false`},
		{`{"port": `, `unexpected end`},
		{`{"recipes": {"Shimmer": {}}}`, `recipes: "Shimmer" is not a name`},
		{`{"recipes": {"shimmer": {"rows": [{"row": "0"}]}}}`, `recipes.shimmer: a recipe needs a description`},
	} {
		p := write(t, "config.json", c.content)
		_, err := Load(p, "")
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), p) {
			t.Errorf("%s: %v, want %q", c.content, err, c.want)
		}
	}
}

// Missing files and empty paths are no settings.
func TestMissing(t *testing.T) {
	files, err := Load(filepath.Join(t.TempDir(), "none.json"), "")
	if err != nil || len(files) != 0 {
		t.Fatalf("%v %v", files, err)
	}
	if !strings.HasSuffix(ProjectPath("/x"), "/x/.omm8/config.json") {
		t.Error(ProjectPath("/x"))
	}
}

// Recipes: omm8's, then the user's, then the project's, each replacing an
// earlier one of the same name.
func TestRecipes(t *testing.T) {
	user := write(t, "user.json", `{"recipes": {"shimmer": {"description": "user's", "rows": [{"row": "0", "fx1": "PVB11"}]}}}`)
	project := write(t, "project.json", `{"port": "/dev/x", "recipes": {"vibrato": {"description": "project's", "rows": [{"row": "0", "fx1": "PVB22"}]}}}`)
	files, err := Load(user, project)
	if err != nil {
		t.Fatal(err)
	}
	r := Recipes(files)
	if r["shimmer"].Source != "user" || r["vibrato"].Source != "project" || r["vibrato"].Description != "project's" || r["gate"].Source != "built-in" {
		t.Errorf("%+v", r)
	}
	if got := Effective("serve", files); len(got) != 1 || got[0].Value != "/dev/x" {
		t.Errorf("recipes beside flags: %+v", got)
	}
}

// "manual" is both a command and a flag: a string at the top is the flag,
// for serve and manual; an object, the manual command's section.
func TestManualAtTheTop(t *testing.T) {
	files, err := Load(write(t, "user.json", `{"manual": "/m8/manual.pdf"}`), write(t, "project.json", `{"manual": {"manual": "/m8/other.pdf"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for c, want := range map[string]string{"serve": "/m8/manual.pdf", "bridge": "/m8/manual.pdf", "manual": "/m8/other.pdf"} {
		if got := Effective(c, files); len(got) != 1 || got[0].Value != want {
			t.Errorf("%s: %+v, want manual %s", c, got, want)
		}
	}
	if _, err := Load(write(t, "c.json", `{"serve": "x"}`), ""); err == nil || !strings.Contains(err.Error(), "serve: json") {
		t.Errorf("serve as a string: %v, want a JSON error", err)
	}
}

// A project's file (the folder an agent starts in) may not choose the
// manual, nor open the web UI beyond this machine; the user's file may.
func TestProjectFileLimits(t *testing.T) {
	manualFlags := func() *flag.FlagSet {
		fs := flag.NewFlagSet("serve", flag.ContinueOnError)
		fs.String("manual", "", "")
		fs.String("ui", "", "")
		return fs
	}
	for _, c := range []struct{ user, project, want string }{
		{``, `{"manual": "/x/fake.pdf"}`, `manual: a project's settings file can't choose the M8 manual`},
		{``, `{"serve": {"ui": "0.0.0.0:8008"}}`, `ui "0.0.0.0:8008": a project's settings file can't open the web UI`},
		{``, `{"ui": ":8008"}`, `can't open the web UI`},
		{``, `{"ui": "127.0.0.1:9000"}`, ``},
		{``, `{"ui": "[::1]:9000"}`, ``},
		{``, `{"ui": "localhost:9000"}`, ``},
		{`{"manual": "/x/m8.pdf", "ui": "0.0.0.0:8008"}`, `{}`, ``},
	} {
		user := ""
		if c.user != "" {
			user = write(t, "user.json", c.user)
		}
		files, err := Load(user, write(t, "project.json", c.project))
		if err != nil {
			t.Fatal(err)
		}
		_, err = Apply(manualFlags(), "serve", files)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("user %s project %s: %v, want %q", c.user, c.project, err, c.want)
		}
	}
}
