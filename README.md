# techo5-squeezelite

A [squeezelite](https://github.com/ralph-irving/squeezelite) add-on for
[TECHO5](https://github.com/HuskerMinion/techo5). It turns a TECHO5 device into a player of your
[Lyrion Music Server](https://lyrion.org) (formerly Logitech Media Server, "Squeezebox server"), which can
play in sync with your other players.

**Status: not in the add-on catalog yet.** Version 0.6.0 runs on TECHO5 **1.0.107** (`dot-v1.0.107`) or newer,
[installed by hand](#install-by-hand): its text fields in Home Assistant need it. Versions 0.3.x run on
**1.0.103** or newer, the first release with both `audio.play` and `volume.set`.

- [How it works](#how-it-works)
- [What you need](#what-you-need)
- [Set up Lyrion](#set-up-lyrion)
- [Install](#install-from-the-setup-page)
- [Set up the add-on](#set-up-the-add-on)
- [Use it](#use-it)
- [If something does not work](#if-something-does-not-work)
- [Known limits](#known-limits)
- [What it uses: network, storage, rights](#what-it-uses-network-storage-rights)
- [Build](#build)

## How it works

```
Lyrion Music Server ──slimproto, TCP 3483──> squeezelite ──audio.sock──> TECHO5 ──> speaker
        │            <─audio stream, 9000──      │
        └──── volume and mute, JSON-RPC 9000 ──> add-on ──volume.set / device.state── TECHO5
```

- The add-on's program starts `squeezelite` with your settings and starts it again if you change them.
- **Music.** The server tells the player what to play; `squeezelite` fetches the stream, decodes it and hands
  48 kHz audio to TECHO5. It holds the speaker only while something plays.
- **One volume.** The server's volume and the device's are the same value, whichever side changes it: the
  server's slider, the device's buttons, its screen, Home Assistant or voice. The device has 30 steps, so the
  value settles on the nearest one (22 % on the server becomes 23 %, for example).
- **Mute** in Lyrion mutes the music only; the device still talks. Changing the volume on either side ends it.
- The voice assistant keeps working: the wake word is heard during music, and the music is turned down while
  it answers.

## What you need

- A TECHO5 **Dot** build (Echo Dot 2, Echo 2, Echo Dot 5), 1.0.103 or newer. Not tried on other devices.
- A Lyrion Music Server on your network. See [lyrion.org](https://lyrion.org) for installing it.

## Set up Lyrion

A fresh Lyrion server works as it is. Check these if you changed its settings:

| Where in the server's web page (`http://SERVER:9000`) | Setting |
|---|---|
| Settings → Security → Password Protection | **Off.** With a password, volume changes made on the device do not reach the server. |
| Settings → Web Server Port Number | 9000, or enter your port as **Lyrion web port** in the add-on's settings. Volume and mute use it. |
| Settings → Player → *this player* → Audio → Volume Control | Leave the volume **adjustable**. Do not fix it at 100 %: the device follows the server's volume and can jump to full. |

A firewall between the device and the server must let the device reach **TCP 3483**, **TCP 9000** (or your web port) and, to find
the server by itself, **UDP 3483** (broadcast, same network only). The server's answer comes back to **UDP 3484** on
the device; the add-on has TECHO5's firewall open that port.

## Install from the setup page

Once the add-on is in the catalog: open `http://DEVICE:8181/setup` (`DEVICE` is the device's address), go to
**System → Add-ons**, and install **Squeezelite**. The page shows what it asks for before you agree.

## Install by hand

For now. This skips the catalog's signature and consent card. You need root SSH access to the device.

1. Download `techo5-squeezelite.tar.gz` from the
   newest entry on the [releases page](https://github.com/gitze/techo5-squeezelite/releases).
2. Unpack it on the device and reboot:

   ```sh
   ssh root@DEVICE 'mkdir -p /data/techo5-addons && tar xzf - -C /data/techo5-addons && reboot' < techo5-squeezelite.tar.gz
   ```

Only one squeezelite add-on may be installed: remove the folder of an older one from `/data/techo5-addons`
before the reboot. To remove this one, delete `/data/techo5-addons/techo5-squeezelite` and reboot.

The other files of a release (`techo5-squeezelite-arm`, `player`, `addon.json`) are what the catalog will
download; you don't need them for this.

## Set up the add-on

On the setup page, **System → Add-ons**, open the add-on's settings:

| Setting | What to enter |
|---|---|
| **Lyrion server** | The server's address, for example `192.168.1.10`; add `:port` only if Slimproto is not on 3483. Left empty, the player searches the same network for one. |
| **Lyrion web port** | Only if the server's web page is not on 9000. |
| **Player name** | How the player is listed on the server, for example `Kitchen`. Empty: the device's name; on a TECHO5 that does not tell add-ons its name ([issue #979](https://github.com/HuskerMinion/techo5/issues/979)), `TECHO5` plus the end of the Wi-Fi MAC address. |

Saving restarts the player; no reboot is needed.

Home Assistant shows **Lyrion server** and **Player name** too, with the device's other entities. A text entered
there wins over the setup page; emptied, the setup page's value counts again. Also there: the server the player
is connected to, the output delay, and a button that restarts the player.

The **Player** switch there turns the player off and on while the add-on stays installed. Off, it stops at once
and leaves the server, which is told that it is off; an alarm set on the server does not ring on this device. The
switch keeps its position over a reboot. Back on, the device keeps its own volume and music does not go on by
itself: play something, or turn the player on at the server.

## Use it

1. Open the server's web page (`http://SERVER:9000`). The new player is in the list of players.
2. Choose it, then play something.
3. **Play in several rooms:** in the player's menu, choose **Synchronize** and pick the other players. If one of
   them is audibly ahead or behind, change **Player Audio Delay (ms)** in that player's settings until they
   are together.

The server's apps (and Home Assistant's Lyrion/Squeezebox integration) see it as any other player.

## If something does not work

| What you see | Check |
|---|---|
| The player is not listed | The server address in the settings; a firewall on TCP 3483; with no address set, that device and server are on the same network. |
| It is listed but stays silent | The volume on the server or device; that Lyrion's mute is off; that no other add-on holds the speaker. |
| The server's volume works, the device's buttons do not reach the server | The web port (9000 unless set); no password. With no server address set, the add-on uses the one the player found. |
| The device goes to full volume | Volume Control of this player is fixed at 100 % (see [Set up Lyrion](#set-up-lyrion)). |
| Rooms echo when synchronized | **Player Audio Delay (ms)**, see [Use it](#use-it). |

The add-on's card on the setup page shows the last lines it printed, which name what failed (the server not
answering, `volume.set` refused).

## Known limits

- The server's web interface must have no password.
- The player does not report its output delay to the server, so synchronized rooms may need the delay set by
  hand.
- In the device's quiet hours a raise stops at the night volume and the server is told that value; not tried
  on a device.

## What it uses: network, storage, rights

- **Network:** only your Lyrion server (TCP 3483, the web port, UDP 3483 broadcast to find it), and the address
  of a stream if the server tells the player to fetch it directly (internet radio, for example). It opens one
  port, UDP 3484, for the server's answer to that broadcast; it sends no telemetry and downloads no code.
- **Storage:** it writes nothing of its own to flash. TECHO5 saves the two settings, and the device's volume
  when it changes; the add-on sets the volume only when it differs.
- **Rights:** no root. It asks for `settings`, `audio.play`, `volume.set` and `device.state`.

## Build

```sh
./build.sh
```

Needs Linux, Go, zig 0.17.1 and a static apk (`apk-tools-static`). The result is in `bin/`.

```sh
go test ./...
python3 squeezelite/test-squeezelite.py --addon qemu-arm bin/player
```

A `vX.Y.Z` tag that matches `addon.json` makes CI build a draft release with `SHA256SUMS` and, for the public
repository, a build provenance attestation.

- `main.go` starts squeezelite with the settings; `volume.go` keeps the two volumes together.
- `squeezelite/` holds the patches (output to TECHO5's audio socket, mute by signal), the build and its test.
- `third_party/echod/` holds the TECHO5 add-on API as of the two changes above plus the device name (#979); it goes away once they are
  released.

Licenses: see `LICENSE` and `NOTICE`.
