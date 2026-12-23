//go:build linux

package main

// What the server is told about the output delay (test build): the device says in audio.state how long
// what it has taken off audio.sock takes to be heard; what waits in the socket comes on top.

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	rate      = 48000
	frameSize = 4                // 16-bit stereo
	block     = 3028 * frameSize // squeezelite's writes: FRAME_BLOCK in squeezelite-stdout.patch
)

// socketBytes is how much a connection like squeezelite's to audio.sock holds while nobody reads: the
// kernel's own answer, so it need not be guessed for each device. squeezelite-stdout.patch sets the size.
func socketBytes() (int, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return 0, err
	}
	defer unix.Close(fds[0])
	defer unix.Close(fds[1])
	if err := unix.SetsockoptInt(fds[0], unix.SOL_SOCKET, unix.SO_SNDBUF, 16384); err != nil {
		return 0, err
	}
	buf, total := make([]byte, block), 0
	for total < 1<<20 {
		n, err := unix.Write(fds[0], buf)
		if err == unix.EAGAIN {
			return total, nil
		}
		if err != nil {
			return 0, err
		}
		total += n
	}
	return 0, fmt.Errorf("the socket never filled")
}

// writeDelay says the delay in squeezelite's delay file: nanoseconds pending, as of no particular time (0),
// so it does not count down. One write of one length, so a reader never sees half of it.
func writeDelay(f *os.File, ns int64) error {
	_, err := f.WriteAt(fmt.Appendf(nil, "%020d 0\n", ns), 0)
	return err
}

// delayNanos is the whole delay for a device's delay_ms; 0, a device that does not say, stays 0.
func delayNanos(deviceMs, socket int) int64 {
	if deviceMs <= 0 {
		return 0
	}
	return int64(deviceMs)*1_000_000 + int64(socket)*1_000_000_000/(rate*frameSize)
}

// late is how much longer than its delay_ms a board takes to be heard, in ms: its driver tuning (biscuit,
// cronos 4, radar 21, cannoli 3), the converter (1), the resampler (cannoli 0.5), what delay_ms rounds off
// and what is left of the block size. It is the same at every volume. device is the delay_ms that lacks
// it: a TECHO5 that counts it itself says another, and nothing is added.
// The tuning files themselves are in a folder only root may open.
// shortcut: with the driver tuning switched off this is too much by its share, which no add-on is told;
// goes when TECHO5's delay_ms holds it all.
var late = map[string]struct{ device, ms int }{
	"biscuit":  {191, 5},  // Echo Dot 2
	"radar":    {191, 22}, // Echo 2
	"cannoli":  {229, 6},  // Echo Dot 5
	"cronos":   {165, 7},  // Echo Show 5 (2nd gen)
	"checkers": {165, 7},  // Echo Show 5 (1st gen), as cronos by TECHO5's source; its files were not seen
	"crown":    {165, 7},  // Echo Show 8 (1st gen), the same
}

// jackState is 1 or 2 while something is plugged into the Echo's jack; a board without one has no such file.
const jackState = "/sys/class/switch/h2w/state"

func jackPlugged(file string) bool {
	b, err := os.ReadFile(file)
	return err == nil && strings.TrimSpace(string(b)) != "0"
}

// lateMs is what to add to the device's delay_ms; the jack plays without the tuning.
func lateMs(board string, deviceMs int, jack bool) int {
	if l := late[board]; !jack && l.device == deviceMs {
		return l.ms
	}
	return 0
}
