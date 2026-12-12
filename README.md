# techo5-squeezelite

A [squeezelite](https://github.com/ralph-irving/squeezelite) add-on for
[TECHO5](https://github.com/HuskerMinion/techo5): a TECHO5 Dot (Echo 2, Echo Dot) shows up as a player in
[Lyrion Music Server](https://lyrion.org) and plays in sync with other players.

**Status: not installable from the add-on catalog yet.** It needs two add-on capabilities that are not in a
TECHO5 release: `audio.play` ([PR #963](https://github.com/HuskerMinion/techo5/pull/963)) and `volume.set`
([issue #965](https://github.com/HuskerMinion/techo5/issues/965)). Until then it runs only on a TECHO5 build
that has both.

## What it does

- **Music.** squeezelite takes the stream from the server and hands the audio to TECHO5. It holds the
  speaker only while something plays.
- **One volume.** Lyrion's volume and the device's are the same value, whichever side changes it (the device
  has 30 steps, so the value settles on the nearest one).
- **Mute** in Lyrion mutes the music only; the device still talks.

## Settings

| Setting | Meaning |
|---|---|
| Lyrion server | Address of the server. Set it: empty, squeezelite searches the network, but the volume then only goes from server to device. |
| Player name | Empty: the device's name, as its Home Assistant API announces it (`Echo dot2a` becomes `echo dot2a`). If that cannot be read: `TECHO5` plus the end of the Wi-Fi MAC address. |

Limits: the server's web port must be 9000, without a password.

## Build

```sh
./build.sh
```

Needs Linux, Go, zig 0.17.1 and a static apk (`apk-tools-static`). The result is in `bin/`.

```sh
python3 squeezelite/test-squeezelite.py --addon qemu-arm bin/player
```

## Install by hand

```sh
python3 tools/pack.py addon.tar.gz SERVER NAME
```

Copy `addon.tar.gz` to the device, unpack it as root into `/data/techo5-addons` and reboot. This skips the
catalog's signature and consent card.

## Source layout

- `main.go` starts squeezelite with the settings; `volume.go` keeps the two volumes together.
- `squeezelite/` holds the patches (output to TECHO5's audio socket, mute by signal), the build and its test.
- `third_party/echod/` holds the TECHO5 add-on API as of the two changes above; it goes away once they are released.

Licenses: see `LICENSE` and `NOTICE`.
