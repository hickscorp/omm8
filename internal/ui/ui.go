// Package ui is omm8's small web UI: the M8's screen in the browser, the
// player's buttons (keyboard, on-screen buttons, gamepads), and omm8's
// side: whose turn it is, the last action's receipts and the changes seen.
//
// It uses only the standard library: Server-Sent Events carry the screen,
// POST carries buttons, and the assets are embedded.
package ui

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/raster"
	"omm8/internal/turns"
	"omm8/internal/view"
	"omm8/internal/wire"
)

//go:embed assets
var assets embed.FS

// Backend is the M8 the UI shows.
type Backend interface {
	// Current is the connection, or nil before the first one.
	Current() *device.Conn
	// Connect connects, or reconnects after an error.
	Connect(ctx context.Context) (*device.Conn, error)
	Model() *model.Model
	// LastAction is the last editor action's result, and when it ended.
	LastAction() (turns.Result, time.Time)
	// Tools lists the MCP tools, for the tools card.
	Tools(ctx context.Context) ([]Tool, error)
	// Call runs an MCP tool as an agent would, with its arguments as JSON.
	Call(ctx context.Context, name string, args json.RawMessage) (CallResult, error)
	// Conductor is the last conductor track m8_conductor wrote, or nil.
	Conductor() *Conductor
	// Live is the live strip now: the MIDI clock and the levels.
	Live() Live
}

// Handler serves the UI. listen is the address it listens on: on a
// loopback address, requests must name a loopback host (against DNS
// rebinding).
func Handler(b Backend, listen string) http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "assets")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /screen", func(w http.ResponseWriter, r *http.Request) { stream(w, r, b) })
	mux.HandleFunc("GET /frame", func(w http.ResponseWriter, r *http.Request) {
		c, err := conn(r.Context(), b)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(frame(c))
	})
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) { state(w, r, b) })
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, r *http.Request) { live(w, r, b) })
	held := &lease{}
	mux.HandleFunc("POST /buttons", func(w http.ResponseWriter, r *http.Request) { buttons(w, r, b, held) })
	mux.HandleFunc("GET /tools", func(w http.ResponseWriter, r *http.Request) { tools(w, r, b) })
	mux.HandleFunc("POST /call", func(w http.ResponseWriter, r *http.Request) { call(w, r, b) })
	return guard(mux, listen)
}

// guard refuses requests that name a foreign host while listening on a
// loopback address, and button presses without the UI's own header (a
// cross-site form can't send one).
func guard(next http.Handler, listen string) http.Handler {
	listenHost, _, _ := net.SplitHostPort(listen)
	loopback := isLoopbackHost(listenHost)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if loopback && !isLoopbackHost(hostOnly(r.Host)) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("X-OMM8") != "1" {
			http.Error(w, "missing X-OMM8 header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostOnly drops the port (and the brackets of an IPv6 address) from a
// Host header.
func hostOnly(hostport string) string {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil { // no port
		h = hostport
	}
	return strings.Trim(h, "[]")
}

// isLoopbackHost is true for "localhost" and loopback IP addresses.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// conn returns a live connection, connecting if needed.
func conn(ctx context.Context, b Backend) (*device.Conn, error) {
	if c := b.Current(); c != nil && c.Err() == nil {
		return c, nil
	}
	return b.Connect(ctx)
}

// -- the screen --------------------------------------------------------------------

// hexColor is c as a CSS colour, "#rrggbb".
func hexColor(c wire.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Frame is the screen as the browser draws it.
type Frame struct {
	Version int      `json:"v"`
	Size    [2]int   `json:"size"`
	BG      string   `json:"bg"`
	Cell    [2]int   `json:"cell"`
	Glyph   []int    `json:"glyph,omitempty"` // x, y, w, h of a character from its position
	Rects   [][]any  `json:"rects"`           // x, y, w, h, colour
	Chars   [][]any  `json:"chars"`           // x, y, char, fg, bg ("" for none)
	Wave    *Wave    `json:"wave,omitempty"`
	Profile string   `json:"profile"`
	Notes   []string `json:"notes,omitempty"`
}

// Wave is the oscilloscope: a y per column, right-aligned.
type Wave struct {
	Color string `json:"color"`
	Ys    []int  `json:"ys"`
}

// frame is the screen as the browser draws it, from the connection's raster.
func frame(c *device.Conn) Frame {
	p := c.Profile()
	f := Frame{Profile: p.String(), Notes: p.Notes, Rects: [][]any{}, Chars: [][]any{}}
	if g := p.Font.Glyph; !g.Empty() {
		f.Glyph = []int{g.Min.X, g.Min.Y, g.Dx(), g.Dy()}
	}
	c.WithScreen(func(s *raster.Screen) {
		f.Version = s.Version
		size := s.Size()
		f.Size = [2]int{size.X, size.Y}
		bg, _ := s.BG()
		f.BG = hexColor(bg)
		if m, ok := s.Metrics(); ok {
			f.Cell = [2]int{m.CW, m.RH}
		}
		s.Rects(func(x, y, w, h int, col wire.Color) bool {
			f.Rects = append(f.Rects, []any{x, y, w, h, hexColor(col)})
			return true
		})
		s.Chars(func(x, y int, cell raster.Cell) bool {
			back := ""
			if cell.BG != cell.FG && cell.BG != bg {
				back = hexColor(cell.BG)
			}
			if cell.Char != ' ' || back != "" {
				f.Chars = append(f.Chars, []any{x, y, string(rune(cell.Char)), hexColor(cell.FG), back})
			}
			return true
		})
		if wf := s.Waveform; wf != nil && len(wf.Data) > 0 {
			ys := make([]int, len(wf.Data))
			for i, d := range wf.Data {
				ys[i] = int(d)
			}
			f.Wave = &Wave{Color: hexColor(wf.Color), Ys: ys}
		}
	})
	return f
}

// stream sends a frame on every change of the screen, at most 30 a second.
func stream(w http.ResponseWriter, r *http.Request, b Backend) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	send := func(event string, v any) bool {
		data, _ := json.Marshal(v)
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	last, lastWave := -1, (*wire.Waveform)(nil)
	for ctx.Err() == nil {
		c, err := conn(ctx, b)
		if err != nil {
			if !send("offline", err.Error()) {
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		changed := c.Changed()
		var version int
		var wave *wire.Waveform
		c.WithScreen(func(s *raster.Screen) { version, wave = s.Version, s.Waveform })
		if version != last || wave != lastWave {
			last, lastWave = version, wave
			if !send("frame", frame(c)) {
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-changed:
			time.Sleep(33 * time.Millisecond) // gather a burst of draws
		case <-time.After(time.Second): // notice a lost connection
		}
	}
}

// -- the live strip ----------------------------------------------------------------

// Live is the live strip: the M8's MIDI clock (serve --clock) and its
// levels (serve --audio). A part that is off has neither its value nor its
// status; one that is on but has nothing has its status, which says why.
type Live struct {
	Clock        *LiveClock `json:"clock,omitempty"`
	ClockStatus  string     `json:"clock_status,omitempty"`
	Levels       *Levels    `json:"levels,omitempty"`
	LevelsStatus string     `json:"levels_status,omitempty"`
}

// LiveClock is what the M8's MIDI clock says.
type LiveClock struct {
	BPM     float64 `json:"bpm"`     // 0 when unknown
	Ticking bool    `json:"ticking"` // ticks arrive
	Running bool    `json:"running"` // the song plays
	// Bar, Beat and Step are the position from the start, each from 1.
	Bar  int `json:"bar"`
	Beat int `json:"beat"`
	Step int `json:"step"`
}

// Levels are the M8's audio levels over the last window measured, in
// dBFS, left and right.
type Levels struct {
	Peak [2]float64 `json:"peak"`
	RMS  [2]float64 `json:"rms"`
	Clip bool       `json:"clip"`
}

// LiveEvery is how often the live strip is sent while it changes.
var LiveEvery = 50 * time.Millisecond

// live streams the live strip as server-sent events, when it changes.
func live(w http.ResponseWriter, r *http.Request, b Backend) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	// Neither the clock nor the audio is on, and both are chosen at start:
	// hold no connection, as a browser has only six a host for all its
	// tabs. 204 tells the page's EventSource not to come back.
	if b.Live() == (Live{}) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	tick := time.NewTicker(LiveEvery)
	defer tick.Stop()
	var last []byte
	for {
		data, _ := json.Marshal(b.Live())
		if !bytes.Equal(data, last) {
			last = data
			if _, err := fmt.Fprintf(w, "event: live\ndata: %s\n\n", data); err != nil {
				return
			}
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

// -- buttons -----------------------------------------------------------------------

// buttons sets the buttons the player holds (one byte, as on the wire).
func buttons(w http.ResponseWriter, r *http.Request, b Backend, held *lease) {
	var in struct {
		Buttons int `json:"b"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil || in.Buttons < 0 || in.Buttons > 0xFF {
		http.Error(w, "want {\"b\": 0-255}", http.StatusBadRequest)
		return
	}
	c, err := conn(r.Context(), b)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	bs := wire.Buttons(in.Buttons)
	if err := c.SetPlayerButtons(bs); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	held.hold(c, bs)
	if bs != 0 {
		b.Model().PlayerPressed("pressed " + bs.String())
	}
	w.WriteHeader(http.StatusNoContent)
}

// -- omm8's side -------------------------------------------------------------------

// State is omm8's side, for the UI.
type State struct {
	Connected bool     `json:"connected"`
	Error     string   `json:"error,omitempty"`
	Acting    bool     `json:"acting"`
	View      string   `json:"view"`
	PlayerAgo *float64 `json:"player_ago"`
	PlayerDid string   `json:"player_did"`
	// PlayerIdle is how long the player must leave the buttons alone
	// before omm8 takes its turn (turns.UserIdle), in seconds.
	PlayerIdle float64          `json:"player_idle"`
	Last       *Action          `json:"last,omitempty"`
	Conductor  *Conductor       `json:"conductor,omitempty"`
	Changes    []map[string]any `json:"changes"`
}

// Conductor is a conductor track omm8 wrote (m8_conductor): its timeline,
// and whether its track plays.
type Conductor struct {
	Track   int             `json:"track"`
	SongRow int             `json:"song_row"`
	Chain   int             `json:"chain"`
	Groove  string          `json:"groove"`
	Bars    int             `json:"bars"`
	Events  []ConductorStep `json:"events"`
	// Request is the m8_conductor arguments that wrote it, for the editor.
	Request json.RawMessage `json:"request,omitempty"`
	// Playing is whether its track plays its song row, as last seen.
	Playing bool `json:"playing"`
}

// ConductorStep is what happens at one bar of a conductor's timeline.
type ConductorStep struct {
	Bar  int      `json:"bar"`
	Time string   `json:"time,omitempty"`
	FX   []string `json:"fx"`
}

// Action is the last editor action.
type Action struct {
	Status   string           `json:"status"`
	Reason   string           `json:"reason,omitempty"`
	Ago      float64          `json:"ago"`
	Receipts []map[string]any `json:"receipts"`
}

// round1 is d in seconds, to a tenth.
func round1(d time.Duration) float64 { return math.Round(d.Seconds()*10) / 10 }

// state answers omm8's side as JSON.
func state(w http.ResponseWriter, _ *http.Request, b Backend) {
	now := time.Now()
	st := State{Changes: []map[string]any{}, PlayerIdle: turns.UserIdle.Seconds()}
	if c := b.Current(); c != nil {
		if err := c.Err(); err != nil {
			st.Error = err.Error()
		} else {
			st.Connected = true
			st.Acting = c.Acting()
			p := c.Profile()
			c.WithScreen(func(s *raster.Screen) { st.View = view.ParseWith(s, &p.Firmware.Layout).Summary() })
		}
	}
	m := b.Model()
	if at, what := m.UserActive(); !at.IsZero() {
		ago := round1(now.Sub(at))
		st.PlayerAgo, st.PlayerDid = &ago, what
	}
	if res, at := b.LastAction(); !at.IsZero() {
		a := &Action{Status: res.Status, Reason: res.Reason, Ago: round1(now.Sub(at)), Receipts: []map[string]any{}}
		for _, r := range res.Receipts {
			a.Receipts = append(a.Receipts, map[string]any{"cell": r.Cell, "before": r.Before, "after": r.After})
		}
		st.Last = a
	}
	if c := b.Conductor(); c != nil {
		shown := *c
		ui := m.UI()
		row, seen := ui.SongPlayRows[c.Track]
		shown.Playing = slices.Contains(ui.Playing, c.Track) && (!seen || row == c.SongRow)
		st.Conductor = &shown
	}
	changes := m.Recent(30)
	for i := len(changes) - 1; i >= 0; i-- {
		st.Changes = append(st.Changes, changes[i].Report(now))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(st)
}

// PlayerLease is how long the player's buttons stay down without the page
// saying so again (it does every second): a closed tab or a lost network
// must not leave a button held on the M8.
var PlayerLease = 3 * time.Second

// lease lets go of the player's buttons when the page stops refreshing them.
type lease struct {
	mu  sync.Mutex
	gen int
	t   *time.Timer
}

// hold records the buttons the page holds, and when to let go of them.
func (l *lease) hold(c *device.Conn, bs wire.Buttons) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gen++
	if l.t != nil {
		l.t.Stop()
		l.t = nil
	}
	if bs == 0 {
		return
	}
	gen := l.gen
	l.t = time.AfterFunc(PlayerLease, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.gen == gen { // not refreshed or changed since
			c.SetPlayerButtons(0)
		}
	})
}
