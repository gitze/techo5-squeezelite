# techo5-squeezelite

Turns an Echo running [TECHO5](https://github.com/HuskerMinion/techo5) into a player of your
[Lyrion Music Server](https://lyrion.org) (formerly Logitech Media Server, "Squeezebox server").

## What it can do

- **Plays your Lyrion music** on the Echo: your library, radio and whatever else your server plays.
- **Plays in sync** with your other Lyrion players.
- **Shows what plays.** Title, artist, album, cover and progress on the Echo's screen (Show and Spot), and in Home
  Assistant's now playing sensors.
- **Play, pause, stop, next and previous** on the screen, with the Echo's buttons, by voice or in Home Assistant control Lyrion.
- **The star on the Echo's screen does not work for Lyrion's music.** TECHO5 shows it for every track and offers no way
  for an add-on to handle it; it answers with a message about a Home Assistant script.
- **One volume.** Change it in Lyrion, with the Echo's buttons, by voice or in Home Assistant: it is the same volume
  everywhere.
- **Voice keeps working.** The wake word is heard during music, and the music gets quieter while the Echo answers.
- **Finds your server by itself.** On a normal home network there is nothing to enter.
- **Controlled from Home Assistant:** turn the player on and off, name it, choose the server.

## What you need

- An Echo with TECHO5: a Dot build **1.0.115** (`dot-v1.0.115`), a Show build **1.6.88** or a Spot build
  **1.4.88**, or newer. Tried on Echo Dot 2, Echo 2, Echo Dot 5 and Echo Show 5 (2nd gen); not tried on Echo Dot 3,
  Echo Input, Echo Show 8, Skylight, ThinkSmart View or Echo Spot.
- A [Lyrion Music Server](https://lyrion.org) on your network, with no password set.

## Install

The add-on is **not in TECHO5's add-on catalog yet**, so for now it is installed by hand. This skips the catalog's signature
and the page that asks for your consent. You need root SSH access to the Echo.

1. Download `techo5-squeezelite.tar.gz` from the newest entry on the
   [releases page](https://github.com/gitze/techo5-squeezelite/releases).
2. Unpack it on the Echo and reboot (`DEVICE` is the Echo's address):

   ```sh
   ssh root@DEVICE 'mkdir -p /data/techo5-addons && tar xzf - -C /data/techo5-addons && reboot' < techo5-squeezelite.tar.gz
   ```

To update, do the same with the new file. To remove it, delete `/data/techo5-addons/techo5-squeezelite` and reboot. Only one
squeezelite add-on may be installed: remove the folder of another one first.

Once it is in the catalog: open `http://DEVICE:8181/setup`, go to **System → Add-ons** and install **Squeezelite**.

## First music

1. Open your server's web page (`http://SERVER:9000`). The Echo is in the list of players, under its own name.
2. Choose it and play something.

The server's apps and Home Assistant's Lyrion integration see it like any other player.

**Several rooms:** in the player's menu on the server, choose **Synchronize** and pick the other players.

## In Home Assistant

The add-on adds these to the Echo's device. Installed from the catalog, they are on its **Playback** page; installed by hand,
they are on the Echo's own page.

| Field | What it does |
|---|---|
| **Player** (switch) | Turns the player off and on; the add-on stays installed. Off: the music stops at once, the player leaves the server, and alarms set on the server do not ring on this Echo. On again: the Echo keeps its volume and stays silent until you play something. The switch keeps its position over a reboot. |
| **Lyrion server** (text) | **Leave it empty** to find the server automatically. Otherwise the server's name or address: `myserver` or `192.168.1.10`. Add a port, `myserver:3483`, only if the server's player port (Slimproto) is not 3483. This is not the web page's port. |
| **Player name** (text) | The name shown in Lyrion, for example `Kitchen`. Empty: the Echo's name. |
| **Connected to** | The address of the server the player is connected to. Empty while it is switched off. |
| **Output delay** | How long sound takes to leave the speaker, in milliseconds. The server is told, to keep rooms in sync. Nothing to set. |
| **Restart player** (button) | Restarts the player, for example if it hangs. Does nothing while it is switched off. |

A new server or name restarts the player: music breaks off briefly.

## On the setup page

`http://DEVICE:8181/setup`, **System → Add-ons**, the add-on's settings:

| Setting | What to enter |
|---|---|
| **Lyrion server** | As in Home Assistant. |
| **Player name** | As in Home Assistant. |
| **Lyrion web port** | Only if the server's web page is not on port 9000. Volume and mute need it. |

A server or name entered in Home Assistant wins. Empty it there, and the setup page's value counts again.

## Good to know

- **Player ID:** the player tells Lyrion the Echo's Wi-Fi MAC address (`wlan0`) as its ID, so Lyrion keeps its
  settings for the Echo across restarts and updates.
- **Volume steps:** the Echo has 30 steps, so Lyrion's volume settles on the nearest one (22 % becomes 23 %, for example).
- **Mute in Lyrion** mutes the music only; the Echo still talks. Changing the volume ends it.
- **Lyrion is not paused** while the Echo needs the speaker for something else, such as a call or other music. What would have
  played meanwhile is skipped ([issue #1](https://github.com/gitze/techo5-squeezelite/issues/1)). With TECHO5's "Music during a
  turn" set to Pause, this goes for voice answers and alarms too.
- **The nightly update waits** while a title shows as playing. An Echo that plays radio around the clock is not updated
  until it stops.
- **Radio** shows no progress bar, and next and previous do nothing there (nor with a playlist of one title).
- **Quiet hours:** with a night volume set on the Echo, Lyrion cannot raise it above that. Not tried on a device.

## If something does not work

| What you see | What to check |
|---|---|
| The player is not in Lyrion's list | Is the **Player** switch on? Are the Echo and the server on the same network? If not, enter the server. A firewall may block it, see [Network](#network). |
| It is listed but silent | The volume on the server and the Echo; mute in Lyrion; whether another add-on is using the speaker. |
| The Echo's buttons do not change Lyrion's volume | The server must have no password (Settings → Security → Password Protection: off). Is the **Lyrion web port** right? |
| The Echo jumps to full volume | In Lyrion: Settings → Player → *this player* → Audio → Volume Control. It must be adjustable, not fixed at 100 %. |
| Rooms are not quite together | In Lyrion: change **Player Audio Delay (ms)** in that player's settings. |

The add-on's card on the setup page shows its last messages, which say what failed.

## Network

It talks to your Lyrion server, and to a radio station or other stream directly if the server tells it to. No telemetry, and it
downloads no code. A firewall between the Echo and the server must allow:

| From → to | Port | For |
|---|---|---|
| Echo → server | TCP 3483 | control |
| Echo → server | TCP 9000, or your web port | music, volume and mute, what plays, the cover, the buttons |
| Echo → server | TCP 9090, or the server's CLI port | hearing that something changed (now playing) |
| Echo → network | UDP 3483 (broadcast) | finding the server, only with no server entered |
| server → Echo | UDP 3484 | the server's answer to that; the add-on has TECHO5 open this port |

## What it may do on the Echo

- It does not run as root, does not use the microphones and draws nothing on the screen itself.
- It asks for six rights: `settings`, `entities` (the fields in Home Assistant), `audio.play` (play music), `volume.set`,
  `device.state` (read the volume and mute) and `nowplaying` (say what plays, and get the play, pause, stop, next and
  previous buttons).
- It stores only what you enter in Home Assistant and the switch's position, under 1 KB. TECHO5 saves the rest.

## For developers

```
Lyrion Music Server ──slimproto, TCP 3483──> squeezelite ──audio.sock──> TECHO5 ──> speaker
        │            <─audio stream, 9000──      │
        ├──── volume and mute, JSON-RPC 9000 ──> add-on ──volume.set / device.state── TECHO5
        └──── title, cover, buttons; CLI 9090 ─> add-on ──nowplaying.set / transport── TECHO5
```

```sh
./build.sh      # Linux, Go, zig 0.17.1 and a static apk (apk-tools-static); the result is in bin/
go test ./...
python3 squeezelite/test-squeezelite.py --addon qemu-arm bin/player
```

- `main.go` starts squeezelite with the settings; `volume.go` keeps the two volumes together; `texts.go` keeps what Home
  Assistant sets.
- `squeezelite/` holds the patches, the build and its test.
- `third_party/echod/` is a copy of TECHO5's add-on API.
- A `vX.Y.Z` tag that matches `addon.json` makes CI build a draft release with `SHA256SUMS` and a build provenance attestation.
  Its files `techo5-squeezelite-arm`, `player` and `addon.json` are for the catalog.

## Credits

- **[squeezelite](https://github.com/ralph-irving/squeezelite)**, the player inside this add-on: written by Adrian Smith,
  maintained by Ralph Irving.
- **[TECHO5](https://github.com/HuskerMinion/techo5)** by HuskerMinion and contributors: the firmware this add-on runs on, and the
  add-on API it uses.

The add-on is MIT licensed, squeezelite GPL-3.0-or-later; see `LICENSE` and `NOTICE`. The license texts of
everything linked into the two binaries are in [`LICENSES/`](LICENSES/), and [`SOURCES.md`](SOURCES.md) lists
each library with its version and where its source is.
