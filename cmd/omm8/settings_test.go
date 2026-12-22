package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The user's file (XDG_CONFIG_HOME), then the project's (the current
// directory), then the command line.
func TestSettingsFiles(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Chdir(project)
	for path, content := range map[string]string{
		filepath.Join(home, "omm8", "config.json"):     `{"port": "/dev/user", "bridge": {"listen": "127.0.0.1:9001"}}`,
		filepath.Join(project, ".omm8", "config.json"): `{"serve": {"ui": "127.0.0.1:9000", "audio": true}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port, ui := fs.String("port", "", ""), fs.String("ui", "", "")
	audio, unverified := fs.Bool("audio", false, ""), fs.Bool("unverified", false, "")
	if _, err := parseWithSettings(fs, "serve", []string{"--ui", "127.0.0.1:7000"}); err != nil {
		t.Fatal(err)
	}
	if *port != "/dev/user" || *ui != "127.0.0.1:7000" || !*audio || *unverified {
		t.Errorf("port %q ui %q audio %v unverified %v", *port, *ui, *audio, *unverified)
	}
	var out strings.Builder
	if err := config(nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"user:    " + filepath.Join(home, "omm8", "config.json") + " (read)",
		"omm8 bridge --listen 127.0.0.1:9001\t(user)",
		"omm8 serve --audio=true\t(project)",
		"omm8 serve --port /dev/user\t(user)",
		"omm8 screen --port /dev/user\t(user)",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}

// serve's tools: the command line, then OMM8_TOOLS, then the files.
func TestToolsFromTheEnvironmentBeatTheFiles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)
	if err := os.MkdirAll(filepath.Join(project, ".omm8"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".omm8", "config.json"), []byte(`{"serve": {"tools": "perform"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		env  string
		args []string
		want string
	}{
		{"", nil, "perform"},
		{"conduct", nil, "conduct"},
		{"conduct", []string{"--tools", "m8_state"}, "m8_state"},
		// An empty --tools= is every tool, whatever the environment: omp's
		// daemon starts servers with the environment of the session that
		// started it.
		{"conduct", []string{"--tools="}, ""},
	} {
		t.Setenv("OMM8_TOOLS", c.env)
		fs := flag.NewFlagSet("serve", flag.ContinueOnError)
		tools := fs.String("tools", "", "")
		if _, err := parseWithSettings(fs, "serve", c.args); err != nil {
			t.Fatal(err)
		}
		if *tools != c.want {
			t.Errorf("OMM8_TOOLS=%q %v: tools %q, want %q", c.env, c.args, *tools, c.want)
		}
	}
}
