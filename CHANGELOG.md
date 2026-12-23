# Changelog

Older versions: see the [releases](https://github.com/gitze/techo5-squeezelite/releases).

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
  Measured with TECHO5's own code on a test computer, not yet with a microphone.

### Good to know

- Update all Echos you play in sync. This version starts a little later than 0.6.1 (about 0.04 s), so a group with both
  versions starts further apart. Lyrion puts that right within a few seconds.
- **Output delay** in Home Assistant shows about 19 ms more than before. That is correct: the player keeps a little more
  music ready.

### Known issues

- On an Echo Show 5 about 1 position in 20 is still 16 ms off (Dot 5: 1 in 500). With a *Minimum sync adjustment* of
  10 ms Lyrion can correct that now and then. Set it to 20 ms for this player if you hear it.
- Now and then a player starts about 0.3 s late. It is back in step after a few seconds.

### Also

- The license texts of everything in the binaries are now included, in `LICENSES/`.
