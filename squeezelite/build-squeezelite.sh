#!/bin/bash
# build-squeezelite.sh [-o DIR] — cross-compile the patched squeezelite for the devices (armv7, musl), static,
# as DIR/player (bin/ by default). Needs zig 0.17.1 (ZIG on PATH or under ~/zig) and a static apk
# (apk-tools-static; APK=/path/to/apk.static).
#
# FLAC and mpg123 are built from source: Alpine's libFLAC.a holds only GCC's LTO bytecode, which zig cannot
# link, and it has no static mpg123. gcc is installed for libgomp.a, which Alpine's soxr needs.
#
# squeezelite is GPL-3.0-or-later. Linked in statically: FLAC, Ogg and Vorbis (BSD), FAAD2 (GPL-2.0-or-later),
# soxr and mpg123 (LGPL-2.1). No Opus, ALAC or TLS: the server transcodes or proxies those for a player that
# says it cannot take them.
#
# squeezelite-server.patch (says the server it reached, for the add-on), squeezelite-stdout.patch and
# squeezelite-mute.patch (SIGUSR1 mutes the music, SIGUSR2 plays again), beside this script: with -o - it writes nothing while stopped, paused or
# buffering, rather than silence for ever, and counts what is still to be heard (SQUEEZELITE_DELAY_FILE),
# for the server's multiroom sync. squeezelite-mpg123.patch cuts the MP3 decoder's delay from the start, as
# squeezelite does with libmad. NO_ALSA leaves out sound card output, which Alpine has no static
# library for and the daemon does not use.
#
# As a TECHO5 add-on (TECHO5_ADDON_API set) the same output goes to the add-on audio socket (audio.play).
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
APK=${APK:-$(command -v apk.static || echo "$HOME/apk/apk.static")}
WORK=${WORK:-$HOME/squeezelite-build}
J=${J:-$(nproc)}
OUT=$HERE/../bin
SL_COMMIT=b02a9ac77794c9914fa2b70caa98010e9f23cc2d
SL_SHA256=aaba1edae29a5ac2722fd71945aaa97d4406b424d4e710a6eaae0e99ef7c3f33
FLAC_VERSION=1.5.0
FLAC_SHA256=f2c1c76592a82ffff8413ba3c4a1299b6c7ab06c734dee03fd88630485c2b920
ALPINE_VERSION=3.24.2
ALPINE_SHA256=5552f1ef2398cee46ef2cf733f8f1258f39a77ad065dfd47282fc0df9fe1976c
MPG_VERSION=1.34.1
MPG_SHA256=e96ff1978a60511fa2e23c06bcd056d81f57e2a11de7d3dcbbaca71975fcb0ad
DEV_PACKAGES="musl-dev linux-headers gcc libogg-dev libogg-static libvorbis-dev libvorbis-static faad2-dev faad2-static soxr-dev soxr-static"
while [ $# -gt 0 ]; do
	case "$1" in
	-o) OUT=$2; shift 2;;
	*) echo "unknown argument: $1" >&2; exit 1;;
	esac
done

command -v zig >/dev/null || for z in "$HOME"/zig/zig-*/; do [ -x "$z/zig" ] && PATH="$z:$PATH"; done
command -v zig >/dev/null || { echo "zig is not on PATH" >&2; exit 1; }

SYS=$WORK/sysroot
mkdir -p "$WORK/dl" "$WORK/bin"
fetch() { # name url sha256
	local f=$WORK/dl/$1
	[ -f "$f" ] || { curl -fsSL -A "techo5 build-squeezelite.sh" -o "$f.part" "$2" && mv "$f.part" "$f"; }
	echo "$3  $f" | sha256sum -c - || { echo "$1 is not the one this script was written for" >&2; exit 1; }
}
if [ "${ROOTS:-}" = fresh ] || [ ! -e "$SYS/usr/lib/libsoxr.a" ] || [ ! -e "$SYS/usr/lib/libgomp.a" ]; then
	echo "== making the Alpine armv7 root at $SYS"
	[ -x "$APK" ] || { echo "no static apk at $APK" >&2; exit 1; }
	rm -rf "$SYS"; mkdir -p "$SYS"
	fetch alpine-$ALPINE_VERSION.tar.gz https://dl-cdn.alpinelinux.org/alpine/v${ALPINE_VERSION%.*}/releases/armv7/alpine-minirootfs-$ALPINE_VERSION-armv7.tar.gz $ALPINE_SHA256
	tar -xzf "$WORK/dl/alpine-$ALPINE_VERSION.tar.gz" -C "$SYS"
	"$APK" --root "$SYS" --arch armv7 --usermode --no-scripts --no-cache add $DEV_PACKAGES
fi

fetch squeezelite.tar.gz https://github.com/ralph-irving/squeezelite/archive/$SL_COMMIT.tar.gz $SL_SHA256
fetch flac-$FLAC_VERSION.tar.xz https://github.com/xiph/flac/releases/download/$FLAC_VERSION/flac-$FLAC_VERSION.tar.xz $FLAC_SHA256
fetch mpg123-$MPG_VERSION.tar.bz2 https://www.mpg123.de/download/mpg123-$MPG_VERSION.tar.bz2 $MPG_SHA256

cat > "$WORK/bin/armcc" <<EOC
#!/bin/sh
exec zig cc -target arm-linux-musleabihf -mcpu=cortex_a53 -isystem "$SYS/usr/include" -L"$SYS/usr/lib" "\$@"
EOC
chmod +x "$WORK/bin/armcc"
export PATH="$WORK/bin:$PATH" ZIG_GLOBAL_CACHE_DIR=$WORK/zig-cache ZIG_LOCAL_CACHE_DIR=$WORK/zig-cache

unpack() { # tarball dir
	rm -rf "$WORK/$2"; mkdir -p "$WORK/$2"
	tar -xf "$WORK/dl/$1" -C "$WORK/$2" --strip-components=1
}

echo "== mpg123 $MPG_VERSION, the library alone, static"
unpack mpg123-$MPG_VERSION.tar.bz2 mpg123
MPG=$WORK/mpg123-out
rm -rf "$MPG"
(cd "$WORK/mpg123" && ./configure CC=armcc AR="zig ar" RANLIB="zig ranlib" --host=arm-linux-musleabihf \
	--prefix="$MPG" --disable-shared --enable-static --disable-components --enable-libmpg123 >/dev/null &&
	make -j"$J" >/dev/null && make install >/dev/null)

echo "== FLAC $FLAC_VERSION, the library alone, static"
unpack flac-$FLAC_VERSION.tar.xz flac
FL=$WORK/flac-out
rm -rf "$FL"
(cd "$WORK/flac" && ./configure CC=armcc AR="zig ar" RANLIB="zig ranlib" --host=arm-linux-musleabihf --prefix="$FL" \
	--disable-shared --enable-static --disable-programs --disable-examples --disable-cpplibs --disable-doxygen-docs \
	--with-ogg-includes="$SYS/usr/include" --with-ogg-libraries="$SYS/usr/lib" >/dev/null &&
	make -j"$J" >/dev/null && make install >/dev/null)

echo "== squeezelite $SL_COMMIT"
unpack squeezelite.tar.gz squeezelite
for p in squeezelite-stdout squeezelite-mute squeezelite-server squeezelite-discovery squeezelite-mpg123; do
	(cd "$WORK/squeezelite" && patch -p1 --forward --no-backup-if-mismatch < "$HERE/$p.patch")
done
# In the environment, not make's command line: the Makefile adds the libraries and its own flags to these.
(cd "$WORK/squeezelite" && CFLAGS="-Os -ffunction-sections -fdata-sections -I$FL/include -I$MPG/include" LDFLAGS="-static -s -Wl,--gc-sections -L$FL/lib -L$MPG/lib" LDADD="-lgomp -lpthread -lm -lrt" \
	make -j"$J" CC=armcc OPTS="-DLINKALL -DRESAMPLE -DNO_MAD -DNO_ALSA" LINK_ALSA= >/dev/null)

B=$WORK/squeezelite/squeezelite
if grep -a -q -F "$HOME" "$B"; then echo "$B names $HOME; not copying it" >&2; exit 1; fi
mkdir -p "$OUT"
if ! file "$B" | grep -q "statically linked"; then echo "$B is not static (wrong zig version?)" >&2; exit 1; fi
cp "$B" "$OUT/player"
file "$OUT/player"
sha256sum "$OUT/player"
