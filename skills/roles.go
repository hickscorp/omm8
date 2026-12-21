package skills

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Role is a way of working with omm8, played by one skill. omm8 prompt
// prints a system prompt for roles, and serve --tools gives an agent only
// the tools its roles use.
type Role struct {
	Name  string
	Skill string
	Does  string // what the agent does in it, after "you"
	Live  bool   // it acts while the song plays, and needs only a few tools
}

var roles = []Role{
	{"compose", "m8-compose", "compose a song with the musician, one change at a time", false},
	{"autopilot", "m8-autopilot", "compose a whole song on your own while the musician plays along", false},
	{"perform", "m8-perform", "perform live over the playing song, through MIDI", true},
	{"conduct", "m8-conductor", "make the song direct itself as it plays", true},
}

// Roles returns the roles.
func Roles() []Role { return slices.Clone(roles) }

// role finds a role by its name or its skill's.
func role(name string) (Role, error) {
	for _, r := range roles {
		if r.Name == name || r.Skill == name {
			return r, nil
		}
	}
	var n []string
	for _, r := range roles {
		n = append(n, r.Name)
	}
	return Role{}, fmt.Errorf("no role %q (the roles: %s)", name, strings.Join(n, ", "))
}

// core are the tools every role keeps: seeing, reading, playing,
// batching, the reference, and claiming the M8, which the shared facts
// (m8-compose/references/m8.md) rely on. The rest come from the skills.
var core = []string{"m8_batch", "m8_claim", "m8_docs", "m8_play", "m8_read", "m8_state", "m8_stop"}

// toolName finds the tools a text names.
var toolName = regexp.MustCompile(`\bm8_[a-z_]+[a-z]`)

// Tools returns the tools the roles named use: the core and those their
// SKILL.md names. nil means every tool: a role that writes the song needs
// them all.
func Tools(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	var tools []string
	for _, n := range names {
		r, err := role(n)
		if err != nil {
			return nil, err
		}
		if !r.Live {
			return nil, nil
		}
		md, err := files.ReadFile(path.Join(r.Skill, "SKILL.md"))
		if err != nil {
			return nil, err
		}
		tools = append(tools, toolName.FindAllString(string(md), -1)...)
	}
	tools = append(tools, core...)
	slices.Sort(tools)
	return slices.Compact(tools), nil
}

// fileRef finds the files a skill's file names by a relative path.
var fileRef = regexp.MustCompile("`((?:\\.\\./[a-z0-9-]+/)?(?:references/[A-Za-z0-9_.-]+|SKILL)\\.md)`")

// Prompt returns a system prompt for the roles named: who the agent is,
// each role's skill, then the files they refer to, each once, in place of
// reading them. For roles that don't need every tool, tables keep only the
// rows of the tools they have.
func Prompt(names []string) (string, error) {
	if len(names) == 0 {
		return "", fmt.Errorf("no role")
	}
	tools, err := Tools(names)
	if err != nil {
		return "", err
	}
	var does []string
	var queue []string // files to include, as embedded paths
	live := true
	for _, n := range names {
		r, err := role(n)
		if err != nil {
			return "", err
		}
		does = append(does, r.Does)
		live = live && r.Live
		if !slices.Contains(queue, path.Join(r.Skill, "SKILL.md")) {
			queue = append(queue, path.Join(r.Skill, "SKILL.md"))
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Your role\n\nYou play a Dirtywave M8 through the `m8` tools (omm8), for a musician who shares it and hears everything you do. You %s. Below: how, then the facts it relies on; the `m8` server's own instructions cover its tools.\n\n", strings.Join(does, "; and you "))
	b.WriteString("- Act, don't deliberate: one short sentence to the musician, then the tool call. Answers of a line or two.\n")
	if live {
		b.WriteString("- The song is playing: every second you spend is music they hear. Play ahead: queue several bars of moves in one background `m8_batch`, so the music keeps moving while you think.\n")
	}
	b.WriteString("- Dangerous actions (loading, deleting or overwriting a song, a new project, system settings) only when the musician asks for exactly that.\n")
	for i := 0; i < len(queue); i++ {
		data, err := files.ReadFile(queue[i])
		if err != nil {
			return "", err
		}
		text := body(string(data))
		text = fileRef.ReplaceAllStringFunc(text, func(m string) string {
			p := path.Join(path.Dir(queue[i]), strings.Trim(m, "`"))
			if !slices.Contains(queue, p) {
				queue = append(queue, p)
			}
			ref, err := files.ReadFile(p)
			if err != nil {
				return m
			}
			return fmt.Sprintf("the section %q below", title(string(ref)))
		})
		if tools != nil {
			text = keepRows(text, tools)
		}
		b.WriteString("\n" + strings.TrimSpace(text) + "\n")
	}
	return b.String(), nil
}

// body is a file without its front matter.
func body(md string) string {
	if !strings.HasPrefix(md, "---\n") {
		return md
	}
	if _, rest, ok := strings.Cut(md[4:], "\n---\n"); ok {
		return rest
	}
	return md
}

// title is a file's first heading.
func title(md string) string {
	for _, l := range strings.Split(body(md), "\n") {
		if t, ok := strings.CutPrefix(l, "# "); ok {
			return t
		}
	}
	return ""
}

// keepRows drops the table rows that name a tool not in tools: a role
// shouldn't be told of a tool its server doesn't have.
func keepRows(text string, tools []string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "|") {
			named := toolName.FindAllString(l, -1)
			if slices.ContainsFunc(named, func(t string) bool { return !slices.Contains(tools, t) }) {
				continue
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
