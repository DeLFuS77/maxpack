// SPDX-License-Identifier: GPL-3.0-or-later
// .ffpfs image tests: the tiny tree of mp_exfat_fixture.h written through mp_pack_out_ffpfs, reading an inode of
// an image by the format's arithmetic, and a game packed into an image by mp_pack_run.
#ifndef MP_PFS_FIXTURE_H
#define MP_PFS_FIXTURE_H

#include <stdint.h>

#include "mp_exfat_fixture.h"
#include "mp_ffpfs.h"
#include "mp_platform.h"

// Writes the tiny tree to the image at path (removed first) through mp_pack_out_ffpfs. 0, or -1 with the
// reason on stderr.
static inline int mpt_ffpfs_tiny(const char *path, const mp_ffpfs_opts *o, uint64_t zidx_max) {
    return mpt_image_tiny(mp_pack_out_ffpfs, "mpt_ffpfs_tiny", path, o, zidx_max);
}

// The 0xA8 bytes of inode ino of the PFS image img: 390 to a 64 KiB block, from block 1. 0, or -1 when it cannot
// be read.
static inline int mpt_pfs_inode(const char *img, uint32_t ino, uint8_t out[0xA8]) {
    mp_file *f = NULL;
    size_t got = 0;
    if (mp_file_open_read(img, &f, NULL) != 0) return -1;
    uint64_t at = (1 + (uint64_t)(ino / 390)) * 65536 + (uint64_t)(ino % 390) * 0xA8;
    int rc = mp_file_pread(f, out, 0xA8, at, &got, NULL) == 0 && got == 0xA8 ? 0 : -1;
    mp_file_close(f);
    return rc;
}

// Packs src with o into the image dst (removed first, only inside MP_TEST_TMP) by mp_pack_run.
static inline mpt_xpack mpt_pack_ffpfs_with(const char *src, const char *dst, const mp_pack_opts *o) {
    return mpt_pack_image_with(mp_pack_out_ffpfs, mp_pack_out_ffpfs_code, src, dst, o);
}

// Packs src into the image dst as mpt_pack_exfat does (4 threads, the default level), with the runtime (or
// NULL), volumes of at most volume_limit bytes and the DLC dlc[0..ndlc).
static inline mpt_xpack mpt_pack_ffpfs(const char *src, const char *dst, const char *runtime, uint64_t volume_limit,
                                       const char *const *dlc, size_t ndlc) {
    return mpt_pack_image(mp_pack_out_ffpfs, mp_pack_out_ffpfs_code, src, dst, runtime, volume_limit, dlc, ndlc);
}

#endif
