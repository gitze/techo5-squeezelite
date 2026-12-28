# Sources

Where the source of everything inside the two release binaries comes from. The license texts are in
[`LICENSES/`](LICENSES/). Versions and checksums are pinned in
[`squeezelite/build-squeezelite.sh`](squeezelite/build-squeezelite.sh), [`go.mod`](go.mod) and
[`.github/workflows/build.yml`](.github/workflows/build.yml).

## `player` (squeezelite, armv7, static)

| Component | Version | License | Source |
|---|---|---|---|
| squeezelite | commit `b02a9ac77794c9914fa2b70caa98010e9f23cc2d` | GPL-3.0-or-later | https://github.com/ralph-irving/squeezelite/archive/b02a9ac77794c9914fa2b70caa98010e9f23cc2d.tar.gz |
| patches to squeezelite | this repository | GPL-3.0-or-later | [`squeezelite/*.patch`](squeezelite/), applied by `build-squeezelite.sh` |
| FLAC (libFLAC only) | 1.5.0, built from source | BSD-3-Clause | https://github.com/xiph/flac/releases/download/1.5.0/flac-1.5.0.tar.xz |
| mpg123 (libmpg123 only) | 1.34.1, built from source | LGPL-2.1 | https://www.mpg123.de/download/mpg123-1.34.1.tar.bz2 |
| faad2 | Alpine `faad2-static` 2.11.2-r0 | GPL-2.0-or-later | https://github.com/knik0/faad2, Alpine aports `community/faad2` |
| soxr | Alpine `soxr-static` 0.1.3-r7 | LGPL-2.1-or-later | https://sourceforge.net/projects/soxr/, Alpine aports `community/soxr` |
| libogg | Alpine `libogg-static` 1.3.6-r0 | BSD-3-Clause | https://xiph.org/ogg/, Alpine aports `main/libogg` |
| libvorbis | Alpine `libvorbis-static` 1.3.7-r2 | BSD-3-Clause | https://xiph.org/vorbis/, Alpine aports `main/libvorbis` |
| libgomp (from gcc) | Alpine `gcc` 15.2.0-r5 | GPL-3.0-or-later with the GCC Runtime Library Exception 3.1 | https://gcc.gnu.org, Alpine aports `main/gcc` |
| musl (C library) | linked by zig 0.17.1; Alpine `musl-dev` 1.2.6-r3 supplies the headers | MIT | https://musl.libc.org/, https://ziglang.org/download/0.17.1/ |

The Alpine packages come from Alpine Linux v3.24 (armv7), installed into the 3.24.2 minirootfs. Their sources
and build recipes are at https://gitlab.alpinelinux.org/alpine/aports (branch `3.24-stable`), and the source
tarballs Alpine used are at https://dl-cdn.alpinelinux.org/alpine/v3.24/.

soxr needs libgomp (OpenMP), which is why gcc is installed. The compiler is `zig cc` 0.17.1; the binary has no
dynamic dependencies.

## `techo5-squeezelite-arm` (the add-on, Go, static)

| Component | Version | License | Source |
|---|---|---|---|
| the add-on | this repository | MIT | this repository |
| TECHO5 echod (add-on API) | vendored in `third_party/echod` (release `v1.6.90`) | MIT | https://github.com/HuskerMinion/techo5 |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | https://go.googlesource.com/sys |
| Go standard library | Go 1.27 | BSD-3-Clause | https://go.dev/dl/ |
