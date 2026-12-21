package mcpserver

import (
	"context"
	"strconv"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/manual"
)

// manualDoc is the manual m8_manual reads, loaded on its first call. A
// failed load is tried again on the next call (the network may be back).
type manualDoc struct {
	mu  sync.Mutex
	doc *manual.Manual
}

// get loads the manual, once.
func (d *manualDoc) get(ctx context.Context, o manual.Options) (*manual.Manual, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.doc != nil {
		return d.doc, nil
	}
	m, err := manual.Load(ctx, o)
	if err != nil {
		return nil, err
	}
	d.doc = m
	return m, nil
}

// answerBudget bounds an answer of m8_manual, in characters.
const answerBudget = 6000

// addManualTool adds m8_manual.
func (s *Server) addManualTool(ts toolset) {
	type manualIn struct {
		Query string `json:"query,omitempty" jsonschema:"Words to look for, such as \"instrument pool\" or \"live quantize\""`
		// Page is a string or a number: answers cite pages as [p. 28].
		Page any `json:"page,omitempty" jsonschema:"A page to read whole, by its printed number (the [p. N] answers cite), such as 28 or \"28\""`
	}
	tool(ts, "m8_manual", `Look something up in the M8's operation manual (Dirtywave's): with a
query, the sections that match best, the best one whole when it is short,
the others as the lines that match, each with its pages; with page, that
page whole; with neither, the contents. m8_docs is shorter and has what
omm8 learned on the M8 (read it first); this is the manual itself, for
what m8_docs doesn't cover.
- The first call downloads the manual (about 4 MB, once: it is kept in
  the user's cache), unless serve --manual gives a copy.
- Answers are cut at about 6000 characters: ask for a page to read on.`,
		func(ctx context.Context, in manualIn) (*mcp.CallToolResult, error) {
			m, err := s.manual.get(ctx, s.opts.Manual)
			if err != nil {
				return failed("%v", err), nil
			}
			var page string
			switch p := in.Page.(type) {
			case string:
				page = p
			case float64: // a JSON number: 28, not 28.0
				page = strconv.FormatFloat(p, 'f', -1, 64)
			}
			switch {
			case page != "":
				i, ok := m.FindPage(page)
				if !ok {
					return failed("the manual has no page %s", quote(page)), nil
				}
				return text(m.PageText(i)), nil
			case in.Query != "":
				return text(m.Answer(in.Query, answerBudget)), nil
			}
			return text(m.Contents()), nil
		})
}
