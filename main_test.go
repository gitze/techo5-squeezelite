//go:build linux

package main

import (
	"io"
	"net"
	"slices"
	"testing"
)

func TestSettingsWinOverTheInstalled(t *testing.T) {
	for _, c := range []struct {
		values       map[string]any
		server, name string
	}{
		{nil, "10.0.0.1", "Echo"},
		{map[string]any{"server": "  ", "name": ""}, "10.0.0.1", "Echo"},
		{map[string]any{"server": " lms.lan ", "name": "-Küche"}, "lms.lan", "-Küche"},
	} {
		a := args(c.values, "10.0.0.1", "Echo", "02:00:00:00:00:01")
		if s, n := a[slices.Index(a, "-s")+1], a[slices.Index(a, "-n")+1]; s != c.server || n != c.name {
			t.Errorf("%v: server %q name %q", c.values, s, n)
		}
	}
	if slices.Contains(args(nil, "", "Echo", ""), "-s") {
		t.Error("an empty server is left to squeezelite to find")
	}
}

func TestDefaultNameTellsDevicesApart(t *testing.T) {
	for mac, want := range map[string]string{"02:00:00:ab:cd:ef": "TECHO5 abcdef", "": "TECHO5"} {
		if got := defaultName(mac); got != want {
			t.Errorf("%q: %q, want %q", mac, got, want)
		}
	}
}

func TestDeviceNameFromTheAPIsHello(t *testing.T) {
	for reply, want := range map[string]string{
		"\x01\x00\x19\x01echo-dot2a\x00020000abcdef\x00": "echo dot2a",
		"\x00\x00\x00":      "", // an API without encryption
		"\x01\x00\x02\x01x": "",
		"":                  "",
	} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = io.ReadFull(c, make([]byte, 3))
			_, _ = c.Write([]byte(reply))
			_ = c.Close()
		}()
		if got := deviceName(l.Addr().String()); got != want {
			t.Errorf("%q: %q, want %q", reply, got, want)
		}
		_ = l.Close()
	}
}
