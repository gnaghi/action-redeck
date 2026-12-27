# Android app

The Flutter app that drives `redeck serve` from a phone. Android 7 or newer.
[Building](../docs/BUILDING.md#android-app) tells how to compile and sign it,
[Architecture](../docs/ARCHITECTURE.md#the-app) how it is organised.

## Tests

`flutter test` needs neither a phone nor a Deck: `test/support/` has a small
server that answers as the daemon does. The certificates of `test/fixtures/` are
only for tests.

## Rules

- HTTP, WebSocket and TLS use `dart:io`. The certificate is accepted only when
  its fingerprint is the one of the QR code (`lib/src/api/transport.dart`).
- The token stays in the Android Keystore, and is never logged. Backups are
  disabled.
- A feature is shown only when `/capabilities` announces it.
- `int64` and `uint64` values go through `BigInt`, never through a `double`.
- Files are picked and saved by Android itself (`MainActivity.kt`): the app asks
  for no storage permission.
- Tables are read by the Deck, never by the app.

## Pictures of games

They come from the Deck first, then from the public servers of Steam, and are
kept for 7 days. The second source can be turned off in the settings.

## Colours and fonts

They are defined in `lib/src/ui/theme.dart`. The app is dark, for use next to a
game. Fonts are bundled: nothing is loaded from the network.

| Token | Value | Use |
|---|---|---|
| background | `#0E1116` | behind everything |
| surface | `#171B22` | cards, lists |
| border | `#232A35` | separators |
| text | `#E6EAF0`, `#9AA4B2` | main, secondary |
| accent | `#3DD6B5` | main action, success |
| freeze | `#7AA7FF` | frozen values |
| warning | `#F5A524` | code regions, anti-cheat |
| danger | `#FF9B9B` | destructive actions |

Titles use Space Grotesk, text Inter, addresses and values JetBrains Mono.
Targets are at least 44 dp high.
