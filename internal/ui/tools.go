package ui

import (
	"encoding/json"
	"net/http"
	"time"
)

// The tools card runs omm8's MCP tools from the browser, the way an agent
// calls them: the backend sends them through an MCP client of its own, so
// they take turns with the player, return receipts and keep the safety
// guard, exactly as an agent's calls do.

// Tool is an MCP tool, for the tools card.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// InputSchema is the tool's JSON Schema: the card builds its form from it.
	InputSchema json.RawMessage `json:"input_schema"`
}

// CallResult is a tool's answer.
type CallResult struct {
	// Text is the answer as an agent reads it.
	Text string `json:"text"`
	// Error is set when the tool failed (a bad argument, no M8).
	Error bool `json:"error"`
	// Seconds is how long the call took.
	Seconds float64 `json:"seconds"`
}

// maxCallBody bounds a call's arguments: a whole phrase is a few KiB.
const maxCallBody = 1 << 20

// tools answers the list of tools.
func tools(w http.ResponseWriter, r *http.Request, b Backend) {
	list, err := b.Tools(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
}

// call runs one tool: {"tool": NAME, "arguments": {...}}. It answers when
// the tool does: a write can take several seconds. Leaving the page
// cancels it, as an agent cancelling its request would.
func call(w http.ResponseWriter, r *http.Request, b Backend) {
	var in struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	body := http.MaxBytesReader(w, r.Body, maxCallBody)
	if err := json.NewDecoder(body).Decode(&in); err != nil || in.Tool == "" {
		http.Error(w, `want {"tool": NAME, "arguments": {...}}`, http.StatusBadRequest)
		return
	}
	start := time.Now()
	res, err := b.Call(r.Context(), in.Tool, in.Arguments)
	if err != nil {
		// The call itself failed (unknown tool, arguments that don't fit
		// the schema): show it like a failed tool.
		res = CallResult{Text: err.Error(), Error: true}
	}
	res.Seconds = round1(time.Since(start))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(res)
}
