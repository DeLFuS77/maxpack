// SPDX-License-Identifier: GPL-3.0-or-later
// The FIH of a PS5 package (see mp_pkg_cnt.h): fih_write.rs write, the 64 KiB "\x7FFIH" header,
// little-endian, with the values ps5upload measured on the samples. The game digest goes in the three
// digest slots (0x30, 0x70, 0xD0) and SHA3-256 of naps_pkg_layout.dat in the fourth (0xB0).
//
// The header records the inner superblock's position at 0x50 in units of the header's own 0x60 size:
// the console multiplies the two to get the offset it reads the inner superblock from. A value off by
// a factor reads the superblock out of the middle of the payloads, and the mount's verification fails
// (verifyImage, nmount, CE-100096-6) (fih_write.rs).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/fih_write.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#include <string.h>

#include "mp_crypto.h"
#include "mp_pkg_cnt.h"

#define BLOCK 0x10000ull   // crate::BLOCK

static void put(uint8_t *p, uint64_t v, int n) {
    for (int k = 0; k < n; k++) p[k] = (uint8_t)(v >> (8 * k));
}

void mp_pkg_fih_write(const mp_pkg_fih *f, uint8_t out[0x10000]) {
    uint8_t *h = out;
    memset(h, 0, BLOCK);
    memcpy(h, "\x7F" "FIH", 4);
    h[4] = 0x01;
    h[5] = 0x00;   // debug
    h[6] = 0x03;
    put(h + 0x08, 1, 4);
    put(h + 0x10, BLOCK, 8);
    put(h + 0x18, f->outer_size, 8);
    put(h + 0x20, BLOCK + f->sb_block * BLOCK, 8);
    put(h + 0x28, BLOCK, 8);
    memcpy(h + 0x30, f->game_digest, 32);
    memcpy(h + 0x70, f->game_digest, 32);
    memcpy(h + 0xD0, f->game_digest, 32);
    // The loader reads the inner superblock at this value times the header's block size (0x60), so
    // it is the metadata base in mount blocks.
    put(h + 0x50, (uint32_t)(f->meta_base / BLOCK), 4);
    put(h + 0x58, f->cnt_offset, 8);
    put(h + 0x60, BLOCK, 8);
    put(h + 0x68, 0x0000800000000000ull, 8);
    put(h + 0x90, f->inner_blocks, 4);
    put(h + 0x94, f->content_inodes, 4);
    put(h + 0x98, f->content_inodes, 4);
    put(h + 0x9C, f->content_version, 4);
    put(h + 0xA0, f->inner_mount, 8);
    put(h + 0xA8, f->naps_len, 8);
    mp_sha3_256(f->naps, f->naps_len, h + 0xB0);
    put(h + 0xF0, f->app_files, 4);
    put(h + 0xF8, f->flt_count, 4);
}
