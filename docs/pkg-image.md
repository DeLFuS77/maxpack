<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
# `.pkg`: the PS5 package MaxPack writes

`maxpack pack <game> -o <game.pkg> --pkg` writes a game's own files as a PS5 debug package (FPKG), Kraken-compressed,
that the console installs from its **Package Installer**. It is a package a person makes of a game they own, to
install it as a game of the console instead of mounting an image of it. This page is the format MaxPack writes, for
a reader of the bytes, and what has been tried on a console. [source-images.md](source-images.md) describes the same
container as MaxPack reads it; the command is in [guide.md](guide.md#pack---pkg-a-ps5-package-the-console-installs)
and the window's destination in [pc-window.md](pc-window.md#to-pkg).

The layout and the encoder are a port, in C, of phantomptr/ps5upload (`engine/crates/ps5upload-fpkg`, GPL-3.0-or-later,
at commit `0341b87d3eabcebd5275cd20ba232e9dbefdc119`); see [What it is made from](#what-it-is-made-from). Each C file
says which Rust file it follows.

## What goes in, and what does not

The package holds **the game's original files**, from any source that gives them whole: a dump folder, an image or a
package of another tool, a game packed by another tool (read from its packs), a `.p5z` (the files it was made of) or a
MaxPack image that keeps every file of its dump that a package carries. Such an image need not keep its dump's own
`ampr_emu.index` and AMPR runtime, which MaxPack replaced with its own and only a `.p5z` keeps: the package leaves them
out anyway, so the image is taken (its `not_stored_for_pkg`, below, is 0). One that lacks any other file of its dump
is refused with `not_whole`: make the `.pkg` from the `.p5z`.

Left out, because the console makes it at install or because it is not the game's:

- the AMPR emulator and the packs of a game packed already: `fakelib/libSceAmpr.sprx` (every other `fakelib/` file
  stays), `ampr_emu.index`, `ampr_zstd*`, `ampr_assets*` (LZ4 packs), `ampr_lz4*`, `ampr_commands.bin` and the emulator's logs, and `maxpack.sums`;
- what dump and packaging tools leave behind (the list is ps5upload's): the copies of what the package makes anew,
  in `sce_sys` (the old PlayGo files, `pfsimage.xml`, `param.sfo`, the delta and relocation tables and the like);
  `sce_suppl/`, `sce_sc/`, `decrypted/`, `playgo-languages/`, `playgo-chunks/` and `.gp5-assets/` at the root;
  `*.esbak`, `*.gp4` and `*.gp5`; `entitlements.txt` and `entitlement_key.dat`; and the `.auth_info` sidecars of an
  extraction in `sce_sys`;
- an Unreal game's `<Project>/Saved/` tree.

`maxpack info --json` of a MaxPack image says in `not_stored_for_pkg` how many files of its dump the image does not
keep that a package would need: 0 means the package can be made from that image. The count of the files of the source
a package left out (those above, and from a MaxPack image the files of its dump it does not give back) comes back in
the result of `pack` (`left_out`).

A DLC, a patch or any content that is not a full game is not made a `.pkg` (`not_a_game`), and `--dlc` does not go with
`--pkg`. Names are those of a PFS image (printable ASCII, 1 to 255 bytes, no `\`, not `.` or `..`, no two that differ
only in case, a path under 1018 bytes): every one that breaks the rule is refused at once with `bad_names`.

## The package, top to bottom

```
FIH header (64 KiB) | outer PFS (data first, in the clear) | CNT | SI (a ZIP)
```

All integers are little-endian.

1. **FIH.** `\x7FFIH`, version 1, debug, the outer size and the superblock offset, the SHA3 of the outer superblock
   (the game digest), the CNT offset, the stored inner blocks, the counts of folders and files, the content version,
   the mount size and the length and SHA3 of the layout map.
2. **The outer PFS**, stored **in the clear**: every block as it is, with the marker `PPRPLAIN-NOAUTH!` at the
   superblock's 0x370 and at the CNT's 0x4A0, SHA3 block digests, and the signature tree and the superblock's ICV
   computed as for an encrypted one. Nothing is encrypted. The console mounts a package nobody signed with Sony's keys
   through that marked path: ps5upload's notes say the console serves only an image marked this way without
   authenticating it. The data blocks come
   first (`pfs_image.dat`, then `naps_pkg_layout.dat`), then the superblock (version 2, magic 20130315, mode 0x0D,
   blocks of 64 KiB), the inode table, the super-root, the flat path table, the signature blocks and `uroot`.
3. **`pfs_image.dat`**: the game's files as an inner PFS image, in Kraken blocks. The mount (logical) space is the
   files in `afid` order (`sce_sys/keystone` first, at 0; then the `sce_sys` tree; then the other folders' files),
   packed byte to byte with two spread rules (a file never starts in the 16-byte unit of the previous one's start, and
   at most 16 files start in each 256 KiB unit); then zeros up to the metadata, then the inner PFS metadata. Each file
   is cut from its own start into blocks of at most 256 KiB that never span two files, and each block is two halves,
   each coded as LZ, LZ with delta literals, or raw, as is best for it. The stored image is the blocks back to back,
   padded to 64 KiB. No block-info table and no metadata container.
4. **`naps_pkg_layout.dat`**: the map the console reads to find each block (a count of files and of blocks, then one
   72-bit record per block, with an anchor opening every window of 16 records and the terminator never at the last
   place of a window). It is checked against a port of ps5upload's `check_descriptor` before it is written.
5. **CNT**: the entries the console installs from, in ps5upload's set and order: `param.json`, the trophy and user data
   files and the NP files (also in the image), the art (in the CNT only), `playgo-scenario.json` and the licence
   (entries 0x0400 and 0x0401, see below); its header carries the DRM type, the version date and hash, the
   digests and the marker.
6. **SI**: a ZIP of the members that need no secret (`naps_meta_300`, `301`, `302` and `308`, `pfsimage.xml`,
   `playgo-chunk.dat` and `config/<content ID>/playgo-chunk.crc`), dated with the game's newest file date.

Nothing comes from the clock or from a random source, and the bytes do not depend on `--threads`: the same game gives
the same package. Every time field of the outer and the inner image is 0, as Sony's own plaintext packages and
ps5upload's have it, so a MaxPack `.pkg` read back as a source gives files dated 1970.

### The compression

Kraken, with an encoder ported from ps5upload's (itself written from powzix/ooz, GPL-3.0-or-later). The levels are
`stored` (the same layout, every half raw), `fast`, `balanced` (the default) and `smallest`. The shape of what the
console accepts, as ps5upload found it on hardware, is a rule of the encoder: offsets coded the traditional way,
arrays raw unless a Huffman table pays (code lengths 1 to 11), no match closer than 8 bytes, no match shorter than 4
for a new offset or 2 for a recent one, at most 512 length escapes in a half, and a half is kept compressed only if it
saves more than a fiftieth of its size. Every block is decoded at once with MaxPack's own decoder and compared, and
passes a strict check of those forms, before it is kept. The bytes at `balanced` and `smallest` need not equal
ps5upload's (its price estimates use floating point); they are the same kind of stream, and a round trip checks them.

### `param.json`

`sce_sys/param.json` goes into the package rewritten, and only these values change: `applicationDrmType` becomes
`standard`; `versionFileUri` is cleared; `originContentVersion` and `targetContentVersion` are removed;
`addcont.serviceIdForSharing` is blanked; `contentId` and `titleId` are made to agree with the package's content ID
(which is taken from `param.json`); and **`kernel.appSizeInGib` is removed**. `requiredSystemSoftwareVersion` is left
as it is. Removing `kernel.appSizeInGib` comes from a console test (firmware 13.60, kstuff-ng 1.04; see
[What has been tried](#what-has-been-tried)): the large game declared it, and the console refused to mount its package;
it started once `kernel.appSizeInGib` was removed by hand from the installed copy of its `param.json`; the engine now
leaves it out of the package itself, and a package written that way has not been installed yet. One more effect of
leaving it out: on firmware 11.xx–12.xx ps5upload says the install size check counts `appSizeInGib`; without it a
package over 256 GiB may be refused there — not tried.

### PlayGo

PlayGo is regenerated, not copied: `playgo-chunk.dat`, `playgo-hash-table.dat`, `playgo-ficm.dat` and
`playgo-scenario.json` are written as ps5upload does, from the game's own counts. One chunk, or as many as the game
declares: the largest of 1, the number at 0x0A of its `playgo-chunk.dat` and 1 plus the highest Unreal `pakchunk<N>` in
the names of its `.pak`, `.utoc` and `.ucas` files; at most 255; the game's own languages (from its `playgo-scenario.json`, else its language mask, else every
language). The game's own PlayGo files are not copied.

A game whose `playgo-scenario.json` declares more than one play mode keeps its own layout instead (ps5upload's
`OwnLayout`): its chunk count, each chunk's record and label, its scenarios and default, its language mask and its
`playgo-scenario.json` as it is. Where the chunks lay in the game's own image is not kept: chunk 0 holds the game, and
every other chunk is 1 MiB of zeros in `playgo-chunks/NNN.bin`, stored raw on 64 KiB units of its own after the game's
data. When its `playgo-chunk.dat` is missing or does not agree with the scenario file, the package is generated with one
play mode and the engine says why.

### The licence and the keystone are the game's own

MaxPack never makes a licence or a keystone. `sce_sys/license.dat` goes into the CNT (with `license.info`) only when
it is 1024 bytes, starts `RIF\0`, holds the package's content ID and carries the initialisation vector that content ID
gives; checks that need no key. A game that has none of that stops with `no_licence`, and one without `sce_sys/keystone`
with `no_keystone`: it is not given a made-up one. The keystone goes into the image as it is.

The executables that are fake-signed already (`eboot*.bin`, `*.elf`, `*.self`, `*.prx`, `*.sprx`) go in as they are,
with the content ID in their NPDRM block set to the package's, as ps5upload's builds write it. One that is a plain ELF
is not signed by MaxPack: the conversion stops with `unsigned_executables` and lists them.

### Keys: only Sony's public RSA moduli

The CNT's entry keys (entry 0x0010), the mount image (0x0020) and the header wrap (at CNT+0x1000) are RSA-3072 wraps
under the public moduli of Sony's publishing tools, the values ProsperoPkgTool, Alembic and ps5upload carry. They are
public-key encryptions: **no secret key and no private key is in MaxPack**, and none is derived or fetched. They live in
one file, `src/pack/mp_pkg_keys.c`. The licence's AES key, the keystone's HMAC keys and the NAPS XTS keys, which are
Sony's secrets, are never used. For that reason `naps_meta_18.dat` (which is encrypted with a fixed Sony key) is not
written; it was not needed on the console (see below).

### Checked before it counts

The package is written in one pass over the source. Then MaxPack opens it with its own reader and reads every file
back, comparing each file's SHA-256 with what went in (`param.json`: with its rewritten bytes). One that fails is
deleted (`verify_failed`). A package carries no `maxpack.sums`, so `verify` does not take a `.pkg`; the read-back is
its check.

### Size limits

A package over 1 TiB, the format's cap, is refused with `too_big`. One whose size plus the room its `param.json` keeps
for add-ons (`acSizeInGib`) passes **450 GiB** is written, with a warning: that is the ceiling ps5upload gives for 13.x,
from a firmware analysis; neither ps5upload nor MaxPack measured it. By ps5upload's analysis, firmware 13.x installs
such a package but does not start it.

## What has been tried

On 6 and 7 December 2026, on a PS5 on firmware 13.60. The packages were copied to the root of an exFAT USB drive and
installed from Debug Settings › Game › Package Installer, with MaxPack for the console closed during the install.

- With **Kstuff Lite 1.11** (fake packages up to firmware 11.60), a package installed but did not start
  (`sceFsMountPprPkg` 0x80020016). With **kstuff-ng 1.04**, it started.
- A 9.5 GB game, 8.44 GB as a balanced package, installed and started.
- A 580.6 GB game, 216.18 GB as a balanced package, installed on an M.2 drive in about 9 minutes. Its `param.json`
  declared `kernel.appSizeInGib` as 320, and the console refused to mount the package ("appSizeInGib should not be
  specified for the configuration"): the system showed "Please wait..." and hung when the game was closed. It started
  once `kernel.appSizeInGib` was removed by hand from the installed copy of its `param.json`; the engine now leaves it
  out of the package itself, and a package written that way has not been installed yet. Started that way, it played
  its opening scene smoothly, with its textures loaded.
- Not needed on the console: `naps_meta_18.dat` and any secret key.
- A title MaxPack for the console had registered already (played from its `.p5z`) made the installer ask whether to
  overwrite it: yes. MaxPack for the console 1.4.1 then sees the installed copy and does not register or mount the
  title's `.p5z`.

Nothing else was tried: other firmware versions, other kstuff versions and other games are not covered by this.

### On the PC

On an AMD Ryzen 9 7950X3D (16 cores, 32 threads, 64 GB), with the sources and the outputs on USB SSDs or NVMe: the
580.6 GB game, from its `.p5z`, became the 216.18 GB package in 3836 s (about 151 MB/s of game data, the read-back
included); the 9.5 GB game became the 8.44 GB package in 68 s (about 140 MB/s). The size of the package of the large
game is close to that of Sony's own package of the same game.

## What it is made from

The package writer is a port of phantomptr/ps5upload's `ps5upload-fpkg` crate at commit
`0341b87d3eabcebd5275cd20ba232e9dbefdc119` (GPL-3.0-or-later): the Kraken encoder (`kraken.rs` and `kraken/huff.rs`),
the PFS, CNT, SI and FIH writers, PlayGo and the content-ID rewrite of fake SELFs (`fself.rs`). The layout map and the
encoder are ps5upload's; packages MaxPack wrote installed and started on the console as
[What has been tried](#what-has-been-tried) tells, the large game's after a hand edit. The public moduli are those named above. [THIRD_PARTY_NOTICES](../THIRD_PARTY_NOTICES) lists these and the rest of what MaxPack uses.

## What the CI checks

A Linux job added to the repository's CI in 1.6.0 builds ps5upload's own verifier and extractor from that
commit, and checks that its verifier accepts a stored and a balanced package MaxPack wrote and that its extractor
gives back the game's files (except those a package leaves out and the licence pair, which that reader does not take
from the CNT). It is a check the CI makes on each change, not a result this page reports. Nothing of ps5upload is
built or run on a user's PC.
