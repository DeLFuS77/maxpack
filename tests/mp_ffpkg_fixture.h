// SPDX-License-Identifier: GPL-3.0-or-later
// .ffpkg image tests: the tiny tree of mp_exfat_fixture.h written through mp_pack_out_ffpkg, reading an inode
// of an image by the format's arithmetic, and a game packed into an image by mp_pack_run.
#ifndef MP_FFPKG_FIXTURE_H
#define MP_FFPKG_FIXTURE_H

#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "mp_exfat_fixture.h"
#include "mp_ffpkg.h"
#include "mp_platform.h"

// The image at path (removed first, only inside MP_TEST_TMP): plan p, the items, finish with man.
static inline int mpt_ff_image(const char *path, const mp_ffpkg_opts *o, const mpt_xf_item *it, size_t n,
                               const mp_pack_plan *p, const mp_pack_manifest *man, mp_err *e) {
    return mpt_image_write(mp_pack_out_ffpkg, path, o, it, n, p, man, e);
}

// Writes the tiny tree to the image at path (removed first) through mp_pack_out_ffpkg. 0, or -1 with the
// reason on stderr.
static inline int mpt_ffpkg_tiny(const char *path, const mp_ffpkg_opts *o, uint64_t zidx_max) {
    return mpt_image_tiny(mp_pack_out_ffpkg, "mpt_ffpkg_tiny", path, o, zidx_max);
}

static inline uint32_t mpt_ff_rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static inline uint64_t mpt_ff_rd64(const uint8_t *p) {
    return (uint64_t)mpt_ff_rd32(p) | (uint64_t)mpt_ff_rd32(p + 4) << 32;
}

// The 256 bytes of inode ino of the image img: in cylinder group ino / ipg, at frag cg x fpg + iblkno, entry
// ino % ipg (ipg, fpg and iblkno from the superblock at byte 65536). 0, or -1 when it cannot be read.
static inline int mpt_ffpkg_inode(const char *img, uint32_t ino, uint8_t out[256]) {
    mp_file *f = NULL;
    uint8_t sb[1376];
    size_t got = 0;
    if (mp_file_open_read(img, &f, NULL) != 0) return -1;
    int rc = -1;
    if (mp_file_pread(f, sb, sizeof sb, 65536, &got, NULL) == 0 && got == sizeof sb) {
        uint32_t iblkno = mpt_ff_rd32(sb + 16), ipg = mpt_ff_rd32(sb + 184), fpg = mpt_ff_rd32(sb + 188);
        if (ipg && fpg) {
            uint64_t at = ((uint64_t)(ino / ipg) * fpg + iblkno) * 65536 + (uint64_t)(ino % ipg) * 256;
            rc = mp_file_pread(f, out, 256, at, &got, NULL) == 0 && got == 256 ? 0 : -1;
        }
    }
    mp_file_close(f);
    return rc;
}

// Packs src with o into the image dst (removed first, only inside MP_TEST_TMP) by mp_pack_run.
static inline mpt_xpack mpt_pack_ffpkg_with(const char *src, const char *dst, const mp_pack_opts *o) {
    return mpt_pack_image_with(mp_pack_out_ffpkg, mp_pack_out_ffpkg_code, src, dst, o);
}

// Packs src into the image dst as mpt_pack_exfat does (4 threads, the default level), with the runtime (or
// NULL), volumes of at most volume_limit bytes and the DLC dlc[0..ndlc).
static inline mpt_xpack mpt_pack_ffpkg(const char *src, const char *dst, const char *runtime, uint64_t volume_limit,
                                       const char *const *dlc, size_t ndlc) {
    return mpt_pack_image(mp_pack_out_ffpkg, mp_pack_out_ffpkg_code, src, dst, runtime, volume_limit, dlc, ndlc);
}

#endif
