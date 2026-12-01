// SPDX-License-Identifier: GPL-3.0-or-later
// Conversions into and out of an .ffpkg with nothing compressed again: a .p5z into an .ffpkg (mp_unpack_to into
// mp_pack_out_ffpkg), and a MaxPack .exfat into an .ffpkg and back (mp_maximg_copy), each stored file checked
// against maxpack.sums on the way; a damaged source refused with nothing left, and another tool's image packed
// as any source is.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpkg_fixture.h"
#include "mp_grow.h"
#include "mp_idx3.h"
#include "mp_maximg.h"
#include "mp_p5z.h"
#include "mp_p5z_internal.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/ffpkg_convert"
#define RUNTIME TMP "/libSceAmpr.sprx"
#define RUNTIME_TEXT "AMPRZPK1 test runtime"
#define LIMIT MP_ZPK_VOLUME_LIMIT
#define SMALL 262208
#define V1 TMP "/v1.p5z"       // MPT_BASIC packed with volumes of SMALL bytes
#define GROWN TMP "/g.p5z"     // V1 after an update (need_grown)
#define X1 TMP "/x1.exfat"     // MPT_BASIC packed into an .exfat with volumes of SMALL bytes

// What converting a .p5z gave: mp_unpack_to's return (-2: the .p5z or the output could not be opened), its
// result and error, and the image's code.
typedef struct {
    int rc;
    mp_unpack_result r;
    mp_err e;
    const char *code;
} conv;

// Converts the .p5z at src into the .ffpkg dst (removed first), with volumes laid out again of at most limit
// bytes and the runtime (or NULL).
static conv convert(const char *src, const char *dst, uint64_t limit, const char *runtime) {
    conv c;
    memset(&c, 0, sizeof c);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_p5z *p = NULL;
    mp_pack_out out;
    if (mp_p5z_open(src, &p, &c.e) != 0 || mp_pack_out_ffpkg(dst, NULL, &out, &c.e) != 0) {
        mp_p5z_close(p);
        c.rc = -2;
        return c;
    }
    mp_unpack_opts o = {limit, 0, NULL, runtime};
    c.rc = mp_unpack_to(p, &out, &o, &c.r, &c.e);
    c.code = mp_pack_out_ffpkg_code(&out);
    out.destroy(out.ctx);
    mp_p5z_close(p);
    return c;
}

static int converted(const conv *c, const char *what) {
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
} copied;

// Copies the MaxPack image src into dst (removed first), of the kind dst's extension says.
static copied copy_image(const char *src, const char *dst) {
    copied c;
    memset(&c, 0, sizeof c);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    int ffpkg = strstr(dst, ".ffpkg") != NULL;
    mp_pack_out out;
    if ((ffpkg ? mp_pack_out_ffpkg(dst, NULL, &out, &c.e) : mp_pack_out_exfat(dst, NULL, &out, &c.e)) != 0) {
        c.rc = -2;
        return c;
    }
    mp_maximg_copy_opts o = {0, NULL};
    c.rc = mp_maximg_copy(src, &out, &o, &c.r, &c.e);
    c.code = ffpkg ? mp_pack_out_ffpkg_code(&out) : mp_pack_out_exfat_code(&out);
    out.destroy(out.ctx);
    return c;
}

static int copy_ok(const copied *c, const char *what) {
    if (c->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, c->rc, c->code ? c->code : "(none)", c->e.msg);
    return c->rc == 0;
}

static mp_p5z *open_p5z(const char *path) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(path, &p, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return p;
}

static mp_source *open_src(const char *path) {
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return s;
}

// The folder unpack --folder makes of the .p5z at src (volumes laid out again of at most limit bytes).
static int unpack_folder(const char *src, const char *dir, uint64_t limit) {
    mpt_clear(dir);
    mp_p5z *p = open_p5z(src);
    mp_err e = {{0}};
    int rc = p ? mp_unpack_folder_ex(p, dir, limit, 2, 0, &e) : -1;
    if (p && rc != 0) MP_FAIL_("unpack --folder %s: %s", src, e.msg);
    mp_p5z_close(p);
    return rc;
}

// 1 when the image holds exactly the files of the folder, byte for byte, and maxpack.sums.
static int image_is_folder(const char *img, const char *dir) {
    mp_source *s = open_src(img);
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

static int read_sums(const char *img, mp_sums *s) {
    memset(s, 0, sizeof *s);
    mp_source *src = open_src(img);
    mp_err e = {{0}};
    int rc = src ? mp_sums_read(src, s, &e) : -1;
    if (src && rc != 0) MP_FAIL_("%s: its maxpack.sums: %s", img, e.msg);
    mp_source_close(src);
    return rc == 0;
}

// The quick verify of an image of either kind.
static int quick_ok(const char *img) {
    mp_qv_report rep;
    mp_err e = {{0}};
    int ok = mp_maximg_verify_quick(img, NULL, NULL, &rep, &e) == MP_QV_CHECKED && rep.ok;
    if (!ok) MP_FAIL_("%s does not verify: %s", img, e.msg);
    mp_qv_report_free(&rep);
    return ok;
}

// The flags maxpack.sums gives the original at path (-1: none).
static long original_flags(const mp_sums *s, const char *path) {
    for (size_t i = 0; i < s->man.n; i++)
        if (!strcmp(s->man.v[i].path, path)) return (long)s->man.v[i].flags;
    return -1;
}

// The size the image's ampr_emu.index gives path (UINT64_MAX: none).
static uint64_t idx3_row_size(const char *img, const char *path) {
    mp_source *s = open_src(img);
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
static int holds_text(const char *img, const char *path, const char *text) {
    mp_source *s = open_src(img);
    size_t n = 0;
    uint8_t *b = s ? mpt_source_whole(s, path, &n) : NULL;
    int ok = b && n == strlen(text) && !memcmp(b, text, n);
    free(b);
    mp_source_close(s);
    return ok;
}

// 1 when the two files have the same bytes, compared in pieces.
static int same_bytes(const char *a, const char *b) {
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

// Flips the byte at off (xor 0x01).
static void flip(const char *path, uint64_t off) {
    mp_file *f = NULL;
    uint8_t v = 0;
    size_t got = 0;
    if (mp_file_open_read(path, &f, NULL) != 0 || mp_file_pread(f, &v, 1, off, &got, NULL) != 0 || got != 1)
        MP_FAIL_("cannot read byte %llu of %s", (unsigned long long)off, path);
    mp_file_close(f);
    v ^= 1;
    mp_wfile *w = NULL;
    if (mp_wfile_reopen(path, &w, NULL) != 0 || mp_wfile_pwrite(w, &v, 1, off, NULL) != 0)
        MP_FAIL_("cannot write byte %llu of %s", (unsigned long long)off, path);
    if (w) mp_wfile_close(w, NULL);
}

static int need_v1(void) {
    if (mp_path_kind(V1) == 1) return 0;
    return mpt_pack_vol(MPT_BASIC, V1, 1, NULL, SMALL);
}

// X1, made once: a MaxPack .exfat of MPT_BASIC with several volumes.
static int need_x1(void) {
    if (mp_path_kind(X1) == 1) return 0;
    mpt_xpack k = mpt_pack_exfat(MPT_BASIC, X1, NULL, SMALL, NULL, 0);
    if (k.rc != 0) MP_FAIL_("the .exfat: %s", k.e.msg);
    return k.rc == 0 ? 0 : -1;
}

// A .p5z as packed: each volume of the image is the .p5z's, its files are those of unpack --folder.
MP_TEST(p5z_packs_identical) {
    if (need_v1() != 0) return;
    conv c = convert(V1, TMP "/v1.ffpkg", LIMIT, NULL);
    if (!converted(&c, "v1")) return;
    MP_CHECK(!c.r.relaid);
    mp_p5z *p = open_p5z(V1);
    mp_p5z_sums ps;
    memset(&ps, 0, sizeof ps);
    mp_err e = {{0}};
    mp_source *img = open_src(TMP "/v1.ffpkg");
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
    if (unpack_folder(V1, TMP "/v1_folder", LIMIT) != 0) return;
    MP_CHECK(image_is_folder(TMP "/v1.ffpkg", TMP "/v1_folder"));
    MP_CHECK_EQ_U64(c.r.bytes, mpt_dir_size(TMP "/v1_folder"));
    MP_CHECK(quick_ok(TMP "/v1.ffpkg"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/v1.ffpkg"));
    mpt_clear(TMP "/v1_folder");
    mpt_clear(TMP "/v1.ffpkg");
}

// GROWN, made once: V1 updated to its next version, random.bin's first 4096 bytes changed to zeros, so its first
// chunk is stored smaller and the chunks after it move (the packs laid out again get a new archive_id).
static int need_grown(void) {
    if (mp_path_kind(GROWN) == 1) return 0;
    if (need_v1() != 0) return -1;
    mp_p5z *p = open_p5z(V1);
    mp_err e = {{0}};
    mpt_clear(TMP "/dump2");
    int rc = p ? mp_unpack_original(p, TMP "/dump2", 2, 0, &e) : -1;
    mp_p5z_close(p);
    if (rc != 0) {
        MP_FAIL_("unpack --original: %s", e.msg);
        return -1;
    }
    size_t n = 0;
    uint8_t *b = mpt_slurp(TMP "/dump2/random.bin", &n);
    MP_CHECK(b && n > 4096);
    if (!b || n <= 4096) {
        free(b);
        return -1;
    }
    memset(b, 0, 4096);
    mpt_put(TMP "/dump2/random.bin", b, n);
    free(b);
    mp_set_mtime(TMP "/dump2/random.bin", 1714979400, NULL);
    mpt_put_text(TMP "/dump2/sce_sys/param.json", "{\"titleId\": \"TEST00001\", \"contentVersion\": \"01.001.000\"}");
    mp_set_mtime(TMP "/dump2/sce_sys/param.json", 1714979400, NULL);
    mpt_copy_file(V1, GROWN);
    mp_grow_opts go;
    mp_grow_opts_default(&go);
    go.threads = 2;
    go.progress = 0;
    go.force = 1;
    go.volume_limit = SMALL;
    mp_grow_result gr;
    rc = mp_grow_update(GROWN, TMP "/dump2", &go, &gr, &e);
    mpt_clear(TMP "/dump2");
    if (rc != 0) {
        MP_FAIL_("update: %s", e.msg);
        mpt_clear(GROWN);
        return -1;
    }
    return 0;
}

// A .p5z that grew (update): its volumes laid out again, as unpack --folder lays them out at the same limit.
MP_TEST(p5z_grown_relaid) {
    if (need_grown() != 0) return;
    mp_p5z *p = open_p5z(GROWN);
    MP_CHECK(p && mp_p5z_version(p) == 2);
    uint8_t old_aid[16] = {0};
    if (p) memcpy(old_aid, mp_p5z_manifest(p)->archive_id, 16);
    mp_p5z_close(p);
    conv c = convert(GROWN, TMP "/g.ffpkg", SMALL, NULL);
    if (!converted(&c, "grown")) return;
    MP_CHECK_EQ_U64(c.r.relaid, 1);
    // maxpack.sums has the archive_id of the packs laid out again, not the .p5z's
    mp_source *img = open_src(TMP "/g.ffpkg");
    mp_sums s;
    size_t n = 0;
    uint8_t *zidx = img ? mpt_source_whole(img, "ampr_zstd.index", &n) : NULL;
    if (zidx && n >= 40 && read_sums(TMP "/g.ffpkg", &s)) {
        MP_CHECK(memcmp(s.man.archive_id, zidx + 24, 16) == 0);
        MP_CHECK(memcmp(s.man.archive_id, old_aid, 16) != 0);
        mp_sums_free(&s);
    } else {
        MP_FAIL_("the image's ampr_zstd.index or maxpack.sums");
    }
    free(zidx);
    mp_source_close(img);
    if (unpack_folder(GROWN, TMP "/g_folder", SMALL) != 0) return;
    MP_CHECK(mp_path_kind(TMP "/g_folder/ampr_zstd-002.pak") == 1);
    MP_CHECK(image_is_folder(TMP "/g.ffpkg", TMP "/g_folder"));
    MP_CHECK_EQ_U64(c.r.bytes, mpt_dir_size(TMP "/g_folder"));
    MP_CHECK(quick_ok(TMP "/g.ffpkg"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/g.ffpkg"));
    mpt_clear(TMP "/g_folder");
    mpt_clear(TMP "/g.ffpkg");
}

// With a runtime: that file at fakelib/libSceAmpr.sprx and its row in ampr_emu.index, the dump's own runtime
// marked replaced, and a .p5z's runtime replaced by another.
MP_TEST(p5z_with_runtime) {
    if (need_v1() != 0) return;
    mpt_put_text(RUNTIME, RUNTIME_TEXT);
    // a .p5z without a runtime
    conv c = convert(V1, TMP "/rt.ffpkg", LIMIT, RUNTIME);
    if (!converted(&c, "with a runtime")) return;
    MP_CHECK(!c.r.runtime_without_zstd);
    MP_CHECK(holds_text(TMP "/rt.ffpkg", MP_RUNTIME_PATH, RUNTIME_TEXT));
    MP_CHECK_EQ_U64(idx3_row_size(TMP "/rt.ffpkg", MP_RUNTIME_PATH), strlen(RUNTIME_TEXT));
    mp_sums s;
    if (read_sums(TMP "/rt.ffpkg", &s)) {
        for (size_t i = 0; i < s.man.n; i++)
            if (s.man.v[i].flags & MP_MANIFEST_REPLACED) MP_FAIL_("%s is replaced", s.man.v[i].path);
        mp_sums_free(&s);
    }
    MP_CHECK(quick_ok(TMP "/rt.ffpkg"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/rt.ffpkg"));

    // a dump with its own runtime, packed without one: converted with the runtime, its own marked replaced
    mp_p5z *p = open_p5z(V1);
    mp_err e = {{0}};
    mpt_clear(TMP "/own");
    int rc = p ? mp_unpack_original(p, TMP "/own", 2, 0, &e) : -1;
    mp_p5z_close(p);
    if (rc != 0) {
        MP_FAIL_("unpack --original: %s", e.msg);
        return;
    }
    mpt_put_text(TMP "/own/" MP_RUNTIME_PATH, "old runtime");
    if (mpt_pack(TMP "/own", TMP "/own.p5z", 1, NULL) != 0) return;
    c = convert(TMP "/own.p5z", TMP "/own.ffpkg", LIMIT, RUNTIME);
    if (converted(&c, "its own runtime replaced")) {
        MP_CHECK(!c.r.runtime_without_zstd);
        if (read_sums(TMP "/own.ffpkg", &s)) {
            MP_CHECK_EQ_U64(original_flags(&s, MP_RUNTIME_PATH), MP_MANIFEST_REPLACED);
            mp_sums_free(&s);
        }
        MP_CHECK(holds_text(TMP "/own.ffpkg", MP_RUNTIME_PATH, RUNTIME_TEXT));
        MP_CHECK_EQ_U64(idx3_row_size(TMP "/own.ffpkg", MP_RUNTIME_PATH), strlen(RUNTIME_TEXT));
        MP_CHECK(quick_ok(TMP "/own.ffpkg"));
        MP_CHECK(mpt_idx3_matches_image(TMP "/own.ffpkg"));
    }

    // a .p5z packed with a runtime, converted with another
    if (mpt_pack(MPT_BASIC, TMP "/rt.p5z", 1, RUNTIME) != 0) return;
    mpt_put_text(TMP "/newer.sprx", "AMPRZPK1 a newer runtime");
    c = convert(TMP "/rt.p5z", TMP "/newer.ffpkg", LIMIT, TMP "/newer.sprx");
    if (converted(&c, "another runtime")) {
        MP_CHECK(holds_text(TMP "/newer.ffpkg", MP_RUNTIME_PATH, "AMPRZPK1 a newer runtime"));
        MP_CHECK_EQ_U64(idx3_row_size(TMP "/newer.ffpkg", MP_RUNTIME_PATH), strlen("AMPRZPK1 a newer runtime"));
        MP_CHECK(mpt_idx3_matches_image(TMP "/newer.ffpkg"));
    }
    mpt_clear(TMP "/own");
    mpt_clear(TMP "/own.p5z");
    mpt_clear(TMP "/own.ffpkg");
    mpt_clear(TMP "/rt.p5z");
    mpt_clear(TMP "/rt.ffpkg");
    mpt_clear(TMP "/newer.ffpkg");
}

// The bytes of maxpack.sums of an image (malloc'd), or NULL.
static uint8_t *sums_bytes(const char *img, size_t *n) {
    mp_source *s = open_src(img);
    uint8_t *b = s ? mpt_source_whole(s, MP_EXFAT_SUMS, n) : NULL;
    mp_source_close(s);
    return b;
}

// 1 when every file maxpack.sums lists has the same bytes in the images a and b (volumes with their headers).
static int same_stored(const char *a, const char *b, const mp_sums *s) {
    mp_source *x = open_src(a), *y = open_src(b);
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

// A MaxPack .exfat with several volumes into an .ffpkg, and that .ffpkg into an .exfat: the three have the same
// maxpack.sums, byte for byte, and the same bytes in every file it lists; both copies verify.
MP_TEST(exfat_to_ffpkg_and_back) {
    if (need_x1() != 0) return;
    copied c = copy_image(X1, TMP "/y.ffpkg");
    if (!copy_ok(&c, "the .exfat into an .ffpkg")) return;
    copied d = copy_image(TMP "/y.ffpkg", TMP "/z.exfat");
    if (!copy_ok(&d, "the .ffpkg into an .exfat")) return;
    MP_CHECK(mp_maximg_has_sums(TMP "/y.ffpkg") == MP_MAXIMG_FFPKG);
    MP_CHECK(mp_maximg_has_sums(TMP "/z.exfat") == MP_MAXIMG_EXFAT);
    mp_sums s;
    if (!read_sums(X1, &s)) return;
    size_t vols = 0;
    uint64_t stored = 0, originals = 0;
    for (size_t i = 0; i < s.nstored; i++) {
        vols += s.stored[i].kind == MP_SUMS_VOLUME;
        stored += s.stored[i].size;
    }
    for (size_t i = 0; i < s.man.n; i++)
        if (!(s.man.v[i].flags & MP_MANIFEST_REPLACED)) originals += s.man.v[i].size;
    MP_CHECK(vols >= 2);
    MP_CHECK_EQ_U64(c.r.bytes, stored);
    MP_CHECK_EQ_U64(d.r.bytes, stored);
    MP_CHECK_EQ_U64(c.r.original_bytes, originals);
    size_t n1 = 0, n2 = 0, n3 = 0;
    uint8_t *s1 = sums_bytes(X1, &n1), *s2 = sums_bytes(TMP "/y.ffpkg", &n2), *s3 = sums_bytes(TMP "/z.exfat", &n3);
    MP_CHECK(s1 && s2 && s3 && n1 == n2 && n1 == n3 && !memcmp(s1, s2, n1) && !memcmp(s1, s3, n1));
    free(s1);
    free(s2);
    free(s3);
    MP_CHECK(same_stored(X1, TMP "/y.ffpkg", &s));
    MP_CHECK(same_stored(X1, TMP "/z.exfat", &s));
    mp_sums_free(&s);
    MP_CHECK(quick_ok(TMP "/y.ffpkg"));
    MP_CHECK(quick_ok(TMP "/z.exfat"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/y.ffpkg"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/z.exfat"));
    mpt_clear(TMP "/y.ffpkg");
    mpt_clear(TMP "/z.exfat");
}

// Two copies of the same image give the same bytes.
MP_TEST(copy_deterministic) {
    if (need_x1() != 0) return;
    copied a = copy_image(X1, TMP "/a.ffpkg"), b = copy_image(X1, TMP "/b.ffpkg");
    if (!copy_ok(&a, "first") || !copy_ok(&b, "second")) return;
    MP_CHECK(same_bytes(TMP "/a.ffpkg", TMP "/b.ffpkg"));
    mpt_clear(TMP "/a.ffpkg");
    mpt_clear(TMP "/b.ffpkg");
}

// A MaxPack image one of whose files no longer matches maxpack.sums: the copy stops with that file's name and
// leaves nothing, so a damaged file is never vouched for by the new image's maxpack.sums.
MP_TEST(copy_damaged_source) {
    const char *bad = TMP "/damaged.exfat";
    mpt_clear(bad);
    mpt_parent_dirs(bad);
    if (mpt_exfat_tiny(bad, NULL, 0) != 0) {
        MP_FAIL_("the tiny image could not be written");
        return;
    }
    flip(bad, 917504);   // cluster 14: data/three.bin
    copied c = copy_image(bad, TMP "/damaged.ffpkg");
    MP_CHECK_EQ_U64(c.rc, (uint64_t)(int64_t)MP_VERIFY_INVALID);
    MP_CHECK_CONTAINS(c.e.msg, "data/three.bin");
    MP_CHECK_CONTAINS(c.e.msg, "does not match its maxpack.sums");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/damaged.ffpkg"), 0);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/damaged.ffpkg.maxpack-tmp"), 0);
    mpt_clear(bad);
}

// Another tool's image has no maxpack.sums: it is not copied.
MP_TEST(copy_not_maxpack) {
    copied c = copy_image(MPT_BASIC, TMP "/other.ffpkg");
    MP_CHECK_EQ_U64(c.rc, (uint64_t)(int64_t)MP_VERIFY_NOT_MAXPACK);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/other.ffpkg"), 0);
}

// Another tool's .ffpkg is packed as any source is (the command line takes this path for it): the .exfat's
// maxpack.sums lists its files.
MP_TEST(foreign_is_compressed) {
    MP_CHECK_EQ_U64(mp_maximg_has_sums(FX "/profile.ffpkg"), 0);
    mpt_xpack k = mpt_pack_exfat(FX "/profile.ffpkg", TMP "/profile.exfat", NULL, LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("profile.ffpkg into an .exfat: %s", k.e.msg);
        return;
    }
    mp_source *src = open_src(FX "/profile.ffpkg");
    mp_sums s;
    if (src && read_sums(TMP "/profile.exfat", &s)) {
        MP_CHECK(s.man.n > 0);
        for (size_t i = 0; i < mp_source_count(src); i++) {
            const char *path = mp_source_entry(src, i)->path;
            int listed = 0;
            for (size_t j = 0; j < s.man.n && !listed; j++) listed = !strcmp(s.man.v[j].path, path);
            if (!listed) MP_FAIL_("%s is not in the .exfat's maxpack.sums", path);
        }
        mp_sums_free(&s);
    }
    mp_source_close(src);
    MP_CHECK(quick_ok(TMP "/profile.exfat"));
    mpt_clear(TMP "/profile.exfat");
}

int main(void) {
    mpt_clear(TMP);
    MP_RUN(p5z_packs_identical);
    MP_RUN(p5z_grown_relaid);
    MP_RUN(p5z_with_runtime);
    MP_RUN(exfat_to_ffpkg_and_back);
    MP_RUN(copy_deterministic);
    MP_RUN(copy_damaged_source);
    MP_RUN(copy_not_maxpack);
    MP_RUN(foreign_is_compressed);
    mpt_clear(TMP);
    MP_TEST_MAIN_END();
}
