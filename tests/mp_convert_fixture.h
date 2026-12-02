// SPDX-License-Identifier: GPL-3.0-or-later
// Conversion tests with nothing compressed again, for any image kind (.exfat, .ffpkg, .ffpfs, told by the output's
// extension): a .p5z through mp_unpack_to, a MaxPack image through mp_maximg_copy, and the checks both share (the
// files of unpack --folder, maxpack.sums, the stored files byte for byte, the quick verify).
#ifndef MP_CONVERT_FIXTURE_H
#define MP_CONVERT_FIXTURE_H

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpkg_fixture.h"
#include "mp_idx3.h"
#include "mp_maximg.h"
#include "mp_p5z.h"
#include "mp_pfs_fixture.h"
#include "mp_test.h"

#define MPT_CV_RUNTIME_TEXT "AMPRZPK1 test runtime"

// The output of an image kind by the extension of dst (.ffpkg, .ffpfs, else .exfat), and its code.
static inline mpt_out_open mpt_cv_out(const char *dst) {
    return strstr(dst, ".ffpkg") ? mp_pack_out_ffpkg : strstr(dst, ".ffpfs") ? mp_pack_out_ffpfs : mp_pack_out_exfat;
}

static inline mpt_out_code mpt_cv_code(const char *dst) {
    return strstr(dst, ".ffpkg")   ? mp_pack_out_ffpkg_code
           : strstr(dst, ".ffpfs") ? mp_pack_out_ffpfs_code
                                   : mp_pack_out_exfat_code;
}

// What converting a .p5z gave: mp_unpack_to's return (-2: the .p5z or the output could not be opened), its
// result and error, and the image's code.
typedef struct {
    int rc;
    mp_unpack_result r;
    mp_err e;
    const char *code;
} mpt_cv_conv;

// Converts the .p5z at src into the image dst (removed first) of the kind its extension says, with volumes laid
// out again of at most limit bytes and the runtime (or NULL).
static inline mpt_cv_conv mpt_cv_convert(const char *src, const char *dst, uint64_t limit, const char *runtime) {
    mpt_cv_conv c;
    memset(&c, 0, sizeof c);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_p5z *p = NULL;
    mp_pack_out out;
    if (mp_p5z_open(src, &p, &c.e) != 0 || mpt_cv_out(dst)(dst, NULL, &out, &c.e) != 0) {
        mp_p5z_close(p);
        c.rc = -2;
        return c;
    }
    mp_unpack_opts o = {limit, 0, NULL, runtime};
    c.rc = mp_unpack_to(p, &out, &o, &c.r, &c.e);
    c.code = mpt_cv_code(dst)(&out);
    out.destroy(out.ctx);
    mp_p5z_close(p);
    return c;
}

static inline int mpt_cv_converted(const mpt_cv_conv *c, const char *what) {
    if (c->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, c->rc, c->code ? c->code : "(none)", c->e.msg);
    return c->rc == 0;
}

// What copying a MaxPack image gave: mp_maximg_copy's return (-2: the output could not be made), its result and
// error, and the output's code.
typedef struct {
    int rc;
    mp_maximg_copy_result r;
    mp_err e;
    const char *code;
} mpt_cv_copied;

// Copies the MaxPack image src into dst (removed first), of the kind dst's extension says.
static inline mpt_cv_copied mpt_cv_copy(const char *src, const char *dst) {
    mpt_cv_copied c;
    memset(&c, 0, sizeof c);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_pack_out out;
    if (mpt_cv_out(dst)(dst, NULL, &out, &c.e) != 0) {
        c.rc = -2;
        return c;
    }
    mp_maximg_copy_opts o = {0, NULL};
    c.rc = mp_maximg_copy(src, &out, &o, &c.r, &c.e);
    c.code = mpt_cv_code(dst)(&out);
    out.destroy(out.ctx);
    return c;
}

static inline int mpt_cv_copy_ok(const mpt_cv_copied *c, const char *what) {
    if (c->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, c->rc, c->code ? c->code : "(none)", c->e.msg);
    return c->rc == 0;
}

static inline mp_p5z *mpt_cv_open_p5z(const char *path) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(path, &p, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return p;
}

static inline mp_source *mpt_cv_open_src(const char *path) {
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return s;
}

// The folder unpack --folder makes of the .p5z at src (volumes laid out again of at most limit bytes).
static inline int mpt_cv_unpack_folder(const char *src, const char *dir, uint64_t limit) {
    mpt_clear(dir);
    mp_p5z *p = mpt_cv_open_p5z(src);
    mp_err e = {{0}};
    int rc = p ? mp_unpack_folder_ex(p, dir, limit, 2, 0, &e) : -1;
    if (p && rc != 0) MP_FAIL_("unpack --folder %s: %s", src, e.msg);
    mp_p5z_close(p);
    return rc;
}

// 1 when the image holds exactly the files of the folder, byte for byte, and maxpack.sums.
static inline int mpt_cv_image_is_folder(const char *img, const char *dir) {
    mp_source *s = mpt_cv_open_src(img);
    if (!s) return 0;
    mpt_list l = mpt_list_dir(dir);
    int ok = l.n > 0 && mp_source_count(s) == l.n + 1 && mp_source_find(s, MP_EXFAT_SUMS) >= 0;
    if (!ok) MP_FAIL_("%s has %zu files; %s, %zu and maxpack.sums", img, mp_source_count(s), dir, l.n);
    for (size_t i = 0; i < l.n; i++) {
        char path[2048];
        snprintf(path, sizeof path, "%s/%s", dir, l.v[i]);
        size_t a = 0, b = 0;
        uint8_t *x = mpt_slurp(path, &a), *y = mpt_source_whole(s, l.v[i], &b);
        if (!x || !y || a != b || memcmp(x, y, a) != 0) {
            MP_FAIL_("%s is not in the image as it is in the folder", l.v[i]);
            ok = 0;
        }
        free(x);
        free(y);
    }
    mpt_list_free(&l);
    mp_source_close(s);
    return ok;
}

static inline int mpt_cv_read_sums(const char *img, mp_sums *s) {
    memset(s, 0, sizeof *s);
    mp_source *src = mpt_cv_open_src(img);
    mp_err e = {{0}};
    int rc = src ? mp_sums_read(src, s, &e) : -1;
    if (src && rc != 0) MP_FAIL_("%s: its maxpack.sums: %s", img, e.msg);
    mp_source_close(src);
    return rc == 0;
}

// The quick verify of an image of any kind.
static inline int mpt_cv_quick_ok(const char *img) {
    mp_qv_report rep;
    mp_err e = {{0}};
    int ok = mp_maximg_verify_quick(img, NULL, NULL, &rep, &e) == MP_QV_CHECKED && rep.ok;
    if (!ok) MP_FAIL_("%s does not verify: %s", img, e.msg);
    mp_qv_report_free(&rep);
    return ok;
}

// The flags maxpack.sums gives the original at path (-1: none).
static inline long mpt_cv_original_flags(const mp_sums *s, const char *path) {
    for (size_t i = 0; i < s->man.n; i++)
        if (!strcmp(s->man.v[i].path, path)) return (long)s->man.v[i].flags;
    return -1;
}

// The size the image's ampr_emu.index gives path (UINT64_MAX: none).
static inline uint64_t mpt_cv_idx3_row_size(const char *img, const char *path) {
    mp_source *s = mpt_cv_open_src(img);
    size_t n = 0, nrows = 0;
    uint8_t *d = s ? mpt_source_whole(s, "ampr_emu.index", &n) : NULL;
    mp_idx3_entry *rows = NULL;
    mp_err e = {{0}};
    uint64_t size = UINT64_MAX;
    if (d && mp_idx3_parse(d, n, &rows, &nrows, &e) == 0) {
        long r = mp_idx3_find(rows, nrows, path);
        if (r >= 0) size = rows[r].size;
    }
    mp_idx3_entries_free(rows, nrows);
    free(d);
    mp_source_close(s);
    return size;
}

// 1 when the file path of the image holds exactly the text.
static inline int mpt_cv_holds_text(const char *img, const char *path, const char *text) {
    mp_source *s = mpt_cv_open_src(img);
    size_t n = 0;
    uint8_t *b = s ? mpt_source_whole(s, path, &n) : NULL;
    int ok = b && n == strlen(text) && !memcmp(b, text, n);
    free(b);
    mp_source_close(s);
    return ok;
}

// 1 when the two files have the same bytes, compared in pieces.
static inline int mpt_cv_same_bytes(const char *a, const char *b) {
    mp_file *fa = NULL, *fb = NULL;
    uint64_t na = 0, nb = 0;
    if (mp_stat(a, &na, NULL) != 0 || mp_stat(b, &nb, NULL) != 0 || na != nb || na == 0) return 0;
    if (mp_file_open_read(a, &fa, NULL) != 0 || mp_file_open_read(b, &fb, NULL) != 0) {
        mp_file_close(fa);
        return 0;
    }
    size_t piece = 4u << 20;
    uint8_t *x = malloc(piece), *y = malloc(piece);
    int same = x && y;
    for (uint64_t off = 0; same && off < na; off += piece) {
        size_t k = na - off < piece ? (size_t)(na - off) : piece, ga = 0, gb = 0;
        same = mp_file_pread(fa, x, k, off, &ga, NULL) == 0 && mp_file_pread(fb, y, k, off, &gb, NULL) == 0 &&
               ga == k && gb == k && memcmp(x, y, k) == 0;
    }
    free(x);
    free(y);
    mp_file_close(fa);
    mp_file_close(fb);
    return same;
}

// Flips the byte at off of the file (xor 0x01).
static inline void mpt_cv_flip(const char *path, uint64_t off) {
    uint8_t *b = mpt_pfs_read_at(path, off, 1);
    if (!b) {
        MP_FAIL_("cannot read byte %llu of %s", (unsigned long long)off, path);
        return;
    }
    b[0] ^= 1;
    mpt_pfs_write_at(path, off, b, 1);
    free(b);
}

// The bytes of maxpack.sums of an image (malloc'd), or NULL.
static inline uint8_t *mpt_cv_sums_bytes(const char *img, size_t *n) {
    mp_source *s = mpt_cv_open_src(img);
    uint8_t *b = s ? mpt_source_whole(s, MP_EXFAT_SUMS, n) : NULL;
    mp_source_close(s);
    return b;
}

// 1 when the images a and b have the same maxpack.sums, byte for byte.
static inline int mpt_cv_same_sums(const char *a, const char *b) {
    size_t na = 0, nb = 0;
    uint8_t *x = mpt_cv_sums_bytes(a, &na), *y = mpt_cv_sums_bytes(b, &nb);
    int same = x && y && na == nb && !memcmp(x, y, na);
    if (!same) MP_FAIL_("%s and %s do not have the same maxpack.sums", a, b);
    free(x);
    free(y);
    return same;
}

// 1 when every file maxpack.sums lists has the same bytes in the images a and b (volumes with their headers).
static inline int mpt_cv_same_stored(const char *a, const char *b, const mp_sums *s) {
    mp_source *x = mpt_cv_open_src(a), *y = mpt_cv_open_src(b);
    int ok = x && y;
    for (size_t i = 0; ok && i < s->nstored; i++) {
        size_t na = 0, nb = 0;
        uint8_t *p = mpt_source_whole(x, s->stored[i].path, &na), *q = mpt_source_whole(y, s->stored[i].path, &nb);
        if (!p || !q || na != nb || na != s->stored[i].size || memcmp(p, q, na) != 0) {
            MP_FAIL_("%s is not the same in %s and %s", s->stored[i].path, a, b);
            ok = 0;
        }
        free(p);
        free(q);
    }
    mp_source_close(x);
    mp_source_close(y);
    return ok;
}

// ---- the cases every image kind runs -------------------------------------------------------------------------

// The .p5z v1 (several volumes) as packed into the image dst: each volume of the image is the .p5z's (from byte
// 64), its files are those of unpack --folder (into the folder dir), its ampr_emu.index matches.
static inline void mpt_cv_p5z_packs_identical(const char *v1, const char *dst, const char *dir) {
    mpt_cv_conv c = mpt_cv_convert(v1, dst, MP_ZPK_VOLUME_LIMIT, NULL);
    if (!mpt_cv_converted(&c, "v1")) return;
    MP_CHECK(!c.r.relaid);
    mp_p5z *p = mpt_cv_open_p5z(v1);
    mp_p5z_sums ps;
    memset(&ps, 0, sizeof ps);
    mp_err e = {{0}};
    mp_source *img = mpt_cv_open_src(dst);
    if (!p || !img || mp_p5z_sums_get(p, &ps, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        mp_source_close(img);
        mp_p5z_close(p);
        return;
    }
    MP_CHECK(ps.nvolumes >= 3);
    for (size_t i = 0; i < ps.nvolumes; i++) {
        long k = mp_source_find(img, ps.volumes[i].name);
        uint8_t sha[32];
        if (k < 0 || mp_source_entry(img, (size_t)k)->size != ps.volumes[i].size ||
            mpt_source_sha(img, (size_t)k, MP_ZPK_VOL_HEADER, sha) != 0 || memcmp(sha, ps.volumes[i].sha256, 32) != 0)
            MP_FAIL_("%s is not the .p5z's", ps.volumes[i].name);
    }
    mp_source_close(img);
    mp_p5z_sums_free(&ps);
    mp_p5z_close(p);
    if (mpt_cv_unpack_folder(v1, dir, MP_ZPK_VOLUME_LIMIT) != 0) return;
    MP_CHECK(mpt_cv_image_is_folder(dst, dir));
    MP_CHECK_EQ_U64(c.r.bytes, mpt_dir_size(dir));
    MP_CHECK(mpt_cv_quick_ok(dst));
    MP_CHECK(mpt_idx3_matches_image(dst));
    mpt_clear(dir);
    mpt_clear(dst);
}

// With a runtime, into images of extension ext in the folder tmp: that file at fakelib/libSceAmpr.sprx and its
// row in ampr_emu.index, a dump's own runtime marked replaced, and a .p5z's runtime replaced by another. v1 is a
// .p5z of game, without a runtime.
static inline void mpt_cv_p5z_with_runtime(const char *game, const char *v1, const char *tmp, const char *ext) {
    char runtime[1024], rt[1024], own[1024], own_p5z[1024], own_img[1024], own_rt[1100], rt_p5z[1024],
        newer[1024], newer_img[1024];
    snprintf(runtime, sizeof runtime, "%s/libSceAmpr.sprx", tmp);
    snprintf(rt, sizeof rt, "%s/rt%s", tmp, ext);
    snprintf(own, sizeof own, "%s/own", tmp);
    snprintf(own_p5z, sizeof own_p5z, "%s/own.p5z", tmp);
    snprintf(own_img, sizeof own_img, "%s/own%s", tmp, ext);
    snprintf(own_rt, sizeof own_rt, "%s/" MP_RUNTIME_PATH, own);
    snprintf(rt_p5z, sizeof rt_p5z, "%s/rt.p5z", tmp);
    snprintf(newer, sizeof newer, "%s/newer.sprx", tmp);
    snprintf(newer_img, sizeof newer_img, "%s/newer%s", tmp, ext);
    mpt_put_text(runtime, MPT_CV_RUNTIME_TEXT);
    // a .p5z without a runtime
    mpt_cv_conv c = mpt_cv_convert(v1, rt, MP_ZPK_VOLUME_LIMIT, runtime);
    if (!mpt_cv_converted(&c, "with a runtime")) return;
    MP_CHECK(!c.r.runtime_without_zstd);
    MP_CHECK(mpt_cv_holds_text(rt, MP_RUNTIME_PATH, MPT_CV_RUNTIME_TEXT));
    MP_CHECK_EQ_U64(mpt_cv_idx3_row_size(rt, MP_RUNTIME_PATH), strlen(MPT_CV_RUNTIME_TEXT));
    mp_sums s;
    if (mpt_cv_read_sums(rt, &s)) {
        for (size_t i = 0; i < s.man.n; i++)
            if (s.man.v[i].flags & MP_MANIFEST_REPLACED) MP_FAIL_("%s is replaced", s.man.v[i].path);
        mp_sums_free(&s);
    }
    MP_CHECK(mpt_cv_quick_ok(rt));
    MP_CHECK(mpt_idx3_matches_image(rt));

    // a dump with its own runtime, packed without one: converted with the runtime, its own marked replaced
    mp_p5z *p = mpt_cv_open_p5z(v1);
    mp_err e = {{0}};
    mpt_clear(own);
    int rc = p ? mp_unpack_original(p, own, 2, 0, &e) : -1;
    mp_p5z_close(p);
    if (rc != 0) {
        MP_FAIL_("unpack --original: %s", e.msg);
        return;
    }
    mpt_put_text(own_rt, "old runtime");
    if (mpt_pack(own, own_p5z, 1, NULL) != 0) return;
    c = mpt_cv_convert(own_p5z, own_img, MP_ZPK_VOLUME_LIMIT, runtime);
    if (mpt_cv_converted(&c, "its own runtime replaced")) {
        MP_CHECK(!c.r.runtime_without_zstd);
        if (mpt_cv_read_sums(own_img, &s)) {
            MP_CHECK_EQ_U64(mpt_cv_original_flags(&s, MP_RUNTIME_PATH), MP_MANIFEST_REPLACED);
            mp_sums_free(&s);
        }
        MP_CHECK(mpt_cv_holds_text(own_img, MP_RUNTIME_PATH, MPT_CV_RUNTIME_TEXT));
        MP_CHECK_EQ_U64(mpt_cv_idx3_row_size(own_img, MP_RUNTIME_PATH), strlen(MPT_CV_RUNTIME_TEXT));
        MP_CHECK(mpt_cv_quick_ok(own_img));
        MP_CHECK(mpt_idx3_matches_image(own_img));
    }

    // a .p5z packed with a runtime, converted with another
    if (mpt_pack(game, rt_p5z, 1, runtime) != 0) return;
    mpt_put_text(newer, "AMPRZPK1 a newer runtime");
    c = mpt_cv_convert(rt_p5z, newer_img, MP_ZPK_VOLUME_LIMIT, newer);
    if (mpt_cv_converted(&c, "another runtime")) {
        MP_CHECK(mpt_cv_holds_text(newer_img, MP_RUNTIME_PATH, "AMPRZPK1 a newer runtime"));
        MP_CHECK_EQ_U64(mpt_cv_idx3_row_size(newer_img, MP_RUNTIME_PATH), strlen("AMPRZPK1 a newer runtime"));
        MP_CHECK(mpt_idx3_matches_image(newer_img));
    }
    mpt_clear(own);
    mpt_clear(own_p5z);
    mpt_clear(own_img);
    mpt_clear(rt_p5z);
    mpt_clear(rt);
    mpt_clear(newer_img);
}

// Two copies of the MaxPack image src into a and b give the same bytes.
static inline void mpt_cv_copy_deterministic(const char *src, const char *a, const char *b) {
    mpt_cv_copied x = mpt_cv_copy(src, a), y = mpt_cv_copy(src, b);
    if (!mpt_cv_copy_ok(&x, "first") || !mpt_cv_copy_ok(&y, "second")) return;
    MP_CHECK(mpt_cv_same_bytes(a, b));
    mpt_clear(a);
    mpt_clear(b);
}

// The MaxPack image bad, one of whose files (data/three.bin) no longer matches maxpack.sums, copied into dst:
// the copy stops with that file's name and leaves nothing, so a damaged file is never vouched for by the new
// image's maxpack.sums.
static inline void mpt_cv_copy_damaged(const char *bad, const char *dst) {
    char tmp[1100];
    snprintf(tmp, sizeof tmp, "%s.maxpack-tmp", dst);
    mpt_cv_copied c = mpt_cv_copy(bad, dst);
    MP_CHECK_EQ_U64(c.rc, (uint64_t)(int64_t)MP_VERIFY_INVALID);
    MP_CHECK_CONTAINS(c.e.msg, "data/three.bin");
    MP_CHECK_CONTAINS(c.e.msg, "does not match its maxpack.sums");
    MP_CHECK_EQ_U64(mp_path_kind(dst), 0);
    MP_CHECK_EQ_U64(mp_path_kind(tmp), 0);
}

#endif
