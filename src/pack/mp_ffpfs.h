// SPDX-License-Identifier: GPL-3.0-or-later
// MaxPack .ffpfs images: a game folder inside an unsigned PFS image (MkPFS's raw layout, every file stored as is)
// that the PS5 mounts, with maxpack.sums at its root. The format is in docs/pfs-image.md. The writer
// (mp_ffpfs_out.c) is a packing output; the name rule and the layout check (mp_pfs_check.c) are built by MaxPack
// for the console too, so they have no global state and no OS call outside mp_platform.h.
#ifndef MP_FFPFS_H
#define MP_FFPFS_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"
#include "mp_exfat.h"
#include "mp_image.h"
#include "mp_pack.h"

#define MP_FFPFS_STEM_MAX 63   // bytes of an image's name without .ffpfs or .ffpfsc

// The read-back after writing: its progress and what may cancel it (as for an .exfat).
typedef mp_exfat_opts mp_ffpfs_opts;

// The image at path as a packing output, with the life cycle of mp_pack_out_ffpkg: o NULL is no progress and no
// cancel; the file must not exist; plan checks every name at once (each refused one on stderr as "bad name:
// <path>: <why>"), that the tree is a game's (eboot.bin and sce_sys/param.json at its root), takes the metadata
// blocks of the largest tree the plan allows (every file, every volume, maxpack.sums) and creates the file cut to
// them. Every file then streams forward from the next free block, contiguous; finish writes maxpack.sums last, lays
// the metadata of the files written (header, inodes, super-root, path table, resolver, folders) from block 0, cuts
// the file to the end of maxpack.sums and reads it back before it counts as done. destroy deletes an image that
// did not finish.
int mp_pack_out_ffpfs(const char *path, const mp_ffpfs_opts *o, mp_pack_out *out, mp_err *e);
// Why the output stopped, as a code for a front end: NULL, "bad_names", "not_a_game" or "verify_failed".
const char *mp_pack_out_ffpfs_code(const mp_pack_out *out);

// 1 when the file name of path is <stem>.ffpfs (or <stem>.ffpfsc) (ASCII case-insensitive), or that name and
// .maxpack-tmp, with a stem of 1 to MP_FFPFS_STEM_MAX bytes; else 0.
int mp_ffpfs_image_name_ok(const char *path);
int mp_ffpfsc_image_name_ok(const char *path);

// What mp_pfs_check_image read of an image: its bytes, ndblock, the inode count, the inode-table blocks, the
// metadata blocks, the folders (uroot included) and files, the hashes the collision resolver holds, and the time
// of the header's inode-table record (gen_mtime).
typedef struct {
    uint64_t size, ndblock, ninodes, iblocks, meta_blocks, dirs, files;
    uint32_t collisions;
    int64_t time;
} mp_pfs_layout;

// Checks that img has the layout MaxPack writes (docs/pfs-image.md): the header's fields ("header: <what>"), the
// inode count and table, every inode's mode, flags, size and blocks ("inode N: <what>"), no two files' blocks
// overlapping, the super-root, the path table and the resolver recomputed from the tree ("flat_path_table",
// "collision_resolver"), each folder's entries in the Contract's order ("folder <path>"), and ndblock x 65536 the
// image's size. 0 and l filled, or -1 with e saying what does not match.
int mp_pfs_check_image(mp_image *img, mp_pfs_layout *l, mp_err *e);

// mp_pfs_check_image on the file at path.
int mp_ffpfs_check_layout(const char *path, mp_pfs_layout *l, mp_err *e);

#endif
