// SPDX-License-Identifier: GPL-3.0-or-later
// Reading a MaxPack image through its maxpack.sums, for any kind (test_exfat_read.c, test_ffpkg_read.c,
// test_pfs_read.c): srcA (MPT_BASIC's dump with a dump tool's list and an old runtime of its own) packed into an
// image with a copy of it whose volume 0 is damaged, the original dump of a .p5z, and what the full verify and info
// say.
#ifndef MP_READ_FIXTURE_H
#define MP_READ_FIXTURE_H

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <io.h>
#define mpt_dup _dup
#define mpt_dup2 _dup2
#define mpt_close _close
#define mpt_fileno _fileno
#else
#include <unistd.h>
#define mpt_dup dup
#define mpt_dup2 dup2
#define mpt_close close
#define mpt_fileno fileno
#endif

#include "mp_exfat_fixture.h"
#include "mp_p5z.h"
#include "mp_test.h"

// The original dump of the .p5z rebuilt in dir. 0, or -1 (said as a failure).
static inline int mpt_original_of(const char *p5z, const char *dir) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(p5z, &p, &e) != 0 || mp_unpack_original(p, dir, 2, 0, &e) != 0) {
        MP_FAIL_("%s: %s", p5z, e.msg);
        mp_p5z_close(p);
        return -1;
    }
    mp_p5z_close(p);
    return 0;
}

// A copy dst of the image img with the byte 200 bytes into volume 0's chunks flipped (the volume starts with its
// header, on a multiple of align bytes: where the image's files start). 0, or -1 (said as a failure).
static inline int mpt_vol0_damaged_copy(const char *img, const char *dst, size_t align) {
    size_t n = 0;
    uint8_t *b = mpt_slurp(img, &n);
    size_t at = n;
    for (size_t i = 0; b && i + MP_ZPK_VOL_HEADER + 201 <= n && at == n; i += align)
        if (!memcmp(b + i, "AMPRZDT1", 8) && (b[i + 16] | b[i + 17] | b[i + 18] | b[i + 19]) == 0) at = i;
    if (at == n) {
        MP_FAIL_("volume 0 is not in %s", img);
        free(b);
        return -1;
    }
    b[at + MP_ZPK_VOL_HEADER + 200] ^= 0x5A;
    mpt_clear(dst);
    mpt_put(dst, b, n);
    free(b);
    return 0;
}

// What the image's maxpack.sums lists: its stored files, and the dump's files, packed or replaced.
typedef struct {
    size_t stored, originals, packed, replaced;
} mpt_sums_counts;

// The counts of the maxpack.sums of the image at path. 0, or -1 (said as a failure).
static inline int mpt_sums_counts_of(const char *path, mpt_sums_counts *c) {
    memset(c, 0, sizeof *c);
    mp_err e = {{0}};
    mp_source *s = NULL;
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    if (mp_source_open(path, &s, &e) != 0 || mp_sums_read(s, &sums, &e) != 0) {
        MP_FAIL_("%s: %s", path, e.msg);
        mp_source_close(s);
        return -1;
    }
    c->stored = sums.nstored;
    c->originals = sums.man.n;
    for (size_t i = 0; i < sums.man.n; i++) {
        c->packed += (sums.man.v[i].flags & MP_MANIFEST_PACKED) != 0;
        c->replaced += (sums.man.v[i].flags & MP_MANIFEST_REPLACED) != 0;
    }
    mp_sums_free(&sums);
    mp_source_close(s);
    return 0;
}

// Packs src into the image dst with a runtime, as mpt_pack_exfat does.
typedef mpt_xpack (*mpt_pack_image_fn)(const char *src, const char *dst, const char *runtime, uint64_t volume_limit,
                                       const char *const *dlc, size_t ndlc);

// In the new folder tmp: srcA (tmp/srcA, MPT_BASIC's dump with ampr_emu.index and fakelib/libSceAmpr.sprx of its
// own), the same without those two (tmp/basic_orig, what the image keeps of it), and srcA packed by pack into img
// with the runtime tmp/libSceAmpr.sprx, which replaces both; then bad, img with volume 0 damaged (mpt_vol0_damaged_copy
// with align), and c the counts of img's maxpack.sums. 1 when all of it was made, else 0 (said as a failure).
static inline int mpt_read_image(const char *tmp, mpt_pack_image_fn pack, const char *img, const char *bad,
                                 size_t align, mpt_sums_counts *c) {
    char p5z[1024], src_a[1024], less[1024], runtime[1024], path[1024];
    snprintf(p5z, sizeof p5z, "%s/basic.p5z", tmp);
    snprintf(src_a, sizeof src_a, "%s/srcA", tmp);
    snprintf(less, sizeof less, "%s/basic_orig", tmp);
    snprintf(runtime, sizeof runtime, "%s/libSceAmpr.sprx", tmp);
    mpt_clear(tmp);
    if (mpt_pack(MPT_BASIC, p5z, 1, NULL) != 0) return 0;
    if (mpt_original_of(p5z, src_a) != 0 || mpt_original_of(p5z, less) != 0) return 0;
    snprintf(path, sizeof path, "%s/ampr_emu.index", src_a);
    mpt_put_text(path, "dump tool list");
    snprintf(path, sizeof path, "%s/fakelib/libSceAmpr.sprx", src_a);
    mpt_put_text(path, "old runtime");
    mpt_put_text(runtime, "AMPRZPK1 test runtime");
    mpt_xpack k = pack(src_a, img, runtime, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("pack %s: rc %d: %s", img, k.rc, k.e.msg);
        return 0;
    }
    if (mpt_sums_counts_of(img, c) != 0) return 0;
    MP_CHECK_EQ_U64(c->replaced, 2);   // the dump tool's list and the old runtime
    MP_CHECK(c->packed > 100);
    return mpt_vol0_damaged_copy(img, bad, align) == 0;
}

// The full verify fn of path (2 threads) with what it says on stderr in out (n bytes at most), through the file
// errs.
typedef int (*mpt_verify_fn)(const char *path, unsigned threads, int progress, mp_verify_result *r, mp_err *e);
static inline int mpt_verify_said(mpt_verify_fn fn, const char *path, const char *errs, mp_verify_result *r,
                                  mp_err *e, char *out, size_t n) {
    out[0] = 0;
    fflush(stderr);
    int saved = mpt_dup(mpt_fileno(stderr));
    FILE *f = fopen(errs, "wb");
    if (saved < 0 || !f) {
        MP_FAIL_("cannot redirect stderr");
        if (f) fclose(f);
        if (saved >= 0) mpt_close(saved);
        return -1;
    }
    mpt_dup2(mpt_fileno(f), mpt_fileno(stderr));
    int rc = fn(path, 2, 0, r, e);
    fflush(stderr);
    mpt_dup2(saved, mpt_fileno(stderr));
    mpt_close(saved);
    fclose(f);
    size_t k = 0;
    uint8_t *b = mpt_slurp(errs, &k);
    if (b) {
        if (k >= n) k = n - 1;
        memcpy(out, b, k);
        out[k] = 0;
        free(b);
    }
    return rc;
}

// The text info fn gives of path in buf (n bytes at most); *rc what it returned (a failure is said).
typedef int (*mpt_info_fn)(const char *path, FILE *out, mp_err *e);
static inline void mpt_info_text(mpt_info_fn fn, const char *path, char *buf, size_t n, int *rc) {
    mp_err e = {{0}};
    FILE *f = tmpfile();
    buf[0] = 0;
    *rc = f ? fn(path, f, &e) : -1;
    if (*rc != 0) MP_FAIL_("info %s: %s", path, e.msg);
    if (!f) return;
    rewind(f);
    size_t k = fread(buf, 1, n - 1, f);
    buf[k] = 0;
    fclose(f);
}

#endif
