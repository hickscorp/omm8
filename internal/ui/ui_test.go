package ui

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/turns"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

type backend struct {
	conn      *device.Conn
	model     *model.Model
	conductor *Conductor
	live      atomic.Pointer[Live]
}

func (b *backend) Current() *device.Conn                         { return b.conn }
func (b *backend) Connect(context.Context) (*device.Conn, error) { return b.conn, nil }
func (b *backend) Model() *model.Model                           { return b.model }
func (b *backend) LastAction() (turns.Result, time.Time)         { return turns.Result{}, time.Time{} }
func (b *backend) Conductor() *Conductor                         { return b.conductor }

func (b *backend) Live() Live {
	if l := b.live.Load(); l != nil {
		return *l
	}
	return Live{}
}

// Tools and Call echo, to test the tools card's endpoints.
func (b *backend) Tools(context.Context) ([]Tool, error) {
	return []Tool{{Name: "m8_echo", InputSchema: json.RawMessage(`{"type":"object"}`)}}, nil
}

func (b *backend) Call(_ context.Context, name string, args json.RawMessage) (CallResult, error) {
	return CallResult{Text: name + " " + string(args)}, nil
}

// setup serves the UI for a virtual M8.
func setup(t *testing.T) (*httptest.Server, *vm8.M8, *backend) {
	t.Helper()
	m8 := vm8.New(profile.Fallback())
	c, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	p := c.Profile()
	b := &backend{conn: c, model: model.New(&p.Firmware.Layout)}
	srv := httptest.NewServer(Handler(b, "127.0.0.1:0"))
	t.Cleanup(srv.Close)
	return srv, m8, b
}

// post POSTs body to url, with header as X-OMM8 unless it is empty, and
// returns the status code.
func post(t *testing.T, url, header string, body string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	if header != "" {
		req.Header.Set("X-OMM8", header)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestScreenStream(t *testing.T) {
	srv, _, _ := setup(t)
	res, err := http.Get(srv.URL + "/screen")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var f Frame
		if err := json.Unmarshal([]byte(data), &f); err != nil {
			t.Fatal(err)
		}
		if f.Size != [2]int{480, 320} || f.Cell != [2]int{12, 14} || len(f.Chars) < 100 || !strings.HasPrefix(f.Profile, "M8 Model:02") {
			t.Fatalf("frame: size %v cell %v %d chars, %s", f.Size, f.Cell, len(f.Chars), f.Profile)
		}
		// The large font's glyphs are 10x10, 4 pixels below where they are
		// drawn: the browser puts them there, clear of the cursor.
		if !slices.Equal(f.Glyph, []int{0, 4, 10, 10}) {
			t.Fatalf("glyph %v", f.Glyph)
		}
		return
	}
	t.Fatal("no frame")
}

// TestLiveStream: the live strip is sent at once, and again when it changes.
func TestLiveStream(t *testing.T) {
	srv, _, b := setup(t)
	b.live.Store(&Live{ClockStatus: "no clock"})
	res, err := http.Get(srv.URL + "/live")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	next := func() Live {
		t.Helper()
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var l Live
				if err := json.Unmarshal([]byte(data), &l); err != nil {
					t.Fatal(err)
				}
				return l
			}
		}
		t.Fatal("the stream ended")
		return Live{}
	}
	if l := next(); l.ClockStatus != "no clock" || l.Clock != nil {
		t.Fatalf("first: %+v", l)
	}
	b.live.Store(&Live{Clock: &LiveClock{BPM: 120, Ticking: true, Running: true, Bar: 2, Beat: 1, Step: 3},
		Levels: &Levels{Peak: [2]float64{-3, -4}, RMS: [2]float64{-12, -13}}})
	if l := next(); l.Clock == nil || l.Clock.BPM != 120 || l.Clock.Step != 3 || l.Levels == nil || l.Levels.Peak[1] != -4 {
		t.Fatalf("changed: %+v", l)
	}
}

func TestPlayerButtons(t *testing.T) {
	srv, m8, b := setup(t)
	if code := post(t, srv.URL+"/buttons", "", `{"b": 32}`); code != http.StatusForbidden {
		t.Fatalf("a press without the header: %d", code)
	}
	if code := post(t, srv.URL+"/buttons", "1", `{"b": 300}`); code != http.StatusBadRequest {
		t.Fatalf("a bad state: %d", code)
	}
	for _, state := range []wire.Buttons{wire.Down, 0} {
		if code := post(t, srv.URL+"/buttons", "1", `{"b": `+itoa(int(state))+`}`); code != http.StatusNoContent {
			t.Fatalf("press: %d", code)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if !strings.Contains(m8.Text(), "SONG") || b.conn.State().PlayerPresses != 2 {
		t.Fatalf("player presses %d", b.conn.State().PlayerPresses)
	}
	if _, what := b.model.UserActive(); what != "pressed down" {
		t.Fatalf("user activity %q", what)
	}
	var st State
	res, err := http.Get(srv.URL + "/state")
	if err != nil {
		t.Fatal(err)
	}
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if !st.Connected || st.PlayerAgo == nil || !strings.HasPrefix(st.View, "SONG, cursor row 1 ") {
		t.Fatalf("state %+v", st)
	}
}

func TestForeignHost(t *testing.T) {
	srv, _, _ := setup(t)
	req, _ := http.NewRequest("GET", srv.URL+"/state", nil)
	req.Host = "evil.example:80"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign host: %d", res.StatusCode)
	}
}

// TestHostGuard checks which Host headers a loopback listener accepts.
func TestHostGuard(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h := guard(ok, "127.0.0.1:8008")
	for host, want := range map[string]int{
		"127.0.0.1:8008": 200, "localhost:8008": 200, "LocalHost": 200, "[::1]:8008": 200, "[::1]": 200,
		"evil.example": 403, "evil.example:8008": 403, "127.0.0.1.evil.example": 403, "": 403,
	} {
		req := httptest.NewRequest("GET", "/state", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("host %q: %d, want %d", host, rec.Code, want)
		}
	}
	// A listener that is not on loopback accepts any host.
	req := httptest.NewRequest("GET", "/state", nil)
	req.Host = "m8.example"
	rec := httptest.NewRecorder()
	guard(ok, "0.0.0.0:8008").ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("open listener: %d", rec.Code)
	}
}

// itoa is n in decimal.
func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The tools card's endpoints: the list, and a call, which needs the UI's
// header like a button press.
func TestToolsAndCall(t *testing.T) {
	srv, _, _ := setup(t)
	res, err := http.Get(srv.URL + "/tools")
	if err != nil {
		t.Fatal(err)
	}
	var list []Tool
	json.NewDecoder(res.Body).Decode(&list)
	res.Body.Close()
	if len(list) != 1 || list[0].Name != "m8_echo" {
		t.Fatalf("tools: %+v", list)
	}

	body := `{"tool": "m8_echo", "arguments": {"a": 1}}`
	if code := post(t, srv.URL+"/call", "", body); code != http.StatusForbidden {
		t.Fatalf("call without the header: %d", code)
	}
	if code := post(t, srv.URL+"/call", "1", `{"arguments": {}}`); code != http.StatusBadRequest {
		t.Fatalf("call without a tool: %d", code)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/call", strings.NewReader(body))
	req.Header.Set("X-OMM8", "1")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got CallResult
	json.NewDecoder(res.Body).Decode(&got)
	if got.Text != `m8_echo {"a": 1}` || got.Error {
		t.Fatalf("call: %+v", got)
	}
}

// A page that stops refreshing its held buttons (closed, offline) has them
// let go of.
func TestPlayerLease(t *testing.T) {
	old := PlayerLease
	PlayerLease = 100 * time.Millisecond
	t.Cleanup(func() { PlayerLease = old })
	srv, _, b := setup(t)
	if code := post(t, srv.URL+"/buttons", "1", `{"b": `+itoa(int(wire.Shift))+`}`); code != http.StatusNoContent {
		t.Fatalf("press: %d", code)
	}
	time.Sleep(300 * time.Millisecond)
	if n := b.conn.State().PlayerPresses; n != 2 {
		t.Fatalf("player button states sent: %d, want the press and the release", n)
	}
}

// The state carries the last conductor written, and whether its track plays.
func TestConductorState(t *testing.T) {
	srv, _, b := setup(t)
	b.conductor = &Conductor{Track: 8, SongRow: 0, Groove: "1F", Bars: 20,
		Events: []ConductorStep{{Bar: 1, Time: "0:00", FX: []string{"GRV1F"}}, {Bar: 5, Time: "0:08", FX: []string{"TBX81"}}}}
	res, err := http.Get(srv.URL + "/state")
	if err != nil {
		t.Fatal(err)
	}
	var st State
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	c := st.Conductor
	if c == nil || c.Track != 8 || c.Bars != 20 || len(c.Events) != 2 || c.Events[1].FX[0] != "TBX81" || c.Playing {
		t.Fatalf("conductor %+v", c)
	}
}

// Without the clock and the audio, /live holds no connection: a browser
// has six a host, and each tab already holds the screen's.
func TestLiveOffHoldsNoConnection(t *testing.T) {
	srv, _, _ := setup(t)
	client := &http.Client{Timeout: 2 * time.Second}
	res, err := client.Get(srv.URL + "/live")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Errorf("/live with nothing on: %s, want 204 No Content", res.Status)
	}
}
