package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/ui"
)

// The web UI's tools card calls the tools through an MCP client of its own,
// connected in memory to this server's tools. Its calls go the way an
// agent's do: the same handlers, the same turns, the same answers.

// uiClient is the web UI's MCP session, made on first use.
type uiClient struct {
	once   sync.Once
	err    error
	client *mcp.ClientSession
	// session is its server side, to tell its calls apart. Agents' calls
	// read it while it is being set: hence atomic.
	session atomic.Pointer[mcp.ServerSession]
}

// sessionKey is the context key of the MCP session a tool call came from.
type sessionKey struct{}

// Readers of the changes (model.ChangesSince): each keeps its own bookmark,
// so the UI's m8_state doesn't take changes away from the agent.
const (
	agentReader = "agent"
	uiReader    = "ui"
)

// reader names who is calling a tool: the web UI, or an agent.
func (s *Server) reader(ctx context.Context) string {
	session, _ := ctx.Value(sessionKey{}).(*mcp.ServerSession)
	if session != nil && session == s.ui.session.Load() {
		return uiReader
	}
	return agentReader
}

// uiSession connects the UI's client the first time it is needed.
func (s *Server) uiSession() (*mcp.ClientSession, error) {
	s.ui.once.Do(func() {
		serverEnd, clientEnd := mcp.NewInMemoryTransports()
		session, err := s.MCP().Connect(s.ctx, serverEnd, nil)
		if err != nil {
			s.ui.err = err
			return
		}
		s.ui.session.Store(session)
		client := mcp.NewClient(&mcp.Implementation{Name: "omm8-ui", Version: s.opts.Version}, nil)
		s.ui.client, s.ui.err = client.Connect(s.ctx, clientEnd, nil)
	})
	return s.ui.client, s.ui.err
}

// Tools lists the tools for the UI's tools card.
func (s *Server) Tools(ctx context.Context) ([]ui.Tool, error) {
	cs, err := s.uiSession()
	if err != nil {
		return nil, err
	}
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make([]ui.Tool, 0, len(res.Tools))
	for _, t := range res.Tools {
		schema, err := json.Marshal(t.InputSchema)
		if err != nil {
			return nil, err
		}
		out = append(out, ui.Tool{Name: t.Name, Description: t.Description, InputSchema: schema})
	}
	return out, nil
}

// Call runs a tool for the UI, as an agent would, and returns its text.
func (s *Server) Call(ctx context.Context, name string, args json.RawMessage) (ui.CallResult, error) {
	cs, err := s.uiSession()
	if err != nil {
		return ui.CallResult{}, err
	}
	params := &mcp.CallToolParams{Name: name}
	if len(args) > 0 && string(args) != "null" {
		params.Arguments = args
	}
	res, err := cs.CallTool(ctx, params)
	if err != nil {
		return ui.CallResult{}, err
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return ui.CallResult{Text: strings.Join(parts, "\n"), Error: res.IsError}, nil
}
