package mcpserver

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/editor"
	"omm8/internal/raster"
)

// Arguments as agents give them, and the answers to wrong ones.

// quote quotes s as omm8 shows screen text.
func quote(s string) string { return raster.Quote(s) }

// text is a tool's plain text answer.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// contentText is the text of a tool's answer, its parts joined by lines.
func contentText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// failed is a tool's answer when the arguments are wrong: "FAILED: why".
func failed(format string, a ...any) *mcp.CallToolResult {
	return text("FAILED: " + fmt.Sprintf(format, a...))
}

// outOfRange is "FAILED: ..." when an argument is outside lo-hi, else nil.
// MIDI values are checked before anything is sent: masking them would play
// another note than the one asked for.
func outOfRange(what string, v, lo, hi int) *mcp.CallToolResult {
	if v < lo || v > hi {
		return failed("%s must be %d-%d, got %d", what, lo, hi, v)
	}
	return nil
}

// firstFailed is the first answer that is not nil, or nil.
func firstFailed(answers ...*mcp.CallToolResult) *mcp.CallToolResult {
	for _, a := range answers {
		if a != nil {
			return a
		}
	}
	return nil
}

// or is *p, or def when p is nil: the default of an optional argument.
func or[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// hexArg parses a hex argument, such as "0A"; what names it in the error.
func hexArg(value, what string) (int, error) {
	var n int
	v := strings.TrimSpace(value)
	if _, err := fmt.Sscanf(v, "%x", &n); err != nil || v == "" || strings.Trim(v, "0123456789abcdefABCDEF") != "" {
		return 0, fmt.Errorf("%s must be hex, got %s", what, quote(value))
	}
	if n > 0xFF {
		return 0, fmt.Errorf("%s must be 00-FF, got %s", what, quote(value))
	}
	return n, nil
}

// rowArg is a chain, phrase or table row: hex 0-F.
func rowArg(value, what string) (int, error) {
	n, err := hexArg(value, what)
	if err == nil && n > 0xF {
		err = fmt.Errorf("%s must be 0-F, got %s: the 16 rows count in hex, 0 to 9 then A to F", what, quote(value))
		if d, derr := strconv.Atoi(strings.TrimSpace(value)); derr == nil && d <= 0xF {
			err = fmt.Errorf("%w (decimal %d is %X)", err, d, d)
		}
	}
	return n, err
}

// rowRangeArg is a chain, phrase or table row (hex 0-F), or a range of them
// such as "0-B", first to last: the rows in order.
func rowRangeArg(value, what string) ([]int, error) {
	first, last, isRange := strings.Cut(value, "-")
	if !isRange {
		n, err := rowArg(value, what)
		return []int{n}, err
	}
	a, err := rowArg(first, what)
	if err != nil {
		return nil, err
	}
	b, err := rowArg(last, what)
	if err != nil {
		return nil, err
	}
	if b < a {
		return nil, fmt.Errorf("%s range %s runs backwards", what, quote(value))
	}
	var rows []int
	for n := a; n <= b; n++ {
		rows = append(rows, n)
	}
	return rows, nil
}

// numberArg is the number of an instrument, groove, scale or table: hex,
// up to the M8's last of that kind (its profile), checked before any press
// (the M8 would stop at its last, short of it).
func (s *Server) numberArg(kind, value, what string) (int, error) {
	n, err := hexArg(value, what)
	if top, ok := s.profile().Firmware.Nav.Last[kind]; err == nil && ok && n > top {
		err = fmt.Errorf("%s must be 00-%02X (the M8's %ss), got %s", what, top, kind, quote(value))
	}
	return n, err
}

// instrumentArg is an instrument number: hex 00-7F on the Model:02.
func (s *Server) instrumentArg(value, what string) (int, error) {
	return s.numberArg("instrument", value, what)
}

// trackArg is a track, 1-8.
func trackArg(t int) (int, error) {
	if t < 1 || t > 8 {
		return 0, fmt.Errorf("track must be 1-8, got %d", t)
	}
	return t, nil
}

// tracksArg is a range of tracks, "1-8", "3" or "2-4".
func tracksArg(value string) (first, last int, err error) {
	a, b, isRange := strings.Cut(strings.TrimSpace(value), "-")
	if !isRange {
		b = a
	}
	// Atoi, not Sscanf: Sscanf reads "1,3" as 1 and ignores the rest.
	first, errA := strconv.Atoi(strings.TrimSpace(a))
	last, errB := strconv.Atoi(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return 0, 0, fmt.Errorf("tracks must be like 1-8 or 3, got %s", quote(value))
	}
	if first < 1 || last > 8 || first > last {
		return 0, 0, fmt.Errorf("tracks must be 1-8, first to last, got %s", quote(value))
	}
	return first, last, nil
}

// Hex arguments are parsed inside actions, so a bad one is a FAILED answer
// like any other failure of the action. must panics with a badArg to leave
// the action at once; guarded turns the panic back into the action's error.
type badArg struct{ error }

// must returns n, or ends the guarded action with err.
func must[T any](n T, err error) T {
	if err != nil {
		panic(badArg{err})
	}
	return n
}

// guarded runs action, turning a bad argument (must) into its error. Any
// other panic goes on.
func guarded(action func(*editor.Editor) (any, error)) func(*editor.Editor) (any, error) {
	return func(ed *editor.Editor) (v any, err error) {
		defer func() {
			if r := recover(); r != nil {
				b, ok := r.(badArg)
				if !ok {
					panic(r)
				}
				v, err = nil, b.error
			}
		}()
		return action(ed)
	}
}

// phraseChainRow is the chain row naming a phrase by its song position,
// for a phrase only (nil otherwise): chain_row, 0 by default.
func phraseChainRow(what string, chainRow *string) (*int, error) {
	if what != "phrase" {
		return nil, nil
	}
	r, err := rowArg(or(chainRow, "0"), "chain_row")
	return &r, err
}
