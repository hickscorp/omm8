package mcpserver

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"omm8/internal/model"
	"omm8/internal/profile"
)

// fakeAudio sends a signal in real time, until closed.
type fakeAudio struct {
	mu     sync.Mutex
	closed bool
	start  time.Time
	done   chan struct{}
}

func (f *fakeAudio) Name() string       { return "fake M8" }
func (f *fakeAudio) Started() time.Time { return f.start }
func (f *fakeAudio) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.done)
	}
	return nil
}

// withAudio makes s record l and r (functions of the frame) from a fake.
func withAudio(s *Server, l, r func(i int) float32) {
	s.openAudio = func(dev profile.Audio, write func([]float32)) (audioIn, error) {
		f := &fakeAudio{start: time.Now(), done: make(chan struct{})}
		go func() {
			i := 0
			for {
				p := make([]float32, 0, 2*1024)
				for range 1024 {
					p = append(p, l(i), r(i))
					i++
				}
				f.mu.Lock()
				if f.closed {
					f.mu.Unlock()
					return
				}
				write(p)
				f.mu.Unlock()
				time.Sleep(1024 * time.Second / 44100)
			}
		}()
		return f, nil
	}
}

func sine440(i int) float32 { return float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/44100)) }
func zero(int) float32      { return 0 }

// listenJSON is m8_listen's answer, past its status line.
func listenJSON(t *testing.T, out string) map[string]any {
	t.Helper()
	status, body, _ := strings.Cut(out, "\n")
	if status != "ok" {
		t.Fatalf("m8_listen: %s", out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	return v
}

func TestListen(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	withAudio(s, sine440, zero)
	v := listenJSON(t, call(t, cs, "m8_listen", map[string]any{"seconds": 2}))
	if v["seconds"] != 2.0 || v["source"] != "fake M8" {
		t.Errorf("seconds %v, source %v", v["seconds"], v["source"])
	}
	peak := v["peak_dbfs"].([]any)
	if math.Abs(peak[0].(float64)+6) > 0.1 || peak[1].(float64) != -120 {
		t.Errorf("peak = %v", peak)
	}
	// The right channel is dead: one silence on R, all along.
	sil := v["silences"].([]any)
	if len(sil) != 1 || sil[0].(map[string]any)["channels"] != "R" {
		t.Errorf("silences = %v", sil)
	}
	if tl := v["timeline"].([]any); len(tl) != 2 || tl[0].(map[string]any)["at"] != "stopped" {
		t.Errorf("timeline = %v", tl)
	}
	if v["stereo"].(map[string]any)["correlation"] != nil {
		t.Errorf("stereo = %v", v["stereo"])
	}
}

// start_playback plays the song while listening, stamps the timeline with
// the song row, and stops it afterwards.
func TestListenStartsPlayback(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	withAudio(s, sine440, sine440)
	m8.Song[0][0] = 0x01
	v := listenJSON(t, call(t, cs, "m8_listen", map[string]any{"seconds": 2, "start_playback": true}))
	if v["playback"] != "started at song row 00, then stopped" {
		t.Errorf("playback = %v", v["playback"])
	}
	if m8.Playing() {
		t.Error("still playing")
	}
	var rows []string
	for _, e := range v["timeline"].([]any) {
		if at, ok := e.(map[string]any)["at"].(string); ok {
			rows = append(rows, at)
		}
	}
	if !strings.Contains(strings.Join(rows, ","), "song row 00") {
		t.Errorf("timeline positions = %v", rows)
	}
}

func TestListenRefuses(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	withAudio(s, sine440, sine440)
	for args, want := range map[string]map[string]any{
		"FAILED: seconds must be 1-60":              {"seconds": 0.5},
		"FAILED: song_row goes with start_playback": {"song_row": "02"},
		"FAILED: silence_db must be below 0":        {"silence_db": 3},
	} {
		if out := call(t, cs, "m8_listen", want); !strings.HasPrefix(out, args) {
			t.Errorf("%v: %s", want, out)
		}
	}
	// Below the floor of the levels it measures: the answer gives the range.
	if out := call(t, cs, "m8_listen", map[string]any{"silence_db": -130}); out != "FAILED: silence_db must be below 0 and at least -120 (dBFS)" {
		t.Errorf("silence_db -130: %s", out)
	}
	s.openAudio = func(profile.Audio, func([]float32)) (audioIn, error) {
		return nil, errors.New("no PipeWire or PulseAudio server answers")
	}
	if out := call(t, cs, "m8_listen", map[string]any{"seconds": 1}); out != "FAILED: no PipeWire or PulseAudio server answers" {
		t.Errorf("no server: %s", out)
	}
}

func TestSongPosition(t *testing.T) {
	t.Parallel()
	n, step, ff := 0x1A, 8, 0xFF
	prompt := "SAVE?"
	for _, c := range []struct {
		ui        model.UI
		text, why string
	}{
		{model.UI{Kind: "song"}, "stopped", ""},
		{model.UI{Kind: "song", Playing: []int{1, 2}, SongPlayRows: map[int]int{1: 4, 2: 4}}, "song row 04", ""},
		{model.UI{Kind: "song", Playing: []int{1, 2}, SongPlayRows: map[int]int{2: 5, 1: 4}}, "song rows 1:04 2:05", ""},
		{model.UI{Kind: "song", Playing: []int{7, 8}, SongPlayRows: map[int]int{7: 0, 8: 0}, NowPlaying: map[int]string{1: "C-4"}}, "song rows 7:00 8:00, track 1 off screen", ""},
		{model.UI{Kind: "phrase", Number: &n, PlayRow: &step, Playing: []int{1}}, "phrase 1A step 8", ""},
		{model.UI{Kind: "instrument", Playing: []int{1}}, "", "the instrument view shows no song position"},
		{model.UI{Kind: "song", Prompt: &prompt}, "", "a prompt covered the screen"},
		{model.UI{Kind: "song", CursorRow: &ff, NowPlaying: map[int]string{1: "C-4"}}, "", "the rows playing were off the song view's screen (its cursor on row FF)"},
		{model.UI{Kind: "live", Playing: []int{1}, SongPlayRows: map[int]int{1: 4}}, "song row 04", ""},
	} {
		if text, why := songPosition(c.ui); text != c.text || why != c.why {
			t.Errorf("%+v: %q, %q; want %q, %q", c.ui, text, why, c.text, c.why)
		}
	}
}

// Past the screen's last position, a window gets that position and its age.
func TestPositionsAt(t *testing.T) {
	t.Parallel()
	t0 := time.Now()
	p := positions{start: t0, seen: []position{
		{at: t0.Add(-time.Second), text: "song row 04"},
		{at: t0.Add(time.Second), why: "the instrument view shows no song position"},
	}}
	if got := p.at(0); got != "song row 04" {
		t.Errorf("at 0: %v", got)
	}
	if got := p.at(2 * time.Second); got != "song row 04 (seen 3.0 s before)" {
		t.Errorf("at 2 s: %v", got)
	}
	if got := (positions{start: t0}).at(0); got != nil {
		t.Errorf("nothing seen: %v", got)
	}
	if b := p.blind(); len(b) != 1 {
		t.Errorf("blind = %v", b)
	}
}

// With serve --audio, m8_state sums up the last seconds, and m8_listen
// recent=true answers from them at once.
func TestHearing(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	withAudio(s, sine440, zero)
	if out := call(t, cs, "m8_listen", map[string]any{"recent": true, "seconds": 1}); !strings.HasPrefix(out, "FAILED: omm8 records the M8 in the background only with serve --audio") {
		t.Errorf("recent without --audio: %s", out)
	}
	if strings.Contains(call(t, cs, "m8_state", nil), `"audio"`) {
		t.Error("m8_state has audio without --audio")
	}
	s.startHearing(s.ctx)
	// Once a second is recorded, m8_state sums it up.
	eventually(t, "a second recorded", func() bool {
		ws, _, _, err := s.hear.recent(hearState)
		return err == nil && len(ws) >= 10
	})
	if state := call(t, cs, "m8_state", nil); !strings.Contains(state, `"audio": {"clipping":null,"last_s":`) || !strings.Contains(state, `"peak_dbfs":[-6,-120]`) {
		t.Errorf("m8_state: %s", state)
	}
	// The web UI's live strip has the last window's levels.
	if l := s.Live(); l.Levels == nil || l.Levels.Peak != [2]float64{-6, -120} || l.LevelsStatus != "" {
		t.Errorf("live levels: %+v", l)
	}
	start := time.Now()
	v := listenJSON(t, call(t, cs, "m8_listen", map[string]any{"recent": true, "seconds": 1}))
	if time.Since(start) > 500*time.Millisecond {
		t.Errorf("recent took %v", time.Since(start))
	}
	if s := v["seconds"].(float64); s < 0.7 || s > 1.2 { // the last window may not be complete
		t.Errorf("seconds = %v", s)
	}
	if out := call(t, cs, "m8_listen", map[string]any{"recent": true, "start_playback": true}); !strings.HasPrefix(out, "FAILED") {
		t.Errorf("recent with start_playback: %s", out)
	}
}

// When the audio stops, the background recording says so and tries again.
func TestHearingStalls(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	s.openAudio = func(profile.Audio, func([]float32)) (audioIn, error) {
		return &fakeAudio{start: time.Now(), done: make(chan struct{})}, nil // sends nothing
	}
	s.startHearing(s.ctx)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(call(t, cs, "m8_state", nil), `"audio": "not recording (the audio stopped): trying again every 5 s"`) {
			if out := call(t, cs, "m8_listen", map[string]any{"recent": true}); !strings.HasPrefix(out, "FAILED: not recording") {
				t.Errorf("recent after a stall: %s", out)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Error("no stall reported")
}

// A song already playing is neither restarted nor stopped by
// start_playback: it is the user's.
func TestListenLeavesPlayingSong(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	withAudio(s, sine440, sine440)
	m8.Song[0][0] = 0x01
	call(t, cs, "m8_play", map[string]any{})
	v := listenJSON(t, call(t, cs, "m8_listen", map[string]any{"seconds": 1, "start_playback": true}))
	if v["playback"] != "already playing: not started again" {
		t.Errorf("playback = %v", v["playback"])
	}
	if !m8.Playing() {
		t.Error("the user's song was stopped")
	}
}

// Of two listens at once, the one that started playback leaves it to the
// other, which stops it when it ends.
func TestListensOverlap(t *testing.T) {
	t.Parallel()
	_, m8, s := client(t)
	withAudio(s, sine440, sine440)
	m8.Song[0][0] = 0x01
	one, two := 1.0, 4.0
	var first, second string
	var wg sync.WaitGroup
	firstDone := make(chan struct{})
	wg.Go(func() {
		defer close(firstDone)
		first = s.listen(s.ctx, listenIn{Seconds: &one, StartPlayback: true})
	})
	eventually(t, "the first listen starts the song", m8.Playing)
	wg.Go(func() { second = s.listen(s.ctx, listenIn{Seconds: &two, StartPlayback: true}) })
	eventually(t, "both listen", func() bool {
		s.listening.mu.Lock()
		defer s.listening.mu.Unlock()
		return s.listening.n == 2
	})
	<-firstDone // the second still records
	if !m8.Playing() {
		t.Error("the first listen stopped the song the second records")
	}
	wg.Wait()
	if m8.Playing() {
		t.Error("still playing after both")
	}
	if !strings.Contains(first, `left playing for another m8_listen`) {
		t.Errorf("first: %.300s", first)
	}
	if !strings.Contains(second, `already playing: not started again; stopped the playback another m8_listen started`) {
		t.Errorf("second: %.300s", second)
	}
}

// quietAudio is a recording whose input the host turned down.
type quietAudio struct {
	*fakeAudio
	volume float64
	muted  bool
}

func (q quietAudio) HostInput() (float64, bool, bool) { return q.volume, q.muted, true }

// The host's volume and mute of the M8's input come before omm8 hears it:
// the answer says so when it isn't 100% and unmuted.
func TestListenHostVolume(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		volume float64
		muted  bool
		want   string
	}{
		{0.6, false, "the M8's input is at 60% on this computer (PipeWire or PulseAudio), not 100%: every level reads -13.3 dB off"},
		{1, true, "the M8's input is muted on this computer"},
		{1, false, ""},
	} {
		cs, _, s := client(t)
		withAudio(s, sine440, sine440)
		open := s.openAudio
		s.openAudio = func(dev profile.Audio, write func([]float32)) (audioIn, error) {
			rec, err := open(dev, write)
			if err != nil {
				return nil, err
			}
			return quietAudio{rec.(*fakeAudio), c.volume, c.muted}, nil
		}
		out := call(t, cs, "m8_listen", map[string]any{"seconds": 1})
		if c.want == "" {
			if strings.Contains(out, "on this computer") {
				t.Errorf("at 100%%: %s", out)
			}
			continue
		}
		if !strings.Contains(out, c.want) {
			t.Errorf("volume %v muted %v: %s", c.volume, c.muted, out)
		}
	}
}
