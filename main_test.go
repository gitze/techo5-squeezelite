//go:build linux

package main

import (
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

func TestDefaultName(t *testing.T) {
	for _, c := range []struct{ device, mac, want string }{
		{"Echo dot2a", "02:00:00:ab:cd:ef", "Echo dot2a"},
		{"", "02:00:00:ab:cd:ef", "TECHO5 abcdef"},
		{"", "", "TECHO5"},
	} {
		if got := defaultName(c.device, c.mac); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.device, c.mac, got, c.want)
		}
	}
	if a := args(map[string]any{"name": "Kitchen"}, "", "Echo dot2a", ""); a[len(a)-1] != "Kitchen" {
		t.Errorf("a name that is set wins: %v", a)
	}
}
