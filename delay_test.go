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
