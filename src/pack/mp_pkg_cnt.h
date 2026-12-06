// SPDX-License-Identifier: GPL-3.0-or-later
// The pieces of a PS5 package around its outer PFS (design §2, D8):
//
//   FIH   the 64 KiB "\x7FFIH" header at byte 0 (fih_write.rs write)
//   CNT   the "\x7FCNT" metadata container after the outer PFS (cnt_write.rs write): param.json, the
//         art, the licence, the NP files, the PlayGo tables, the digests and the key wraps
//         (mp_pkg_keys.h), padded to 64 KiB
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
// Deterministic: the ZIP's times come from gen_mtime, never the clock; the CNT's wraps are padded
// with 0xFF, never at random. No global state, no OS call.
#ifndef MP_PKG_CNT_H
#define MP_PKG_CNT_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"
#include "mp_pkg_playgo.h"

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

// Where a game file goes, by its path (cnt_write.rs PRESENTATION, CONTAINER_ONLY and PROTECTED, and
// build.rs's split), the one place that decides it: the CNT writer and the package's driver both ask.
//   MP_PKG_CNT_ONLY    the art: sce_sys/icon0.png, icon0.dds, pic0.png, pic0.dds, pic1.dds, pic2.dds,
//                      snd0.at9, save_data.png (the installer puts the CNT's copies in /user/appmeta)
//   MP_PKG_BOTH        sce_sys/param.json, trophy2/trophy00.ucp, uds/uds00.ucp, and the NP files
//                      sce_sys/nptitle.dat, uds/npbind.dat, trophy2/npbind.dat (in the CNT protected,
//                      key 3): in the image as well, where the game's tools read them
//   MP_PKG_PROTECTED   sce_sys/license.dat (0x0400, key 3) and license.info (0x0401, key 4): in the CNT
//                      only, protected; the game's own bytes, never generated (design D10)
//   MP_PKG_IMAGE       everything else (NULL too); paths compare exactly, letter case included
enum { MP_PKG_IMAGE = 0, MP_PKG_CNT_ONLY = 1, MP_PKG_BOTH = 2, MP_PKG_PROTECTED = 3 };
int mp_pkg_cnt_role(const char *path);

// cnt_write.rs content_class: the CNT's content type (0x74) and flags (0x78) from param.json (a byte-
// order mark in front skipped). A game (applicationCategoryType 0 or absent) 0x20 / 0x02020000, an app
// (any other category) 0x26 / 0x06020000; a param.json that parses and names neither
// applicationCategoryType nor applicationDrmType, of a source without eboot.bin, additional content
// 0x21 / 0x0A020000. One that does not parse is a game.
void mp_pkg_content_class(const uint8_t *param_json, size_t len, int has_eboot, uint32_t *content_type,
                          uint32_t *content_flags);

// The CNT's input (cnt_write.rs CntParams).
//   content_id     the package's, 36 printable ASCII characters
//   passcode       32 printable ASCII characters (NULL or "": MP_PKG_DEFAULT_PASSCODE); keys entry 0x0010
//                  and the protected entries
//   param_json     the rewritten param.json (entry 0x2000), given apart from the members
//   members        every other game file whose role is not MP_PKG_IMAGE, by its game path, each once:
//                  its entry id, name and key come from the path as cnt_write.rs maps it. A member also
//                  in the image (MP_PKG_BOTH) that is empty gets no entry, as ps5upload skips it; one
//                  only in the CNT gets its entry even empty (icon0.png and icon0.dds always have one)
//   playgo         the generated PlayGo tables: 0x1001, 0x2010, 0x2011, and 0x3000 (playgo-scenario.json)
//                  when its scenario is not empty
//   imagedigs      SHA3-256 of every block of the outer PFS, in block order (0x040A stores each one
//                  byte-reversed)
//   game_digest    SHA3-256 of the outer plaintext superblock (0x440 and the general digests)
//   fih            the 64 KiB FIH (its SHA3-256 at 0x460)
//   outer_size     the outer PFS's length (0x418)
//   cnt_offset     where the CNT starts in the package (0x4B0; the SI's offset is it plus the CNT's
//                  length, at 0x428 and 0x430)
//   inner_size     the inner image's mount size: kept as upstream's parameter; the CNT records none
typedef struct {
    const char *content_id, *passcode;
    const uint8_t *param_json;
    size_t param_len;
    const mp_pkg_member *members;
    size_t nmembers;
    const mp_pkg_playgo *playgo;
    const uint8_t (*imagedigs)[32];
    size_t nimagedigs;
    uint8_t game_digest[32];
    const uint8_t *fih;
    uint64_t outer_size, cnt_offset, inner_size;
} mp_pkg_cnt_in;

// The CNT (cnt_write.rs write), malloc'd in *cnt (*len bytes, a multiple of 64 KiB: the SI follows
// it). The content type and flags are mp_pkg_content_class's with an eboot.bin (a package always has
// one), the DRM type 0x10 (LICENSED_DRM_TYPE); the seed slot at 0x4A0 holds MP_PKG_MARKER. facts (may be
// NULL) is filled for the install manifest: its entries are malloc'd (mp_pkg_cnt_facts_free), their
// names static. Refuses, with *e, a missing input, a content ID or passcode not of that form, a member
// whose path the CNT does not carry (or param.json among them), a member given twice, a CNT past 4 GiB.
// 0, or -1 with *cnt NULL and facts zeroed.
int mp_pkg_cnt_write(const mp_pkg_cnt_in *in, uint8_t **cnt, size_t *len, mp_pkg_cnt_facts *facts, mp_err *e);
// Frees the entries mp_pkg_cnt_write gave facts (f may be NULL) and zeroes them.
void mp_pkg_cnt_facts_free(mp_pkg_cnt_facts *f);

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
