# User guide

[Français](USER_GUIDE.fr.md)

- [Installation](#installation)
- [Pairing the phone](#pairing-the-phone)
- [Finding and changing a value](#finding-and-changing-a-value)
- [Making a cheat](#making-a-cheat)
- [Using a cheat table](#using-a-cheat-table)
- [Keeping values after a restart](#keeping-values-after-a-restart)
- [Troubleshooting](#troubleshooting)
- [Options of the daemon](#options-of-the-daemon)
- [Updating and uninstalling](#updating-and-uninstalling)

Save your game before you change anything. A wrong value can crash a game or
end up in its save file.

## Installation

### On the Deck, with Decky

[Decky Loader](https://github.com/SteamDeckHomebrew/decky-loader) must be
installed first, once, in Desktop Mode. The rest happens in Game Mode.

1. Copy `redeck-decky-<version>.zip` to the Deck, for instance into
   `~/Downloads`.
2. Press the `…` button, open the Decky tab, then its settings (gear).
3. In **General**, turn **Developer mode** on.
4. In **Developer**, choose **Install Plugin from ZIP File** and pick the file.
5. Open the **Action ReDeck** plugin and press **Install Action ReDeck**.

To check it, press **Installation → Test the engine**. It should say "Engine OK".

### On the Deck, without Decky

Copy `redeck`, `redeck.service` and `install-deck.sh` into the same folder of
the Deck. In Konsole, from that folder:

```sh
sh install-deck.sh
~/redeck/redeck selftest
systemctl --user start redeck
~/redeck/redeck pair
```

The last command shows the QR code. `systemctl --user stop redeck` stops the
daemon.

### On the phone

Install the `.apk` file. Android asks once for the permission to install apps
from that source.

## Pairing the phone

The phone and the Deck must be on the same network.

1. In the plugin, turn **Action ReDeck** on, then press **Show the QR code**.
2. In the app, press **Scan the QR code**. You can also paste the pairing URL.

This is needed only once. The connection is encrypted, and the phone checks that
it talks to your Deck. Scan the code again if the address of the Deck changes;
reserving an address for it in your router avoids that.

To withdraw access from every phone, press **Re-pair (new code)** in the plugin.

## Finding and changing a value

Say you have 100 gold.

1. Start the game and load your save.
2. **Game** tab: press **Attach to …**. The right process is already selected.
3. **Scan** tab: choose the type **All**, enter `100`, press **Start scan**. There
   are usually thousands of results.
4. In the game, spend or earn some gold.
5. **Next scan**: enter the new amount. Repeat until only a few results remain.
6. **Results** tab: select them, then **Write selection**, or **Watch** to keep
   them in the **Watchlist** tab.

In the watchlist, a value can be named, changed or frozen. A frozen value is
written again several times per second.

### When the number is not shown

For a health bar, start with **Unknown value**, then use **Decreased** after
each hit and **Increased** after each heal. **Unchanged** helps too: use it when
nothing has happened. Choose a type first; `float32` is common for bars, `int32`
for counters.

### Good to know

- **All** searches for every kind of number. The same address may appear several
  times, once per type.
- Many games show a rounded number: `100` may be stored as `99.7`. **All** and
  the **Rounded** precision take care of it.
- **Pause the game during the scan** helps with values that move all the time.
- **Undo last round** goes back when a scan was started too early.
- Several results may remain because the game really has several counters: the
  gold in your bank, the gold of this run, the total ever earned. In many Unity
  games their names are shown under the values.
- A value that comes back at once is only a copy for display. Look for another
  one, or make a cheat from it.

## Making a cheat

A frozen value has limits: it cannot grow, and it is lost when the game moves it.
A cheat changes the part of the game that writes the value.

1. Open the menu of a value, in the results or the watchlist, and choose **Make
   a cheat**.
2. Play, and make the value change: spend gold, take a hit. The parts of the
   game that change it appear, with what they do.
3. Pick one, then the effect:

   | Effect | Result |
   |---|---|
   | **Never goes down** | losses are cancelled |
   | **Never goes up** | gains are cancelled |
   | **Never changes** | both are cancelled |
   | **Multiplied gains** | what you gain is multiplied, losses stay normal |
   | **Fixed value** | each change gives this value |

4. Name it. It is stored in **My cheats**, in the **Cheats** tab, turned off.
   Turn it on whenever you like.

The app warns you when the same part of the game also changes other values.
"Never goes down" on a health bar may then protect enemies as well.

Turning a cheat off puts the game back as it was. A cheat survives a restart of
the game, but may stop working after an update of it.

When two to eight results remain, the results offer a cheat for each of them, one
after the other.

## Using a cheat table

Tables are the `.CT` files of Cheat Engine. Many can be found for one game: take
the one made for your version of it.

1. Copy the file to the phone.
2. **Cheats** tab: **Import a .CT table**.
3. Turn its cheats on with their switches, or add its values to the watchlist.

The original code of the game is always compared with the one of the table
before anything is changed. **Made for another version of the game** means it
differs: this cheat cannot be used, and nothing was written.

What cannot be used is listed with its reason. See
[Cheat tables](CHEAT_TABLES.md).

**Find the values**: some tables need a script to know where their values are.
Enter one or two numbers you can see in the game, and the Deck finds the others.

## Keeping values after a restart

Values usually move when a game starts again: the watchlist then shows them as
**Previous session**. To find them again without a search:

1. In the watchlist, choose **Keep after a restart** in the menu of a value.
2. When asked, quit the game completely, start it again and load your save.
3. Find the values once more, as the app shows you.

From then on their place is known. This does not work for every value.

## Troubleshooting

`~/redeck/redeck doctor` checks the system and explains each problem. It changes
nothing. The plugin runs it from **Diagnostics**.

| Problem | What to do |
|---|---|
| No game detected | Start it from Steam. For a game started another way, see [Options of the daemon](#options-of-the-daemon). |
| The Deck cannot be reached | Check that both devices are on the same network and that the daemon runs. Guest networks often keep devices apart. |
| Token rejected | Scan the QR code again. |
| The daemon stops at once | It needs the network: connect the Wi-Fi, then start it again. The log is in `journalctl --user -u redeck`. |
| Permission denied | A native Linux game started outside Steam may not be readable. |
| Write refused, anti-cheat | On purpose. See below. |
| No room to add code | The game has no free place for this cheat. |
| Making a cheat is unavailable | The system does not let a program watch memory. This works on SteamOS as it is delivered. |
| The game crashed | Values were probably written at the wrong place. Start it again: nothing was changed on disk. |

**Online games.** A game only played online against other players (PUBG,
Counter-Strike, Apex…) is refused: no search, no reading, no writing. No option
lifts that. A game that also has a single-player mode, or that is cooperative, can
be used; in a cooperative game, ask the other players first.

**Anti-cheat.** When EasyAntiCheat or BattlEye is present, writing is refused.
Some single-player games come with one all the same. The option
`--allow-anticheat-writes` lifts the refusal, at your own risk: never use it for a
game that goes online.

**After a crash of the daemon** cheats may remain in the game. They are shown as
on, can be turned off, and go away with the game.

## Options of the daemon

`redeck serve --help` lists them. To use one with the service, run
`systemctl --user edit redeck` in Konsole and write:

```ini
[Service]
ExecStart=
ExecStart=%h/redeck/redeck serve --allow-any-process
```

then `systemctl --user restart redeck`.

| Option | Effect |
|---|---|
| `--allow-any-process` | attach to any of your programs, for games started outside Steam |
| `--allow-anticheat-writes` | write although an anti-cheat is present |
| `--listen ADDRESS[:PORT]` | listen on this address instead of the one found |
| `--lang fr` or `en` | language, that of the system by default |

## Updating and uninstalling

To update, install the new zip in Decky the same way, then press **Update** in
the plugin. Install the new `.apk` over the old one. Phones stay paired.

To uninstall, press **Installation → Uninstall Action ReDeck** *before* removing
the plugin from Decky. Your data is kept, unless **Also delete the data** is on.

| Path | Content |
|---|---|
| `~/redeck/` | the program |
| `~/.config/systemd/user/redeck.service` | the service |
| `~/.config/redeck/` | pairing and settings |
| `~/.local/share/redeck/` | watch lists, tables, searches |
