# Changelog

Older versions: see the [releases](https://github.com/gitze/techo5-squeezelite/releases).

## 0.7.0

The Echo shows what Lyrion plays, and its play, pause, stop, next and previous buttons control Lyrion.

### Added

- **Now playing:** title, artist, album, cover (on Echos with a screen) and progress on the screen, and in Home
  Assistant's now playing sensors.
- **Buttons:** play, pause, stop, next and previous, from the screen, the Echo's buttons, voice or Home Assistant.

### Good to know

- Needs TECHO5 Dot `v1.0.115`, Show `v1.6.88` or Spot `v1.4.88`, or newer.
- One new right, `nowplaying`.
- The add-on also connects to the server's CLI port (9090).
- The nightly update of the Echo waits while a title shows as playing.
- The star on the screen does not work for Lyrion's music: TECHO5 shows it for every track.

## 0.6.3

The add-on is smaller: 3.6 MB less to download and store. On the Echo Dot 5 the install needs about 7 MB less free space (98 → 91 MB) once the catalog lists the new size.
Nothing is meant to change in how it plays.

### Changed

- **Add-on program 7.27 → 3.93 MB.** It used Go's full HTTP client (with TLS) only to ask Lyrion for the volume. That is
  now a small plain HTTP/1.0 client. Lyrion answers with Content-Length or chunked; both are tested.
- **Player 1.37 → 1.14 MB.** Built for size (`-Os`) and without unused code.

### Good to know

- The new client does not follow redirects, use a proxy from the environment, or speak HTTPS. Lyrion's web port is plain HTTP, so this only matters if something in front of it redirects or proxies.

## 0.6.2

Playing in sync with other players is much steadier. In a sync group of four Echos at home, Lyrion made 19 corrections
in 5 minutes with 0.6.1. With this version on three of them it made none in 20 minutes.

### Fixed

- **No more needless corrections.** On the Echo Dot 5, Show 5, Show 8 and the first Spot, the position the player told
  Lyrion jumped back and forth by about 5 ms while the music played evenly. Lyrion kept correcting what was not wrong.
- **No more sudden skips of a whole group.** Now and then a player told a position that was up to 128 ms off. Lyrion made
  that player skip, and then all the others after it. Three Echos played for 7 hours with this version, about 25,000
  positions each, and none was off like that.
- **Small corrections arrive as asked.** On the Echo Dot 2, 3 and 4, Echo 2 and 4, Input and Pop, a pause of a few
  milliseconds came out too short or too long, by 8 ms on average. Now it is right to within 1 ms.
- **Radio in step with other players.** MP3 stations played about 11 ms later than on other players, for example
  piCorePlayer, and Lyrion could not see it. That delay is gone.
- **Every start alike.** Where a player lay in a group was partly chance: up to 21 ms from one start to the next, and
  Lyrion could not see it. Now the player tells its position to within about 2 ms, a few seconds after the start.
  With a microphone, four starts on four Echos lay within about 1 ms.
- **In step without setting it by hand.** An Echo's own sound tuning takes time that nobody told Lyrion: about 22 ms on the
  Echo 2, 5 to 7 ms on the Echo Dot 2 and 5 and the Show 5 and 8 (1st gen). Now the player counts it. On other Echos it is
  not known yet, and nothing changes.

### Good to know

- Update all Echos you play in sync. This version starts a little later than 0.6.1 (about 0.04 s), so a group with both
  versions starts further apart. Lyrion puts that right within a few seconds.
- If you set a **Player Audio Delay** in Lyrion to bring an Echo in step, set it back to 0 and listen again.
- **Output delay** in Home Assistant shows 19 to 41 ms more than before. That is correct: the player keeps a little more
  music ready, and counts the Echo's sound tuning.
- With the Echo's sound tuning switched off, the Echo 2 plays about 21 ms early, the others 3 to 4 ms. Set a *Player Audio
  Delay* there if you hear it. With something plugged into the jack the player notices by itself.

### Known issues

- On an Echo Show 5 about 1 position in 20 is still 16 ms off (Dot 5: 1 in 500). With a *Minimum sync adjustment* of
  10 ms Lyrion can correct that now and then. Set it to 20 ms for this player if you hear it.
- Now and then a player starts about 0.3 s late. It is back in step after a few seconds.

### Also

- The license texts of everything in the binaries are now included, in `LICENSES/`.
