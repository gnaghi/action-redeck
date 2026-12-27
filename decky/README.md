# Decky plugin

Installs Action ReDeck on the Deck and drives it from the Quick Access Menu. The
[user guide](../docs/USER_GUIDE.md) tells how to install and use it,
[Building](../docs/BUILDING.md#decky-plugin) how to compile it.

| File | Role |
|---|---|
| `src/index.tsx` | the panel |
| `main.py` | the backend, run by Decky |
| `tests/` | tests of the backend, without Decky |

## What it does

- installs, updates, repairs and removes `~/redeck/redeck` and its systemd unit;
- starts and stops the unit;
- shows the QR code, for 2 minutes at most, and hides it once a phone is paired;
- shows the detected game and the number of connected phones;
- runs `redeck selftest` and `redeck doctor`.

## Rules

- It runs as the user who owns `~/homebrew`, never as root, never calls `sudo`
  and writes nothing outside the home folder. Links that lead elsewhere are
  refused.
- It never touches the memory of a game.
- The program it carries is copied after a check of its SHA-256 sum, never run
  from the folder of the plugin. Each file is written next to its target,
  flushed, checked, then renamed: a power cut never leaves half a program.
- The token never reaches it. `redeck pair --json` gives the QR code as a picture
  and the address of the daemon.
- Uninstalling keeps the data unless asked otherwise, and then removes only the
  files Action ReDeck creates.

## Where it reads the state

`$XDG_RUNTIME_DIR/redeck/status.json`, written by the daemon, has the number of
connected phones and the time of the last authenticated request. A phone that was
already paired and sends a request while the QR code is shown also counts as a
pairing.
