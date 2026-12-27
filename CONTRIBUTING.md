# Contributing

Bug reports, corrections and tests on other games are welcome.

## Scope

Single-player and cooperative games, on the machine of the player. Patches that
hide the program from an anti-cheat, target games played online against others,
or lift a check by default will not be taken.

A game only played online against others that is not refused can be added to the
lists of `internal/steam/game/online.go`.

Do not add cheat tables made by others, nor code from Cheat Engine or its server.
Put your own test tables in `internal/cheats/ct/testdata/local/`, which git ignores.

Ask first, in an issue, before you add a dependency or change what is reachable
from the network.

## Reporting a problem

Give the version (`redeck version`), the output of `redeck doctor`, the name of
the game, whether it runs under Proton, and the lines of
`journalctl --user -u redeck` around the problem. They do not contain the pairing
token. Never post a screenshot of the QR code.

For anything about security, see [SECURITY.md](SECURITY.md).

## Coding style

The code follows the spirit of the
[Linux kernel coding style](https://docs.kernel.org/process/coding-style.html).
Read it once: it is short. Where the tools of a language decide otherwise, they
win.

**Layout.** `gofmt` for Go, with tabs. `dart format` for Dart. Aim for 80 columns
and never go beyond 100. Do not cut a message that someone may search for.

**Functions.** Short, and doing one thing. If one needs headings, it is several
functions. More than three levels of indentation is a sign too. A long `switch`
over many simple cases is fine.

**Leave early.** Handle the error and return. The normal case stays on the left.

**Names.** Short for what is local (`i`, `n`, `addr`), descriptive for what is
seen from afar. No type in a name.

**Comments.** Say what the code does and why, not how. Put them at the head of a
function rather than inside. Do not comment what is obvious, do not tell the
history of a change: that is what commits are for. In English.

**Errors.** Never dropped silently. A function that fails leaves things as they
were.

**No unused generality.** No option nobody sets, no layer with one user.

Texts shown to users exist in English and in French.

## Tests

A correction comes with a test that fails without it. Before you send a patch:

```sh
gofmt -l . && go vet ./... && go test ./...
(cd mobile && flutter analyze && flutter test)
python3 -m unittest discover -s decky/tests
```

[Building](docs/BUILDING.md) tells how to run the tests that need hardware
watchpoints. Anything that writes to the memory of a game must be tested against
a program of `internal/testtarget` first.

## Commits

One change per commit. The subject says which part is concerned and what is done,
in the imperative, within 72 columns:

```
server: keep a freeze when its path cannot be followed

Going back to the menu of a game frees the object that holds the value.
The freeze was dropped after ten failures; suspend it instead, and try
again once per second.
```

The body tells why. Every commit builds and passes the tests.

By sending a patch you agree to publish it under the license of the project, GPL
version 3 or later. New files start with:

```go
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) <year> <name>
```

Files that come from memscan keep the notice of their author.
