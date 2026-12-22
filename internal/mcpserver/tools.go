package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/editor"
	"omm8/internal/turns"
)

// The tools are added by kind: tools_screen.go (the screen and the
// buttons), tools_write.go (the declarative writes), tools_recipe.go
// (m8_table_recipe), tools_conductor.go (m8_conductor), tools_read.go
// (reads, m8_state, the reference), manual.go (m8_manual), tools_play.go
// (playback and MIDI), listen.go (the audio) and batch.go (m8_batch).

// none is the input of tools without arguments.
type none struct{}

// toolset is where tools are added: the MCP server, and the handlers by
// name, which m8_batch calls.
type toolset struct {
	srv      *mcp.Server
	handlers map[string]stepHandler
}

// stepHandler runs a tool for m8_batch. check is the tool's input schema,
// which the MCP server applies to a call of its own.
type stepHandler struct {
	check func(args map[string]any) error
	run   func(ctx context.Context, args json.RawMessage) (*mcp.CallToolResult, error)
}

// addTools adds the tools named to srv, or every tool when none is.
// m8_batch runs only those too.
func (s *Server) addTools(srv *mcp.Server, only []string) {
	ts := toolset{srv: srv, handlers: map[string]stepHandler{}}
	s.addAll(ts)
	if len(only) == 0 {
		return
	}
	for name := range ts.handlers {
		if !slices.Contains(only, name) {
			srv.RemoveTools(name)
			delete(ts.handlers, name)
		}
	}
}

// notInSession says that tools exist but this server doesn't offer them.
const notInSession = "not in this session: omm8 runs with only some of its tools (serve --tools, or OMM8_TOOLS). Tell the user what needs it: it takes omm8 with every tool"

// absent are the tools a text names that exist but that this server lacks
// (serve --tools).
func (ts toolset) absent(text string) []string {
	var out []string
	for _, n := range toolName.FindAllString(text, -1) {
		if _, ok := ts.handlers[n]; !ok && slices.Contains(allTools(), n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// noteAbsent adds to an answer that names tools this server lacks that
// they aren't in this session, so that an agent sent to one (write a
// phrase first with m8_write_phrase) doesn't look for it.
func (ts toolset) noteAbsent(res *mcp.CallToolResult) *mcp.CallToolResult {
	if res == nil {
		return res
	}
	for i, c := range res.Content {
		t, ok := c.(*mcp.TextContent)
		if !ok || strings.Contains(t.Text, notInSession) {
			continue
		}
		if names := ts.absent(t.Text); len(names) > 0 {
			// A copy: an answer's content may be shared.
			note := *t
			note.Text += fmt.Sprintf("\n(%s: %s.)", strings.Join(names, ", "), notInSession)
			res.Content[i] = &note
		}
	}
	return res
}

// addAll adds every tool. m8_batch comes last: it calls the others by name.
func (s *Server) addAll(ts toolset) {
	s.addScreenTools(ts)
	s.addWriteTools(ts)
	s.addRecipeTools(ts)
	s.addConductorTools(ts)
	s.addReadTools(ts)
	s.addPlayTools(ts)
	s.addListenTools(ts)
	s.addManualTool(ts)
	s.addBatch(ts)
}

// tool adds a tool whose answer is text, to the MCP server and to the
// handlers m8_batch calls.
func tool[In any](ts toolset, name, description string, h func(context.Context, In) (*mcp.CallToolResult, error)) {
	mcp.AddTool(ts.srv, &mcp.Tool{Name: name, Description: description},
		func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			// Handlers can tell who called (Server.reader).
			ctx = context.WithValue(ctx, sessionKey{}, req.Session)
			res, err := h(ctx, in)
			return ts.noteAbsent(res), nil, err
		})
	// mcp.AddTool has inferred the same schema, and panicked if it can't:
	// m8_batch checks its steps against it before running the first.
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
	ts.handlers[name] = stepHandler{
		check: func(args map[string]any) error {
			if args == nil {
				args = map[string]any{}
			}
			return resolved.Validate(args)
		},
		run: func(ctx context.Context, args json.RawMessage) (*mcp.CallToolResult, error) {
			var in In
			if err := json.Unmarshal(args, &in); err != nil {
				return failed("%v", err), nil
			}
			return h(ctx, in)
		},
	}
}

// edit runs an editor action taking turns with the user, and answers with
// its status, value, receipts, the user's changes and, if needed, the screen.
func (s *Server) edit(ctx context.Context, opt turns.Options, action func(*editor.Editor) (any, error)) (*mcp.CallToolResult, error) {
	return text(s.turns.Do(ctx, opt, action).Text()), nil
}

// force is the turns option of a tool's force argument.
func force(f bool) turns.Options { return turns.Options{Force: f} }
