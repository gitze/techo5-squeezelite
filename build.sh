#!/bin/sh
# Builds the release files in bin/:
#   techo5-squeezelite-arm   the add-on (static, GOARM=7)
#   player                   squeezelite, patched (squeezelite/build-squeezelite.sh; Linux only)
#   addon.json, SHA256SUMS
#   techo5-squeezelite.tar.gz  the three above as an installed add-on folder, to install by hand (tools/pack.py)
# VERSION=v1.2.3 ./build.sh (the release tag) checks that addon.json says the same version.
set -eu
cd "$(dirname "$0")"
manifest_version=$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' addon.json)
if [ -n "${VERSION:-}" ] && [ "${VERSION#v}" != "$manifest_version" ]; then
	echo "build.sh: addon.json says version $manifest_version, not ${VERSION#v}" >&2
	exit 1
fi
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o bin/techo5-squeezelite-arm .
bash squeezelite/build-squeezelite.sh -o "$PWD/bin"
cp addon.json bin/addon.json
python3 tools/pack.py bin/techo5-squeezelite.tar.gz
(cd bin && sha256sum techo5-squeezelite-arm player addon.json techo5-squeezelite.tar.gz > SHA256SUMS)
ls -l bin
