//go:build linux

package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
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

func TestManifestEntitiesAreValid(t *testing.T) {
	b, err := os.ReadFile("addon.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Entities []addonapi.Entity `json:"entities"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Entities) == 0 {
		t.Fatal("no entities declared")
	}
	var known []addonapi.Entity // the vendored copy does not know the core's text domain yet
	for _, e := range m.Entities {
		if e.Domain != "text" {
			known = append(known, e)
		}
	}
	if err := addonapi.ValidEntities(known); err != nil {
		t.Error(err)
	}
}

func TestTextsWinOverSettings(t *testing.T) {
	v := overlay(map[string]any{"server": "a", "name": "n"}, map[string]string{"server": " b ", "name": " ", "player": "off"})
	if _, ok := v["player"]; ok {
		t.Error("the switch is no setting")
	}
	if v["server"] != "b" || v["name"] != "n" {
		t.Errorf("%v", v)
	}
}
