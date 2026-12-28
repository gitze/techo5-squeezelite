//go:build linux

// Command techo5-squeezelite-addon is the squeezelite add-on's program: it takes the server and the
// player's name from the add-on's settings on the setup page and runs squeezelite with them, again when
// they are saved. The server's volume and mute go to the device (volume.set) and the device's (its
// buttons) back to the server; see volume.go. What the server plays is the device's now playing, and its
// transport buttons are the server's; see nowplaying.go.
//
// squeezelite is an extra file of the add-on, which the device keeps unexecutable (0644), so it is run
// from memory.
package main

import (
	"bufio"
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// get is a setting, or what the add-on was installed with where it is empty.
func get(values map[string]any, key, or string) string {
	if s, _ := values[key].(string); strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return or
}

// args is squeezelite's command line: the settings, or what the add-on was installed with where one is
// empty. An empty server lets squeezelite look for one.
func args(values map[string]any, server, name, mac string) []string {
	a := []string{"-o", "-", "-a", "16", "-r", "48000-48000", "-R", "-M", "TECHO5", "-n", get(values, "name", name)}
	if s := get(values, "server", server); s != "" {
		a = append(a, "-s", s)
	}
	if mac != "" {
		a = append(a, "-m", mac)
	}
	return a
}

// defaultName is the device's own name; a TECHO5 that does not say it gets one that tells devices apart in
// the server's player list.
func defaultName(device, mac string) string {
	if device != "" {
		return device
	}
	if h := strings.ReplaceAll(mac, ":", ""); len(h) == 12 {
		return "TECHO5 " + h[6:]
	}
	return "TECHO5"
}

// load copies the program into a file that exists only in memory.
func load(path string) (*os.File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fd, err := unix.MemfdCreate("squeezelite", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "squeezelite")
	_, err = f.Write(b)
	return f, err
}

// say sets one of the add-on's entities; a refusal is only logged, the player does not need it.
func say(c *addonapi.Client, id string, state any) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.SetEntity(ctx, id, state); err != nil {
		log.Print("entity ", id, ": ", err)
	}
}

func main() {
	server := flag.String("server", "", "the server when none is set")
	name := flag.String("name", "", "the player's name when none is set")
	flag.Parse()
	log.SetFlags(log.Ltime)

	prog, err := load(filepath.Join(os.Getenv("TECHO5_ADDON_BIN"), "player"))
	if err != nil {
		log.Fatal("squeezelite: ", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	c, err := addonapi.Dial(ctx, os.Getenv(addonapi.EnvSocket))
	cancel()
	if err != nil {
		log.Fatal("the add-on API: ", err)
	}
	mac := ""
	if i, err := net.InterfaceByName("wlan0"); err == nil {
		mac = i.HardwareAddr.String()
	}
	if *name == "" {
		*name = defaultName(c.Welcome().Device.Name, mac)
	}

	fd, err := unix.MemfdCreate("delay", unix.MFD_CLOEXEC)
	if err != nil {
		log.Fatal("the delay file: ", err)
	}
	delay := os.NewFile(uintptr(fd), "delay")
	socket, err := socketBytes()
	if err != nil {
		log.Print("the socket's share of the delay: ", err)
	}
	board := c.Welcome().Device.Board
	if _, ok := late[board]; !ok {
		log.Printf("board %q: not known how late its speaker is beyond what the device says, adding nothing", board)
	}
	deviceMs, told := 0, int64(-1)
	tellDelay := func() {
		more := lateMs(board, deviceMs, jackPlugged(jackState))
		ns := delayNanos(deviceMs+more, socket)
		if ns == told {
			return
		}
		told = ns
		log.Printf("output delay %d ms (device %d ms, speaker %d ms more)", ns/1_000_000, deviceMs, more)
		if err := writeDelay(delay, ns); err != nil {
			log.Print("the delay file: ", err)
		}
		go say(c, "output_delay", ns/1_000_000)
	}
	jack := time.NewTicker(2 * time.Second) // nobody tells an add-on that something was plugged in

	settings := c.Welcome().Settings
	texts := loadTexts()
	values := overlay(settings, texts)
	for _, id := range textIDs {
		go say(c, "text_"+id, texts[id])
	}
	go say(c, "player", texts["player"] != "off")
	gains := make(chan uint32, 8)
	b := newBridge(c, mac)
	b.setPort(values)
	// The bridge holds its lock while it talks to the device (volume.set), so it has its own goroutine: the
	// main loop must hand a transport button on at once.
	states := make(chan addonapi.DeviceState, 32)
	go func() {
		for {
			select {
			case g := <-gains:
				b.fromServer(g)
			case st := <-states:
				b.fromDevice(st)
			}
		}
	}()
	np := newNowPlaying(b, c.Welcome().Device.Width > 0)
	np.set = func(n addonapi.NowPlaying) error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return c.SetNowPlaying(ctx, n)
	}
	np.reply = func(call uint64, ok bool) error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return c.ReplyTransport(ctx, call, ok)
	}
	go np.run(context.Background())
	for {
		np.reset() // the track is the last squeezelite's
		line := args(values, *server, *name, mac)
		var cmd *exec.Cmd
		var exited chan error // stays nil, and silent, while the player is switched off
		kill := func() {
			_ = cmd.Process.Kill()
			<-exited
		}
		off := texts["player"] == "off"
		if off {
			b.player(nil)
			go say(c, "reached", "")
		} else {
			// The descriptor is the child's 3, and stays open only as long as the exec needs it.
			cmd = exec.Command("/proc/self/fd/3", line...)
			cmd.ExtraFiles = []*os.File{prog, delay} // the delay file is the child's 4
			cmd.Env = append(os.Environ(), "SQUEEZELITE_DELAY_FILE=/proc/self/fd/4")
			cmd.Stdout = os.Stdout
			stderr, err := cmd.StderrPipe()
			if err != nil {
				log.Fatal("squeezelite: ", err)
			}
			b.setServer(host(get(values, "server", *server))) // before squeezelite says which one it reached
			cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
			if err := cmd.Start(); err != nil {
				log.Fatal("starting squeezelite: ", err)
			}
			exited = make(chan error, 1)
			go func() { // the patched squeezelite says "techo5-volume LEFT RIGHT" and "techo5-server ADDRESS"
				sc := bufio.NewScanner(stderr)
				for sc.Scan() {
					if g, ok := volumeLine(sc.Text()); ok {
						select {
						case gains <- g:
						default: // a newer one follows
						}
						continue
					}
					if s, ok := serverLine(sc.Text()); ok {
						b.setServer(s)
						go say(c, "reached", s)
						continue
					}
					log.Print(sc.Text())
				}
				exited <- cmd.Wait()
			}()
			b.player(func(on bool) { // squeezelite's SIGUSR1 mutes its music, SIGUSR2 plays again
				sig := syscall.SIGUSR2
				if on {
					sig = syscall.SIGUSR1
				}
				_ = cmd.Process.Signal(sig)
			})

		}
	running:
		for {
			select {
			case err := <-exited:
				log.Fatal("squeezelite stopped: ", err) // the device starts the add-on again
			case <-c.Done():
				log.Fatal("the add-on API ended: ", c.Err())
			case <-jack.C:
				tellDelay()
			case e := <-c.Events():
				if e.Event == addonapi.EventDeviceState {
					var st addonapi.DeviceState
					if err := e.Decode(&st); err == nil {
						select {
						case states <- st:
						default:
							log.Print("device.state: the server is not answering, one dropped")
						}
					}
					continue
				}
				if e.Event == addonapi.EventTransport {
					var t addonapi.TransportEvent
					if err := e.Decode(&t); err != nil {
						log.Print("transport: ", err)
						continue
					}
					np.press(t)
					continue
				}
				if e.Event == "audio.state" {
					var st struct {
						DelayMs int `json:"delay_ms"`
					}
					if err := e.Decode(&st); err == nil {
						deviceMs = st.DelayMs
						tellDelay()
					}
					continue
				}
				if e.Event == addonapi.EventEntityCommand {
					var ec addonapi.EntityCommand
					if err := e.Decode(&ec); err != nil {
						continue
					}
					if ec.ID == "restart" && ec.Press && !off {
						kill()
						break running
					}
					if on, ok := ec.State.(bool); ok && ec.ID == "player" {
						go say(c, "player", on)
						if on != off {
							continue // as it is already
						}
						texts["player"] = "on"
						if !on {
							texts["player"] = "off"
						}
						if err := saveTexts(texts); err != nil {
							log.Print("texts: ", err)
						}
						if on {
							b.switchOn()
							break running
						}
						b.switchOff()
						kill()
						b.setServer("")                   // squeezelite may have named it again meanwhile
						for drained := false; !drained; { // what the server said while it switched the player off
							select {
							case <-gains: // the bridge's goroutine reads them too
							default:
								drained = true
							}
						}
						break running
					}
					id, ok := strings.CutPrefix(ec.ID, "text_")
					text, isText := ec.State.(string)
					if !ok || !isText || !slices.Contains(textIDs, id) {
						continue
					}
					texts[id] = strings.TrimSpace(text)
					if err := saveTexts(texts); err != nil {
						log.Print("texts: ", err)
					}
					go say(c, ec.ID, texts[id])
					values = overlay(settings, texts)
					if off || slices.Equal(line, args(values, *server, *name, mac)) {
						continue
					}
					kill()
					break running
				}
				if e.Event != addonapi.EventSettings {
					continue
				}
				var saved struct {
					Values map[string]any `json:"values"`
				}
				if err := e.Decode(&saved); err != nil {
					log.Print("settings: ", err)
					continue
				}
				settings = saved.Values
				values = overlay(settings, texts)
				b.setPort(values) // no restart of squeezelite needed
				if off || slices.Equal(line, args(values, *server, *name, mac)) {
					continue
				}
				kill()
				break running
			}
		}
	}
}
