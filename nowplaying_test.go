//go:build linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// fake is a Lyrion with a web port (JSON-RPC and the cover) and a CLI port that only says "something".
type fake struct {
	mu       sync.Mutex
	status   map[string]any
	commands []string
	cover    []byte
	covers   int               // cover requests
	noCover  int               // cover requests to fail
	byPath   map[string]string // covers that have their own address; the rest is the current one
	onCover  func()            // runs, once, before a cover request is answered
	hang     chan struct{}     // when set, commands and covers wait for it
	cli      []net.Conn
	accepted int
	cliPort  int
	unknown  int // connections answered as for a player the server does not know yet
}

func (f *fake) song(title string) {
	f.set(map[string]any{"mode": "play", "power": 1, "time": 1.0, "duration": 200.0, "playlist_tracks": 3,
		"playlist_loop": []any{map[string]any{"id": title, "title": title, "artist": "Miles Davis", "album": "Kind of Blue", "duration": "200"}}})
}

func (f *fake) set(st map[string]any) {
	f.mu.Lock()
	f.status = st
	f.mu.Unlock()
	f.notify()
}

func (f *fake) mode(m string) {
	f.mu.Lock()
	f.status["mode"] = m
	f.mu.Unlock()
	f.notify()
}

func (f *fake) notify() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cli {
		fmt.Fprint(c, "aa status - 1 player_name%3Ax\n")
	}
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	hang := f.hang
	f.mu.Unlock()
	if r.Method == "GET" {
		f.mu.Lock()
		on := f.onCover
		f.onCover = nil
		f.mu.Unlock()
		if on != nil {
			on()
		}
		f.mu.Lock()
		f.covers++
		b := f.cover // what was current when it was asked
		if own, ok := f.byPath[r.URL.Path]; ok {
			b = []byte(own)
		}
		fail := f.noCover > 0
		f.noCover--
		f.mu.Unlock()
		if fail {
			w.WriteHeader(500)
		}
		if hang != nil {
			<-hang
		}
		w.Write(b)
		return
	}
	var req struct {
		Params []any `json:"params"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	cmd := strings.TrimSpace(fmt.Sprintln(req.Params[1].([]any)...))
	var result any = map[string]any{}
	switch {
	case strings.HasPrefix(cmd, "pref "):
		result = map[string]any{"_p2": strconv.Itoa(f.cliPort)}
	case strings.HasPrefix(cmd, "status "):
		f.mu.Lock()
		defer f.mu.Unlock()
		result = f.status
	default:
		if hang != nil {
			<-hang
		}
		f.mu.Lock()
		f.commands = append(f.commands, cmd)
		f.mu.Unlock()
	}
	json.NewEncoder(w).Encode(map[string]any{"result": result})
}

type sent struct {
	at time.Time
	n  addonapi.NowPlaying
}

type device struct {
	mu      sync.Mutex
	sets    []sent
	replies []bool
}

func (d *device) last() addonapi.NowPlaying {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.sets) == 0 {
		return addonapi.NowPlaying{}
	}
	return d.sets[len(d.sets)-1].n
}

func (d *device) count() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.sets) }

func (d *device) answered() []bool { d.mu.Lock(); defer d.mu.Unlock(); return slices.Clone(d.replies) }

func start(t *testing.T, screen bool, setup ...func(*nowPlaying)) (*fake, *device, *nowPlaying) {
	t.Helper()
	f := &fake{status: map[string]any{"mode": "stop"}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.cliPort = l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			if line != "aa%3Abb status - 1 subscribe:30\n" {
				t.Errorf("subscription %q", line)
			}
			f.mu.Lock()
			f.accepted++
			if f.unknown > 0 {
				f.unknown--
				f.mu.Unlock()
				fmt.Fprint(c, "aa status - 1 subscribe%3A30\n") // what Lyrion 9.1.1 says
				continue
			}
			f.cli = append(f.cli, c)
			f.mu.Unlock()
			f.notify()
		}
	}()
	srv := httptest.NewServer(f)
	d := &device{}
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	p := newNowPlaying(&bridge{mac: "aa:bb", server: "127.0.0.1", port: port}, screen)
	p.retry, p.hold = 50*time.Millisecond, 600*time.Millisecond
	p.set = func(n addonapi.NowPlaying) error {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.sets = append(d.sets, sent{time.Now(), n})
		return nil
	}
	p.reply = func(_ uint64, ok bool) error {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.replies = append(d.replies, ok)
		return nil
	}
	for _, s := range setup {
		s(p)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.run(ctx); close(done) }()
	p.reset()
	t.Cleanup(func() {
		cancel()
		<-done
		f.mu.Lock()
		if f.hang != nil {
			close(f.hang)
			f.hang = nil
		}
		for _, c := range f.cli {
			c.Close()
		}
		f.mu.Unlock()
		l.Close()
		srv.Close()
	})
	return f, d, p
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: ", what)
		}
	}
}

func parse(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTrack(t *testing.T) {
	long := strings.Repeat("ü", 300)
	for name, c := range map[string]struct {
		status string
		want   addonapi.NowPlaying
	}{
		"with a duration": {`{"mode":"play","time":12.5,"duration":239.44,"playlist_loop":[{"title":"So What","artist":"Miles","album":"Blue","duration":"239.44"}]}`,
			addonapi.NowPlaying{Source: "Lyrion", Title: "So What", Artist: "Miles", Album: "Blue", Playing: true, Position: 12.5, Duration: 239.44}},
		"radio": {`{"mode":"play","time":30,"playlist_loop":[{"title":"Song","artist":"A","remote_title":"SRF 3","duration":"0"}]}`,
			addonapi.NowPlaying{Source: "Lyrion", Title: "Song", Artist: "A", Album: "SRF 3", Playing: true}},
		"radio without a title": {`{"mode":"play","playlist_loop":[{"remote_title":"SRF 3"}]}`,
			addonapi.NowPlaying{Source: "Lyrion", Title: "SRF 3", Playing: true}},
		"local file, paused, numbers as text": {`{"mode":"pause","time":"3","duration":"100","playlist_loop":[{"title":1999}]}`,
			addonapi.NowPlaying{Source: "Lyrion", Title: "1999", Position: 3, Duration: 100}},
		"stopped":        {`{"mode":"stop","playlist_loop":[{"title":"x"}]}`, addonapi.NowPlaying{}},
		"switched off":   {`{"mode":"play","power":0,"playlist_loop":[{"title":"x"}]}`, addonapi.NowPlaying{}},
		"empty playlist": {`{"mode":"play","playlist_tracks":0}`, addonapi.NowPlaying{}},
		"long names": {`{"mode":"play","playlist_loop":[{"title":"` + long + `"}]}`,
			addonapi.NowPlaying{Source: "Lyrion", Title: long[:2*256], Playing: true}},
	} {
		got, _ := track(parse(t, c.status))
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestChangesReachTheDeviceAndRepeatsDoNot(t *testing.T) {
	f, d, _ := start(t, false)
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Title == "So What" && d.last().Playing })
	n := d.count()
	f.notify()
	time.Sleep(500 * time.Millisecond)
	if d.count() != n {
		t.Error("sent again: ", d.count()-n)
	}
	f.mu.Lock()
	f.status["time"] = 90.0 // a seek
	f.mu.Unlock()
	f.notify()
	eventually(t, "the seek", func() bool { return d.last().Position == 90 })
	f.mode("stop")
	eventually(t, "the end", func() bool { return d.last().Empty() })
}

func press(p *nowPlaying, command string) {
	p.press(addonapi.TransportEvent{Call: 1, Command: command})
}

func TestAStalePlayAfterAPauseIsNotSent(t *testing.T) {
	f, d, p := start(t, false)
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Playing })
	n := d.count()
	press(p, "pause") // the fake keeps saying "play"
	eventually(t, "the reply", func() bool { return len(d.answered()) == 1 })
	f.notify()
	time.Sleep(300 * time.Millisecond)
	if d.count() != n {
		t.Fatalf("sent while the pause holds: %+v", d.last())
	}
	f.mode("pause")
	eventually(t, "paused", func() bool { return d.count() > n && !d.last().Playing })
	f.mode("play") // too soon to be believed, later it is
	time.Sleep(100 * time.Millisecond)
	if d.last().Playing {
		t.Fatal("stale play sent")
	}
	eventually(t, "playing again", func() bool { return d.last().Playing })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !d.answered()[0] || !slices.Equal(f.commands, []string{"pause 1"}) {
		t.Error(d.answered(), f.commands)
	}
}

func TestButtons(t *testing.T) {
	f, d, p := start(t, false)
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Playing })
	for _, c := range []string{"play", "stop", "next", "previous", "eject"} {
		press(p, c)
	}
	eventually(t, "five replies", func() bool { return len(d.answered()) == 5 })
	f.mu.Lock()
	got := slices.Clone(f.commands)
	f.mu.Unlock()
	if want := []string{"play", "stop", "playlist index +1", "playlist index -1"}; !slices.Equal(got, want) {
		t.Error("commands ", got)
	}
	if !slices.Equal(d.answered(), []bool{true, true, true, true, false}) {
		t.Error(d.answered())
	}
	// Radio: one entry, next would start the station again.
	f.set(parse(t, `{"mode":"play","playlist_tracks":1,"playlist_loop":[{"title":"radio"}]}`))
	eventually(t, "radio", func() bool { return d.last().Title == "radio" })
	press(p, "next")
	eventually(t, "the refusal", func() bool { return len(d.answered()) == 6 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if d.answered()[5] || len(f.commands) != 4 {
		t.Error(d.answered(), f.commands)
	}
}

func TestASilentServerIsRefusedInTime(t *testing.T) {
	f, d, p := start(t, false)
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Playing })
	f.mu.Lock()
	f.hang = make(chan struct{})
	f.mu.Unlock()
	t0 := time.Now()
	press(p, "pause")
	press(p, "play") // waits behind the first, and is due 4 s after its own press
	eventually(t, "both replies", func() bool { return len(d.answered()) == 2 })
	if d := time.Since(t0); d > 4*time.Second {
		t.Error("late: ", d)
	}
	if !slices.Equal(d.answered(), []bool{false, false}) {
		t.Error(d.answered())
	}
}

func TestCover(t *testing.T) {
	f, d, _ := start(t, true)
	f.cover = []byte("first")
	f.hang = make(chan struct{})
	f.song("one")
	eventually(t, "the track without its cover", func() bool { return d.last().Title == "one" })
	if d.last().ArtData != nil {
		t.Fatal("cover before it loaded")
	}
	eventually(t, "the cover asked for", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.covers == 1 })
	f.mu.Lock()
	f.cover, f.status = []byte("second"), map[string]any{"mode": "play", "playlist_loop": []any{map[string]any{"id": "two", "title": "two"}}}
	hang := f.hang
	f.hang = nil
	f.mu.Unlock()
	close(hang) // the first cover arrives after the track changed, before the change was noticed
	f.notify()
	eventually(t, "the second cover", func() bool { return string(d.last().ArtData) == "second" })
	d.mu.Lock()
	for _, s := range d.sets {
		if s.n.Title == "two" && string(s.n.ArtData) == "first" {
			t.Error("the first track's cover on the second")
		}
	}
	d.mu.Unlock()
	f.mu.Lock()
	f.cover = make([]byte, addonapi.MaxImage+1)
	f.mu.Unlock()
	f.song("huge")
	eventually(t, "its cover asked for", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.covers == 3 })
	time.Sleep(500 * time.Millisecond)
	if d.last().Title != "huge" || d.last().ArtData != nil {
		t.Error("cover too large: ", d.last().Title, len(d.last().ArtData))
	}
}

func TestAFailedOrOvertakenCoverIsAskedAgain(t *testing.T) {
	f, d, _ := start(t, true)
	f.cover, f.noCover = []byte("art"), 1
	f.song("one")
	eventually(t, "asked", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.covers == 1 })
	time.Sleep(200 * time.Millisecond) // not again by itself
	f.mu.Lock()
	n := f.covers
	f.mu.Unlock()
	if n != 1 || d.last().ArtData != nil {
		t.Fatal("after a failure: ", n, string(d.last().ArtData))
	}
	f.notify()
	eventually(t, "the cover", func() bool { return string(d.last().ArtData) == "art" })
}

// Skipped to the next title and back again, with only the first of the two noticed.
func TestACoverOfAnotherTrackIsNotKept(t *testing.T) {
	f, d, _ := start(t, true)
	f.onCover = func() {
		f.mu.Lock()
		f.cover = []byte("of B")
		f.status = map[string]any{"mode": "play", "playlist_loop": []any{map[string]any{"id": "B", "title": "B"}}}
		f.mu.Unlock()
	}
	f.song("A")
	eventually(t, "asked", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.covers == 1 })
	time.Sleep(200 * time.Millisecond)
	f.mu.Lock()
	f.cover = []byte("of A")
	f.mu.Unlock()
	f.song("A")
	eventually(t, "A's own cover", func() bool { return string(d.last().ArtData) == "of A" })
}

// What names the track's own picture is asked, so a skip there and back cannot leave another's.
func TestTheTracksOwnCoverIsAsked(t *testing.T) {
	for name, song := range map[string]map[string]any{
		"proxied":    {"id": "-1", "coverid": "-1", "artwork_url": "/imageproxy/https%3A%2F%2Fx%2Fa.jpg/image.jpg"},
		"local file": {"id": 7, "coverid": "ab12"},
	} {
		t.Run(name, func(t *testing.T) {
			f, d, _ := start(t, true)
			f.cover = []byte("of B") // "current" has moved on
			f.byPath = map[string]string{
				"/imageproxy/https://x/a.jpg/image_300x300_o.jpg": "of A",
				"/music/ab12/cover_300x300_o.jpg":                 "of A",
			}
			song["title"] = "A"
			f.set(map[string]any{"mode": "play", "playlist_loop": []any{song}})
			eventually(t, "a cover", func() bool { return d.last().ArtData != nil })
			if got := string(d.last().ArtData); got != "of A" {
				t.Error("cover ", got)
			}
		})
	}
}

// The bridge holds its lock while it talks to the server no more: a restart and the switch do not wait.
func TestRestartAndSwitchDoNotWaitForAHangingServer(t *testing.T) {
	f, _, p := start(t, false)
	f.mu.Lock()
	f.hang = make(chan struct{})
	f.mu.Unlock()
	b := p.b
	b.seen, b.lastVol, b.pushedVol = true, 0.2, -1
	b.push, b.sent = queued(b.rpc)
	t0 := time.Now()
	b.fromDevice(addonapi.DeviceState{Volume: 0.5, SpeakerMuted: true})
	b.player(nil)
	if d := time.Since(t0); d > time.Second {
		t.Error("restart waited ", d)
	}
	t0 = time.Now()
	b.switchOff() // tells the server itself, for at most 3 s
	if d := time.Since(t0); d > 3500*time.Millisecond {
		t.Error("switch off waited ", d)
	}
}

// Four steps at the Echo to a slow server: only the last is sent after the one under way, and what the
// server says meanwhile is older than that and does not move the Echo back.
func TestASlowServerDoesNotPullTheVolumeBack(t *testing.T) {
	b, c := newTest()
	var mu sync.Mutex
	var sent []int
	release := make(chan struct{})
	b.push, b.sent = queued(func(v *int, _ *bool) {
		mu.Lock()
		sent = append(sent, *v)
		mu.Unlock()
		<-release
	})
	b.settle = 10 * time.Millisecond
	var server atomic.Int64
	server.Store(40) // the first step's echo
	b.query = func() (int, bool, error) { return int(server.Load()), false, nil }
	b.seen, b.lastVol, b.pushedVol, b.server = true, 0.3, -1, "x"
	for _, v := range []float64{0.4, 0.47, 0.53, 0.6} {
		b.fromDevice(addonapi.DeviceState{Volume: v})
		eventually(t, "the first under way", func() bool { mu.Lock(); defer mu.Unlock(); return len(sent) == 1 })
	}
	n := len(c.set)
	b.fromServer(lyrionGain(40))
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	moved := len(c.set) - n
	b.mu.Unlock()
	server.Store(70) // and then an app sets it, whether or not the Echo's step arrived
	close(release)
	eventually(t, "the last", func() bool { mu.Lock(); defer mu.Unlock(); return len(sent) == 2 })
	eventually(t, "the app's volume at the Echo", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(c.set) == n+1 })
	if moved != 0 || !slices.Equal(sent, []int{40, 60}) {
		t.Error("device set ", moved, " times, sent ", sent)
	}
}

// A push already on its way when the server is asked, and done before the answer: the answer may be older.
func TestAnAnswerAskedDuringAPushIsAskedAgain(t *testing.T) {
	b, c := newTest()
	release := make(chan struct{})
	b.push, b.sent = queued(func(*int, *bool) { <-release })
	b.settle, b.seen, b.lastVol, b.pushedVol, b.server = 10*time.Millisecond, true, 0.3, -1, "x"
	b.fromDevice(addonapi.DeviceState{Volume: 0.6})
	eventually(t, "under way", func() bool { _, pending := b.sent(); return pending })
	var asked atomic.Int64
	b.query = func() (int, bool, error) {
		if asked.Add(1) > 1 {
			return 60, false, nil
		}
		close(release)
		eventually(t, "done", func() bool { _, pending := b.sent(); return !pending })
		return 40, false, nil // read before the push arrived
	}
	b.fromServer(lyrionGain(40))
	eventually(t, "asked again", func() bool { return asked.Load() == 2 })
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(c.set) != 0 {
		t.Error("the Echo was moved: ", len(c.set))
	}
}

func TestAPressDoesNotWaitForTheVolumeBridge(t *testing.T) {
	f, d, p := start(t, false)
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Playing })
	p.b.mu.Lock() // as while the bridge talks to a server that is slow
	defer p.b.mu.Unlock()
	press(p, "pause")
	eventually(t, "the reply", func() bool { return len(d.answered()) == 1 })
}

func TestAFailedSetIsSentAgain(t *testing.T) {
	var failed atomic.Bool
	f, d, _ := start(t, false, func(p *nowPlaying) {
		set := p.set
		p.set = func(n addonapi.NowPlaying) error {
			if n.Title != "" && failed.CompareAndSwap(false, true) {
				return errors.New("busy")
			}
			return set(n)
		}
	})
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Title == "So What" })
}

func TestNextAfterAPauseIsNotHeld(t *testing.T) {
	f, d, p := start(t, false, func(p *nowPlaying) { p.hold = time.Minute })
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Playing })
	press(p, "pause")
	eventually(t, "the reply", func() bool { return len(d.answered()) == 1 })
	n := d.count()
	press(p, "next")
	eventually(t, "playing", func() bool { return d.count() > n && d.last().Playing })
}

func TestNoScreenNoCover(t *testing.T) {
	f, d, _ := start(t, false)
	f.song("one")
	eventually(t, "the track", func() bool { return d.last().Title == "one" })
	time.Sleep(200 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.covers != 0 {
		t.Error("cover requests: ", f.covers)
	}
}

func TestABrokenCLIConnectionIsOpenedAgain(t *testing.T) {
	f, d, _ := start(t, false)
	eventually(t, "a connection", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.accepted == 1 })
	f.mu.Lock()
	f.cli[0].Close()
	f.cli = nil
	f.status = parse(t, `{"mode":"play","playlist_loop":[{"title":"after"}]}`)
	f.mu.Unlock()
	eventually(t, "the track after the reconnect", func() bool { return d.last().Title == "after" })
}

func TestAPlayerNotYetKnownIsAskedAgainSoon(t *testing.T) {
	f, d, p := start(t, false, func(p *nowPlaying) { p.retry = 30 * time.Second })
	eventually(t, "the first connection", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.accepted == 1 })
	f.mu.Lock()
	f.unknown, f.status = 1, parse(t, `{"mode":"play","playlist_loop":[{"title":"late"}]}`)
	f.mu.Unlock()
	p.reset()
	eventually(t, "the track", func() bool { return d.last().Title == "late" })
}

func TestNoCLIPortNoTrackButButtonsWork(t *testing.T) {
	// A CLI port nobody listens on.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := l.Addr().(*net.TCPAddr).Port
	l.Close()
	f, d, p := start(t, false)
	f.mu.Lock()
	f.cliPort, f.accepted = closed, 0
	f.mu.Unlock()
	p.reset()
	press(p, "play")
	eventually(t, "the reply", func() bool { return len(d.answered()) == 1 })
}

func TestManyChangesStayWithinTheRateAndTheLastArrives(t *testing.T) {
	f, d, _ := start(t, false)
	for i := range 20 {
		f.song(fmt.Sprint("t", i))
		time.Sleep(100 * time.Millisecond)
	}
	eventually(t, "the last", func() bool { return d.last().Title == "t19" })
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := 1; i < len(d.sets); i++ {
		if g := d.sets[i].at.Sub(d.sets[i-1].at); g < 250*time.Millisecond { // 4 a second
			t.Error("sets ", g, " apart")
		}
	}
}

func TestSwitchedOffClearsAndAnotherServerIsFollowed(t *testing.T) {
	f, d, p := start(t, false)
	f.song("So What")
	eventually(t, "the track", func() bool { return d.last().Playing })
	p.b.setServer("")
	eventually(t, "cleared", func() bool { return d.last().Empty() })
	p.b.setServer("127.0.0.1")
	eventually(t, "back", func() bool { return d.last().Title == "So What" })
}
