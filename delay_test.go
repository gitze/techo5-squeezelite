//go:build linux

package main

import (
	"os"
	"testing"
)

func TestDelay(t *testing.T) {
	n, err := socketBytes()
	if err != nil || n < 8192 || n > 1<<17 {
		t.Fatal("socket holds", n, err)
	}
	t.Logf("socket holds %d bytes, %d ms", n, n*1000/(rate*frameSize))
	if delayNanos(0, n) != 0 || delayNanos(192, 19200) != 292_000_000 {
		t.Fatal(delayNanos(0, n), delayNanos(192, 19200))
	}
	f, err := os.CreateTemp(t.TempDir(), "delay")
	if err != nil {
		t.Fatal(err)
	}
	writeDelay(f, 292_000_000)
	writeDelay(f, 0)
	if b, _ := os.ReadFile(f.Name()); string(b) != "00000000000000000000 0\n" {
		t.Fatalf("%q", b)
	}
}

func TestLate(t *testing.T) {
	for _, c := range []struct {
		board    string
		deviceMs int
		jack     bool
		want     int
	}{
		{"cannoli", 229, false, 6},
		{"biscuit", 191, false, 5},
		{"radar", 191, false, 22},
		{"cronos", 165, false, 7},
		{"radar", 191, true, 0},  // headphones and line-out play untuned
		{"radar", 213, false, 0}, // a TECHO5 that counts it itself
		{"radar", 0, false, 0},   // a TECHO5 that says no delay at all
		{"donut", 234, false, 0}, // not known
		{"", 191, false, 0},
	} {
		if got := lateMs(c.board, c.deviceMs, c.jack); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
}

func TestJackPlugged(t *testing.T) {
	f := t.TempDir() + "/state"
	if jackPlugged(f) {
		t.Error("no switch, no jack")
	}
	for s, want := range map[string]bool{"0\n": false, "1\n": true, "2\n": true} {
		os.WriteFile(f, []byte(s), 0o600)
		if jackPlugged(f) != want {
			t.Errorf("%q", s)
		}
	}
}
