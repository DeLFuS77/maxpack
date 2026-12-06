// SPDX-License-Identifier: GPL-3.0-or-later
// The inner image of a PS5 package (pfs_image.dat) as its mount reads it, for the Kraken layout:
//
//   [0, data end)          the game's files in afid order, packed byte to byte from 0:
//                          sce_sys/keystone first, then the rest of the sce_sys tree, then every
//                          other folder's files, the folders in pre-order; a file never starts in
//                          the 16-byte unit of the previous start, and once 16 files with bytes
//                          have started in a 256 KiB ublock the next one starts at the next ublock
//                          (as soon as a flat image, each file on a 64 KiB boundary of its own,
//                          would reach that ublock: ps5upload's build_with waits for it, so after
//                          tens of thousands of empty files a ublock can take more than 16 starts;
//                          the layout map refuses a tree where that passes its one-byte deltas)
//   [data end, meta_base)  zeros; meta_base = floor((data end + 4 MiB) / 256 KiB) * 256 KiB
//   [meta_base, mount)     the inner PFS metadata: a superblock block, the inode table (390 inodes
//                          of 0xA8 bytes to a 64 KiB block), the super-root's four entries, the
//                          inode and apr flat path tables, the afid table, one entry stream per
//                          folder (uroot first, pre-order), a guard block; each structure starts
//                          on a 64 KiB block and runs on into as many as it needs
//
// Inodes 0-3 are the super-root and its three tables, the folders follow from 4 in pre-order, then
// the files (folders in post-order, each folder's files by name). Folder entries are `.`, `..`, the
// sub-folders by name, the files by name, 8-byte packed, none crossing a 64 KiB block.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/plan.rs,
// inner.rs and flt.rs at 0341b87.
//
// Deterministic: the bytes depend only on the files' paths, sizes, dates and module flags and on
// gen_mtime, never on their order in files[]. No global state and no OS call.
#ifndef MP_PKG_INNER_H
#define MP_PKG_INNER_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

// One file of the game. module: the file starts with a SELF or ELF header (plan.rs
// is_module_header); it counts only for a file of 4 bytes or more, as plan.rs mark_modules has it.
typedef struct {
    const char *path;
    uint64_t size;
    int64_t mtime;
    uint8_t module;
} mp_pkg_in_file;

// Where a file is. logical: its start in the mount; span: the bytes its blocks cover, from its
// start up to the next file's start (afid order), or its size for the last file. An empty file that
// is not last spans the 1-16 bytes up to the next start, and they are its block of zeros
// (kraken_image.rs plan_blocks); an empty last file spans 0.
typedef struct {
    uint32_t inode, afid;
    uint64_t logical, span;
} mp_pkg_placed;

typedef struct mp_pkg_inner mp_pkg_inner;

// Plans the image (plan.rs build_with(.., spread = true)). files in any order, paths relative to
// the game's folder with '/' between names; sce_sys/keystone must be among them. Refuses, with *e,
// a missing keystone ("no sce_sys/keystone"), a path that is empty or has an empty, "." or ".." name
// or a name over 255 bytes, a path given twice, a path that is both a file and a folder, two paths
// that differ only by letter case, a mount of 1 TiB or more, more than 2^24 - 5 files and folders,
// a folder whose entries pass 2 GiB. The paths are copied.
int mp_pkg_inner_plan(const mp_pkg_in_file *files, size_t n, int64_t gen_mtime, mp_pkg_inner **out, mp_err *e);

// Of files[i] (NULL past the end).
const mp_pkg_placed *mp_pkg_inner_file(const mp_pkg_inner *p, size_t i);
// The index into files of that afid: afid order is the stream order ((size_t)-1 past the end).
size_t mp_pkg_inner_by_afid(const mp_pkg_inner *p, size_t afid);

// The end of the files' bytes in the mount (the largest logical + size).
uint64_t mp_pkg_inner_data_end(const mp_pkg_inner *p);
// Where the metadata starts in the mount (256 KiB-aligned).
uint64_t mp_pkg_inner_meta_base(const mp_pkg_inner *p);
// The mount's size: ndblock x 64 KiB.
uint64_t mp_pkg_inner_mount(const mp_pkg_inner *p);

// The FIH's 0x94 (folders below uroot plus files), 0xF0 (files outside sce_sys, pfs-version.dat
// left out) and 0xF8 (1 + whether the apr flat path table lists anything).
uint32_t mp_pkg_inner_content_inodes(const mp_pkg_inner *p);
uint32_t mp_pkg_inner_app_files(const mp_pkg_inner *p);
uint32_t mp_pkg_inner_flt_count(const mp_pkg_inner *p);

// The bytes of [meta_base, mount), malloc'd, in *region (*len bytes) (inner.rs metadata_region).
// Every file's inode carries the file's own mtime in its four times; the folders, the super-root,
// the tables and the superblock carry gen_mtime. Nanoseconds are 0.
int mp_pkg_inner_metadata(const mp_pkg_inner *p, uint8_t **region, size_t *len, mp_err *e);

void mp_pkg_inner_free(mp_pkg_inner *p);

// A flat path table (flt.rs write): the 0x40-byte header ("\x7FFLT", the count, the hash's seeds),
// then entries[i] = {hash, packed value} as 16 bytes each, sorted by hash (a stable sort: equal
// hashes keep their order). malloc'd in *out, *len bytes. The inner tables are written this way;
// the outer PFS's needs it too.
int mp_pkg_flt_write(const uint64_t (*entries)[2], size_t n, uint8_t **out, size_t *len, mp_err *e);

#endif
