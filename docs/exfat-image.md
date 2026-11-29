# `.exfat` image format and `maxpack.sums` (version 1)

A MaxPack `.exfat` image is a PS5 game folder (the one `maxpack pack --folder` writes) laid out inside an exFAT
volume, to keep on the PC or to send to the console as a single file. This page is the format that MaxPack
for the console reads, so it does not change without a new engine sync. It sits beside the
[`.p5z` format](p5z-format.md).

## The image

### Boot region

- Sectors 0-11, with the backup at 12-23 byte-identical.
- Jump `EB 76 90`, `"EXFAT   "`, PartitionOffset 0, VolumeLength = file size / 512, FatOffset 128.
- FatLength a multiple of 128 sectors and at least (ClusterCount+2) x 4 bytes; ClusterHeapOffset = 128 + FatLength.
- FileSystemRevision `0x0100`, VolumeFlags 0, shifts 9 (512 B sectors) and 7 (64 KiB clusters), NumberOfFats 1,
  DriveSelect `0x80`.
- VolumeSerialNumber = CRC-32 (zlib's) of the bytes of `maxpack.sums`; PercentInUse = allocated x 100 / ClusterCount.
- Boot code zero, sectors 1-8 ending `00 00 55 AA`, sectors 9-10 zero, sector 11 the checksum repeated.

The geometry is never an option: the volume starts at byte 0, with no partition table.

### Allocation

Every allocation is contiguous and has its FAT chain written (the entries' NoFatChain flag is clear).

- The allocation bitmap at cluster 2 (DataLength `ceil(ClusterCount/8)`).
- The up-case table right after the clusters reserved for the bitmap: the standard 5836-byte table, TableChecksum
  `0xE619D30D`. Readers take every position from the root's `0x81` and `0x82` entries, never from cluster numbers.
- The root, then the other folders in `strcmp` order of their paths.
- The files in the order written, with `maxpack.sums` last.
- Then the free clusters: `ceil(clamp(ceil(data/200), 64 MiB, 512 MiB) / 64 KiB)`, where data is the sum of the
  DataLength of the files. The image size is a multiple of 64 KiB; the free clusters are made by truncating.

### Root and entry sets

- The root holds the `0x83` label (the TITLE_ID when it is 1-11 ASCII characters, else CharacterCount 0), then
  `0x81`, then `0x82`, then the entry sets of its children in `strcmp` order of their UTF-8 names. After the sets
  come zeros, with at least one unused 32-byte slot in every folder.
- An entry set is File `0x85` + Stream `0xC0` + name entries `0xC1`; the NameHash is over the up-cased name (the
  image's own table).
- Flags `0x01`; ValidDataLength = DataLength; an empty file has FirstCluster 0 and DataLength 0; a folder's
  DataLength is whole clusters.
- Attributes: folder `0x10`, file `0x20`, `maxpack.sums` `0x22` (hidden).
- Created, modified and accessed times are the file's mtime in UTC (offset byte `0x80`), the 10 ms fields
  `(mtime & 1) ? 100 : 0`, clamped to 1980-01-01 00:00:00 ... 2107-12-31 23:59:59. Volumes and folders carry the
  game's newest mtime.

### Tree and name

- Exactly the `--folder` tree (loose files, `ampr_zstd-NNN.pak`, `ampr_zstd.index`, `ampr_emu.index`,
  `fakelib/libSceAmpr.sprx`, `addcontN/`, `dlc_emu.ini`), plus `maxpack.sums`. `eboot.bin` and
  `sce_sys/param.json` are at the root. `maxpack.sums` is never listed in `ampr_emu.index`.
- The file name is `<stem>.exfat`, with a stem of 1 to 63 bytes (`-o` may also end `.exfat.maxpack-tmp`, the
  window's temporary name).

### Layout

Cluster c starts at byte ClusterHeapOffset x 512 + (c - 2) x 65536. The sizes come from a bound on the clusters
the image can take, known before the first file is written:

- bound = 1 (the up-case table) + the folders' clusters + the sum of `ceil(size / 64 KiB)` of every file at its
  largest + `ceil(volume bytes / 64 KiB)` + the most volumes (each may end a cluster later than the sum says) +
  the clusters of `maxpack.sums` at its largest + 8192 (the most free clusters, 512 MiB).
- The bitmap's clusters b: the least b with b x 524288 >= bound + b (one bit per cluster, its own included).
- FatLength: (bound + b + 2) x 4 bytes in sectors, rounded up to a multiple of 128; ClusterHeapOffset = 128 +
  FatLength. A bound of at most 16381 clusters (a game of up to about 500 MB) gives FatLength 128 and the heap
  at sector 256.
- A folder takes 32 bytes per entry (File, Stream, and one name entry per 15 UTF-16 units of the name), one
  unused slot at its end, and the root its label, bitmap and up-case entries, in whole clusters. The root is
  sized for every volume the packs may have and for `maxpack.sums`.

The image ends up smaller than the bound, so the FAT may be longer than its ClusterCount needs (the rest is zero),
and the bitmap may take fewer clusters than were kept for it: those stay free (0 in the FAT and in the bitmap)
between the bitmap and the up-case table. ClusterCount is the clusters up to the end of `maxpack.sums`, plus the
free ones.

For example, a game of 7 loose files in 6 folders, two volumes and both indexes (the tests' tiny tree) has the
bitmap at cluster 2, the up-case table at 3, the root at 4, its folders at 5 to 10, the files from 11 and
`maxpack.sums` at 25: 1048 clusters, 68812800 bytes.

### How MaxPack writes it

`mp_pack_out_exfat` (in `src/pack/mp_exfat_out.c`) writes the image in one pass, without knowing how much the
packs will take:

1. **Plan.** Before the first file, the packing output gets every file it will write with its size (an upper
   bound for `ampr_zstd.index`), the most volumes and their bytes, and the size of the manifest. It refuses every
   name an image cannot hold at once (`bad_names`, each one on stderr as `bad name: <path>: <why>`), and a tree
   without `eboot.bin` and `sce_sys/param.json` at its root (`not_a_game`); nothing is created then. Otherwise it
   sizes the folders and the FAT as above, creates the file and extends it to the first cluster of the files.
2. **Files.** Each one starts at the next free cluster, written as it comes and hashed on the way (a volume from
   byte 64, its header written into its first 64 bytes at the end of the packs). The gaps are made by extending
   the file, never by writing zeros. A file dated 0 takes the game's newest date. The original files the folder
   replaces are not written. A file larger than planned, one the plan does not have or one more volume than
   planned stops it.
3. **Finish.** Every `loose` original must be in the image with its size and SHA-256. `maxpack.sums` goes at the
   next free cluster; then the bitmap, the FAT chains, every folder, the up-case table and both boot regions
   (with the CRC-32 of `maxpack.sums` as the serial) are written into the room the plan left, and the file is
   extended over the free clusters to its size. An image that does not finish is deleted.

The same input gives the same bytes: nothing in an image comes from the clock, a random source or the machine.

## `maxpack.sums`

The file at the root of every image, hidden. UTF-8, every line ends in LF (no CR, no BOM), fields separated by one
TAB. exFAT names cannot hold TAB or LF, so a path never breaks a line.

```
maxpack.sums 1
title_id	<TITLE_ID>
content_version	<contentVersion>
title_name	<name, control characters as spaces, at most 127 bytes>
level	<zstd level, 0 without packs>
archive_id	<32 lowercase hex; 32 zeros without packs>
stored	<N>
<file|volume>	<size>	<mtime>	<sha256>	<path>          N lines, strcmp order of path
original	<M>
<loose|packed|replaced>	<size>	<mtime>	<sha256>	<path>  M lines, strcmp order of path
end	<sha256 of every byte before this line>
```

`stored` lists every file of the image but `maxpack.sums`:

- `file`: the SHA-256 of all its bytes.
- `volume` (`ampr_zstd-NNN.pak`): the SHA-256 of bytes 64 to the end. The 64-byte header is checked by its own
  fields (`AMPRZDT1`, version 1, size 64, id = NNN, count = the volume's records, archive_id, size - 64, CRC), as
  `verify --quick` does for a `.p5z`.

`original` lists every file of the dump, as the `.p5z` manifest has it:

- `loose`: in the image at that path with those bytes.
- `packed`: inside the packs.
- `replaced`: not in the image, which holds MaxPack's own file at that path; only a `.p5z` keeps it.

`size` is a decimal u64 and `mtime` a decimal signed Unix time in seconds, as given to the writer (before the exFAT
clamp). Every hash is 64 lowercase hex digits. The `end` line is the last one.

A reader refuses:

- a file over 256 MiB (before reading it);
- a first line other than `maxpack.sums 1` (a higher version says a newer MaxPack wrote it);
- an unknown or out-of-order key, a count that does not match, or records out of `strcmp` order;
- a CR, an uppercase hex digit, or an `end` hash that does not match (damaged), or no `end` line (cut short);
- a path, stored or original, that could not be written under the folder a reader rebuilds the dump in, as a
  `.p5z`'s manifest refuses it: absolute, with a backslash, a NUL, an empty part, `.` or `..`, of 1018 bytes or
  more, with a name of more than 255 bytes, or beginning with a drive letter (`C:`). It is damaged too, and the message names the record
  (`maxpack.sums is damaged (original record 3: ...)`).

The image's own reader (`mp_source_exfat`) refuses a name with a backslash or a NUL, which exFAT cannot hold and a
reader would take for a path, as it refuses `/`, `.` and `..`.

`mp_sums_write` (in `src/pack/mp_sums.c`) writes it and `mp_sums_parse` reads it; the code has no global state and
no OS call outside `mp_platform.h`, so the console builds the same file.

## How MaxPack reads it

- **The quick verify** (`verify --quick`, and the read-back after writing: `mp_exfat_verify_quick` in
  `src/pack/mp_exfat_verify.c`, which the console builds too): the layout above, then every `stored` record read
  once and hashed (a volume from byte 64, its header checked by its own fields), then every file of the image
  that `maxpack.sums` does not list. Each one that does not match is reported with a `why`: `sha256`, `header`,
  `read`, `missing` (listed, not in the image), `size` (in the image with another size) or `extra` (in the
  image, not listed). An image without `maxpack.sums` was made by another tool and is not checked: the code
  `not_maxpack`. One whose layout or `maxpack.sums` does not check is not checked further: the code `invalid`,
  which the full verify and the original dump give too.
- **The full verify** (`verify`: `mp_verify_exfat` in `src/pack/mp_exfat_read.c`): the quick verify, then every
  `packed` original decoded from the image's packs and checked against its SHA-256. A `loose` original is its
  stored copy, so it is not checked again: its `stored` record must give it the same size and SHA-256. A
  `replaced` original is skipped, and said so.
- **The original dump** (`unpack --original`: `mp_unpack_original_exfat`): every original but the `replaced`
  ones, copied from the image (`loose`) or decoded from its packs (`packed`), each checked against its SHA-256
  and dated with its `mtime`; the `replaced` ones are listed as not stored.
- **`info`** takes the title, the version, the name and the dump's files and sizes from `maxpack.sums`, and the
  packs' level from its `level`.

## What the CI checks

`tests/tools/test_exfat_fsck.py` (the ctest `test_exfat_fsck`) makes images with the CLI (a fixture game, a
folder game with 1000 small files, one of 5 MB and accented names, the same in volumes of 256 KiB with
`--volume-limit 262208`, and a converted `.p5z`) and takes the ones `test_exfat_write` leaves in the test's
temporary folder. For each image:

- `tools/exfat_ref.py ls` (a reader that shares no code with the engine) lists exactly the files `maxpack.sums`
  stores, with their sizes, plus `maxpack.sums`;
- **Linux:** `fsck.exfat -n` (exfatprogs) ends with 0;
- **macOS:** `hdiutil attach -nomount -readonly`, `fsck_exfat -n` on the device ends with 0, `hdiutil detach`;
- **Linux, with `MP_MOUNT_EXFAT=1`:** a read-only kernel mount (`sudo -n mount -t exfat -o ro,loop`); the SHA-256
  of every stored file read through the kernel equals `maxpack.sums` (a volume from byte 64); `sudo -n umount`.

Without `fsck.exfat` or `fsck_exfat` the test says "skipped" and ends with 0; with `MP_REQUIRE_FSCK=1`, which
the Linux job and the macOS step of the CI set, that is a failure.

