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
- a CR, an uppercase hex digit, or an `end` hash that does not match (damaged), or no `end` line (cut short).

`mp_sums_write` (in `src/pack/mp_sums.c`) writes it and `mp_sums_parse` reads it; the code has no global state and
no OS call outside `mp_platform.h`, so the console builds the same file.
