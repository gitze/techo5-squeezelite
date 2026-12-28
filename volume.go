//go:build linux

package main

import (
	"bufio"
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
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The server's volume is the device's: squeezelite plays at full scale and says each volume the server
// sends (its 16.16 gain); the bridge sets the device's volume and mute with it (volume.set). A change at
// the device (its buttons, device.state) is set on the server with its JSON-RPC (mixer volume, mixer
// muting). Each side's echo of what the other set is dropped, or the two would answer each other for ever.

// lyrionGain is the gain (16.16) Lyrion sends for a percent: a Squeezelite player has the SqueezePlay
// curve (Slim/Player/SqueezePlay.pm getVolumeParameters, Squeezebox2.pm getVolume and dBToFixed, read on the
// server): -74 dB at 0 %, a knee at 25 % and -37 dB, 0 dB at 100 %; between -30 and 0 dB the gain has 8 bits.
func lyrionGain(percent int) uint32 {
	db := 37.0 / 75 * float64(percent-100)
	if percent <= 25 {
		db = -74 + 37.0/25*float64(percent)
	}
	m := math.Pow(10, db/20)
	if db >= -30 {
		return uint32(int(m*256+0.5)) * 256
	}
	return uint32(int(m*65536 + 0.5))
}

// gainPercent is the percent the server meant by a gain: the one whose lyrionGain it is (the nearest of
// those, where the 8 bits give one gain to several), and a gain of 0 is mute.
// shortcut: a player class with another curve is read as the nearest percent of this one; read the server's then.
func gainPercent(g uint32) (percent int, muted bool) {
	if g == 0 {
		return 0, true
	}
	db := 20 * math.Log10(float64(g)/65536)
	p := 100 + db*75/37
	if db < -37 {
		p = 25 + (db+37)*25/37
	}
	best := min(max(int(math.Round(p)), 0), 100)
	for c := max(best-3, 0); c <= min(best+3, 100); c++ {
		if lyrionGain(c) == g && (lyrionGain(best) != g || math.Abs(float64(c)-p) < math.Abs(float64(best)-p)) {
			best = c
		}
	}
	return best, false
}

// volumeLine reads the patched squeezelite's "techo5-volume LEFT RIGHT" line; the gain is the left one.
func volumeLine(line string) (uint32, bool) {
	var l, r uint32
	if n, err := fmt.Sscanf(line, "techo5-volume %d %d", &l, &r); n != 2 || err != nil {
		return 0, false
	}
	return l, true
}

// host is the server's address without its port ("" for none).
func host(server string) string {
	if h, _, err := net.SplitHostPort(server); err == nil {
		return h
	}
	return server
}

// serverLine reads the patched squeezelite's "techo5-server ADDRESS" line: the server it has connected to,
// the one it found by itself where none is set.
func serverLine(line string) (string, bool) { return strings.CutPrefix(line, "techo5-server ") }

// setServer and setPort do not wait for mu, which is held while the server is talked to: the main loop
// calls them.
func (b *bridge) setServer(server string) {
	b.addrMu.Lock()
	defer b.addrMu.Unlock()
	b.server = server
}

// setPort takes the web port from the add-on's settings; left out it is Lyrion's 9000.
func (b *bridge) setPort(values map[string]any) {
	p, _ := values["web_port"].(float64)
	b.addrMu.Lock()
	defer b.addrMu.Unlock()
	b.port = int(p)
}

// webAddr is the server's web address, host:port.
func webAddr(server string, port int) string {
	if port == 0 {
		port = 9000
	}
	return net.JoinHostPort(server, strconv.Itoa(port))
}

// deviceSteps is how many steps the device's volume has; volume.set rounds a percent down to one.
const deviceSteps = 30

// volEps is how far two volumes of device.state are one: it says them to two decimals (0.37 for 11/30),
// and a step is 0.033.
const volEps = 0.01

// deviceStep is the device's step (of deviceSteps) nearest a percent; stepLevel is the percent that volume.set
// rounds down to exactly that step, and stepPercent the percent the step is.
func deviceStep(percent int) int { return int(math.Round(float64(percent) * deviceSteps / 100)) }
func stepLevel(step int) int     { return (step*100 + deviceSteps - 1) / deviceSteps }
func stepPercent(step int) int   { return int(math.Round(float64(step) * 100 / deviceSteps)) }

type bridge struct {
	c      *addonapi.Client
	mac    string
	server string     // the server's host; empty until squeezelite has found one, and the device's changes stay here
	port   int        // the server's web port; 0 is 9000
	addrMu sync.Mutex // guards server and port

	set    func(addonapi.VolumeSet) error
	status func() (addonapi.DeviceState, error) // the device as it is now
	push   func(volume *int, muting *bool)      // sets the server's volume and/or mute
	sent   func() (pushes int, pending bool)    // of the pushes to the server; nil: none ever

	seen      bool    // lastVol and lastMuted are the device's
	lastVol   float64 // the device's volume, 0 to 1, in the last device.state
	lastMuted bool
	expVol    *float64 // what volume.set made the device say, until it says it
	expMuted  *bool
	pushedVol int  // the percent the server was last given, until its echo or 3 s; -1 none
	pushedMut bool // and whether it was muted
	pushedAt  time.Time
	mu        sync.Mutex
	settle    time.Duration                               // how long a gain must stay before it is read as the server's volume
	query     func() (percent int, muted bool, err error) // the server's volume and mute; nil: read the gain
	settling  *time.Timer
	soft      bool       // the music is muted, here in squeezelite
	mute      func(bool) // mutes or unmutes squeezelite's music
	off       bool       // the player is switched off: a gain still settling is not for the device
	keepUntil time.Time  // until then the first volume from the server is answered with the device's
}

// switchOff tells the server the player is off, so that it does not go on playing by itself when it is back,
// and leaves the device's volume alone from here on.
func (b *bridge) switchOff() {
	b.mu.Lock()
	b.off = true
	a := b.address()
	b.setServer("")
	b.mu.Unlock()
	if a.server == "" {
		return
	}
	// Here and not queued: the server has to hear it before the player is gone.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := lyrionCall(ctx, a, b.mac, "power", 0); err != nil {
		log.Print("server power: ", err)
	}
}

// switchOn keeps the volume the device has now: the server gets it, not the other way round.
// shortcut: for 30 s; a server that is found later sets its own volume, as after any start.
func (b *bridge) switchOn() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.off, b.keepUntil = false, time.Now().Add(30*time.Second)
}

func newBridge(c *addonapi.Client, mac string) *bridge {
	b := &bridge{c: c, mac: mac, pushedVol: -1, settle: 400 * time.Millisecond}
	b.set = func(v addonapi.VolumeSet) error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return c.Call(ctx, addonapi.OpVolumeSet, v, nil)
	}
	b.status = func() (addonapi.DeviceState, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return c.DeviceStatus(ctx)
	}
	b.push, b.sent = queued(b.rpc)
	b.query = b.ask
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if st, err := c.DeviceStatus(ctx); err == nil {
		b.seen, b.lastVol, b.lastMuted = true, st.Volume, st.SpeakerMuted
	}
	return b
}

// fromServer is the server's gain arriving. Lyrion sends gains for a fade, a stop and a start as well, none
// of them a volume the user set, so the bridge waits for the gain to stay and asks the server for its volume
// and mute; the device is one volume with the server, as with Spotify Connect, and a stop leaves it.
func (b *bridge) fromServer(gain uint32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.settling != nil {
		b.settling.Stop()
	}
	if b.query == nil {
		percent, muted := gainPercent(gain)
		b.applyServer(percent, muted)
		return
	}
	b.settleLater(gain, false)
}

// pushed is the state of the pushes, with none where nothing pushes.
func (b *bridge) pushed() (int, bool) {
	if b.sent == nil {
		return 0, false
	}
	return b.sent()
}

// settleLater asks the server for its volume once the gain has stayed; again is a second try, because what the
// server said may have been older than a push. mu is held.
func (b *bridge) settleLater(gain uint32, again bool) {
	b.settling = time.AfterFunc(b.settle, func() {
		before, was := b.pushed()
		percent, muted, err := b.query()
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.off {
			return
		}
		if now, pending := b.pushed(); was || pending || now != before {
			b.settleLater(gain, true) // the server has not heard the newest yet
			return
		}
		if err != nil && again {
			return // the gain is as old as the push that did not arrive
		}
		if err != nil { // the server's web port does not answer: the gain's own volume
			log.Print("server query: ", err)
			percent, muted = gainPercent(gain)
		}
		if b.seen && time.Now().Before(b.keepUntil) {
			b.softMute(muted)
			percent = int(math.Round(b.lastVol * 100))
			b.pushedVol, b.pushedMut, b.pushedAt = percent, muted, time.Now()
			b.push(&percent, nil)
			b.keepUntil = time.Time{}
			return
		}
		b.applyServer(percent, muted)
	})
}

// player takes over how to mute a new squeezelite (nil: none runs), which is not muted yet.
func (b *bridge) player(mute func(bool)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.soft, b.mute = false, mute
}

// softMute has squeezelite play silence (or play again); it is the music that is muted, and the device's
// speaker is not touched.
func (b *bridge) softMute(on bool) {
	if b.soft != on && b.mute != nil {
		b.soft = on
		b.mute(on)
	}
}

// applyServer gives the device the server's volume and mute, unless it is what the bridge itself set on the
// server a moment ago. A volume of 0 is the lowest step, not a mute (as volume.set says).
func (b *bridge) applyServer(percent int, muted bool) {
	if b.pushedVol >= 0 && time.Since(b.pushedAt) < 3*time.Second && muted == b.pushedMut && abs(percent-b.pushedVol) <= 1 {
		b.pushedVol = -1
		return // the server saying back what the device told it
	}
	b.softMute(muted)
	if muted {
		return // the music is muted, not the device: the volume stays, the speaker stays on
	}
	step := deviceStep(percent)
	level := stepLevel(step)
	off := false // a volume or an unmute at the server also ends a mute at the device
	exp := float64(step) / deviceSteps
	b.pushedVol = -1
	// The device saves its volume to flash, so it is set only when it differs from what the device has, or
	// from what it was last told and has not said yet.
	has, muteNow := b.lastVol, b.lastMuted
	if b.expVol != nil {
		has, muteNow = *b.expVol, *b.expMuted
	}
	if !b.seen || muteNow || math.Abs(has-exp) >= volEps {
		b.expVol, b.expMuted = &exp, &off
		if err := b.set(addonapi.VolumeSet{Level: &level, Muted: &off}); err != nil {
			b.expVol, b.expMuted = nil, nil
			log.Print("volume.set: ", err)
			return
		}
		// In quiet hours a raise stops at the night volume, and a device already there says nothing
		// (no device.state), so ask where it ended: the server is told that.
		if b.status != nil {
			if st, err := b.status(); err == nil && !st.SpeakerMuted && st.Volume < exp-volEps {
				b.expVol, b.expMuted = nil, nil
				b.seen, b.lastVol, b.lastMuted = true, st.Volume, false
				step = deviceStep(int(math.Round(st.Volume * 100)))
			}
		}
	}
	if p := stepPercent(step); p != percent { // both sides then say the same percent
		b.pushedVol, b.pushedMut, b.pushedAt = p, false, time.Now()
		b.push(&p, nil)
	}
}

// fromDevice is device.state: a volume or speaker mute that differs from what the bridge set and from
// what was there is a change at the device (a button, quiet hours holding a raise down), and goes to the
// server.
func (b *bridge) fromDevice(st addonapi.DeviceState) {
	b.mu.Lock()
	defer b.mu.Unlock()
	first := !b.seen
	muteChanged := !b.seen || st.SpeakerMuted != b.lastMuted
	// A muted speaker says volume 0, and so does the unmute that ends it (measured on a Dot 2 through
	// Home Assistant): neither is the volume the speaker keeps.
	if (st.SpeakerMuted || muteChanged) && st.Volume == 0 {
		st.Volume = b.lastVol
	}
	volChanged := !b.seen || math.Abs(st.Volume-b.lastVol) > volEps
	b.seen, b.lastVol, b.lastMuted = true, st.Volume, st.SpeakerMuted
	if first || (!volChanged && !muteChanged) {
		return
	}
	if b.expVol != nil && math.Abs(st.Volume-*b.expVol) < volEps && st.SpeakerMuted == *b.expMuted {
		b.expVol, b.expMuted = nil, nil
		return // what volume.set did
	}
	b.expVol, b.expMuted = nil, nil
	if b.address().server == "" {
		return
	}
	b.softMute(false) // a button or the volume at the device is a wish to hear it
	p := int(math.Round(st.Volume * 100))
	var vol *int
	var mut *bool
	if volChanged {
		vol = &p
	}
	if muteChanged {
		mut = &st.SpeakerMuted
	}
	b.pushedVol, b.pushedMut, b.pushedAt = p, st.SpeakerMuted, time.Now()
	b.push(vol, mut)
}

func abs(n int) int { return max(n, -n) }

// rpc sets the server's volume and mute for this player.
func (b *bridge) rpc(volume *int, muting *bool) {
	if muting != nil && !*muting {
		b.command("mixer", "muting", 0) // unmute first, or the volume sets under a mute
	}
	if volume != nil {
		b.command("mixer", "volume", *volume)
	}
	if muting != nil && *muting {
		b.command("mixer", "muting", 1)
	}
}

// command is one command for this player over Lyrion's JSON-RPC, on its web port.
// shortcut: no login; give it settings when a server has a password.
func (b *bridge) command(cmd ...any) {
	body, _ := json.Marshal(map[string]any{"id": 1, "method": "slim.request", "params": []any{b.mac, cmd}})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a := b.address()
	r, status, err := post(ctx, a.server, a.port, body)
	if err != nil {
		log.Print("server ", cmd[0], ": ", err)
		return
	}
	r.Close()
	if status != 200 {
		log.Print("server ", cmd[0], ": ", status)
	}
}

// post sends a JSON body to the server's JSON-RPC.
func post(ctx context.Context, server string, port int, body []byte) (io.ReadCloser, int, error) {
	return request(ctx, server, port, "POST", "/jsonrpc.js", body)
}

// request is a plain HTTP/1.0 request to the server's web port (no net/http: it brings TLS, 3 MB).
// The caller closes the body.
func request(ctx context.Context, server string, port int, method, path string, body []byte) (io.ReadCloser, int, error) {
	addr := webAddr(server, port)
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, 0, err
	}
	if d, ok := ctx.Deadline(); ok {
		c.SetDeadline(d)
	}
	fmt.Fprintf(c, "%s %s HTTP/1.0\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n", method, path, addr, len(body))
	c.Write(body)
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n') // "HTTP/1.1 200 OK"
	f := strings.Fields(line)
	if err != nil || len(f) < 2 {
		c.Close()
		return nil, 0, errors.New("bad answer")
	}
	status, _ := strconv.Atoi(f[1])
	var rd io.Reader = br
	for { // headers
		h, err := br.ReadString('\n')
		if err != nil {
			c.Close()
			return nil, 0, err
		}
		if h == "\r\n" || h == "\n" {
			break
		}
		if k, v, _ := strings.Cut(h, ":"); strings.EqualFold(k, "Transfer-Encoding") && strings.Contains(strings.ToLower(v), "chunked") {
			rd = &chunked{br: br}
		}
	}
	return struct {
		io.Reader
		io.Closer
	}{rd, c}, status, nil
}

// chunked decodes a chunked body (extensions and trailers are ignored: the reader stops at the last chunk).
type chunked struct {
	br   *bufio.Reader
	left int
	done bool
}

func (c *chunked) Read(p []byte) (int, error) {
	if c.done {
		return 0, io.EOF
	}
	if c.left == 0 {
		line, err := c.br.ReadString('\n')
		if err != nil {
			return 0, err
		}
		size, _, _ := strings.Cut(strings.TrimSpace(line), ";")
		n, err := strconv.ParseUint(size, 16, 31)
		if err != nil {
			return 0, err
		}
		if n == 0 {
			c.done = true
			return 0, io.EOF
		}
		c.left = int(n)
	}
	if len(p) > c.left {
		p = p[:c.left]
	}
	n, err := c.br.Read(p)
	if c.left -= n; c.left == 0 && err == nil {
		_, err = c.br.Discard(2) // CRLF after the chunk
	}
	return n, err
}

// ask is the server's volume and mute for this player.
func (b *bridge) ask() (int, bool, error) {
	a := b.address()
	server, port := a.server, a.port // squeezelite may report another one meanwhile
	if server == "" {
		return 0, false, errors.New("no server")
	}
	get := func(cmd ...any) (int, error) {
		body, _ := json.Marshal(map[string]any{"id": 1, "method": "slim.request", "params": []any{b.mac, cmd}})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		resp, _, err := post(ctx, server, port, body)
		if err != nil {
			return 0, err
		}
		defer resp.Close()
		var r struct {
			Result map[string]any `json:"result"`
		}
		if err := json.NewDecoder(io.LimitReader(resp, 4096)).Decode(&r); err != nil {
			return 0, err
		}
		for _, v := range r.Result { // {"_volume": "40"}
			if v == nil && cmd[1] == "muting" { // a player that was never muted: {"_muting": null}
				return 0, nil
			}
			n, err := strconv.ParseFloat(fmt.Sprint(v), 64) // a sync group's volumes have fractions
			return int(math.Round(n)), err
		}
		return 0, errors.New("no value")
	}
	v, err := get("mixer", "volume", "?")
	if err != nil {
		return 0, false, err
	}
	m, err := get("mixer", "muting", "?")
	return min(max(abs(v), 0), 100), m == 1, err // a muted player has its volume negative on some servers
}

// queued sends on its own goroutine, so that a server that hangs does not keep mu, which the caller holds.
// What has not gone yet is replaced by what is newer; state counts the pushes and says whether anything is still
// on its way.
func queued(send func(*int, *bool)) (push func(*int, *bool), state func() (pushes int, pending bool)) {
	var mu sync.Mutex
	var vol *int
	var mut *bool
	sending, pushes := false, 0
	wake := make(chan struct{}, 1)
	go func() {
		for range wake {
			mu.Lock()
			v, m := vol, mut
			vol, mut, sending = nil, nil, true
			mu.Unlock()
			send(v, m)
			mu.Lock()
			sending = false
			mu.Unlock()
		}
	}()
	push = func(volume *int, muting *bool) {
		mu.Lock()
		pushes++
		if volume != nil {
			v := *volume
			vol = &v
		}
		if muting != nil {
			m := *muting
			mut = &m
		}
		mu.Unlock()
		signal(wake)
	}
	state = func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		return pushes, sending || vol != nil || mut != nil
	}
	return push, state
}
