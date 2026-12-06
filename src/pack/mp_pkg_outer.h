// SPDX-License-Identifier: GPL-3.0-or-later
// The outer PFS of a PS5 package, stored in the clear (ps5upload's ImageMode::PlaintextNoAuth): the
// shape kstuff mounts for a package nobody signed with Sony's keys. 64 KiB blocks, in this order:
//
//   [0, inner)              pfs_image.dat, the stored inner image, as it is
//   [inner, sb)             naps_pkg_layout.dat, its layout map, the last block padded with zeros
//   sb                      the superblock: version 2, magic 20130315, mode 0x0D, block 0x10000, five
//                           inodes, the block count; the inode table's signature record (its digest
//                           at 0xB8, its block at 0xD8); 1 at 0x36C; the marker PPRPLAIN-NOAUTH! in the
//                           seed slot at 0x370; at 0x380 its ICV, SHA3-256 of its first 0x5A0 bytes
//                           with the ICV zeroed
//   sb + 1                  the inode table: five signed 32-bit inodes of 0x2C8 bytes (0 the
//                           super-root, 1 its flat path table, 2 uroot, 3 pfs_image.dat, 4
//                           naps_pkg_layout.dat); each has 12 direct and 5 indirect records of
//                           {SHA3-256 of the block, 32-bit block} at 0x64, 36 bytes apart
//   sb + 2                  the super-root's entries: inode_flat_path_table, uroot
//   sb + 3                  the flat path table: pfs_image.dat and naps_pkg_layout.dat
//   sb + 4 ...              the indirect tables of pfs_image.dat, then those of naps_pkg_layout.dat
//                           (only once it passes 12 blocks); 1820 records to a block, each level's
//                           tables before their parent; slot k of an inode is the root of a tree
//                           k + 1 tables deep
//   last                    uroot's entries: ".", "..", pfs_image.dat, naps_pkg_layout.dat
//
// Nothing is encrypted and nothing comes from a seed: the seed slot holds the marker. Every date is
// the one given to mp_pkg_outer_new, its nanoseconds 0: the package writer gives 0 (D11), as
// stream.rs image_time is for a plaintext package.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/outer_write.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#ifndef MP_PKG_OUTER_H
#define MP_PKG_OUTER_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

// The 16 bytes of the superblock's seed slot (0x370) and of the CNT's (0x4A0) in a package stored in
// the clear (lib.rs PLAINTEXT_MARKER).
#define MP_PKG_MARKER "PPRPLAIN-NOAUTH!"

typedef struct mp_pkg_outer mp_pkg_outer;

// The layout (outer_write.rs layout) of an outer PFS around a stored inner image of inner_len bytes
// (a multiple of 64 KiB, not 0) and a layout map of naps_len bytes (not 0). Refuses, with *e, what is
// not that, an inner image or a map past 2^32 - 1 blocks (max_inner_blocks: the records' block field
// is 32-bit) and an outer image of more than 2^32 - 1 blocks. gen_mtime: every date of the outer
// PFS (seconds; the package writer gives 0).
int mp_pkg_outer_new(uint64_t inner_len, uint64_t naps_len, int64_t gen_mtime, mp_pkg_outer **out, mp_err *e);

// The mount the stored image expands to (mp_pkg_inner_mount): pfs_image.dat's second size (0x10 of
// its inode), as ps5upload's streaming writer passes metadata_blocks' mount_size for a Kraken image.
// Unset, the second size is inner_len, a stored image's own mount (mount_size None). Before
// mp_pkg_outer_metadata.
void mp_pkg_outer_set_mount(mp_pkg_outer *o, uint64_t mount);

// The data blocks: pfs_image.dat's, then naps_pkg_layout.dat's. The superblock's block (it equals
// the data blocks). The whole outer image's blocks.
uint64_t mp_pkg_outer_data_blocks(const mp_pkg_outer *o);
uint64_t mp_pkg_outer_sb_block(const mp_pkg_outer *o);
uint64_t mp_pkg_outer_blocks(const mp_pkg_outer *o);

// The metadata (outer_write.rs metadata_blocks): the bytes of blocks [sb, blocks), in block order,
// malloc'd in *meta (*len bytes). digests[i]: SHA3-256 of data block i, mp_pkg_outer_data_blocks of
// them; the map's last block is digested padded with zeros to 64 KiB, as it is stored.
int mp_pkg_outer_metadata(mp_pkg_outer *o, const uint8_t (*digests)[32], uint8_t **meta, size_t *len, mp_err *e);

// The 64 KiB superblock, once mp_pkg_outer_metadata ran (NULL before): its SHA3-256 is the game
// digest the FIH and the CNT carry, and its ICV is at 0x380.
const uint8_t *mp_pkg_outer_superblock(const mp_pkg_outer *o);

// Where the structures are, in 64 KiB blocks of the outer image (outer_write.rs Layout), for the
// install manifest: naps_pkg_layout.dat's first block, the inode table, the super-root's entries, the
// flat path table, uroot's entries. Known from mp_pkg_outer_new on.
typedef struct {
    uint64_t naps, table, root, flt, uroot;
} mp_pkg_outer_layout;
void mp_pkg_outer_layout_of(const mp_pkg_outer *o, mp_pkg_outer_layout *out);

void mp_pkg_outer_free(mp_pkg_outer *o);

#endif
