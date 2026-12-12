//go:build linux

// Command techo5-squeezelite-addon is the squeezelite add-on's program: it takes the server and the
// player's name from the add-on's settings on the setup page and runs squeezelite with them, again when
// they are saved. The server's volume and mute go to the device (volume.set) and the device's (its
// buttons) back to the server; see volume.go.
//
// squeezelite is an extra file of the add-on, which the device keeps unexecutable (0644), so it is run
// from memory.
package main

import (
	"bufio"
	"context"
	"flag"
	"io"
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

// esphomeAPI is the device's own API for Home Assistant.
const esphomeAPI = "127.0.0.1:6053"

// deviceName is the device's name as its API greets with it, before any key: "echo-dot2a" for «Echo dot2a».
// The add-on API does not say it. "" where it cannot be read.
func deviceName(addr string) string {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte{1, 0, 0}); err != nil { // the encrypted API's empty hello
		return ""
	}
	var head [3]byte
	if _, err := io.ReadFull(c, head[:]); err != nil || head[0] != 1 {
		return ""
	}
	b := make([]byte, int(head[1])<<8|int(head[2]))
	if _, err := io.ReadFull(c, b); err != nil {
		return ""
	}
	// The chosen protocol (1), the name, NUL, the MAC, NUL.
	name, _, ok := strings.Cut(string(b), "\x00")
	if !ok || len(name) < 2 || name[0] != 1 {
		return ""
	}
	return strings.ReplaceAll(name[1:], "-", " ")
}

// defaultName tells devices apart in the server's player list where the device's name cannot be read.
func defaultName(mac string) string {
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

func main() {
	server := flag.String("server", "", "the server when none is set")
	name := flag.String("name", "", "the player's name when none is set")
	flag.Parse()
	log.SetFlags(log.Ltime)
	// The device keeps only the last words of an add-on's output; the volume's trail goes to a file of its
	// own in the add-on's state, started afresh each run.
	if f, err := os.Create(filepath.Join(os.Getenv("TECHO5_ADDON_STATE"), "addon.log")); err == nil {
		log.SetOutput(io.MultiWriter(os.Stderr, f))
	}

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
	for i := 0; *name == "" && i < 3; i++ { // the API may not listen yet right after boot
		if i > 0 {
			time.Sleep(time.Second)
		}
		*name = deviceName(esphomeAPI)
	}
	if *name == "" {
		*name = defaultName(mac)
	}

	values := c.Welcome().Settings
	gains := make(chan uint32, 8)
	b := newBridge(c, mac)
	for {
		line := args(values, *server, *name, mac)
		// The descriptor is the child's 3, and stays open only as long as the exec needs it.
		cmd := exec.Command("/proc/self/fd/3", line...)
		cmd.ExtraFiles = []*os.File{prog}
		cmd.Stdout = os.Stdout
		stderr, err := cmd.StderrPipe()
		if err != nil {
			log.Fatal("squeezelite: ", err)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		if err := cmd.Start(); err != nil {
			log.Fatal("starting squeezelite: ", err)
		}
		exited := make(chan error, 1)
		go func() { // the patched squeezelite says the server's volume as "techo5-volume LEFT RIGHT"
			sc := bufio.NewScanner(stderr)
			for sc.Scan() {
				if g, ok := volumeLine(sc.Text()); ok {
					select {
					case gains <- g:
					default: // a newer one follows
					}
					continue
				}
				log.Print(sc.Text())
			}
			exited <- cmd.Wait()
		}()
		b.server = host(get(values, "server", *server))
		b.soft = false
		b.mute = func(on bool) { // squeezelite's SIGUSR1 mutes its music, SIGUSR2 plays again
			sig := syscall.SIGUSR2
			if on {
				sig = syscall.SIGUSR1
			}
			_ = cmd.Process.Signal(sig)
		}

	running:
		for {
			select {
			case err := <-exited:
				log.Fatal("squeezelite stopped: ", err) // the device starts the add-on again
			case <-c.Done():
				log.Fatal("the add-on API ended: ", c.Err())
			case g := <-gains:
				b.fromServer(g)
			case e := <-c.Events():
				if e.Event == addonapi.EventDeviceState {
					var st addonapi.DeviceState
					if err := e.Decode(&st); err == nil {
						b.fromDevice(st)
					}
					continue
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
				values = saved.Values
				if slices.Equal(line, args(values, *server, *name, mac)) {
					continue
				}
				_ = cmd.Process.Kill()
				<-exited
				break running
			}
		}
	}
}
