#!/bin/sh
# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Installs Action ReDeck for the current user on the Steam Deck (SteamOS):
#   ~/redeck/redeck                            static binary (0755)
#   ~/.config/systemd/user/redeck.service      systemd user unit
# then reloads the user manager. Nothing is written outside $HOME, no
# sudo, no pacman, no steamos-readonly. The unit is NOT enabled at login
# unless --enable is given; the Decky plugin starts and stops it on demand.
#
# Usage (on the Deck, as the desktop user, not root):
#   sh install-deck.sh [--binary PATH] [--unit PATH] [--enable] [--dry-run]
#
# Defaults: the binary "redeck" and the unit "redeck.service" next to
# this script, else ../dist/redeck and ../packaging/systemd/redeck.service
# (repository layout). Build the binary on the PC with:
#   CGO_ENABLED=0 go build -trimpath -o dist/redeck ./cmd/redeck
#
# Game Mode users do not need this script: the Decky plugin installs the
# same two files from its panel ("Install redeck", see decky/README.md).
# The plugin itself lives in ~/homebrew/plugins, which Decky Loader owns as
# root: this script never touches it.
set -eu

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
binary=""
unit=""
enable=0
dry=0

say() { printf '%s\n' "$*"; }
die() { printf 'install-deck: %s\n' "$*" >&2; exit 1; }
run() {
	if [ "$dry" -eq 1 ]; then
		say "+ $*"
	else
		"$@"
	fi
}

parse_args() {
	while [ $# -gt 0 ]; do
		case $1 in
		--binary) [ $# -ge 2 ] || die "--binary needs a path"; binary=$2; shift 2 ;;
		--unit) [ $# -ge 2 ] || die "--unit needs a path"; unit=$2; shift 2 ;;
		--enable) enable=1; shift ;;
		--dry-run) dry=1; shift ;;
		-h|--help) sed -n '2,25p' "$0"; exit 0 ;;
		*) die "unknown option: $1 (see --help)" ;;
		esac
	done
}

check_user() {
	[ "$(id -u)" -ne 0 ] || die "do not run as root: run it as the desktop user (deck)"
	[ -n "${HOME:-}" ] || die "HOME is not set"
	case $HOME in
	/home/*) ;;
	*) die "HOME ($HOME) is not under /home: refusing (SteamOS keeps everything in /home)" ;;
	esac
}

# Prints the first of its arguments that is a file.
pick() {
	for f in "$@"; do
		if [ -f "$f" ]; then
			printf '%s\n' "$f"
			return 0
		fi
	done
	return 1
}

find_files() {
	[ -n "$binary" ] || binary=$(pick "$here/redeck" "$here/../dist/redeck") ||
		die "binary not found: pass --binary PATH"
	[ -n "$unit" ] ||
		unit=$(pick "$here/redeck.service" "$here/../packaging/systemd/redeck.service") ||
		die "unit file not found: pass --unit PATH"
	[ -f "$binary" ] || die "binary not found: $binary"
	[ -f "$unit" ] || die "unit file not found: $unit"
}

# The binary must be static (SteamOS root is read-only, no libraries to add).
check_static() {
	command -v file >/dev/null 2>&1 || return 0
	case $(file -b "$binary") in
	*ELF*x86-64*statically\ linked*|*ELF*x86-64*static-pie*) ;;
	*ELF*x86-64*) die "$binary is not statically linked: build with CGO_ENABLED=0" ;;
	*) die "$binary is not an x86-64 ELF binary" ;;
	esac
}

# Sets was_active when the installed unit runs. A transient unit started with
# systemd-run --unit=redeck has the same name: ask the user to stop it first
# rather than killing it.
check_running() {
	was_active=0
	systemctl --user is-active --quiet redeck.service 2>/dev/null || return 0
	frag=$(systemctl --user show -p FragmentPath --value redeck.service 2>/dev/null || true)
	case $frag in
	"$unitdir/redeck.service") was_active=1 ;;
	*) die "a redeck.service is already running (transient or other unit: ${frag:-none}). Stop it first: systemctl --user stop redeck.service" ;;
	esac
}

# install_file SOURCE DESTINATION MODE
# Atomic replacement: a running daemon keeps its old inode.
install_file() {
	run cp "$1" "$2.new"
	run chmod "$3" "$2.new"
	run mv -f "$2.new" "$2"
}

print_summary() {
	say "Action ReDeck installé / installed: $bindir/redeck"
	say "unité / unit: $unitdir/redeck.service"
	if [ "$was_active" -eq 1 ]; then
		say "Le démon tourne encore avec l'ancien binaire : systemctl --user restart redeck."
		say "The daemon still runs the old binary: systemctl --user restart redeck."
	fi
	say ""
	say "Démarrer / start:   systemctl --user start redeck"
	say "QR code:            $bindir/redeck pair"
	say "Diagnostic:         $bindir/redeck doctor"
	say "Journal / log:      journalctl --user -u redeck"
	say ""
	say "Le service s'arrête à la fin de la session sans « loginctl enable-linger » (non activé d'office, voir doctor)."
	say "The service stops when the session ends unless lingering is enabled (not done for you, see doctor)."
}

parse_args "$@"
check_user
find_files
check_static

bindir="$HOME/redeck"
unitdir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
case $unitdir in
"$HOME"/*) ;;
*) die "unit directory ($unitdir) is outside HOME: refusing" ;;
esac

if [ -z "${XDG_RUNTIME_DIR:-}" ]; then
	XDG_RUNTIME_DIR="/run/user/$(id -u)"
	export XDG_RUNTIME_DIR
fi
check_running

run mkdir -p "$bindir" "$unitdir"
run chmod 0700 "$bindir"
install_file "$binary" "$bindir/redeck" 0755
install_file "$unit" "$unitdir/redeck.service" 0644
run systemctl --user daemon-reload
if [ "$enable" -eq 1 ]; then
	run systemctl --user enable redeck.service
fi
print_summary
