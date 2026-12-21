package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"omm8/skills"
)

const skillsUsage = `usage: omm8 skills                          list the skills
       omm8 skills show NAME [FILE]         print a skill's SKILL.md, or another of its files
       omm8 skills install [--force] DIR [NAME...]
                                            write the skills (or those named) into DIR,
                                            one folder each; --force replaces files you edited

DIR is where your agent looks for skills:
  Claude Code   ~/.claude/skills (every project) or .claude/skills (one project)
  OMP, Goose    .agents/skills in the project
`

// skillsCmd lists, shows and installs the agent skills omm8 comes with.
func skillsCmd(args []string, out io.Writer) error {
	if len(args) == 0 {
		return listSkills(out)
	}
	switch args[0] {
	case "list":
		return listSkills(out)
	case "show":
		return showSkill(args[1:], out)
	case "install":
		return installSkills(args[1:], out)
	case "-h", "--help", "help":
		fmt.Fprint(out, skillsUsage)
		return nil
	}
	return fmt.Errorf("skills: unknown subcommand %q\n%s", args[0], skillsUsage)
}

func listSkills(out io.Writer) error {
	all, err := skills.All()
	if err != nil {
		return err
	}
	for _, s := range all {
		fmt.Fprintf(out, "%s\n  %s\n  files: %s\n\n", s.Name, s.Description, strings.Join(s.Files, ", "))
	}
	fmt.Fprint(out, "omm8 skills show NAME prints one; omm8 skills install DIR installs them.\n")
	return nil
}

func showSkill(args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: omm8 skills show NAME [FILE]")
	}
	file := "SKILL.md"
	if len(args) == 2 {
		file = args[1]
	}
	data, err := skills.File(args[0], file)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

func installSkills(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("skills install", flag.ContinueOnError)
	force := fs.Bool("force", false, "replace files that differ from omm8's (your edits)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("skills install: no directory\n%s", skillsUsage)
	}
	res, err := skills.Install(fs.Arg(0), fs.Args()[1:], *force)
	kept := 0
	for _, r := range res {
		fmt.Fprintf(out, "%-9s %s\n", r.Status, r.Path)
		if r.Status == skills.Kept {
			kept++
		}
	}
	if kept > 0 {
		fmt.Fprintf(out, "%d file(s) differ from this omm8's and were kept: --force replaces them.\n", kept)
	}
	return err
}
