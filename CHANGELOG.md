# Changelog

Older versions: see the [releases](https://github.com/gitze/techo5-squeezelite/releases).

## 0.6.2 (not released yet)

Playing in sync with other players is much steadier. In a sync group of four Echos at home, Lyrion made 19 corrections
in 5 minutes with 0.6.1. With this version on three of them it made none in 20 minutes.

### Fixed

- **No more needless corrections.** On the Echo Dot 5, Show 5, Show 8 and the first Spot, the position the player told
  Lyrion jumped back and forth by about 5 ms while the music played evenly. Lyrion kept correcting what was not wrong.
- **No more sudden skips of a whole group.** Now and then a player told a position that was up to 128 ms off. Lyrion made
  that player skip, and then all the others after it.
- **Small corrections arrive as asked.** On the Echo Dot 2, 3 and 4, Echo 2 and 4, Input and Pop, a pause of a few
  milliseconds came out too short or too long, by 8 ms on average. Now it is right to within 1 ms.

### Good to know

- Update all Echos you play in sync. This version starts a little later than 0.6.1 (about 0.04 s), so a group with both
  versions starts further apart. Lyrion puts that right within a few seconds.
- **Output delay** in Home Assistant shows about 22 ms more than before. That is correct: the player keeps a little more
  music ready.

### Also

- The license texts of everything in the binaries are now included, in `LICENSES/`.
