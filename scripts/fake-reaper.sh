#!/bin/sh
# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Fake Steam launch tree for tests: runs COMMAND under three shell layers
#   reaper (argv "reaper SCRIPT SteamLaunch AppId=APPID -- ...")
#     -> wrapper -> adverb -> COMMAND
# with SteamAppId/SteamGameId=APPID in the environment, like a real Steam
# launch (reaper -> steam-launch-wrapper -> pressure-vessel-adverb -> game).
# Layers run COMMAND in the foreground, so stdin is passed down: closing it
# stops internal/testtarget. To kill the whole tree: kill -- -<pgid>.
#
# redeck only accepts a reaper whose argv[0] basename is "reaper", so the
# top layer runs sh through a temporary symlink named reaper (removed as
# soon as that layer has started; /proc/<pid>/cmdline keeps the name).
#
# Usage: scripts/fake-reaper.sh APPID COMMAND [ARGS...]
# Example:
#   go build -o /tmp/testtarget ./internal/testtarget
#   scripts/fake-reaper.sh 12345 /tmp/testtarget &
#   redeck game --json
set -eu

usage() {
	echo "usage: $0 APPID COMMAND [ARGS...]" >&2
	exit 2
}

self=$0
case "${1:-}" in
SteamLaunch)
	[ $# -ge 4 ] || usage
	if [ -n "${FAKE_REAPER_LINKDIR:-}" ]; then
		rm -f "$FAKE_REAPER_LINKDIR/reaper"
		rmdir "$FAKE_REAPER_LINKDIR" 2>/dev/null || true
		unset FAKE_REAPER_LINKDIR
	fi
	appid=${2#AppId=}
	shift 3
	SteamAppId=$appid
	SteamGameId=$appid
	export SteamAppId SteamGameId
	# not exec'ed: the reaper must stay the parent of the next layer
	sh "$self" wrapper -- "$@"
	exit $?
	;;
wrapper)
	shift 2
	sh "$self" adverb -- "$@"
	exit $?
	;;
adverb)
	shift 2
	"$@"
	exit $?
	;;
"" | -h | --help)
	usage
	;;
*)
	[ $# -ge 2 ] || usage
	appid=$1
	shift
	shell=$(command -v sh)
	FAKE_REAPER_LINKDIR=$(mktemp -d "${TMPDIR:-/tmp}/fake-reaper.XXXXXX")
	export FAKE_REAPER_LINKDIR
	ln -s "$shell" "$FAKE_REAPER_LINKDIR/reaper"
	exec "$FAKE_REAPER_LINKDIR/reaper" "$self" SteamLaunch "AppId=$appid" -- "$@"
	;;
esac
