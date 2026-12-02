# `.ffpkg` image format (UFS2)

A MaxPack `.ffpkg` image is a PS5 game folder (the one `maxpack pack --folder` writes) laid out inside a UFS2 file
system, FreeBSD's fast file system, to keep on the PC or to send to the console as a single file. The console mounts
it as it mounts the `.ffpkg` images of other tools. This page is the format that MaxPack for the console reads, so
it does not change without a new engine sync. It sits beside the [`.exfat` format](exfat-image.md), whose
`maxpack.sums` it shares.

## The image

### Geometry

The geometry is that of `newfs -O 2 -b 65536 -f 65536 -m 0 -S 4096` (FreeBSD 14.3's `mkfs.c`, with no `-i`, `-c`,
`-U`, `-j` or `-L`):

- bsize = fsize = 65536, frag 1, fragshift 0, nindir 8192, inopb 256, sbsize 8192, fsbtodb 7;
- the superblock at byte 65536; sblkno 2, cblkno 3, iblkno 4, dblkno = 4 + ipg/256;
- one inode per 2 frags, minfree 0, optim `FS_OPTSPACE`, metaspace 0;
- maxcontig 16 (1 MiB / bsize), contigsumsize 16, maxbpg 8192, avgfilesize 16384, avgfpdir 64;
- fpg and ipg from `mkfs.c`'s loops (at least 4 groups) applied to the image's **planned bound** U (see
  [Layout](#layout)), not to its final size: an image that compressed well has fewer, larger groups than `newfs`
  would give its final size. ipg = roundup(ceil(fpg/2), 256);
- `fs_flags` 0: no soft updates, no journal and no metadata check hashes (`fs_metackhash` 0). The PS5's kernel is
  based on FreeBSD 11, and check hashes came in 12;
- `fs_clean` 1, `fs_volname` the TITLE_ID when it is 1-31 bytes of `[A-Za-z0-9_.-]`, else empty.

### Allocation

- Cylinder group c spans frags [c·fpg, (c+1)·fpg): its superblock copy at c·fpg+2, its header at c·fpg+3 and its
  inodes at c·fpg+4 ... c·fpg+dblkno−1. In the groups after the first, frags 0 and 1 hold data.
- In group 0, from dblkno on: the summary area (csaddr = dblkno, `howmany(ncg_max·16, 65536)` blocks kept for it,
  `fs_cssize = fragroundup(ncg·16)`), then the root, then `.snap`, then the other folders in `strcmp` order of their
  paths, each sized exactly when the image is planned; then the files.
- The files come in the order written, `maxpack.sums` last. Each one streams forward from the next free frag,
  skipping every group's superblock copy, header and inodes.
- The indirect blocks go where FFS's sequential allocation puts them:
  - right before logical block 12, the single-indirect block;
  - right before block 12+8192, the double-indirect block and then its first single-indirect block;
  - right before each later run of 8192 blocks, one single-indirect block;
  - right before block 12+8192+8192², the triple-indirect block, its first double-indirect block and its first
    single-indirect block (and in that range, a double and a single before each later run of 8192², a single before
    each other run of 8192).
- Final size: data_end is the frag after `maxpack.sums`; spare = `ceil(clamp(ceil(data/200), 64 MiB, 512 MiB) /
  65536)` frags, where data is the sum of the files' sizes and that of `maxpack.sums`; F = data_end + spare.
  - If the inodes need more than ncg·ipg (the highest inode + 1), F grows by whole groups.
  - Then, if r = F mod fpg is 1 ... dblkno, F grows by dblkno + 1 − r: the last group holds more than its metadata.
  - ncg = ceil(F/fpg), and the file is F × 65536 bytes, its gaps made by truncating.
- ncg_max = max(ncg(U), ceil((highest inode + 1) / ipg)) is known when the image is planned.
- A block that nothing uses is free, the ones kept for folders or the summary included.

### Inodes

- 2 is the root, mode 040755; 3 is `.snap`, mode 040775, gid 5, as `newfs` makes it.
- Then the folders in `strcmp` order of path, then the plan's files in `strcmp` order of path, then
  `ampr_zstd-NNN.pak` for NNN < volumes_max, then `maxpack.sums`. A volume number the packs did not use stays a free
  inode.
- uid and gid 0 (`.snap` aside). A file has mode 0100755 (every file is executable, `eboot.bin` must be) and nlink 1;
  a folder has nlink 2 + its subfolders, and `di_dirdepth` its depth from the root.
- `di_blocks` counts the data and indirect blocks in 512-byte sectors.

### Times

- Each file has atime = mtime = ctime = birthtime = the mtime given to the writer, stored as given (UFS2 holds any
  int64), with the nanoseconds 0. A file given mtime 0 takes the game's newest date (gen_mtime), as in an `.exfat`.
- Folders, volumes, `maxpack.sums`, `fs_time`, `fs_old_time` and every `cg_time` carry gen_mtime.

### What would be random

Nothing comes from the clock or a random source:

- `fs_id[0] = mp_crc32(sums, len, 0)` and `fs_id[1] = mp_crc32(sums, len, fs_id[0])`, over the bytes of
  `maxpack.sums`;
- `di_gen` of inode i is `mp_crc32(le32(i), 4, fs_id[0])`, for every inode `cg_initediblk` covers.

### Cylinder groups

As `mkfs.c`'s `initcg` lays them out, with the counts of what is used:

- `cg_initediblk` = MAX(MIN(ipg, 512), roundup(highest used index + 1, 256)), and those inode blocks are written;
- rotors 0, `cg_frsum` all 0, the free-block map, the cluster map and the cluster summary filled;
- each superblock copy has `fs_sblockactualloc` = its own byte offset, and is otherwise the superblock;
- the summary area holds each group's counts, and `fs_cstotal` their sums.

### Folders

- 512-byte chunks: `.` (reclen 12) and `..` first, then the children in `strcmp` order of the name (the root's are
  `.snap`, then its others);
- reclen = `(8 + namlen + 1 + 3) & ~3`, the last entry of a chunk runs to its end, and d_type is set;
- di_size is a multiple of 512, held in whole blocks. A folder is sized for every volume the plan allows; the blocks
  it does not need stay free.

### Tree and name

- Exactly the `--folder` tree (loose files, `ampr_zstd-NNN.pak`, `ampr_zstd.index`, `ampr_emu.index`,
  `fakelib/libSceAmpr.sprx`, `addcontN/`, `dlc_emu.ini`), plus `maxpack.sums`, which is visible: UFS2 has no hidden
  attribute. `eboot.bin` and `sce_sys/param.json` are at the root; `maxpack.sums` is never listed in
  `ampr_emu.index`.
- A name holds no `\`, control character or invalid UTF-8, and `.snap` and `maxpack.sums` (any case) are taken at
  the root. Names of more than 255 bytes, paths deeper than 64 folders and a folder over 256 MiB are refused too,
  as is a folder with more than 32765 subfolders (32764 at the root): the console's kernel holds 32767 links.
- The file name is `<stem>.ffpkg`, with a stem of 1 to 63 bytes (`-o` may also end `.ffpkg.maxpack-tmp`).

### Layout

Frag p starts at byte p × 65536. The geometry comes from a bound U on the frags the image can take, known before the
first file is written: the least U with U ≥ D + ncg(U)·dblkno(U), found by iterating from U = D until it stops
growing, where ncg and dblkno are those of the geometry for U and D is the sum of:

- the summary blocks (`howmany(ncg_max·16, 65536)` for U) and every folder's blocks, `.snap`'s included;
- for each file, `ceil(size_max/65536)` blocks and their indirect blocks;
- `ceil(volume_bytes_max/65536)` blocks, plus volumes_max × (1 + the indirect blocks of a volume that large):
  each volume may end a block later than their sum says;
- the blocks of `maxpack.sums` at its largest, and their indirect blocks;
- 8192 spare blocks (512 MiB), and 2 (frags 0 and 1).

For example, the tests' tiny tree (7 loose files in 6 folders, two volumes and both indexes) has fpg 2064, ipg 1280
and dblkno 9: the summary at frag 9, the root at 10, `.snap` at 11, its folders at 12 to 17, the files from 18 and
`maxpack.sums` at 32, in one group of 1057 frags (69271552 bytes).

### How MaxPack writes it

`mp_pack_out_ffpkg` (in `src/pack/mp_ffpkg_out.c`) writes the image in one pass, without knowing how much the packs
will take:

1. **Plan.** Before the first file, the packing output gets every file it will write with its size (an upper bound
   for `ampr_zstd.index`), the most volumes and their bytes, and the size of the manifest. It refuses every name the
   image cannot hold at once (`bad_names`, each one on stderr as `bad name: <path>: <why>`), and a tree without
   `eboot.bin` and `sce_sys/param.json` at its root (`not_a_game`); nothing is created then. Otherwise it gives the
   inode numbers, sizes every folder, takes the geometry from the bound, places the summary area and the folders,
   creates the file and extends it to the first frag of the files.
2. **Files.** Each one streams forward from the next free frag, hashed on the way (a volume from byte 64, its header
   written into its first 64 bytes at the end of the packs). Before each logical block, its indirect blocks are kept;
   each group's metadata is jumped over. The gaps are made by extending the file, never by writing zeros. The
   original files the folder replaces are not written. A file larger than planned, one the plan does not have or one
   more volume than planned stops it.
3. **Finish.** Every `loose` original must be in the image with its size and SHA-256. `maxpack.sums` goes at the next
   free frag; then the indirect blocks, the folders, every initialized block of inodes, every group's header with its
   superblock copy, the summary and the superblock are written into the room left, the file is extended to its size,
   and its layout is read back (`mp_ffpkg_check_layout`). An image that does not finish is deleted.

The same input gives the same bytes: nothing in an image comes from the clock, a random source or the machine.

### The layout check

`mp_ffpkg_check_layout` (in `src/pack/mp_ffpkg_check.c`, which the console builds too) checks the superblock that
MaxPack writes (magic, `fs_sblockloc` 65536, 64 KiB blocks and frags, frag 1, `fs_flags` 0, `fs_metackhash` 0,
`fs_clean` 1), FreeBSD 14.3's `validate_sblock` checks, that the file is `fs_size` × 65536 bytes, the geometry above,
every group's header (magic, index, sizes and the offsets `initcg` gives) and its free count against its map, every
superblock copy against the superblock, and the summary area and `fs_cstotal` against the groups' counts.

## `maxpack.sums`

The same file as in an `.exfat`, version 1, byte for byte as [the `.exfat` page](exfat-image.md#maxpacksums)
defines it (`mp_sums_write`). In a `.ffpkg` it is an ordinary file at the root. The quick verify reports the same
`why` values as for an `.exfat`: `sha256`, `header`, `read`, `missing`, `size` and `extra`.

## What has been tried

On a console, nothing yet: an `.ffpkg` made by MaxPack has not been mounted by ShadowMountPlus, Kraken Mount or
MaxPack for the console, and none has been played or sent to a real PS5. What is checked is on the PC and in CI, as
the next section says. The FreeBSD check it describes exists in the repository's CI but has not run yet.

## What the CI checks

`tests/tools/test_ffpkg_fsck.py` (the ctest `test_ffpkg_fsck`) makes images with the CLI: a fixture game, a folder
game (1000 small files, one of 5 MB, accented names and a name of 255 bytes, all but the 5 MB one kept loose with
`--keep-loose`, so that their names are on the image and `maxpack.sums` must store them), the same in volumes of 256
KiB with `--volume-limit 262208`, a converted `.p5z` and a copied MaxPack `.exfat`. Each one must pass `maxpack
verify`. The CI's `linux` job runs it with `--keep ffpkg-ci`, which adds the images `test_ffpkg_write` leaves
(`big.ffpkg` among them: several cylinder groups and a file that needs a double-indirect block, made in CI by the
built engine) and `geom.txt`, the geometry `mp_ufs2geom` gives 600, 2048, 8300, 100000 and 1000000 frags, and
uploads the folder.

The `ffpkg-freebsd` job checks them in a FreeBSD 14.3 VM with `tests/tools/ffpkg_freebsd.py`, as root. Linux cannot:
its UFS driver refuses fragments over 4096 bytes, and it has no `fsck_ffs`. For each image, attached read-only with
`mdconfig -a -t vnode -o readonly -S 4096`:

- `fsck_ffs -n -f` ends with 0, reaches Phase 5 and asks nothing;
- `dumpfs`: bsize, fsize, frag, minfree, optim, maxcontig, contigsumsize, maxbpg, avgfilesize, avgfpdir, sbsize
  and nindir are those `newfs -O 2 -b 65536 -f 65536 -m 0 -S 4096` gives a device of the same size; sblkno 2,
  cblkno 3, iblkno 4, ipg = roundup(ceil(fpg/2), 256), dblkno = 4 + ipg/256, and the size in frags is the file's.
  Only the geometry is compared: FreeBSD 14.3's `newfs` turns on soft updates and metadata check hashes for UFS2,
  and a MaxPack image has neither (`fs_flags` 0);
- a read-only kernel mount (`mount -t ufs -o ro`): the regular files are exactly the ones `maxpack.sums` stores,
  plus `maxpack.sums`, each with its size and SHA-256 (a volume from byte 64).

At least one image must have several groups and a double-indirect block. For each size of `geom.txt`, `newfs` on a
sparse file of that size must give the fields `mp_ufs2geom` gives. Last, the job makes `reference.ffpkg`: `newfs`
(soft updates off with `tunefs -n disable`) of the size of the folder game's image, its files copied in with
`cp -Rp` from a read-only mount, checked as above, and uploaded for the console's tests.

On a PC without `fsck_ffs` the test makes and verifies the images and says "skipped" for FreeBSD's checks (ends
with 0); with `MP_REQUIRE_FSCK=1` that is a failure. On FreeBSD, as root, it runs them itself.
