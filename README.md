# Action ReDeck

<p align="center">
  <img src="mobile/assets/images/logo.png" alt="Action ReDeck" width="480">
</p>

[Français](README.fr.md)

Find and change values in **single-player** games on the Steam Deck, from an
Android phone, while you play.

A small program runs on the Deck. The phone pairs with it by scanning a QR code
and becomes its screen: search for your gold, freeze your health, turn on the
cheats of a table, or make your own. Nothing is installed in the game, and its
files are never changed.

> Action ReDeck is meant for single-player and cooperative games. Games only
> played online against other players (PUBG, Counter-Strike…) are refused, and no
> option lifts that. It has nothing to get around an anti-cheat: when it finds
> EasyAntiCheat or BattlEye, it refuses to write.

## Features

- **Search** for a number, a text or bytes: exact, between two values, or
  unknown; then changed, unchanged, increased, decreased, by how much.
- **Write** a value, or **freeze** it.
- **Make a cheat** without knowing anything about code: the Deck shows what
  changes a value while you play, and you choose the effect (never goes down,
  multiplied gains, fixed value…).
- **Cheat Engine tables** (`.CT`): values, pointers, and most scripts.
- **Keep after a restart**: values found once are found again the next time.
- **Names of values** in many Unity games, to tell four gold counters apart.
- **Decky plugin**: installation, on/off switch and QR code in the Quick Access
  Menu, without leaving Game Mode.

It works with Windows games under Proton, 32 and 64 bits, and with native Linux
games started by Steam. No root, no password, nothing outside your home folder.

## Installation

You need a Steam Deck with
[Decky Loader](https://github.com/SteamDeckHomebrew/decky-loader), an Android 7
phone or newer, and both on the same network.

1. Install `redeck-decky-<version>.zip` in Decky (Settings → Developer →
   Install Plugin from ZIP File), open the plugin, then press **Install Action
   ReDeck**.
2. Install the `.apk` on the phone.
3. Start a game, turn **Action ReDeck** on in the plugin, press **Show the QR
   code**, and scan it with the app.

The [user guide](docs/USER_GUIDE.md) has every step, the installation without
Decky, and what to do when something fails.

## Documentation

| Document | Content |
|---|---|
| [User guide](docs/USER_GUIDE.md) | installation, use, troubleshooting |
| [Cheat tables](docs/CHEAT_TABLES.md) | what is supported in `.CT` files |
| [Architecture](docs/ARCHITECTURE.md) | how it works, and why it was done this way |
| [HTTP API](docs/API.md) | interface between the Deck and its clients |
| [Building](docs/BUILDING.md) | compiling, testing, packaging |
| [Contributing](CONTRIBUTING.md) | coding style and patches |
| [Security](SECURITY.md) | what is protected, and how to report a problem |
| [Changes](CHANGELOG.md) | history of versions |

## Source tree

| Folder | Content |
|---|---|
| `cmd/redeck/` | the `redeck` program: command line only |
| `internal/memory/` | memory engine: scans, reads, writes, patches, pointers |
| `internal/cheats/` | cheat tables, x86 assembler and decoder |
| `internal/steam/` | processes, detection of the running game |
| `internal/daemon/` | the daemon and its HTTP API |
| `internal/diag/` | `redeck doctor` and `redeck selftest` |
| `internal/testtarget/` | small programs used by the tests |
| `mobile/` | Android app, in Flutter |
| `decky/` | Decky Loader plugin |
| `packaging/`, `scripts/` | systemd unit, installation, packaging |

[Architecture](docs/ARCHITECTURE.md) describes each package.

## License and credits

Copyright (C) 2026 gnaghi. GNU General Public License, version 3 or later; see
[LICENSE](LICENSE).

The memory engine comes from [memscan](https://github.com/kayon/memscan) by
kayon, which also drives the Decky plugin *Reroll*. See [NOTICE](NOTICE).

Steam Deck is a trademark of Valve Corporation. This project is not affiliated
with Valve, nor with Cheat Engine.
