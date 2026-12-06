// SPDX-License-Identifier: GPL-3.0-or-later
// The layout map of a PS5 package's Kraken inner image (naps_pkg_layout.dat): for every block of
// the mount, where its stored bytes end in pfs_image.dat, how long its even half is and each half's
// mode, so the console can find and decode it.
//
//   w0, w1 | outer-block digests (zeros) | fidx | u2c | pad to 8 | 00 00 04 | records | pad to 8
//
// w0: fidx entries - 1, compType 2, ublocks (256 KiB of the mount each); w1: the stored image's 64
// KiB blocks, records - 2. fidx: each afid's start in the mount (40 bits and a type byte), then the
// data end, meta_base and the mount's end (type 0x40). u2c: for each group of 8 ublocks, the record
// of the first block starting at or after the group's first ublock (3 bytes) and 7 one-byte deltas.
// The records, 72 bits each: a block's start in its 256 KiB window (to 16 bytes; the record before
// carries the low nibble of the next record's key in its top 4 bits), even half length - 1, the
// halves' modes and its stored end in the window; an anchor (the stored position) opens every
// window of 16 records and follows every jump of the stored position; bit 66 of the record before
// an anchor announces it, so two anchors never follow each other. ps5upload v13.1.8's rule: neither
// the terminator nor a jump's anchor may end a window (16k+15) and the terminator does not open one
// (16k); a redundant anchor earlier in the window moves the record past it. A map that breaks it
// installs and then refuses to start (0x80a4000c). Last come the terminator and the sentinel. The
// engine's reader (mp_naps.c) numbers the same bits 24 places on (record k's bits 48-71 are its
// record k+1's bits 0-23): there an anchor is a RUN (bit 18) and the sentinel the final STD (bit 19).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken_image.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#ifndef MP_PKG_NAPS_H
#define MP_PKG_NAPS_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"
#include "mp_kraken_enc.h"

// One stored block (kraken_image.rs StoredBlock): len bytes of the mount at logical, its halves
// (enc, as mp_kenc_block gave them) stored back to back from stored_at in pfs_image.dat.
typedef struct {
    uint64_t logical;
    uint32_t len;
    uint64_t stored_at;
    mp_kenc_info enc;
} mp_pkg_block;

// The layout map (kraken_image.rs layout): b[0..nb) in stored order, which is logical order, tiling
// [0, mount); starts[0..nstarts) each afid's logical start; data_end, meta_base and mount the last
// three fidx entries; image_len the stored image's length padded to 64 KiB. A block whose stored_at
// is not the previous block's end gets an anchor of its own (a jump). The map is read back before
// it is returned: it walks back to exactly b and passes mp_pkg_naps_check. malloc'd in *out, *len
// bytes. Refuses with *e (and *out NULL): a mount of 1 TiB or more or an offset past 40 bits, more
// fidx entries, ublocks or stored 64 KiB blocks than the 24-bit counts hold, more than 16,777,215
// records (the sentinel's index is a 3-byte u2c base), a group of 8 ublocks whose first blocks are
// more than 255 records apart, blocks that do not tile the mount or
// whose halves do not fit their length, a block stored past image_len.
int mp_pkg_naps_build(const mp_pkg_block *b, size_t nb, const uint64_t *starts, size_t nstarts, uint64_t data_end,
                      uint64_t meta_base, uint64_t mount, uint64_t image_len, uint8_t **out, size_t *len, mp_err *e);

// What the console's APR metadata build checks of a map (kraken_image.rs check_descriptor, with
// check_windows and the walk of describe): every record 16k an anchor and no two in a row, the
// terminator and the sentinel, each anchor's 1 MiB position, fidx in order with types 0 and 0x40 and
// the mount's end last, u2c (past the mount's end included), the blocks tiling the mount, the length.
// 0, or -1 with *e. Never reads outside blob[0..len).
int mp_pkg_naps_check(const uint8_t *blob, size_t len, mp_err *e);

// The map's length for blocks stored back to back over a mount of `mount` bytes holding `files`
// afids, before the blocks are known (kraken_image.rs layout_len): exact without jumps, which this
// layout never has; each jump adds records.
uint64_t mp_pkg_naps_len_bound(uint64_t files, uint64_t mount, uint64_t image_len, uint64_t blocks);

#endif
