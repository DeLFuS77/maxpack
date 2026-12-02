# `.ffpfs` and `.ffpfsc` image formats (PFS)

A MaxPack `.ffpfs` image is a PS5 game folder (the one `maxpack pack --folder` writes) laid out inside an unsigned
PFS image, the PlayStation File System, to keep on the PC or to send to the console as a single file. A `.ffpfsc` is
the same game's original files in a `.ffpfs` stored compressed inside a second PFS image, a container. This page is
the format that MaxPack for the console reads, so it does not change without a new engine sync. It sits beside the
[`.exfat`](exfat-image.md) and [`.ffpkg`](ffpkg-image.md) formats, whose `maxpack.sums` it shares.

The layout is that of MkPFS 1.1.0 (PSBrew/MkPFS: `mkpfs/pfs.py`, `mkpfs/consts.py`), whose images ShadowMountPlus
(drakmor/ShadowMountPlus 1.7: `include/sm_mount_defs.h`, `src/sm_image.c`, `src/sm_scan.c`) mounts. Both are
GPL-3.0 (only): they were read for their layouts and constants, and no code was taken from either. The engine's PFS
reader is described in [source-images.md](source-images.md).

## The contract

What MaxPack for the console reads:

- version 2, magic 20130315, mode 0x8, block 65536, `nblock` 1, read-only byte 1, 1 at 0x368, a zero seed; 390
  inodes of 0xA8 bytes per block; inodes 0 the super-root, 1 `flat_path_table`, [2 `collision_resolver`], `uroot`,
  the folders, the files, each group in ASCII-lowercase order of path; a file contiguous from `db[0]`, `db[1..11]`
  −1, no indirect blocks, an empty file one block;
- folder entries back to back, `.`, `..`, folders, files, in ASCII-lowercase order, an entry's size
  `(16 + namelen + 1 + 7) & ~7`, a folder's size its whole blocks;
- the path hash `h = h × 31 + toupper(c)` over `"/" + path`, a value `ino | 0x20000000` for a folder and
  `0x80000000 | offset` into the resolver for a hash two paths share;
- times: a file's own date in its four times, `gen_mtime` (the game's newest date) everywhere else;
- `.ffpfsc`: the outer image's blocks 0–5 (header, inodes, super-root, path table, spare block, `uroot`), the inner
  file `<TITLE_ID>.ffpfs` (or `game.ffpfs`) from block 6, flags 0x11, size the stored stream, size2 `N × 65536`;
  the PFSC header `PFSC, 0, 6, 65536, 65536, 0x400, data_start, N × 65536`, `data_start` 0x10000 plus whole blocks
  while the table of `N + 1` offsets does not fit before it; zlib blocks of level 9, a block stored raw when its
  stream is not shorter;
- `maxpack.sums` version 1 at the root of the image that holds the game; in a `.ffpfsc`, `level 0`, a zero
  `archive_id` and every original `loose`;
- file names `<stem>.ffpfs` and `<stem>.ffpfsc`, a stem of 1 to 63 bytes (`-o` may also end `.maxpack-tmp`).

The quick verify reports the same `why` values as for an `.exfat`: `sha256`, `header`, `read`, `missing`, `size`
and `extra`.

## `.ffpfs`

### Layout

All integers are little-endian. Block p starts at byte p × 65536; block numbers in an inode are signed 32-bit (−1 is
"none"). The image is MkPFS's `pack folder --raw --no-compress`: unsigned, unencrypted, case-insensitive, every file
stored as it is.

**The header** (block 0; every byte not listed is 0):

| offset | size | value |
|---|---|---|
| 0x00 | 8 | version 2 |
| 0x08 | 8 | magic 20130315 |
| 0x10 | 8 | 0 (a signed image's seed) |
| 0x18 | 4 | `00 00 01 00` (0x1A: read-only) |
| 0x1C | 2 | mode `0x0008`: case-insensitive; not signed, not encrypted, 32-bit inodes |
| 0x20 | 4 | block size 65536 |
| 0x28 | 8 | `nblock` 1 |
| 0x30 | 8 | the inode count |
| 0x38 | 8 | `ndblock`: the blocks of the image, which is `ndblock × 65536` bytes |
| 0x40 | 8 | the inode-table blocks IB = ceil(inodes / 390) |
| 0x48 | 8 | the super-root, inode 0 |
| 0x50 | 0x310 | the inode table's own record: nlink 1 at 0x52, flags 0x10 at 0x54, size `IB × 65536` at 0x58 and 0x60, the four times `gen_mtime` at 0x68…0x80, blocks IB at 0xB0, and its first block, 1, at 0xD8 |
| 0x368 | 4 | 1 (an unsigned image) |

**Inodes** (0xA8 bytes, 390 to a block from block 1; the last 16 bytes of each table block are zero): mode u16, nlink
u16, flags u32, size i64, size2 i64, four times i64 (atime, mtime, ctime, birth), four nanoseconds u32 (0), uid and
gid u32 (0), two u64 (0), blocks u32, 12 direct i32, 5 indirect i32 (0).

| inode | what | mode | nlink | flags | size and size2 | blocks, db |
|---|---|---|---|---|---|---|
| 0 | super-root | 040555 | 1 | 0x20010 | 65536 | 1, `db[0]` its block, `db[1..11]` 0 |
| 1 | `flat_path_table` | 0100555 | 1 | 0x20010 | its bytes | max(1, ceil(bytes / 65536)), `db[0]`, `db[1..11]` −1 |
| 2 | `collision_resolver`, only when two paths share a hash | 0100555 | 1 | 0x20010 | its bytes | as inode 1 |
| next | `uroot` | 040555 | 3 + its subfolders | 0x10 | its blocks × 65536 | its entries' blocks, `db[0]`, `db[1..11]` −1 |
| next | every other folder, in ASCII-lowercase order of its path | 040555 | 2 + its subfolders | 0x10 | as `uroot` | as `uroot` |
| next | every file, in ASCII-lowercase order of its path (`maxpack.sums` among them) | 0100555 | 1 | 0x10 | its bytes | max(1, ceil(size / 65536)), `db[0]`, `db[1..11]` −1 |

A file is contiguous from `db[0]`; an empty file still has one block of zeros, as MkPFS gives it.

**Folders.** An entry is inode u32, type i32 (2 a file, 3 a folder, 4 `.`, 5 `..`), the name's length i32, the
entry's size i32 = `(16 + namelen + 1 + 7) & ~7`, the name and zeros. A folder lists `.` (itself), `..` (its parent;
`uroot`'s is itself), its folders, then its files, each group in ASCII-lowercase order of the name. Entries follow
each other with no padding to a block boundary, so the entries of a folder of more than about 2,000 names cross a
block, as MkPFS writes them; a reader stops at the first all-zero entry. The super-root lists `flat_path_table`,
then `collision_resolver` when there is one, then `uroot`, with no `.` or `..`.

**The flat path table.** For every folder but `uroot` and every file, the hash `h = (h × 31 + toupper(c)) mod 2^32`
over the bytes of `"/" + path`. One 8-byte record (hash u32, value u32) per distinct hash, in increasing hash order;
the value is the inode, `| 0x20000000` for a folder. For a hash two or more paths share it is `0x80000000 | offset`,
where the hash's group starts in `collision_resolver`: one folder entry per path (its inode, type 3 or 2, the whole
path with its leading `/` as the name), folders first, then 24 zero bytes; the groups are in increasing hash order.
For example `/AB` and `/B#` both hash to 0xb890. With no shared hash there is no resolver, and one zero block (MkPFS's
"spare" block) stands in its place.

**Blocks.** The metadata region: the header (0), the inode table (1 … IB), the super-root (one block), the path table,
the resolver or the spare block, `uroot`'s entries, then each folder's in inode order. The data region follows: the
files, in the order they were written. Inode numbers, entry order, the path table and the resolver follow MkPFS
exactly; the order of the data blocks does not need to (each inode points at its own).

**Times.** A file's inode carries its own date in all four times (nanoseconds 0), whatever it is (0 and dates
before 1970 included); the folders, the super-root, the path table, the resolver and the header's inode-table
record carry `gen_mtime`. Nothing comes from the clock and the seed is zero, so the same game gives the same bytes.

**Names.** Printable ASCII (0x20–0x7E) only, no `/` or `\`, not `.` or `..`, 1–255 bytes, no two names of one
folder equal but for ASCII case, at most 64 folder levels, a path under 1018 bytes, a folder's entries at most 256
MiB, and not `maxpack.sums` (in any case) at the root. A game whose files break these cannot become an `.ffpfs`; it
still can become an `.exfat`, an `.ffpkg` or a `.p5z`.

**Content.** The `--folder` tree (packs, indexes, `fakelib/`, `addcontN/` and `dlc_emu.ini` when there is DLC) plus
`maxpack.sums` at the root, as in an `.ffpkg`. The image has no spare space: it ends at the last block of
`maxpack.sums`. The file name is `<stem>.ffpfs`, with a stem of 1 to 63 bytes.

### How MaxPack writes it

`mp_pack_out_ffpfs` (in `src/pack/mp_ffpfs_out.c`, which the console builds too) writes the image in one pass,
without knowing how much the packs will take, as the `.exfat` and `.ffpkg` writers do:

1. **Plan.** Before the first file, the packing output gets every file it will write with its size (an upper bound
   for `ampr_zstd.index`), the most volumes and their bytes, and the size of the manifest. It refuses every name of
   those files and of `ampr_zstd-NNN.pak` for every volume the plan allows that the image cannot hold, all at once
   (`bad_names`, each one on stderr as `bad name: <path>: <why>`), and a tree without `eboot.bin` and
   `sce_sys/param.json` at its root (`not_a_game`); nothing is created then. It builds the PFS tree of the
   **largest** path set (every planned file, every possible volume, `maxpack.sums`) and takes its metadata blocks
   M_max: the path table, the resolver and every folder of a subset are never larger. It creates the file and
   extends it to M_max blocks.
2. **Files.** Each one starts at the next free block and is written forward, hashed on the way (a volume from byte
   64, its header written into its first 64 bytes at the end of the packs). The rest of its last block comes from
   extending the file when the next one starts, never from writing zeros; an empty file advances one block. The
   original files the folder replaces are not written. A file larger than planned, one the plan does not have or one
   more volume than planned stops it.
3. **Finish.** Every `loose` original must be in the image with its size and SHA-256. `maxpack.sums` goes at the next
   free block. The tree of the paths actually written is built (MkPFS's numbering, a resolver only when needed), its
   metadata is laid from block 0 (it fits in M_max blocks; the reserved blocks it does not use stay zero and no inode
   points at them), `ndblock` is the end of `maxpack.sums`, the file is extended to `ndblock × 65536` bytes, and its
   layout is read back (`mp_ffpfs_check_layout`). An image that does not finish, or does not read back as it was
   written (`verify_failed`), is deleted.

The same input gives the same bytes: numbering, layout and times depend only on the paths, sizes and dates.

### The layout check

`mp_pfs_check_image` (in `src/pack/mp_pfs_check.c`, which the console builds too) checks MaxPack's rules on any PFS
image, a file (`mp_ffpfs_check_layout`) or the image inside a container: the header's fields (`header: <what>`), the
inode count and table, the tree walked from the super-root (each entry's type against its inode's mode, every inode
reached once, the names by the rule above), every file's blocks inside the data region and no two files' blocks
overlapping (`inode N: <what>`), and `ndblock × 65536` the image's size. Then it lays the metadata MaxPack would
write for that tree, its files where the image has them, and compares it with the image's, section by section: the
header, each inode (`inode N: <field>`), the super-root, the path table and the resolver (`flat_path_table`,
`collision_resolver`), and each folder's entries in the order above (`folder /<path>`).

## `.ffpfsc`

### Layout

**The outer image** (as MkPFS's two passes make it: `pack folder --raw --no-compress`, then `pack file --version PS5
--inode-bits 32`): a header as above, `gen_mtime` in its inode-table record; the inode table in block 1 (inode 0 the
super-root at block 2, inode 1 the path table at block 3 with its one record, the spare block 4, inode 2 `uroot` at
block 5 with `.`, `..` and the inner file, inode 3 the inner file); and the inner file from block 6: mode 0100555,
nlink 1, flags 0x11 (read-only and compressed), size the PFSC stream's stored length, size2 the inner image's length
`N × 65536`, blocks ceil(stored / 65536), `db[0]` 6. `ndblock` is 6 + those blocks, and the file is `ndblock × 65536`
bytes. Every time is `gen_mtime`.

**The PFSC stream** (at outer block 6): a 0x30-byte header (`PFSC`, 0, 6, 65536 as u32, then u64 65536, 0x400,
`data_start`, `N × 65536`), the table of `N + 1` u64 offsets at 0x400 (relative to the stream; the first is
`data_start`, the last the stream's length), zeros up to `data_start` = 0x10000, plus whole 64 KiB blocks while the
table does not fit (N + 1 > 8064), then the N blocks in logical order: each one a zlib stream (`78 DA`, level 9)
shorter than 65536 bytes, or exactly 65536 raw bytes when the stream would not be shorter.

**The inner `.ffpfs`**, named `<TITLE_ID>.ffpfs` (`game.ffpfs` when `param.json` gives no TITLE_ID), the name
ShadowMountPlus finds an image inside a container by: the layout above, holding the game's original files (no packs,
no `fakelib`) in ASCII-lowercase order of their paths, the same as their inode order, then `maxpack.sums` with the
blocks of its largest size reserved for it. Its `maxpack.sums` has `level 0`, a zero `archive_id`, every original
`loose`, and no `volume` record. The file name is `<stem>.ffpfsc`, with a stem of 1 to 63 bytes.

### How MaxPack writes it

The layout is fixed at plan, as a `.ffpfsc` has no volumes and its sizes are known: every block position, inode,
folder and path-table record of the inner image is computed from the exact sizes before the first byte, and every
inner metadata block is deflated then, but the one inode block that holds `maxpack.sums`'s inode, which is stored
raw and written at the end. The files must come in the planned order with their planned sizes; their bytes go block
by block into the PFSC encoder (a file's last block zero-padded, an empty file one zero block), which deflates them
on its own workers and gives the same bytes for any number of them. At the end, `maxpack.sums` goes into its
reserved blocks, its inode is patched into the raw block, then the PFSC header and table and the outer image's
blocks 0–5 are written, and the image is read back.

In detail, `mp_pack_out_ffpfsc` (in `src/pack/mp_ffpfsc_out.c`, which the console builds too):

1. **Plan.** Every planned file must be one of the game's own (`MP_ROLE_LOOSE`), and the plan may have no volumes
   ("a .ffpfsc holds the game's own files only"). The names and the game files are checked as for an `.ffpfs`
   (`bad_names`, `not_a_game`). Each planned file carries its exact size and its date (`mp_plan_file.mtime`), as its
   inode is laid now. The inner tree is that of the files and `maxpack.sums`. Its metadata comes first, then the
   files one after another in ASCII-lowercase order of their paths (an empty file one block), then
   `ceil(mp_sums_size_max(…) / 65536)` blocks for `maxpack.sums`. That end is `N`. The file is created and the PFSC
   encoder starts after the outer image's six blocks. It gets the inner metadata: each block deflated, but the inode
   block that holds `maxpack.sums`'s inode, which is kept raw (zeros for now).
2. **Files.** Each one must be the next of that order, with its planned size and date. Anything else stops the
   image with "not the planned file: <path>". More bytes than planned stop it with "larger than planned", fewer at
   its end with "smaller than planned". Its bytes are hashed and go into the encoder, its last block zero-padded.
3. **Finish.** The finish step:
   - checks every `loose` original against the files written;
   - puts `maxpack.sums` (level 0, a zero `archive_id`) into its blocks, with zero blocks to its reservation;
   - finishes the stream (the PFSC header and table);
   - writes the inode block again with `maxpack.sums`'s real size, over the raw block;
   - lays the outer image's blocks 0–5 for one compressed file, `<TITLE_ID>.ffpfs` from the manifest's TITLE_ID
     (`game.ffpfs` without one, or with one that is not letters, digits, `-` and `_`);
   - extends the file to `ndblock × 65536` bytes;
   - reads its layout back (`mp_ffpfsc_check_layout`).

   An image that does not finish, or does not read back, is deleted.

### The layout check

`mp_ffpfsc_check_layout` (in `src/pack/mp_pfs_check.c`) checks three things in turn:

- **The outer image's structure** (`outer: <what>`): a header as MaxPack writes it, `uroot` holding exactly one
  file, its flags 0x11, and its blocks inside the image. Only the structure is checked, so another tool's container
  of a MaxPack `.ffpfs` passes.
- **The PFSC header and table** (`pfsc: <what>`): the fields above, the first offset `data_start`, each block 1 to
  65536 bytes with the offsets increasing, and the last offset the stored length.
- **The inner image**, read through the stream (`inner: <what>`), with `mp_pfs_check_image`'s checks.

It gives the outer size, the stored length, `N`, `data_start`, how many blocks are stored raw, the inner file's
name, and the inner image's layout.

## `maxpack.sums`

The same file as in an `.exfat`, version 1, byte for byte as [the `.exfat` page](exfat-image.md#maxpacksums)
defines it (`mp_sums_write`). In an `.ffpfs` it is an ordinary file at the root, as in an `.ffpkg`; in a `.ffpfsc`,
at the root of the inner `.ffpfs`.

## What the CI checks

The layout check and the quick verify are the engine's own: `mp_pfs_check_image` compares an image with the
metadata MaxPack's writer would lay for it, and it rebuilds that expectation with the writer's own `mp_pfs_meta`,
so a mistake shared by the two would pass. Only `tiny_raw_bytes` (the bytes of a small image written out by hand
in the test), `tools/pfs_ref.py` and MkPFS check the bytes independently. The last two share no code with the
engine:

- **Every machine (`test_pfs_ref`):** `tools/pfs_ref.py` (Python's standard library only), `ls <image>` giving
  `size`, SHA-256 and path of every file and `cat <image> <path>` one file's bytes, enters an `.ffpfsc` through its
  PFSC stream (an exFAT or UFS2 image inside ends with `inner exfat` or `inner ufs2` and exit code 3), and stops a
  folder at its first all-zero entry, as MkPFS does. For each image below and each one `test_ffpfs_write` and
  `test_ffpfsc_write` left in `tmp/pfs_write`, it must list exactly `maxpack.sums`'s stored files plus
  `maxpack.sums`, with their sizes and SHA-256 (a volume's from byte 64). MkPFS's own images of `tests/data` must
  list as the engine reads them, a changed byte of a file or of a PFSC block must show, and the damaged images
  of `make_pfs.py` must be refused.
- **The linux job (`test_pfs_mkpfs`, with `MP_REQUIRE_MKPFS=1`):** MkPFS 1.1.0, installed with pip in a virtual
  environment of its own (only its `mkpfs` command goes on the job's `PATH`). For each of the same images,
  `mkpfs verify` (header, inode ranges and overlap, the path table and the collision resolver, PFSC decoding,
  every file read) exits 0 and prints no error, `mkpfs unpack` exits 0 (MkPFS 1.1.0 has no `extract`: its command is `unpack`), and the files it
  gives are exactly `maxpack.sums`'s, with their SHA-256; for an `.ffpfsc`, the one file it gives is the inner
  `.ffpfs`, verified and unpacked the same way. Elsewhere the test says `skipped`; MkPFS is never installed or run
  on a developer's PC by the tests.

The images, made with the CLI: `basic.exfat` into an `.ffpfs`, and its game without the name that is not ASCII
into an `.ffpfsc`; a game of 3,000 files in its root folder (whose entries cross a 64 KiB block), a 5 MB file that
does not compress, two empty files, one of 64 KiB, and the files `AB` and `B#`, whose paths share the hash 0xb890
(a collision resolver); the same game in volumes of 256 KiB (`--volume-limit 262208`); a `.p5z` of it converted to
an `.ffpfs`, and the `.ffpfsc` made from that `.p5z`.

## What has been tried

On a console, nothing yet: an `.ffpfs` or `.ffpfsc` made by MaxPack has not been mounted by ShadowMountPlus or
MaxPack for the console. What is checked is on the PC, by the engine's tests.
