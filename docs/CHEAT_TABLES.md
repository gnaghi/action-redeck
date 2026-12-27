# Cheat tables

What Action ReDeck does with the `.CT` files of Cheat Engine. The reader was
written from public documentation and from synthetic tables; no code of Cheat
Engine was used.

Only the XML format is read. Old binary tables and protected `.CETRAINER` files
are not.

## Values

| In the table | Support |
|---|---|
| Byte, 2, 4 and 8 bytes, float, double | yes, signed or not, shown in hexadecimal if asked |
| String, array of bytes | yes |
| Pointers, any number of levels | yes |
| Addresses relative to the entry above | yes |
| Drop-down lists | shown as choices |
| Binary and custom types | no |

## Scripts

Scripts for Auto Assembler become changes that can be checked before they are
made, and undone. A script is taken as a whole: one line that is not understood
and it is listed as not supported, never applied in part.

| In the script | Support |
|---|---|
| `[ENABLE]`, `[DISABLE]`, comments, `define` | yes |
| `aobscan`, `aobscanmodule`, with wildcards | yes; the pattern must be found exactly once |
| `assert` | yes |
| `db`, `dw`, `dd`, `dq`, `nop` | yes |
| `label`, `registersymbol`, `unregistersymbol` | yes |
| `alloc`, `globalalloc`, `dealloc`, jumps to added code | yes, in Windows games |
| x86 instructions, 32 and 64 bits | the common ones, integer, SSE and x87 |
| Symbols defined by another script | no |
| `createthread`, `loadlibrary`, `readmem`, `reassemble` | no |
| Calls to functions of Windows | no |
| Lua, Mono | never run |

The script must tell the original bytes, in `[DISABLE]`, with `assert` or
through its pattern. Otherwise nothing could be checked, nor undone.

## Reasons

| Code | Meaning |
|---|---|
| `code_injection` | adds code in a way that is not supported |
| `asm_instruction` | an instruction is not known |
| `no_original` | the original bytes are not given |
| `unknown_symbol` | uses a name the table does not define |
| `lua` | Lua script |
| `custom_type`, `binary_type` | type of value not supported |
| `syntax` | not understood |
| `too_large` | beyond the limits below |
| `forms`, `structures`, `files`, `symbols`, `code_list`, `unknown_element` | parts of a table that have no use here |

## Limits

A table is refused beyond 2 MiB, 64 nested levels or 20,000 entries. A script
changes at most 64 places of 256 bytes each.

An original file is kept as it is and can be exported byte for byte. The watch
list can be exported as a new table.

## Two bits of format

The file lists the offsets of a pointer from top to bottom as Cheat Engine shows
them: the *first* `<Offset>` is applied *last*. The API gives them in the order
in which they are applied.

An address that starts with `+` is relative to the final address of its parent,
pointers followed.
