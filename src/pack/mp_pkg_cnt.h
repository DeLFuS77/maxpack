// SPDX-License-Identifier: GPL-3.0-or-later
// The pieces of a PS5 package around its outer PFS (design §2, D8):
//
//   FIH   the 64 KiB "\x7FFIH" header at byte 0 (fih_write.rs write)
//   CNT   the "\x7FCNT" metadata container after the outer PFS (here, so far, the facts its writer
//         gives the install manifest)
//   SI    the STORED ZIP at the end, which the installer keeps as app.si; its members, in ps5upload's
//         order (stream.rs), without naps_meta_18.dat (encrypted with a fixed Sony XTS key, which
//         never enters MaxPack):
//           common/etc/naps_meta_300.dat, _301, _302, _308   one 48-byte record each, the same
//           common/etc/pfsimage.xml                           the install manifest (mp_pkg_pfsimage.h)
//           common/etc/playgo-chunk.dat                       a copy of the CNT's
//           config/<content ID>/playgo-chunk.crc              CRC-32C per 64 KiB of all before the SI
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/si_write.rs, fih_write.rs, stream.rs and cnt_write.rs at 0341b87.
//
// Deterministic: the ZIP's times come from gen_mtime, never the clock. No global state, no OS call.
#ifndef MP_PKG_CNT_H
#define MP_PKG_CNT_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

// A file of the game the package carries outside its image (a CNT entry), by its game path.
typedef struct {
    const char *path;
    const uint8_t *data;
    size_t len;
} mp_pkg_member;

// What the install manifest repeats of the CNT (cnt_write.rs Facts), filled by the CNT's writer.
// container_size: the container's padded length (the SI follows it); mandatory_size: the header
// region's end (the image digests' offset); body_offset, body_size: the body region; the digests
// are the body's, the package digest (CNT+0xFE0), SHA3 of the FIH, and the general digests' content,
// header, system and param slots; entries[0..nentries): the named entries {offset, size, name},
// relative to the container, in offset order.
typedef struct {
    uint32_t offset, size;
    const char *name;
} mp_pkg_cnt_named;

typedef struct {
    uint64_t container_size, mandatory_size, body_offset, body_size;
    uint8_t body_digest[32], package_digest[32], fih_digest[32];
    uint8_t content_digest[32], header_digest[32], system_digest[32], param_digest[32];
    const mp_pkg_cnt_named *entries;
    size_t nentries;
} mp_pkg_cnt_facts;

// The SI (stream.rs's members, si_write.rs zip): inner_mount the inner image's mount size (the
// naps_meta_300 records' geometry, si_write.rs naps_meta_300); chunk_dat the PlayGo chunk table;
// crc the CRC table (mp_pkg_crc_end); pfsimage the install manifest (mp_pkg_pfsimage_build);
// gen_mtime the time of every member (the game's newest date, Unix seconds, UTC).
typedef struct {
    const char *content_id;
    uint64_t inner_mount;
    const uint8_t *chunk_dat;
    size_t chunk_len;
    const uint8_t *crc;
    size_t crc_len;
    const uint8_t *pfsimage;
    size_t pfsimage_len;
    int64_t gen_mtime;
} mp_pkg_si_in;

// The ZIP, malloc'd in *zip (*len bytes). Refuses, with *e, a missing content ID, an empty member
// (chunk table, CRC table or manifest), a CRC table that is not whole 4-byte entries, a ZIP past
// 4 GiB. 0, or -1 with *zip NULL.
int mp_pkg_si_build(const mp_pkg_si_in *in, uint8_t **zip, size_t *len, mp_err *e);

// The CRC table (si_write.rs chunk_crc): CRC-32C (Castagnoli) of each 64 KiB unit of everything
// before the SI, the last unit short, each little-endian, in unit order. Fed as the bytes are
// written, in any order, the FIH's unit (0) last: mp_pkg_crc_unit takes one whole 64 KiB unit, or
// the last one, short, by its index. A unit given twice, past 2^26, empty or longer than 64 KiB, or
// a second short unit, fails mp_pkg_crc_end. mp_pkg_crc_end gives the table of units 0..units-1,
// malloc'd in *out (*len = 4 x units); -1 if one of them was not given, one past them was, a short
// one is not the last, or memory ran out. mp_pkg_crc_new: NULL if memory ran out.
typedef struct mp_pkg_crc mp_pkg_crc;
mp_pkg_crc *mp_pkg_crc_new(void);
void mp_pkg_crc_unit(mp_pkg_crc *c, uint64_t unit, const void *p, size_t n);
int mp_pkg_crc_end(mp_pkg_crc *c, uint64_t units, uint8_t **out, size_t *len);
void mp_pkg_crc_free(mp_pkg_crc *c);

// The same table over p[0..n) in one call (si_write.rs chunk_crc). -1 if memory ran out.
int mp_pkg_chunk_crc(const void *p, size_t n, uint8_t **out, size_t *len);

// The FIH (fih_write.rs FihParams): outer_size the outer PFS's length (0x18); sb_block its
// superblock's block (0x20 holds 0x10000 + 0x10000 x sb_block); cnt_offset the CNT's offset (0x58);
// inner_mount the inner image's mount size (0xA0); meta_base the inner metadata's start in the mount
// (0x50, in 64 KiB blocks: the console multiplies it by 0x60 to find the inner superblock);
// game_digest SHA3-256 of the outer plaintext superblock (0x30, 0x70, 0xD0); naps the layout map
// (its length at 0xA8, its SHA3-256 at 0xB0); inner_blocks the stored inner image's 64 KiB blocks
// (0x90); content_inodes folders below uroot plus files (0x94 and 0x98); content_version the BCD
// word of param.json's contentVersion (0x9C); app_files (0xF0); flt_count (0xF8).
typedef struct {
    uint64_t outer_size, sb_block, cnt_offset, inner_mount, meta_base;
    uint8_t game_digest[32];
    const uint8_t *naps;
    size_t naps_len;
    uint32_t inner_blocks, content_inodes, content_version, app_files, flt_count;
} mp_pkg_fih;

void mp_pkg_fih_write(const mp_pkg_fih *f, uint8_t out[0x10000]);

#endif
