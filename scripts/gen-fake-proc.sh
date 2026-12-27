#!/bin/sh
# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Regenerates the static fake procfs trees used by the tests of the deck
# and game packages, except the one named "daemon". Every value is
# invented; no real machine data.
# Usage: scripts/gen-fake-proc.sh   (from the repository root)
set -eu

out="internal/steam/deck/testdata/proc"
[ -d scripts ] || { echo "run from the repository root" >&2; exit 1; }

# proc SCENARIO PID PPID UID THREADS VMDATA_KB COMM CMDLINE ENVIRON
# CMDLINE and ENVIRON use '|' as the NUL separator. The process state is
# $STATE (default S).
proc() {
	dir="$out/$1/$2"
	mkdir -p "$dir"
	rss=$(( $6 / 8 ))
	st=${STATE:-S}
	case $st in
	T) stname="T (stopped)" ;;
	*) stname="S (sleeping)" ;;
	esac
	printf '%s (%s) '"$st"' %s %s 0 0 -1 4194560 0 0 0 0 0 0 0 0 20 0 %s 0 100 %s %s 0\n' \
		"$2" "$7" "$3" "$2" "$5" "$(( $6 * 1024 ))" "$rss" \
		>"$dir/stat"
	printf 'Name:\t%s\nState:\t'"$stname"'\nPid:\t%s\nPPid:\t%s\nUid:\t%s\t%s\t%s\t%s\nGid:\t%s\t%s\t%s\t%s\nVmData:\t%8s kB\nThreads:\t%s\n' \
		"$7" "$2" "$3" "$4" "$4" "$4" "$4" "$4" "$4" "$4" "$4" "$6" "$5" >"$dir/status"
	printf '%s|' "$8" | tr '|' '\000' >"$dir/cmdline"
	printf '%s|' "$9" | tr '|' '\000' >"$dir/environ"
}

for scenario in reaper shallow environ nogame spoof stopped; do
	rm -rf "${out:?}/$scenario"
done
H=/home/tester
S=$H/.local/share/Steam
P="$S/steamapps/common/Proton 9.0 (Beta)"
G='Z:\home\tester\.local\share\Steam\steamapps\common\Test Game\Game.exe'
ENV="HOME=$H|USER=tester|SteamAppId=12345|SteamGameId=12345"

# --- reaper: full Proton launch tree, AppId=12345 -------------------------
proc reaper 1 0 0 1 2000 systemd /sbin/init ""
proc reaper 50 1 1001 60 300000 steam "$S/ubuntu12_32/steam|-srt-logger-opened" "HOME=$H|USER=tester"
proc reaper 100 50 1001 1 200 reaper "$S/ubuntu12_32/reaper|SteamLaunch|AppId=12345|--|$S/ubuntu12_32/steam-launch-wrapper|--|$S/steamapps/common/SteamLinuxRuntime_sniper/_v2-entry-point|--verb=waitforexitandrun|--|$P/proton|waitforexitandrun|$S/steamapps/common/Test Game/Game.exe" "$ENV"
proc reaper 101 100 1001 1 300 steam-launch-wr "$S/ubuntu12_32/steam-launch-wrapper|--|$S/steamapps/common/SteamLinuxRuntime_sniper/_v2-entry-point" "$ENV"
proc reaper 102 101 1001 3 900 pressure-vessel "$S/steamapps/common/SteamLinuxRuntime_sniper/pressure-vessel/bin/pressure-vessel-adverb|--exit-with-parent|--|$P/proton" "$ENV"
proc reaper 103 102 1001 2 20000 python3 "python3|$P/proton|waitforexitandrun|$S/steamapps/common/Test Game/Game.exe" "$ENV"
proc reaper 104 103 1001 4 9000 wineserver "$P/files/bin/wineserver" "$ENV"
proc reaper 105 103 1001 3 4000 steam.exe 'C:\windows\system32\steam.exe|'"$G" "$ENV"
proc reaper 106 105 1001 48 2000000 Game.exe "$G" "$ENV"
proc reaper 107 106 1001 3 3000 CrashHandler.ex 'Z:\home\tester\.local\share\Steam\steamapps\common\Test Game\CrashHandler.exe' "$ENV"
proc reaper 108 1 1001 6 5000 services.exe 'C:\windows\system32\services.exe' "$ENV"
proc reaper 120 1 0 2 1000 sshd "/usr/sbin/sshd|-D" ""

# --- shallow: empty AppId, game directly under the reaper -----------------
NS=13835058055282163712
proc shallow 300 1 1001 1 200 reaper "$S/ubuntu12_32/reaper|SteamLaunch|AppId=|--|$H/Games/native/game.x86_64" "HOME=$H"
proc shallow 301 300 1001 20 500000 game.x86_64 "$H/Games/native/game.x86_64|--fullscreen" "HOME=$H|SteamGameId=$NS"

# --- environ: no reaper, game found through SteamAppId ---------------------
proc environ 400 1 1001 1 900 bash "/bin/bash" "HOME=$H"
proc environ 401 400 1001 30 800000 Other.exe 'Z:\home\tester\Games\Other\Other.exe' "HOME=$H|SteamAppId=4242"
proc environ 402 401 1001 2 2000 helper "$H/Games/Other/helper" "HOME=$H|SteamAppId=4242"
proc environ 403 400 1001 40 900000 tool "$H/bin/tool" "HOME=$H|SteamAppId=0"

# --- nogame: nothing Steam related -----------------------------------------
proc nogame 500 1 1001 1 900 bash "/bin/bash" "HOME=$H"
proc nogame 501 500 1001 80 3000000 firefox "/usr/lib/firefox/firefox" "HOME=$H"

# --- spoof: forged reaper lines next to a real one --------------------------
# Only 700 is a reaper: 710 is a grep whose pattern holds the tokens, 720
# has the right tokens but argv0 sh, 730 packs them into a single argv
# entry, 740 has a non-numeric AppId, 750 puts them after "--".
E=/home/other
proc spoof 700 1 1001 1 200 reaper "$S/ubuntu12_32/reaper|SteamLaunch|AppId=12345|--|$H/Games/real/game" "HOME=$H"
proc spoof 701 700 1001 20 400000 game "$H/Games/real/game" "HOME=$H|SteamAppId=12345"
proc spoof 710 1 1002 1 300 grep "grep|SteamLaunch AppId=" "HOME=$E"
proc spoof 720 1 1002 1 300 sh "sh|-c|sleep 1d|SteamLaunch|AppId=1|--|x" "HOME=$E"
proc spoof 721 720 1002 90 3000000 sleep "sleep|1d" "HOME=$E"
proc spoof 730 1 1002 1 300 reaper "$E/reaper|SteamLaunch AppId=7|--|x" "HOME=$E"
proc spoof 731 730 1002 90 3000000 big "$E/big" "HOME=$E"
proc spoof 740 1 1002 1 300 reaper "$E/reaper|SteamLaunch|AppId=7x|--|x" "HOME=$E"
proc spoof 750 1 1002 1 300 reaper "$E/reaper|--|SteamLaunch|AppId=8" "HOME=$E"

# --- stopped: game left in state T (e.g. redeck killed during a pause) ----
proc stopped 800 1 1001 1 200 reaper "$S/ubuntu12_32/reaper|SteamLaunch|AppId=12345|--|$H/Games/real/game" "HOME=$H"
STATE=T proc stopped 801 800 1001 20 400000 game "$H/Games/real/game" "HOME=$H|SteamAppId=12345"

echo "fake procfs written to $out"
