#!/usr/bin/env python3
"""test-squeezelite.py BINARY — check the patched squeezelite against a stand-in Slimproto server.

Needs ffmpeg for the test files, and qemu-arm to run the ARM build on another machine
(python3 test-squeezelite.py qemu-arm bin/techo5-squeezelite-arm). Checks what the daemon relies on:
nothing written while stopped or paused, audio resampled to 44.1 kHz, and the delay file counted
in the elapsed time the server is told.

--addon first checks the TECHO5 add-on's way instead: 48 kHz into audio.sock beside TECHO5_ADDON_API,
connected only while something plays.
"""
import array, http.server, os, socket, statistics, struct, subprocess, sys, tempfile, threading, time

cmd = sys.argv[1:]
addon = cmd[:1] == ['--addon']
if addon:
    cmd = cmd[1:]
RATE = 48000 if addon else 44100
CARD = 768  # frames an Echo Show's or an Echo Dot 5's sound card takes at a time; the others take 1024
tmp = tempfile.mkdtemp()
SECONDS = 4
# flac and mp3 at rates squeezelite has to resample, and one it need not.
FILES = {'f': ('a.flac', 48000), 'm': ('a.mp3', 22050), 'o': ('a.ogg', 44100)}
for name, rate, seconds in [(*f, SECONDS) for f in FILES.values()] + [('long.flac', 48000, 30)]:
    subprocess.run(['ffmpeg', '-loglevel', 'error', '-f', 'lavfi', '-i', 'sine=frequency=1000:sample_rate=%d:duration=%d' % (rate, seconds),
                    '-ac', '2', os.path.join(tmp, name)], check=True)
# A pulse at PULSE s in an MP3: without a tag, as a station sends it, and with a tag that has the number of frames but not
# the encoder's delay. The encoder puts it 576 samples later, and the player must add none of its own (mad.c adds none).
PULSE = 0.5
for name, xing in ('bare.mp3', '0'), ('tag.mp3', '1'):
    subprocess.run(['ffmpeg', '-loglevel', 'error', '-f', 'lavfi', '-i', 'aevalsrc=0.8*exp(-pow((t-%g)*4000\\,2)):s=%d:d=2' % (PULSE, RATE),
                    '-ac', '2', '-b:a', '128k', '-id3v2_version', '0', '-write_xing', xing, os.path.join(tmp, name)], check=True)
with open(os.path.join(tmp, 'tag.mp3'), 'r+b') as f:
    b = f.read(400)
    at = next(b.index(t) for t in (b'Info', b'Xing') if t in b)
    assert b[at + 7] == 15, 'a tag with all its fields'
    f.seek(at + 120)  # past the tag's own fields: the encoder's name and delays
    f.write(bytes(36))


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a): pass


web = http.server.ThreadingHTTPServer(('127.0.0.1', 0), lambda *a: Quiet(*a, directory=tmp))
threading.Thread(target=web.serve_forever, daemon=True).start()

slim = socket.create_server(('127.0.0.1', 0))
delay = os.path.join(tmp, 'delay')
env = dict(os.environ, SQUEEZELITE_DELAY_FILE=delay)
if addon:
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
skew = 0  # frames of a period the card is into when a connection's audio reaches it: another one at each start
taken = []  # when the card took audio, on the player's clock in ms, and how many frames it had by then


def audio_from_connections():
    while True:
        c, _ = audio.accept()
        live[0] += 1
        live[1] += 1
        with c:
            n = skew or CARD
            while b := c.recv(n * 4, socket.MSG_WAITALL):
                n = CARD
                taken.append((time.monotonic() * 1000, (len(got) + len(b)) // 4))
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
stats = []  # event, elapsed ms, the player's clock in ms when it said so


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
                stats.append((body[:4], struct.unpack('>I', body[43:47])[0], struct.unpack('>I', body[25:29])[0]))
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
        for event, ms, _ in stats[before:]:
            if event == b'STMt':
                return ms
        time.sleep(0.02)
    raise AssertionError('no status')


def offsets(seconds):
    """How far the elapsed time the server is told runs from the player's clock, in ms, sorted."""
    before = len(stats)
    end = time.time() + seconds
    while time.time() < end:
        strm(b't')
        time.sleep(0.037)
    return sorted(ms - at for event, ms, at in stats[before:] if event == b'STMt')


def position(seconds=3):
    """The middle of the offsets, and how far they step."""
    off = offsets(seconds)
    return statistics.median(off), off[len(off) * 9 // 10] - off[len(off) // 10]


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

    for name in 'bare.mp3', 'tag.mp3':
        strm(b'q')
        time.sleep(0.5)
        got.clear()
        strm(b's', 'm', header=('GET /%s HTTP/1.0\r\n\r\n' % name).encode())
        time.sleep(3)
        s = array.array('h', bytes(got[:len(got) // 4 * 4]))[0::2]
        late = max(range(len(s)), key=lambda i: s[i]) - round(PULSE * RATE)
        check(abs(late - 576) < 5, '%s: a pulse comes %d samples late, 576 of them the encoder\'s' % (name, late))
    strm(b'q')
    time.sleep(0.5)

    if addon:
        strm(b's', 'f', header=b'GET /long.flac HTTP/1.0\r\n\r\n')
        time.sleep(3)
        at, steps = position()
        check(steps < 4, 'the elapsed time runs evenly on a card that takes %d frames at a time (steps of %.1f ms)' % (CARD, steps))
        off = offsets(8)
        wrong = [round(ms - at) for ms in off if abs(ms - at) > 20]
        check(not wrong, 'none of %d elapsed times is far off (off by %s ms)' % (len(off), wrong[:8]))
        for ms in (10, 5, 7):  # what the server sends to bring a player back in step
            strm(b'p', gain=ms)
            time.sleep(1)
            now, _ = position(1.5)
            check(abs(at - now - ms) < 3, 'a pause of %d ms moves the elapsed time by %.1f ms' % (ms, at - now))
            at = now
        # The card takes audio in periods, and where in one a stream begins is chance. The elapsed time must not show it.
        off = []
        for skew in 0, CARD // 4, CARD // 2, CARD * 3 // 4:
            strm(b'q')
            time.sleep(1)
            got.clear()
            strm(b's', 'f', header=b'GET /long.flac HTTP/1.0\r\n\r\n')
            time.sleep(5)
            taken.clear()
            told, _ = position(1)
            first = next(i for i, v in enumerate(array.array('h', bytes(got[:RATE * 4]))[0::2]) if v)
            off.append(told - statistics.median((n - first) * 1000 / RATE - ms for ms, n in taken[:]))
        check(max(off) - min(off) < 4, 'told and heard differ by the same at every start: %s ms' % ', '.join('%.1f' % o for o in off))
        strm(b'p')
        time.sleep(1)
        got.clear()
        elapsed()
        began = time.time()
        strm(b'u', gain=stats[-1][2] + 300)  # start at that time on the player's clock
        while not any(got) and time.time() < began + 5:
            time.sleep(0.005)
        late = (time.time() - began) * 1000 - 300
        check(0 <= late < 250, 'a start at a set time is heard %d ms after it' % late)

    strm(b'q')
    time.sleep(0.5)
    strm(b's', 'f', header=b'GET /a.flac HTTP/1.0\r\n\r\n')
    time.sleep(2)
    plain = elapsed()
    with open(delay, 'w') as f:  # one second still to be heard, as of a moment from now
        f.write('%d %d\n' % (1_000_000_000, time.time_ns() + 500_000_000))
    time.sleep(0.3)  # squeezelite looks at it with each lot it writes, up to 0.2 s apart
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
