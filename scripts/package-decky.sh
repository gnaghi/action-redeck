#!/bin/sh
# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Packages the Decky plugin into dist/redeck-decky-<version>.zip with the
# layout Decky Loader expects, plus the redeck binary the plugin installs:
#   redeck/{dist/index.js, main.py, plugin.json, package.json, LICENSE, README.md}
#   redeck/bin/redeck          static binary (CGO_ENABLED=0)
#   redeck/bin/redeck.service  copy of packaging/systemd/redeck.service
#   redeck/bin/VERSION         version printed by "redeck version"
#   redeck/bin/SHA256SUMS      checked by the plugin before installing
# Run from the repository root AFTER building the frontend:
#   (cd decky && pnpm install --frozen-lockfile && pnpm run build)
#   scripts/package-decky.sh
# The binary version is $REDECK_VERSION, else "dev+<commit>[-dirty]" (the
# same form "redeck version" prints for an unversioned build). A copy of
# the binary is also written to dist/redeck (for scripts/install-deck.sh).
# Needs Go (GOTOOLCHAIN=local), python3 and sha256sum. No sudo, no network.
# The zip holds no secret (the token only exists on the Deck at run time).
set -eu

die() {
	echo "$*" >&2
	exit 1
}

# Version of the binary when REDECK_VERSION does not give one.
commit_version() {
	rev=$(git rev-parse --short=12 HEAD)
	dirty=""
	[ -z "$(git status --porcelain --untracked-files=no)" ] || dirty="-dirty"
	echo "dev+$rev$dirty"
}

# build_binary OUTPUT VERSION
build_binary() {
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
		-ldflags "-s -w -X main.version=$2" -o "$1" ./cmd/redeck
	if command -v file >/dev/null 2>&1; then
		case $(file -b "$1") in
		*ELF*x86-64*statically\ linked*|*ELF*x86-64*static-pie*) ;;
		*) die "bin/redeck is not a static x86-64 binary" ;;
		esac
	fi
	got=$("$1" version | awk '{print $2}')
	[ "$got" = "$2" ] || die "redeck version prints '$got', expected '$2'"
}

[ -d decky ] && [ -d scripts ] && [ -d cmd/redeck ] || die "run from the repository root"
[ -f decky/dist/index.js ] ||
	die "decky/dist/index.js missing: build the frontend first (cd decky && pnpm run build)"

version=$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' \
	decky/package.json)
case $version in
*[!0-9A-Za-z.+-]*|"") die "bad version in decky/package.json" ;;
esac

bin_version=${REDECK_VERSION:-}
[ -n "$bin_version" ] || bin_version=$(commit_version)
case $bin_version in
*[!0-9A-Za-z.+_~-]*|"") die "bad redeck version: $bin_version" ;;
esac

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
dest="$stage/redeck"
mkdir -p "$dest/dist" "$dest/bin"

build_binary "$dest/bin/redeck" "$bin_version"
printf '%s\n' "$bin_version" > "$dest/bin/VERSION"
cp packaging/systemd/redeck.service "$dest/bin/redeck.service"
(cd "$dest/bin" && sha256sum redeck redeck.service VERSION > SHA256SUMS)

cp decky/dist/index.js "$dest/dist/"
[ ! -f decky/dist/index.js.map ] || cp decky/dist/index.js.map "$dest/dist/"
cp decky/main.py decky/plugin.json decky/package.json decky/LICENSE decky/README.md \
	"$dest/"

mkdir -p dist
cp "$dest/bin/redeck" dist/redeck.new && mv -f dist/redeck.new dist/redeck
out="$(pwd)/dist/redeck-decky-$version.zip"
rm -f "$out"
(cd "$stage" && python3 -I -m zipfile -c "$out" redeck)
echo "redeck $bin_version"
echo "$out"
