#!/usr/bin/env python3
"""test-squeezelite.py BINARY — check the patched squeezelite against a stand-in Slimproto server.

Needs ffmpeg for the test files, and qemu-arm to run the ARM build on another machine
(python3 test-squeezelite.py qemu-arm bin/techo5-squeezelite-arm). Checks what the daemon relies on:
nothing written while stopped or paused, audio resampled to 44.1 kHz, and the delay file counted
in the elapsed time the server is told.

--addon first checks the TECHO5 add-on's way instead: 48 kHz into audio.sock beside TECHO5_ADDON_API,
connected only while something plays.
"""
import array, http.server, os, socket, struct, subprocess, sys, tempfile, threading, time

cmd = sys.argv[1:]
addon = cmd[:1] == ['--addon']
if addon:
    cmd = cmd[1:]
RATE = 48000 if addon else 44100
tmp = tempfile.mkdtemp()
SECONDS = 4
# flac and mp3 at rates squeezelite has to resample, and one it need not.
FILES = {'f': ('a.flac', 48000), 'm': ('a.mp3', 22050), 'o': ('a.ogg', 44100)}
for name, rate in FILES.values():
    subprocess.run(['ffmpeg', '-loglevel', 'error', '-f', 'lavfi', '-i', 'sine=frequency=1000:sample_rate=%d:duration=%d' % (rate, SECONDS),
                    '-ac', '2', os.path.join(tmp, name)], check=True)


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a): pass


web = http.server.ThreadingHTTPServer(('127.0.0.1', 0), lambda *a: Quiet(*a, directory=tmp))
threading.Thread(target=web.serve_forever, daemon=True).start()

slim = socket.create_server(('127.0.0.1', 0))
delay = os.path.join(tmp, 'delay')
env = dict(os.environ, SQUEEZELITE_DELAY_FILE=delay)
if addon:
    del env['SQUEEZELITE_DELAY_FILE']
    env['TECHO5_ADDON_API'] = os.path.join(tmp, 'api.sock')
    audio = socket.socket(socket.AF_UNIX)
    audio.bind(os.path.join(tmp, 'audio.sock'))
    audio.listen()
proc = subprocess.Popen(cmd + ['-o', '-', '-a', '16', '-r', '%d-%d' % (RATE, RATE), '-R', '-s', '127.0.0.1:%d' % slim.getsockname()[1],
                              '-n', 'test', '-m', '02:00:00:00:00:01'],
                        stdout=subprocess.PIPE, stderr=subprocess.PIPE if addon else None, env=env)
got = bytearray()
errs = []  # the add-on's standard error: the server's volume, as "techo5-volume LEFT RIGHT"
if addon:
    threading.Thread(target=lambda: errs.extend(proc.stderr), daemon=True).start()
live = [0, 0]  # connections made, connections open


def audio_from_connections():
    while True:
        c, _ = audio.accept()
        live[0] += 1
        live[1] += 1
        with c:
            while b := c.recv(4096):
                yield b
        live[1] -= 1


def audio_from_stdout():
    while b := os.read(proc.stdout.fileno(), 4096):
        yield b


def play_at_real_time():
    start, n = None, 0
    for b in audio_from_connections() if addon else audio_from_stdout():
        got.extend(b)
        if start is None or time.time() - start > n / (RATE * 4) + 0.2:
            start, n = time.time(), 0
        n += len(b)
        time.sleep(max(0, start + n / (RATE * 4) - time.time()))


threading.Thread(target=play_at_real_time, daemon=True).start()
slim.settimeout(20)
conn, _ = slim.accept()
stats = []


def read_exact(n):
    b = b''
    while len(b) < n:
        c = conn.recv(n - len(b))
        if not c:
            raise EOFError
        b += c
    return b


def listen():
    try:
        while True:
            op, n = struct.unpack('>4sI', read_exact(8))
            body = read_exact(n)
            if op == b'STAT':
                stats.append((body[:4], struct.unpack('>I', body[43:47])[0]))
    except (EOFError, OSError):
        pass


threading.Thread(target=listen, daemon=True).start()


def send(op, body):
    conn.sendall(struct.pack('>H', len(op) + len(body)) + op + body)


def strm(command, fmt='m', gain=0, header=b''):
    send(b'strm', struct.pack('>ccc4c7BIH4s', command, b'1', fmt.encode(), b'?', b'?', b'?', b'?',
                              20, 0, 0, b'0'[0], 0, 0, 0, gain, web.server_port, socket.inet_aton('127.0.0.1')) + header)


def volume(level):
    send(b'audg', struct.pack('>IIBBII', 0, 0, 1, 255, level, level))


def elapsed():
    before = len(stats)
    strm(b't')
    for _ in range(100):
        for event, ms in stats[before:]:
            if event == b'STMt':
                return ms
        time.sleep(0.02)
    raise AssertionError('no status')


def check(ok, what):
    print(('ok   ' if ok else 'FAIL ') + what)
    if not ok:
        proc.kill()
        sys.exit(1)


try:
    time.sleep(1.5)
    check(len(got) == 0, 'nothing written before anything plays (%d bytes)' % len(got))
    volume(0x4000 if addon else 0x10000)  # an add-on is told the volume and plays at full scale
    if addon:
        time.sleep(0.5)
        check(b'techo5-volume 16384 16384\n' in errs, 'the server\'s volume goes to the add-on on stderr')
        check(b'techo5-server 127.0.0.1\n' in errs, 'the server\'s address goes to the add-on on stderr')
    for fmt, (name, rate) in FILES.items():
        strm(b'q')
        time.sleep(1)
        got.clear()
        strm(b's', fmt, header=('GET /%s HTTP/1.0\r\n\r\n' % name).encode())
        time.sleep(SECONDS + 2)
        s = array.array('h', bytes(got[:len(got) // 4 * 4]))[0::2]
        loud = [i for i, v in enumerate(s) if abs(v) > 1000]
        check(bool(loud), '%s %d Hz plays' % (name, rate))
        tone = s[loud[0]:loud[-1]]
        if addon:
            check(max(tone) > 1500, '%s plays at full scale whatever the server\'s volume (peak %d)' % (name, max(tone)))
        seconds = len(tone) / RATE
        hz = sum(1 for a, b in zip(tone, tone[1:]) if a < 0 <= b) / seconds
        check(abs(seconds - SECONDS) < 0.2 and abs(hz - 1000) < 5, '%s comes out at %d Hz: %.2f s, %.0f Hz' % (name, RATE, seconds, hz))
        n = len(got)
        time.sleep(1)
        check(len(got) == n, '%s: quiet once the track has ended' % name)
        if addon:
            check(live[1] == 0, '%s: the speaker is given back (%d connections made)' % (name, live[0]))

    strm(b'q')
    time.sleep(0.5)
    strm(b's', 'f', header=b'GET /a.flac HTTP/1.0\r\n\r\n')
    time.sleep(2)
    if not addon:
        plain = elapsed()
        with open(delay, 'w') as f:  # one second still to be heard, as of a moment from now
            f.write('%d %d\n' % (1_000_000_000, time.time_ns() + 500_000_000))
        time.sleep(0.15)
        with open(delay, 'w') as f:
            f.write('%d %d\n' % (1_000_000_000, time.time_ns()))
        delayed = elapsed()
        check(plain > 1000 and delayed < plain - 400, 'the delay file counts: %d ms, then %d ms' % (plain, delayed))
    strm(b'p')
    time.sleep(1)
    n = len(got)
    time.sleep(1)
    check(len(got) == n, 'paused: nothing written')
    strm(b'u')
    time.sleep(1)
    check(len(got) > n, 'unpaused: plays on')
finally:
    proc.kill()
