# HTTP API

This is the interface between the daemon (`redeck serve`) and its clients. The
Android app only uses what is described here.

- [Conventions](#conventions)
- [Pairing and authentication](#pairing-and-authentication)
- [Errors](#errors)
- [Service and capabilities](#service-and-capabilities)
- [Game and processes](#game-and-processes)
- [Scans and results](#scans-and-results)
- [Reading, writing, freezing](#reading-writing-freezing)
- [Watch lists](#watch-lists)
- [Cheat tables](#cheat-tables)
- [Permanent addresses](#permanent-addresses)
- [Making a cheat](#making-a-cheat)
- [Events](#events)
- [Local files](#local-files)

## Conventions

- HTTPS on port 7342, JSON in UTF-8, paths under `/api/v1`. Only `GET /health`
  is public.
- **Addresses are strings** (`"0x7ffd1234"`), and so are **values** (`"123"`,
  `"-5"`, `"3.5"`, `"de ad ?? ef"`): 64-bit integers do not fit in a JSON
  number. The server parses and formats them according to their type.
- Offsets are signed hexadecimal strings: `"0x10"`, `"-0x260"`.
- Dates are RFC 3339 in UTC.
- Every list is bounded by the server. The limits are given in
  [`/capabilities`](#service-and-capabilities).
- There is one session, shared by all clients, and one heavy search at a time.
- Fields may be added. A client ignores the ones it does not know.

### Types

| Type | Meaning |
|---|---|
| `int8` `int16` `int32` `int64` | signed integers |
| `uint8` `uint16` `uint32` `uint64` | unsigned integers |
| `float32` `float64` | floating point numbers |
| `bytes` | bytes in hexadecimal, separated by spaces |
| `string_utf8` `string_utf16le` | text, taken as it is, spaces included |
| `all` | every number type at once; only for searches |

A `size` in bytes goes with `bytes` (required) and with strings (optional, even
for UTF-16). It ranges from 1 to 1024. For a number it may be omitted, or must
be the size of the type.

### Keys

`{key}` names a game in the paths of watch lists, tables, searches and cheats:
its Steam AppID (`^[0-9]{1,20}$`) or, without one, `exe-` followed by the name
of the program (`^exe-[A-Za-z0-9._-]+$`), 64 characters at most.

## Pairing and authentication

`serve` shows a QR code that holds one URL:

```
redeck://pair?v=1&h=192.0.2.17&p=7342&t=<token>&fp=<SHA-256 of the certificate>
```

| Field | Meaning |
|---|---|
| `v` | version, `1` |
| `h`, `p` | address and port |
| `t` | token: 32 random bytes in base64url, without padding |
| `fp` | SHA-256 of the DER certificate, in lower-case hexadecimal |
| `s` | `http` when the daemon runs with `--insecure-http`; `fp` is then absent |

The certificate is self-signed. A client must accept it only when its
fingerprint is the one of the QR code, and trust no other authority.

Every request, the WebSocket included, carries `Authorization: Bearer <token>`.
The token never goes in a URL.

The server checks the `Host` header (421 when it is not one of its addresses),
sends no CORS header, compares tokens in constant time, and limits the rate: 5
failed authentications per minute and per address, 50 requests per second per
client, 4 WebSocket clients. Above that it answers 429 with `Retry-After`.

## Errors

```json
{"error": {"code": "scan_running",
           "message": {"fr": "Un scan est déjà en cours",
                       "en": "A scan is already running"},
           "details": {}}}
```

`code` is stable. `message` is for people. `details` depends on the error;
`details.reason` makes a code more precise and `details.field` names the faulty
field of the request.

| Status | Code | Meaning |
|---|---|---|
| 400 | `bad_request` | invalid request |
| 401 | `unauthorized` | missing or wrong token |
| 403 | `forbidden` | process refused: `not_game_process`, `steam_client`, `redeck_process`, `online_only` |
| 403 | `permission_denied` | the system refuses access to the process |
| 403 | `write_guard` | an anti-cheat was found: `details.reasons` |
| 404 | `not_found` | unknown path or object |
| 409 | `no_process` | no attached process |
| 409 | `no_scan` | no results, or nothing to undo |
| 409 | `scan_running` | another search runs: `locate_running`, `pointers_running` |
| 410 | `process_lost` | the process has ended |
| 421 | `bad_host` | unexpected `Host` header |
| 428 | `confirmation_required` | send again with `"confirm": true` |
| 429 | `rate_limited` | too many requests |
| 500 | `internal` | failure of the daemon |
| 501 | `not_implemented` | comparison not offered by the engine |
| 504 | `timeout` | the search took too long |
| 507 | `storage` | no room for the snapshot of a scan |

A body that is too large gives 400 with `details.max_bytes`. The usual limit is
64 KiB. The codes that belong to one feature are described with it.

## Service and capabilities

| Request | Answer |
|---|---|
| `GET /health` | `{"status":"ok","api":"…","version":"…"}` |
| `GET /api/v1/capabilities` | what this daemon can do |

```json
{"types": ["int8", "…"],
 "first": ["exact", "between", "unknown"],
 "next": ["exact", "changed", "unchanged", "increased", "decreased",
          "between", "increased_by", "decreased_by"],
 "modes_by_type": {"bytes": {"first": ["exact"],
                             "next": ["exact", "changed", "unchanged"]}},
 "relative_types": ["int8", "…"],
 "ignore_case_types": ["string_utf8", "string_utf16le"],
 "float_modes": ["exact", "rounded", "extreme", "truncated"],
 "wildcards": true, "freeze": true, "detach": true, "tables": true,
 "patches": true, "pointers": true, "pointer_scan": true,
 "freeze_pointers": true, "make_cheats": true, "value_names": true,
 "pause_during_scan": true, "allow_any_process": false,
 "limits": {"results_page": 500, "read_items": 200, "write_addrs": 1000,
            "read_size": 1024, "freeze_items": 200, "watchlist_entries": 500,
            "tables": 20, "table_bytes": 2097152, "locate_known": 8,
            "pointer_targets": 32, "pointer_searches": 20}}
```

A client offers a feature only when its capability is there, and builds its
lists of types and comparisons from this answer.

## Game and processes

| Request | Answer |
|---|---|
| `GET /api/v1/game` | `{"game": Game}`, or `{"game": null}` |
| `GET /api/v1/games/{appid}/art/{kind}` | an image; `kind` is `hero`, `logo`, `capsule` or `header` |
| `GET /api/v1/processes?all=false` | the processes of the game, best first; with `all=true`, those of the user (500 at most) |
| `POST /api/v1/attach` `{"pid": 1234}` | `{"pid", "comm", "attached": true}`; starts a new session |
| `POST /api/v1/detach` | `{"detached": true, "pid": 1234}`, or `{"detached": false}` |
| `GET /api/v1/session` | the session |
| `GET /api/v1/modules` | `{"items": [{"name", "path", "base", "size"}], "total", "truncated"}` |

`Game` is `{"app_id", "name", "name_source", "source", "processes",
"online_only", "modes_known"}`. `online_only` is true for a game only played online
against other players: `attach` then answers 403 `forbidden` with the reason
`online_only`, and no option lifts that. `modes_known` tells whether Steam gave the
modes of the game.

A process is `{"pid", "uid", "comm", "cmdline", "score", "reasons", "attachable"}`.

Only the processes of the detected game can be attached. `serve
--allow-any-process` lifts this for games started outside Steam. The Steam
client, its runtime and `redeck` itself are always refused.

Images come from the cache of Steam on the Deck, 8 MiB at most. 404 when there
is none.

Detaching cancels the scan, removes the freezes and gives the game its original
code back. When a cheat could not be undone the answer has `restore_failed`,
their number.

The session:

```json
{"pid": 1234, "comm": "Game.exe", "process_token": "<32 hex digits>",
 "type": "int32", "round": 2, "count": 14, "can_undo": true,
 "scan_running": false, "pause_during_scan": false, "pointer_scan_id": null,
 "allow_any_process": false,
 "write_guard": {"anticheat": [], "allow_anticheat_writes": false,
                 "writes_blocked": false}}
```

`process_token` changes with every process. An absolute address is only worth
something together with the token of the process it was found in.

## Scans and results

| Request | Body |
|---|---|
| `POST /api/v1/scan/first` | `{"type", "comparison", "value", "min", "max", "float_mode", "ignore_case", "pause"}` |
| `POST /api/v1/scan/next` | `{"mode", "value", "min", "max", "ignore_case", "pause"}` |
| `POST /api/v1/scan/cancel` | `{"scan_id"}`, optional |
| `POST /api/v1/scan/undo` | none; goes one scan back |
| `POST /api/v1/scan/reset` | none; forgets the results |
| `GET /api/v1/results?offset=0&limit=100` | |

A scan answers 202 with `{"scan_id"}`. Its progress and its end come as
[events](#events). The results stay as they were when a scan fails or is
cancelled.

- `exact`, `increased_by` and `decreased_by` need `value`; `between` needs `min`
  and `max`, both included.
- `float_mode` tells how a decimal number is compared: `exact`, `rounded` or
  `truncated` to the digits given, or `extreme`, which accepts both.
- In `bytes`, `??` stands for any byte. The first and the last byte must be
  given; 256 bytes at most with wildcards.
- `ignore_case` is for text, ASCII letters only, and exact comparisons.
- With `all`, a number is searched for in the six signed and floating point
  types. The same address may appear once per type, and each result has its own
  `type`. Only `exact` and `between` can start such a search.
- `pause` stops the game during the scan. It is always resumed, even when the
  daemon fails or is interrupted.

```json
{"total": 2, "offset": 0, "limit": 100, "type": "int32",
 "items": [{"addr": "0x7f12a0", "value": "95", "prev": "100",
            "module": "Game.exe", "offset": "0x2340"}]}
```

`value` is read when the page is asked for. `module` and `offset` are there
only when the address belongs to a module.

### Names of values

`POST /api/v1/names` `{"addrs": ["0x7f12a0"]}` (1 to 200) →
`{"items": [{"addr", "name", "object"}]}`

The name the game itself gives to the field at this exact address, and the
class of the object that holds it. Addresses without a name are left out. Only
64-bit Unity games built with IL2CPP keep such names. They come from the game:
show them, never interpret them.

## Reading, writing, freezing

### Where a value is

An item of `/read`, `/freeze` or a watch list gives its place as:

- `addr`: an absolute address; or
- `module` and `offset`: a place in a program file of the game;
- and optionally `pointer`, at most 16 offsets followed in order. Each step
  reads a pointer at the current address, then adds the offset.

### Reading

`POST /api/v1/read` `{"items": [{"type", "size", "addr"}]}` (1 to 200) →
`{"items": [{"addr", "type", "value", "module", "offset", "error"}]}`

The answers are in the order of the request, with the final address. `error` is
`efault`, `bad_addr`, `bad_type`, `bad_size` or `unresolved`; `value` is then
`null`.

### Writing

`POST /api/v1/write`

```json
{"type": "int32", "value": "999", "addrs": ["0x7f12a0"], "confirm": false}
```

The list of addresses is required (1 to 1000): there is no way to say "write
everywhere". Before anything is written, the server checks that:

1. no anti-cheat is present, else 403 `write_guard`. `serve
   --allow-anticheat-writes` lifts it;
2. each value fits in a single writable region, else the address is refused;
3. the region holds no code, else 428, until `"confirm": true` is sent.

→ `{"requested": 2, "written": 1, "failed": [{"addr", "reason"}]}`, with status
207 when some addresses failed.

### Freezing

| Request | Answer |
|---|---|
| `POST /api/v1/freeze` `{"interval_ms", "items", "confirm"}` | `{"items": [{"id", "addr", "type", "value"}]}` |
| `GET /api/v1/freeze` | `{"interval_ms", "items": [...]}` |
| `DELETE /api/v1/freeze/{id}` | `{"removed": true}` |
| `POST /api/v1/freeze/clear` | `{"removed": 3}` |

A frozen value is written again every `interval_ms` (50 to 5000). Creation
follows the rules of `/write` and is all or nothing. 200 values at most.

Each item of the list also has `writes`, `failures` (in a row) and
`last_error`: `efault`, `outside_region`, `guard`, `exec_region`,
`permission_denied` or `unresolved`. A freeze is removed after 10 failures in a
row. One whose path leads nowhere is only suspended, and starts again by itself:
that happens whenever the player goes back to the menu of the game.

The address of a path is computed again before every write, and goes through the
same checks. Confirming a region that holds code only counts for the address
seen at that time.

## Watch lists

| Request | Answer |
|---|---|
| `GET /api/v1/watchlists/{key}` | `{"key", "entries": [...], "updated_at"}` |
| `PUT /api/v1/watchlists/{key}` `{"entries": [...]}` | the same |
| `GET /api/v1/watchlists/{key}/export` | a `.CT` file; the header `X-Redeck-Skipped` counts the entries left out |

500 entries and 256 KiB at most. An entry:

| Field | Rule |
|---|---|
| `id` | required, unique, up to 64 characters `[A-Za-z0-9._:-]` |
| `label` | up to 64 characters |
| `type`, `size` | any type but `all` |
| `addr`, `module`, `offset`, `pointer` | [where the value is](#where-a-value-is) |
| `process_token` | process in which `addr` was found |
| `source` | `{"table", "entry"}`: where it comes from |
| `freeze` | `{"value"}`: last frozen value |

Unknown fields are refused.

## Cheat tables

`.CT` files of Cheat Engine. See [CHEAT_TABLES.md](CHEAT_TABLES.md) for what is
supported.

| Request | Answer |
|---|---|
| `GET /api/v1/tables/{key}` | `{"items": [{"id", "name", "added_at", "counts", "made"}]}` |
| `POST /api/v1/tables/{key}?name=…` | the summary; the body is the file itself, 2 MiB at most |
| `GET /api/v1/tables/{key}/{id}` | the entries |
| `DELETE /api/v1/tables/{key}/{id}` | `{"removed": true}`, once its cheats are undone |
| `GET /api/v1/tables/{key}/{id}/export` | the original file, byte for byte |

`counts` is `{"values", "patches", "unsupported"}`. An import is refused with
400 and `details.reason`: `invalid_table`, `table_too_large` or `table_limit`.

```json
{"id": "9f0c5e1d2a3b4c5d", "name": "Game.CT", "truncated": false,
 "entries": [
   {"id": "1", "label": "Player", "kind": "group", "children": [
     {"id": "2", "label": "High jump", "kind": "patch", "state": "inactive"},
     {"id": "4", "label": "Coins", "kind": "value", "type": "int32", "size": 4,
      "choices": [{"value": "0", "label": "None"}],
      "address": {"module": "Game.exe", "offset": "0x40", "pointer": ["0x10"]},
      "resolved": "0x7f12a0"},
     {"id": "7", "label": "Script", "kind": "unsupported",
      "reason": "lua", "detail": "{$lua}"}]}],
 "unsupported": [{"reason": "forms", "detail": "Form1"}]}
```

- An address starts from one of `module`, `symbol` (a name a script defines) or
  `absolute`. The module `$process` is the main program of the game.
- `resolved` is the address right now, absent when it leads nowhere.
- Empty fields are left out. The tree is cut at 5000 entries, and `truncated`
  tells it.

### Turning a cheat on or off

`POST /api/v1/tables/{key}/{id}/patches/{entry}`
`{"enabled": true, "confirm": false}` → `{"state": "active"}`

The client never sends code nor addresses: they come from the table. Turning a
cheat on always asks for a confirmation, once the original bytes were checked.
`details.adds_code` tells that the cheat adds code to the game.

| `state` | Meaning |
|---|---|
| `inactive`, `active` | off, on; read in the memory of the game |
| `mismatch` | the bytes are not those of the table: another version of the game |
| `unavailable` | cannot be told: `no_process`, `module_not_found`, `permission_denied`, `not_checked`, `other_bits` |

| Status | Code | Meaning |
|---|---|---|
| 409 | `patch_mismatch` | other bytes; or `module_not_found`, `overlap` (with the `table` and `entry` in the way), `restore_failed`, `shared_memory` |
| 409 | `pattern_not_found`, `pattern_ambiguous` | the code was not found, or found several times |
| 409 | `no_room` | no free place near the code of the game |
| 409 | `other_bits` | the script is for 32-bit games and this one is 64-bit, or the reverse |

Two entries that change exactly the same bytes are one cheat: they switch
together. Everything is undone when the cheat is turned off, when the session
ends, when the table is deleted and when the daemon stops. A cheat left by a
daemon that was killed is found again; turning it off then asks for a
confirmation too.

### Finding values again

`POST /api/v1/tables/{key}/{id}/locate`

```json
{"symbol": "hero", "known": [{"entry": "5", "value": "8127"}]}
```

Many tables get their base address from a script. When it cannot run, this
finds the same block of memory from 1 to 8 values the player can see.

→ `{"matches": [{"score", "items": [{"entry", "addr", "value"}]}], "truncated"}`,
10 at most, best first. The game is only read. 30 seconds at most.

## Permanent addresses

A search for paths of pointers that lead to a value from a fixed place of the
game, so that it is found again after a restart.

| Request | Answer |
|---|---|
| `POST /api/v1/pointers/{key}` `{"targets": [{"id", "label", "type", "size", "addr"}]}` | 202 `{"scan_id"}`; 1 to 32 targets, 60 s at most |
| `POST /api/v1/pointers/{key}/cancel` | `{"cancelled": true}` |
| `GET /api/v1/pointers/{key}` | `{"items": [Search]}`, 20 at most |
| `GET /api/v1/pointers/{key}/{id}` | `Search` |
| `DELETE /api/v1/pointers/{key}/{id}` | `{"removed": true}` |
| `POST /api/v1/pointers/{key}/{id}/verify` `{"targets": [{"id", "addr"}], "process_token"}` | `Search` |

```json
{"id": "1b2c3d4e5f607182", "created_at": "2026-12-24T10:00:00Z", "rounds": 2,
 "same_process": true,
 "targets": [{"id": "a1", "label": "Gold", "type": "int32", "rounds": 2,
              "count": 14,
              "best": [{"module": "Game.exe", "offset": "0x2340",
                        "pointer": ["0x2c", "0x10", "0xa68", "0x0"],
                        "addr": "0x7f12a0", "value": "42876"}]}]}
```

`rounds` counts the different processes in which the paths were checked. A
search alone gives many false paths. The game must be started again, the values
found once more, and `verify` called with their new addresses: it keeps only the
paths that lead there. `best` has 5 paths at most.

A failed `verify` changes nothing. It answers 409 with `same_process` (start the
game again first), `process_changed` (the token is not the one of the attached
process) or `no_path_left` (none of the targets given kept a path: the addresses
are probably wrong). `pointer_limit` tells that 20 searches are already stored.

A search that finds nothing is not stored, and does not prove that no path
exists.

## Making a cheat

The daemon watches which instructions of the game write a value while the user
plays, then turns one of them into a cheat.

| Request | Answer |
|---|---|
| `POST /api/v1/cheats/{key}/watch` `{"addr", "type"}` | `Watch`; the previous one ends |
| `GET /api/v1/cheats/{key}/watch` | `{"watch": Watch}`, or `null` |
| `DELETE /api/v1/cheats/{key}/watch` | `{"stopped": true}` |
| `POST /api/v1/cheats/{key}` `{"watch_id", "writer", "effect", "number", "label"}` | `{"table", "entry"}` |
| `DELETE /api/v1/cheats/{key}/{entry}` | `{"removed": true}`, once it is undone |

```json
{"id": "5c6d…", "running": true, "addr": "0x7f12a0", "type": "int32",
 "value": "95",
 "writers": [{"id": "1", "hits": 3, "module": "Game.exe", "offset": "0x1045",
              "ups": 0, "downs": 2, "last": {"from": "120", "to": "95"},
              "shared": 4,
              "effects": ["block", "no_decrease", "no_increase", "set",
                          "multiply"]}]}
```

- `ups` and `downs` count the changes of the value. `shared` is the number of
  other values the same code writes, often those of enemies; `null` when it is
  not known yet.
- `effects` is empty when no cheat can be made; `reason` tells why:
  `unknown_instruction`, `not_supported` or `own_code` (an active cheat).
- A watch lasts 5 minutes at most. Its own `reason` tells why it ended:
  `stopped`, `timeout`, `too_frequent`, `process_lost` or `failed`. A cheat can
  still be made from it.

| Effect | Result |
|---|---|
| `block` | this code no longer changes the value |
| `no_decrease`, `no_increase` | losses, or gains, are cancelled |
| `multiply` | gains are multiplied by `number`, 2 to 1000 |
| `set` | the value always becomes `number` |

Making a cheat changes nothing in the game. It goes, turned off, in a table of
the game marked `"made": true`, and is used like any other. Errors, all 409:
`watch_ended`, `watch_unavailable` (the system does not allow it),
`watch_busy`, `no_signature` (the code cannot be told from another place of the
game), `no_room` and `patch_mismatch`.

## Events

`GET /api/v1/events` opens a WebSocket. Each message is a JSON object with
`type` and `ts` (milliseconds since 1970).

| `type` | Fields |
|---|---|
| `hello` | `session`, `api`; the first message |
| `session` | `pid`, `session`; after an attach or a detach |
| `scan_progress` | `scan_id`, `done_bytes`, `total_bytes`, `elapsed_ms` |
| `scan_done` | `scan_id`, `count`, `round`, `can_undo`, `duration_ms`, `paused` |
| `scan_cancelled` | `scan_id` |
| `scan_error` | `scan_id`, `error` |
| `game_started`, `game_stopped` | `game`; `app_id` |
| `process_lost` | `pid` |
| `freeze_state` | `items`, `removed: [{"id", "reason"}]` |
| `patch_state` | `key`, `table`, `entry`, `state`, `reason` |
| `pointer_progress` | `scan_id`, `done`, `total` |
| `pointer_done` | `scan_id`, `search` |
| `pointer_error` | `scan_id`, `error` |
| `cheat_watch` | `key`, `watch` |

A client may send `{"type": "ping"}` (answered by `pong`) and
`{"type": "cancel", "scan_id": "…"}`. The server pings every 20 seconds. After a
reconnection, read the session again: events are not replayed.

An event may arrive before the answer of the request that caused it.

## Local files

| File | Content |
|---|---|
| `~/.config/redeck/token` | the token |
| `~/.config/redeck/tls/` | certificate and key |
| `~/.config/redeck/config.json` | optional: `steam_web_api_key`, `steam_id64` |
| `~/.local/share/redeck/watchlists/` | watch lists |
| `~/.local/share/redeck/tables/` | tables |
| `~/.local/share/redeck/pointers/` | searches for permanent addresses |
| `~/.local/share/redeck/scratch/` | snapshots of running scans |
| `$XDG_RUNTIME_DIR/redeck/pairing.txt` | pairing URL, when the output is not a terminal |
| `$XDG_RUNTIME_DIR/redeck/status.json` | `{"clients", "last_auth_at", "started_at"}`, for the Decky plugin |

Folders have mode 0700 and files 0600. Files are written next to their target
and renamed.
