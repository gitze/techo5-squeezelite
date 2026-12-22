//go:build linux

package main

// What the server is told about the output delay (test build): the device says in audio.state how long
// what it has taken off audio.sock takes to be heard; what waits in the socket comes on top.

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

const (
	rate      = 48000
	frameSize = 4                // 16-bit stereo
	block     = 3072 * frameSize // squeezelite's writes: FRAME_BLOCK in squeezelite-stdout.patch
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
