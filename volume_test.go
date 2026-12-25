//go:build linux

package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func serverGain(percent int) uint32 { return lyrionGain(percent) }

// The gains Lyrion was seen to send a Squeezelite player (2026-12-11).
func TestLyrionGainsAsMeasured(t *testing.T) {
	for p, g := range map[int]uint32{10: 72, 20: 395, 25: 926, 40: 2048, 80: 20992} {
		if got := lyrionGain(p); got != g {
			t.Errorf("percent %d: gain %d, the server sent %d", p, got, g)
		}
	}
}

func TestGainPercentInvertsTheServersCurve(t *testing.T) {
	for p := 1; p <= 100; p++ {
		if got, muted := gainPercent(serverGain(p)); lyrionGain(got) != serverGain(p) || muted {
			t.Errorf("percent %d: gain %d reads %d (muted %v)", p, serverGain(p), got, muted)
		}
	}
	if p, muted := gainPercent(0); p != 0 || !muted {
		t.Errorf("gain 0 is mute, got %d %v", p, muted)
	}
}

func TestVolumeLine(t *testing.T) {
	if g, ok := volumeLine("techo5-volume 16384 16384"); !ok || g != 16384 {
		t.Errorf("got %d %v", g, ok)
	}
	if _, ok := volumeLine("output: stopped"); ok {
		t.Error("another line is not a volume")
	}
}

type calls struct {
	set  []addonapi.VolumeSet
	vols []int
	mut  []bool
	soft []bool // squeezelite muted (true) or playing again (false)
}

func newTest() (*bridge, *calls) {
	c := &calls{}
	b := &bridge{pushedVol: -1, server: "lms", seen: true, lastVol: 0.5}
	b.set = func(v addonapi.VolumeSet) error { c.set = append(c.set, v); return nil }
	b.mute = func(on bool) { c.soft = append(c.soft, on) }
	b.push = func(v *int, m *bool) {
		if v != nil {
			c.vols = append(c.vols, *v)
		}
		if m != nil {
			c.mut = append(c.mut, *m)
		}
	}
	return b, c
}

func TestServerVolumeReachesTheDeviceOnceAndItsEchoStays(t *testing.T) {
	b, c := newTest()
	b.fromServer(serverGain(45)) // 13.5 steps: the nearest step is 14, which is 47 %
	if len(c.set) != 1 || *c.set[0].Level != 47 || *c.set[0].Muted {
		t.Fatalf("set %+v", c.set)
	}
	if len(c.vols) != 1 || c.vols[0] != 47 {
		t.Fatalf("the server is told the device's percent: %v", c.vols)
	}
	b.fromDevice(addonapi.DeviceState{Volume: 14.0 / 30})
	if len(c.vols) != 1 {
		t.Errorf("the device's echo went back to the server: %v", c.vols)
	}
	b.fromServer(serverGain(47)) // the server saying back what it was told
	if len(c.set) != 1 {
		t.Errorf("the server's echo set the device again: %v", c.set)
	}
}

func TestEveryPercentGivesTheDeviceTheStepItShows(t *testing.T) {
	for p := 0; p <= 100; p++ {
		step := deviceStep(p)
		if got := stepLevel(step) * deviceSteps / 100; got != step { // what volume.set rounds down to
			t.Errorf("percent %d: step %d, but level %d gives step %d", p, step, stepLevel(step), got)
		}
	}
}

func TestButtonGoesToTheServerAndItsEchoStays(t *testing.T) {
	b, c := newTest()
	b.fromDevice(addonapi.DeviceState{Volume: 18.0 / 30}) // a button: 60 %
	if len(c.vols) != 1 || c.vols[0] != 60 {
		t.Fatalf("pushed %v", c.vols)
	}
	b.fromServer(serverGain(60)) // the server answers the mixer command with the gain
	if len(c.set) != 0 {
		t.Errorf("the server's echo reached the device: %+v", c.set)
	}
	b.fromServer(serverGain(30)) // someone else on the server
	if len(c.set) != 1 {
		t.Errorf("a real change did not: %+v", c.set)
	}
}

func TestQuietHoursCapGoesBackToTheServer(t *testing.T) {
	b, c := newTest()
	b.fromServer(serverGain(80))
	b.fromDevice(addonapi.DeviceState{Volume: 10.0 / 30}) // the night volume, not 80 %
	if len(c.vols) != 1 || c.vols[0] != 33 {
		t.Errorf("pushed %v", c.vols)
	}
}

func TestMicrophoneMuteIsNotAVolume(t *testing.T) {
	b, c := newTest()
	b.fromDevice(addonapi.DeviceState{Volume: 0.5, Muted: true})
	if len(c.vols)+len(c.mut) != 0 {
		t.Errorf("pushed %v %v", c.vols, c.mut)
	}
}

func TestDeviceMuteSaysVolumeZeroButOnlyTheMuteGoesBack(t *testing.T) {
	b, c := newTest() // volume 0.5
	b.fromDevice(addonapi.DeviceState{Volume: 0, SpeakerMuted: true})
	if len(c.vols) != 0 || len(c.mut) != 1 || !c.mut[0] {
		t.Errorf("pushed volume %v, mute %v", c.vols, c.mut)
	}
	b.fromDevice(addonapi.DeviceState{Volume: 0.5, SpeakerMuted: false})
	if len(c.vols) != 0 || len(c.mut) != 2 || c.mut[1] {
		t.Errorf("unmute: volume %v, mute %v", c.vols, c.mut)
	}
}

func TestDeviceStateIsRoundedToTwoDecimals(t *testing.T) {
	b, c := newTest()
	b.fromServer(serverGain(37)) // 11 of 30 steps, 37 %
	b.fromDevice(addonapi.DeviceState{Volume: 0.37})
	if len(c.vols) != 0 {
		t.Errorf("the rounded echo went back to the server: %v", c.vols)
	}
}

// A fade is a run of gains; the device gets the server's own volume once, and a volume of 0 is no mute.
func TestFadeIsReadAsTheServersVolume(t *testing.T) {
	b, c := newTest()
	b.settle, b.lastVol = 20*time.Millisecond, 0.3
	b.query = func() (int, bool, error) { return 50, false, nil }
	for _, p := range []int{41, 26, 10, 2} {
		b.fromServer(serverGain(p))
	}
	b.fromServer(0)
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(c.set) != 1 || *c.set[0].Level != 50 || *c.set[0].Muted {
		t.Errorf("set %+v", c.set)
	}
}

// The device writes its volume to flash: it is set only when it would change.
func TestSameVolumeIsNotSetAgain(t *testing.T) {
	b, c := newTest() // volume 0.5
	b.fromServer(serverGain(50))
	if len(c.set) != 0 {
		t.Fatalf("set what the device already had: %+v", c.set)
	}
	b.fromServer(serverGain(70))
	b.fromServer(serverGain(70)) // before the device has said so
	if len(c.set) != 1 {
		t.Fatalf("set %+v", c.set)
	}
	b.fromServer(serverGain(50)) // back, while the device still says 0.5
	if len(c.set) != 2 {
		t.Errorf("the way back was skipped: %+v", c.set)
	}
}

// Lyrion's mute mutes the music in squeezelite; the device's speaker and volume are not touched.
func TestServerMuteIsTheMusicOnly(t *testing.T) {
	b, c := newTest()
	b.fromServer(0)
	if len(c.set) != 0 || len(c.soft) != 1 || !c.soft[0] {
		t.Fatalf("set %+v, soft %v", c.set, c.soft)
	}
	b.fromServer(serverGain(60)) // the server's volume or unmute ends it, and the volume is taken
	if len(c.soft) != 2 || c.soft[1] || len(c.set) != 1 || *c.set[0].Muted {
		t.Errorf("set %+v, soft %v", c.set, c.soft)
	}
}

// A button or the volume at the device ends the music's mute, and goes to the server.
func TestDeviceChangeEndsTheMusicsMute(t *testing.T) {
	b, c := newTest()
	b.fromServer(0)
	b.fromDevice(addonapi.DeviceState{Volume: 0.7})
	if len(c.soft) != 2 || c.soft[1] || len(c.vols) != 1 || c.vols[0] != 70 {
		t.Errorf("soft %v, pushed %v", c.soft, c.vols)
	}
}

// A device already at the night volume does not move and says nothing: the server still hears where it is.
func TestQuietHoursCapWithNoDeviceStateGoesBackToTheServer(t *testing.T) {
	b, c := newTest()
	b.lastVol = 10.0 / 30
	b.status = func() (addonapi.DeviceState, error) { return addonapi.DeviceState{Volume: 0.33}, nil }
	b.fromServer(serverGain(80))
	if len(c.set) != 1 || len(c.vols) != 1 || c.vols[0] != 33 {
		t.Fatalf("set %+v, pushed %v", c.set, c.vols)
	}
	b.fromServer(serverGain(80)) // a second raise is tried again
	if len(c.set) != 2 || len(c.vols) != 2 {
		t.Errorf("set %+v, pushed %v", c.set, c.vols)
	}
}

func TestServerSqueezeliteFoundTakesTheDevicesChanges(t *testing.T) {
	b, c := newTest()
	b.server = ""
	b.fromDevice(addonapi.DeviceState{Volume: 18.0 / 30})
	s, ok := serverLine("techo5-server 192.0.2.7")
	if !ok || s != "192.0.2.7" {
		t.Fatalf("got %q %v", s, ok)
	}
	b.setServer(s)
	b.fromDevice(addonapi.DeviceState{Volume: 21.0 / 30})
	if len(c.vols) != 1 || c.vols[0] != 70 {
		t.Errorf("pushed %v", c.vols)
	}
}

// lyrion is a JSON-RPC server on a local port: it hands each request body to answer and replies
// with Content-Length (chunk 0) or chunked in pieces of chunk bytes, as HTTP/1.1.
func lyrion(t *testing.T, chunk int, answer func(body string) string) (string, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				n := 0
				for {
					h, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if h == "\r\n" {
						break
					}
					if k, v, _ := strings.Cut(h, ":"); strings.EqualFold(k, "Content-Length") {
						n, _ = strconv.Atoi(strings.TrimSpace(v))
					}
				}
				body := make([]byte, n)
				if _, err := io.ReadFull(br, body); err != nil {
					return
				}
				out := answer(string(body))
				if chunk == 0 {
					fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(out), out)
					return
				}
				fmt.Fprint(c, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n")
				for len(out) > 0 {
					k := min(chunk, len(out))
					fmt.Fprintf(c, "%X;ext=1\r\n%s\r\n", k, out[:k])
					out = out[k:]
				}
				fmt.Fprint(c, "0\r\n\r\n")
			}()
		}
	}()
	a := l.Addr().(*net.TCPAddr)
	return "127.0.0.1", a.Port
}

// Lyrion says null, not 0, for the mute of a player that was never muted.
func TestNeverMutedPlayerIsNotMuted(t *testing.T) {
	for _, chunk := range []int{0, 1, 7} { // Content-Length, and chunked in pieces
		host, port := lyrion(t, chunk, func(body string) string {
			if strings.Contains(body, "muting") {
				return `{"result":{"_muting":null}}`
			}
			return `{"result":{"_volume":"40"}}`
		})
		v, muted, err := (&bridge{server: host, port: port}).ask()
		if err != nil || v != 40 || muted {
			t.Errorf("chunk %d: got %d %v %v, want 40 false nil", chunk, v, muted, err)
		}
	}
}

func TestFractionalVolumeFromASyncGroup(t *testing.T) {
	for _, chunk := range []int{0, 5} {
		host, port := lyrion(t, chunk, func(body string) string {
			if strings.Contains(body, "muting") {
				return `{"result":{"_muting":"1"}}`
			}
			return `{"result":{"_volume":-33.568283872036}}`
		})
		v, muted, err := (&bridge{server: host, port: port}).ask()
		if err != nil || v != 34 || !muted {
			t.Errorf("chunk %d: got %d %v %v, want 34 true nil", chunk, v, muted, err)
		}
	}
}

func TestWebPort(t *testing.T) {
	b := &bridge{}
	if got := webAddr("lms", b.port); got != "lms:9000" {
		t.Error(got)
	}
	b.setPort(map[string]any{"web_port": 9002.0})
	if got := webAddr(host("lms:3483"), b.port); got != "lms:9002" {
		t.Error(got)
	}
	b.setPort(map[string]any{}) // the field emptied again
	if b.port != 0 {
		t.Error(b.port)
	}
}

func TestSwitchedOffTellsTheServerAndLeavesTheDevice(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	host, port := lyrion(t, 0, func(body string) string {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, body)
		return `{}`
	})
	b, c := newTest()
	b.server, b.port = host, port
	b.settle = 20 * time.Millisecond
	b.query = func() (int, bool, error) { return 80, false, nil }
	b.fromServer(serverGain(80)) // still settling when it is switched off
	b.switchOff()
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || !strings.Contains(sent[0], `["power",0]`) {
		t.Errorf("the server was told %v", sent)
	}
	b.fromDevice(addonapi.DeviceState{Volume: 0.25})
	if len(c.set) != 0 || len(c.vols) != 0 {
		t.Errorf("switched off: device %v, server %v", c.set, c.vols)
	}
}

func TestSwitchedOnKeepsTheDevicesVolume(t *testing.T) {
	b, c := newTest()
	b.settle = time.Millisecond
	percent := 60
	b.query = func() (int, bool, error) { return percent, false, nil }
	gain := func() {
		b.fromServer(serverGain(percent))
		time.Sleep(30 * time.Millisecond)
		b.mu.Lock() // what the timer did is done
		defer b.mu.Unlock()
	}
	b.server = "" // nobody to tell
	b.switchOff()
	b.fromDevice(addonapi.DeviceState{Volume: 0.3})
	b.switchOn()
	b.setServer("lms")
	gain()
	if len(c.set) != 0 || len(c.vols) != 1 || c.vols[0] != 30 {
		t.Fatalf("device %v, server %v", c.set, c.vols)
	}
	percent = 30
	gain() // the server saying it back
	percent = 80
	gain() // a volume set at the server counts again
	if len(c.set) != 1 || *c.set[0].Level != 80 {
		t.Errorf("then: device %v", c.set)
	}
}
