//go:build linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// What Lyrion plays is the device's now playing (nowplaying.set), and the device's transport buttons are
// Lyrion's (the transport event). Lyrion's CLI port only says that something changed; what changed is read
// with "status" over JSON-RPC.
//
// One goroutine (run) does the reading, the sending and the buttons, so a status read before a button was
// handled is never sent after it: after an "ok" to a pause, a stale playing=true would start the audio anew.

// transportKey is a button press; the reply is due 4 s after it arrived.
type transportKey struct {
	ev addonapi.TransportEvent
	at time.Time
}

type cover struct {
	key    string
	data   []byte
	failed bool // not loaded, or the track changed meanwhile: asked again at a later status
}

type address struct {
	server string
	port   int
}

type nowPlaying struct {
	b      *bridge
	screen bool // without one no cover is loaded
	set    func(addonapi.NowPlaying) error
	reply  func(call uint64, ok bool) error

	gap     time.Duration // between two sets (the device allows 4 a second)
	hold    time.Duration // after a pause or stop, a "playing" status is not believed
	retry   time.Duration // before the CLI connection is opened again
	keys    chan transportKey
	restart chan struct{} // squeezelite is (re)started or switched off
	changed chan struct{} // the CLI says something changed
	covers  chan cover

	// owned by run
	addr   address
	stop   context.CancelFunc // ends the CLI connection
	again  *time.Timer
	sent   addonapi.NowPlaying // what the device has, if known
	known  bool
	sentAt time.Time
	held   time.Time
	tracks int // of the playlist, at the last status
	art    cover
	wanted string // the cover being loaded
	missed bool   // the last status read failed
}

func newNowPlaying(b *bridge, screen bool) *nowPlaying {
	return &nowPlaying{
		b: b, screen: screen,
		gap: 300 * time.Millisecond, hold: 2 * time.Second, retry: 30 * time.Second,
		keys: make(chan transportKey, 8), restart: make(chan struct{}, 1),
		changed: make(chan struct{}, 1), covers: make(chan cover, 1),
		known: true, // the device starts with no track
	}
}

// press hands a transport event to run; it never blocks the caller.
func (p *nowPlaying) press(ev addonapi.TransportEvent) {
	select {
	case p.keys <- transportKey{ev, time.Now()}:
	default:
		log.Print("transport: too many presses, ", ev.Command, " dropped")
	}
}

// reset drops the track and the connection to the server.
func (p *nowPlaying) reset() {
	select {
	case p.restart <- struct{}{}:
	default:
	}
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default: // one is waiting already
	}
}

func (b *bridge) address() address {
	b.addrMu.Lock()
	defer b.addrMu.Unlock()
	return address{b.server, b.port}
}

func (p *nowPlaying) run(ctx context.Context) {
	p.again = time.NewTimer(time.Hour)
	p.again.Stop()
	look := time.NewTicker(time.Second) // squeezelite may report another server, the settings another port
	defer look.Stop()
	defer func() {
		if p.stop != nil {
			p.stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case k := <-p.keys:
			p.transport(ctx, k)
		case <-p.restart:
			p.drop()
			p.follow(ctx)
		case <-look.C:
			if p.b.address() != p.addr {
				p.drop()
				p.follow(ctx)
			}
		case <-p.changed:
			p.refresh(ctx)
		case <-p.again.C:
			p.refresh(ctx)
		case c := <-p.covers:
			if p.wanted == c.key {
				p.wanted = ""
			}
			if c.failed {
				continue // not at once: the next status, at the latest in 30 s
			}
			p.art = c
			p.refresh(ctx) // reads the status again: the track may have changed while it loaded
		}
	}
}

// drop takes the track off the device and closes the CLI connection.
func (p *nowPlaying) drop() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.addr, p.art, p.wanted, p.held, p.tracks = address{}, cover{}, "", time.Time{}, 0
	p.send(addonapi.NowPlaying{})
}

// follow opens the CLI connection to the server squeezelite has now, if it has one.
func (p *nowPlaying) follow(ctx context.Context) {
	p.addr = p.b.address()
	if p.addr.server == "" {
		return
	}
	ctx, p.stop = context.WithCancel(ctx)
	go watch(ctx, p.addr, p.b.mac, p.retry, p.changed)
}

// errUnknown: squeezelite has not registered at the server yet; asked again soon, not after retry.
var errUnknown = errors.New("the server does not know the player yet")

// watch keeps a CLI connection with a status subscription until ctx ends.
func watch(ctx context.Context, a address, mac string, retry time.Duration, changed chan struct{}) {
	said := ""
	for ctx.Err() == nil {
		err := listen(ctx, a, mac, changed)
		if ctx.Err() != nil {
			return
		}
		if err.Error() != said { // once, not every retry
			said = err.Error()
			log.Print("server CLI: ", err)
		}
		wait := retry
		if errors.Is(err, errUnknown) {
			wait = min(retry, 2*time.Second)
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// listen signals changed for every line of the subscription; it returns when the connection does.
func listen(ctx context.Context, a address, mac string, changed chan struct{}) error {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(a.server, strconv.Itoa(cliPort(ctx, a))))
	if err != nil {
		return err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	// Lyrion says a status at once, on every change, and after 30 s without one.
	if _, err := fmt.Fprintf(c, "%s status - 1 subscribe:30\n", strings.ReplaceAll(mac, ":", "%3A")); err != nil {
		return err
	}
	br := bufio.NewReader(c)
	for {
		c.SetReadDeadline(time.Now().Add(45 * time.Second))
		line, err := br.ReadString('\n')
		if err != nil {
			return err
		}
		// A player the server does not know yet gets no subscription: its answer names no player.
		if !strings.Contains(line, "player_name%3A") {
			return errUnknown
		}
		signal(changed)
	}
}

// cliPort is the server's CLI port; 9090 where it does not say.
func cliPort(ctx context.Context, a address) int {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	r, err := lyrionCall(ctx, a, "", "pref", "plugin.cli:cliport", "?")
	if n := int(number(r["_p2"])); err == nil && n > 0 {
		return n
	}
	return 9090
}

// lyrionCall is one command over Lyrion's JSON-RPC, with its result.
func lyrionCall(ctx context.Context, a address, player string, cmd ...any) (map[string]any, error) {
	body, _ := json.Marshal(map[string]any{"id": 1, "method": "slim.request", "params": []any{player, cmd}})
	resp, status, err := post(ctx, a.server, a.port, body)
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	if status != 200 {
		return nil, fmt.Errorf("status %d", status)
	}
	var r struct {
		Result map[string]any `json:"result"`
	}
	err = json.NewDecoder(io.LimitReader(resp, 64<<10)).Decode(&r)
	return r.Result, err
}

// number and text read a field that Lyrion says as a number in one place and as text in another.
func number(v any) float64 {
	if v == nil {
		return 0
	}
	n, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	if err != nil || math.IsNaN(n) || n < 0 || n > addonapi.MaxNowPlayingTime {
		return 0
	}
	return n
}

func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// short keeps a name within what nowplaying.set takes.
func short(s string) string {
	if r := []rune(s); len(r) > addonapi.MaxNowPlayingText {
		return string(r[:addonapi.MaxNowPlayingText])
	}
	return s
}

// track is Lyrion's status as nowplaying.set, and what names its cover ("" for none).
func track(st map[string]any) (addonapi.NowPlaying, string) {
	var none addonapi.NowPlaying
	mode := text(st["mode"])
	if mode != "play" && mode != "pause" {
		return none, ""
	}
	if on, said := st["power"]; said && number(on) == 0 {
		return none, ""
	}
	loop, _ := st["playlist_loop"].([]any)
	if len(loop) == 0 {
		return none, ""
	}
	s, _ := loop[0].(map[string]any)
	title, album, station := text(s["title"]), text(s["album"]), text(s["remote_title"])
	if title == "" {
		title, station = station, ""
	}
	if album == "" {
		album = station
	}
	if title == "" {
		return none, ""
	}
	n := addonapi.NowPlaying{Source: "Lyrion", Title: short(title), Artist: short(text(s["artist"])), Album: short(album), Playing: mode == "play"}
	if d := number(st["duration"]); d > 0 { // none for radio
		n.Duration, n.Position = d, number(st["time"])
	}
	key := ""
	if id, coverid, url := text(s["id"]), text(s["coverid"]), text(s["artwork_url"]); id+coverid+url != "" {
		key = id + "\n" + coverid + "\n" + url
	}
	return n, key
}

// redo is how long after a failed status read or set it is tried again.
const redo = 2 * time.Second

func readStatus(ctx context.Context, a address, mac string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	return lyrionCall(ctx, a, mac, "status", "-", 1, "tags:aAlcdJKxuNo")
}

// refresh reads the status and sends what is new.
func (p *nowPlaying) refresh(ctx context.Context) {
	if len(p.keys) > 0 {
		return // the button reads again
	}
	if p.addr.server == "" {
		p.send(addonapi.NowPlaying{}) // again, if the set that took the track off failed
		return
	}
	if wait := p.gap - time.Since(p.sentAt); wait > 0 {
		p.again.Reset(wait)
		return
	}
	st, err := readStatus(ctx, p.addr, p.b.mac)
	if err != nil {
		log.Print("server status: ", err)
		if !p.missed { // once: a server that is gone says nothing until the CLI connection is back
			p.missed = true
			p.again.Reset(redo)
		}
		return
	}
	p.missed = false
	if len(p.keys) > 0 {
		return
	}
	n, key := track(st)
	p.tracks = int(number(st["playlist_tracks"]))
	if wait := time.Until(p.held); n.Playing && wait > 0 {
		p.again.Reset(wait)
		return
	}
	if p.screen && key != "" {
		if key == p.art.key {
			n.ArtData = p.art.data
		} else if key != p.wanted {
			p.wanted = key
			go loadCover(ctx, p.addr, p.b.mac, key, p.covers)
		}
	}
	p.send(n)
}

// send tells the device, if it does not have this already.
func (p *nowPlaying) send(n addonapi.NowPlaying) {
	if p.known && same(p.sent, n, time.Since(p.sentAt)) {
		return
	}
	p.sentAt = time.Now()
	if err := p.set(n); err != nil {
		log.Print("nowplaying.set: ", err)
		p.known = false
		p.again.Reset(redo)
		return
	}
	p.sent, p.known = n, true
}

// same is whether now says nothing new after was: the position moves by itself while playing.
func same(was, now addonapi.NowPlaying, since time.Duration) bool {
	at := was.Position
	if was.Playing {
		at += since.Seconds()
	}
	return was.Title == now.Title && was.Artist == now.Artist && was.Album == now.Album && was.Source == now.Source &&
		was.Playing == now.Playing && was.Duration == now.Duration && bytes.Equal(was.ArtData, now.ArtData) &&
		(now.Duration == 0 || math.Abs(now.Position-at) <= 2)
}

// coverPath is where the server has the cover of the track that key names, scaled. An address of the
// track's own cannot give another's picture; where there is none (a station's icon), it is the player's
// current cover. /music/<coverid>/ is only a placeholder for streams (Lyrion 9.1.1).
func coverPath(key, mac string) string {
	f := strings.SplitN(key, "\n", 3) // id, coverid, artwork_url
	coverid, art := f[1], f[2]
	plain := func(s string) bool { return !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' }) } // goes into the request line
	if dir, file, ok := cutLast(art, "/"); ok && strings.HasPrefix(art, "/imageproxy/") && strings.HasPrefix(file, "image") && plain(dir) {
		return dir + "/image_300x300_o.jpg"
	}
	if art == "" && coverid != "" && !strings.HasPrefix(coverid, "-") && plain(coverid) && !strings.Contains(coverid, "/") {
		return "/music/" + coverid + "/cover_300x300_o.jpg"
	}
	return "/music/current/cover_300x300_o.jpg?player=" + strings.ReplaceAll(mac, ":", "%3A")
}

func cutLast(s, sep string) (string, string, bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// loadCover gets the track's cover; none if it is too large.
func loadCover(ctx context.Context, a address, mac, key string, done chan<- cover) {
	c := cover{key: key}
	ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, status, err := request(ctx2, a.server, a.port, "GET", coverPath(key, mac), nil)
	if err == nil {
		defer resp.Close()
		var b []byte
		b, err = io.ReadAll(io.LimitReader(resp, addonapi.MaxImage+1))
		switch {
		case err != nil:
		case status != 200:
			err = fmt.Errorf("status %d", status)
		case len(b) > addonapi.MaxImage:
			log.Print("cover: too large")
		default:
			c.data = b
		}
	}
	if err == nil { // "current" is whatever played when it was asked
		var st map[string]any
		if st, err = readStatus(ctx, a, mac); err == nil {
			if _, now := track(st); now != key {
				err = errors.New("the track changed while it loaded")
			}
		}
	}
	if err != nil {
		log.Print("cover: ", err)
		c.data, c.failed = nil, true
	}
	select {
	case done <- c:
	case <-ctx.Done():
	}
}

// transport does a button press at the server, answers it, and only then reads the status again.
func (p *nowPlaying) transport(ctx context.Context, k transportKey) {
	cmd, ok := map[string][]any{
		addonapi.TransportPlay:     {"play"},
		addonapi.TransportPause:    {"pause", 1},
		addonapi.TransportStop:     {"stop"},
		addonapi.TransportNext:     {"playlist", "index", "+1"},
		addonapi.TransportPrevious: {"playlist", "index", "-1"},
	}[k.ev.Command]
	// With one entry (radio) next and previous would only start the station again.
	if (k.ev.Command == addonapi.TransportNext || k.ev.Command == addonapi.TransportPrevious) && p.tracks <= 1 {
		ok = false
	}
	a := p.b.address()
	if ok && a.server != "" {
		cctx, cancel := context.WithDeadline(ctx, k.at.Add(3*time.Second))
		_, err := lyrionCall(cctx, a, p.b.mac, cmd...)
		cancel()
		if err != nil {
			log.Print("server ", k.ev.Command, ": ", err)
			ok = false
		}
	} else {
		ok = false
	}
	if err := p.reply(k.ev.Call, ok); err != nil {
		log.Print("transport.reply: ", err)
	}
	switch {
	case ok && (k.ev.Command == addonapi.TransportPause || k.ev.Command == addonapi.TransportStop):
		p.held = time.Now().Add(p.hold)
	case ok: // play, next, previous: Lyrion plays on its own again
		p.held = time.Time{}
	}
	p.known, p.sentAt = false, time.Time{} // the device has changed its track by itself
	p.refresh(ctx)
}
