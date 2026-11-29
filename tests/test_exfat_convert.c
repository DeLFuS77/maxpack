// SPDX-License-Identifier: GPL-3.0-or-later
// pack <game.p5z> --exfat (mp_unpack_to into mp_pack_out_exfat): the .p5z's packs copied as they are, laid out
// again for a .p5z that grew (and refused when one of its volumes is damaged), the runtime and ampr_emu.index made
// again with a runtime, its DLC, the same bytes twice, and the names an image cannot hold.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat_fixture.h"
#include "mp_grow.h"
#include "mp_idx3.h"
#include "mp_p5z.h"
#include "mp_p5z_internal.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/exfat_convert"
#define RUNTIME TMP "/libSceAmpr.sprx"
#define RUNTIME_TEXT "AMPRZPK1 test runtime"
#define LIMIT MP_ZPK_VOLUME_LIMIT
#define SMALL 262208
#define V1 TMP "/v1.p5z"   // MPT_BASIC packed with volumes of SMALL bytes
#define GROWN TMP "/g.p5z"   // V1 after an update (need_grown)

// What converting a .p5z gave: mp_unpack_to's return (-2: the .p5z or the output could not be opened), its
// result and error, and the image's code.
typedef struct {
    int rc;
    mp_unpack_result r;
    mp_err e;
    const char *code;
} conv;

// Converts the .p5z at src into the image dst (removed first), with volumes laid out again of at most limit bytes
// and the runtime (or NULL).
static conv convert(const char *src, const char *dst, uint64_t limit, const char *runtime) {
    conv c;
    memset(&c, 0, sizeof c);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_p5z *p = NULL;
    mp_pack_out out;
    if (mp_p5z_open(src, &p, &c.e) != 0 || mp_pack_out_exfat(dst, NULL, &out, &c.e) != 0) {
        mp_p5z_close(p);
        c.rc = -2;
        return c;
    }
    mp_unpack_opts o = {limit, 0, NULL, runtime};
    c.rc = mp_unpack_to(p, &out, &o, &c.r, &c.e);
    c.code = mp_pack_out_exfat_code(&out);
    out.destroy(out.ctx);
    mp_p5z_close(p);
    return c;
}

static int converted(const conv *c, const char *what) {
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

static int quick_ok(const char *img) {
    mp_qv_report rep;
    mp_err e = {{0}};
    int ok = mp_exfat_verify_quick(img, NULL, NULL, &rep, &e) == MP_QV_CHECKED && rep.ok;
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

static int need_v1(void) {
    if (mp_path_kind(V1) == 1) return 0;
    return mpt_pack_vol(MPT_BASIC, V1, 1, NULL, SMALL);
}

// A .p5z as packed: each volume of the image is the .p5z's, its files are those of unpack --folder.
MP_TEST(v1_packs_identical) {
    if (need_v1() != 0) return;
    conv c = convert(V1, TMP "/v1.exfat", LIMIT, NULL);
    if (!converted(&c, "v1")) return;
    MP_CHECK(!c.r.relaid);
    MP_CHECK(c.r.runtime_without_zstd);
    mp_p5z *p = open_p5z(V1);
    mp_p5z_sums ps;
    memset(&ps, 0, sizeof ps);
    mp_err e = {{0}};
    mp_sums s;
    if (!p || mp_p5z_sums_get(p, &ps, &e) != 0 || !read_sums(TMP "/v1.exfat", &s)) {
        MP_FAIL_("%s", e.msg);
        mp_p5z_close(p);
        return;
    }
    MP_CHECK(ps.nvolumes >= 3);
    size_t vols = 0;
    for (size_t i = 0; i < s.nstored; i++) vols += s.stored[i].kind == MP_SUMS_VOLUME;
    MP_CHECK_EQ_U64(vols, ps.nvolumes);
    for (size_t i = 0; i < ps.nvolumes; i++) {
        long k = mp_sums_find(&s, ps.volumes[i].name);
        if (k < 0 || s.stored[k].kind != MP_SUMS_VOLUME || s.stored[k].size != ps.volumes[i].size ||
            memcmp(s.stored[k].sha, ps.volumes[i].sha256, 32) != 0)
            MP_FAIL_("%s is not the .p5z's", ps.volumes[i].name);
    }
    MP_CHECK(memcmp(s.man.archive_id, ps.archive_id, 16) == 0);
    MP_CHECK_EQ_U64(s.man.level, ps.level);
    MP_CHECK_EQ_U64(s.man.level, 19);   // the level of its packs
    mp_sums_free(&s);
    mp_p5z_sums_free(&ps);
    mp_p5z_close(p);
    if (unpack_folder(V1, TMP "/v1_folder", LIMIT) != 0) return;
    MP_CHECK(image_is_folder(TMP "/v1.exfat", TMP "/v1_folder"));
    MP_CHECK_EQ_U64(c.r.bytes, mpt_dir_size(TMP "/v1_folder"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/v1.exfat"));
    mpt_clear(TMP "/v1_folder");
    mpt_clear(TMP "/v1.exfat");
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
MP_TEST(grown_relaid) {
    if (need_grown() != 0) return;
    mp_p5z *p = open_p5z(GROWN);
    MP_CHECK(p && mp_p5z_version(p) == 2);
    uint8_t old_aid[16] = {0};
    if (p) memcpy(old_aid, mp_p5z_manifest(p)->archive_id, 16);
    mp_p5z_close(p);
    conv c = convert(GROWN, TMP "/g.exfat", SMALL, NULL);
    if (!converted(&c, "grown")) return;
    MP_CHECK_EQ_U64(c.r.relaid, 1);
    // maxpack.sums has the archive_id of the packs laid out again, not the .p5z's
    mp_source *img = open_src(TMP "/g.exfat");
    mp_sums s;
    size_t n = 0;
    uint8_t *zidx = img ? mpt_source_whole(img, "ampr_zstd.index", &n) : NULL;
    if (zidx && n >= 40 && read_sums(TMP "/g.exfat", &s)) {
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
    MP_CHECK(image_is_folder(TMP "/g.exfat", TMP "/g_folder"));
    MP_CHECK_EQ_U64(c.r.bytes, mpt_dir_size(TMP "/g_folder"));
    MP_CHECK(quick_ok(TMP "/g.exfat"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/g.exfat"));
    mpt_clear(TMP "/g_folder");
    mpt_clear(TMP "/g.exfat");
}

// A .p5z that grew with one bit flipped in a chunk of its packs: laying them out again copies the chunks as they
// are, and the image's maxpack.sums would vouch for the damaged one. Each volume is read whole against its
// SHA-256 first: the conversion is refused with the damaged file's error and leaves no image, and unpack
// --folder, which lays them out the same way, refuses it too.
MP_TEST(grown_damaged_refused) {
    if (need_grown() != 0) return;
    mp_p5z *p = open_p5z(GROWN);
    if (!p) return;
    mp_zpk *z = NULL;
    mp_err e = {{0}};
    uint32_t vol = 0, stored = 0;
    uint64_t off = 0, at = 0;
    char name[32] = "";
    if (mp_p5z_zpk(p, &z, &e) == 0) {
        for (size_t i = 0; i < mp_zpk_count(z); i++)   // the first chunk of the first file that has one
            if (mp_zpk_chunk(z, i, 0, &vol, &off, &stored, NULL) == 0 && stored > 1) break;
        snprintf(name, sizeof name, "ampr_zstd-%03u.pak", vol);
        for (size_t i = 0; stored > 1 && i < p->nfiles; i++)
            if (p->files[i].role == MP_ROLE_VOLUME && !strcmp(p->files[i].path, name) &&
                p->files[i].storage == P5Z_STORE_RAW)
                at = p->files[i].data_off + off + stored / 2;
    }
    mp_zpk_close(z);
    mp_p5z_close(p);
    if (!at) {
        MP_FAIL_("no chunk of the packs found in %s: %s", GROWN, e.msg);
        return;
    }
    size_t n = 0;
    uint8_t *b = mpt_slurp(GROWN, &n);
    if (!b || at >= n) {
        free(b);
        MP_FAIL_("cannot change byte %llu of %s", (unsigned long long)at, GROWN);
        return;
    }
    b[at] ^= 0x10;
    mpt_clear(TMP "/g_bad.p5z");
    mpt_put(TMP "/g_bad.p5z", b, n);
    free(b);
    conv c = convert(TMP "/g_bad.p5z", TMP "/g_bad.exfat", SMALL, NULL);
    MP_CHECK(c.rc == -1);
    MP_CHECK_CONTAINS(c.e.msg, name);
    MP_CHECK_CONTAINS(c.e.msg, "the SHA-256 does not match (file damaged in the .p5z)");
    MP_CHECK(c.code == NULL);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/g_bad.exfat"), 0);
    mpt_clear(TMP "/g_bad_folder");
    p = open_p5z(TMP "/g_bad.p5z");
    mp_err fe = {{0}};
    MP_CHECK(p && mp_unpack_folder_ex(p, TMP "/g_bad_folder", SMALL, 2, 0, &fe) == -1);
    MP_CHECK_CONTAINS(fe.msg, "the SHA-256 does not match (file damaged in the .p5z)");
    mp_p5z_close(p);
    mpt_clear(TMP "/g_bad_folder");
    mpt_clear(TMP "/g_bad.p5z");
}

// With a runtime: that file at fakelib/libSceAmpr.sprx and its row in ampr_emu.index, the dump's own runtime
// marked replaced, and a .p5z's runtime replaced by another.
MP_TEST(with_runtime) {
    if (need_v1() != 0) return;
    mpt_put_text(RUNTIME, RUNTIME_TEXT);
    // a .p5z without a runtime
    conv c = convert(V1, TMP "/rt.exfat", LIMIT, RUNTIME);
    if (!converted(&c, "with a runtime")) return;
    MP_CHECK(!c.r.runtime_without_zstd);
    mp_source *img = open_src(TMP "/rt.exfat");
    size_t n = 0;
    uint8_t *b = img ? mpt_source_whole(img, MP_RUNTIME_PATH, &n) : NULL;
    MP_CHECK(b && n == strlen(RUNTIME_TEXT) && !memcmp(b, RUNTIME_TEXT, n));
    free(b);
    mp_source_close(img);
    MP_CHECK_EQ_U64(idx3_row_size(TMP "/rt.exfat", MP_RUNTIME_PATH), strlen(RUNTIME_TEXT));
    mp_sums s;
    if (read_sums(TMP "/rt.exfat", &s)) {
        for (size_t i = 0; i < s.man.n; i++)
            if (s.man.v[i].flags & MP_MANIFEST_REPLACED) MP_FAIL_("%s is replaced", s.man.v[i].path);
        mp_sums_free(&s);
    }
    MP_CHECK(quick_ok(TMP "/rt.exfat"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/rt.exfat"));

    // a dump with its own runtime, packed without one: converted as it is, then with the runtime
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
    c = convert(TMP "/own.p5z", TMP "/own_kept.exfat", LIMIT, NULL);
    if (converted(&c, "its own runtime")) {
        MP_CHECK(c.r.runtime_without_zstd);
        MP_CHECK_EQ_U64(idx3_row_size(TMP "/own_kept.exfat", MP_RUNTIME_PATH), strlen("old runtime"));
        if (read_sums(TMP "/own_kept.exfat", &s)) {
            MP_CHECK_EQ_U64(original_flags(&s, MP_RUNTIME_PATH), 0);
            mp_sums_free(&s);
        }
    }
    c = convert(TMP "/own.p5z", TMP "/own.exfat", LIMIT, RUNTIME);
    if (!converted(&c, "its own runtime replaced")) return;
    MP_CHECK(!c.r.runtime_without_zstd);
    if (read_sums(TMP "/own.exfat", &s)) {
        MP_CHECK_EQ_U64(original_flags(&s, MP_RUNTIME_PATH), MP_MANIFEST_REPLACED);
        mp_sums_free(&s);
    }
    img = open_src(TMP "/own.exfat");
    b = img ? mpt_source_whole(img, MP_RUNTIME_PATH, &n) : NULL;
    MP_CHECK(b && n == strlen(RUNTIME_TEXT) && !memcmp(b, RUNTIME_TEXT, n));
    free(b);
    mp_source_close(img);
    MP_CHECK_EQ_U64(idx3_row_size(TMP "/own.exfat", MP_RUNTIME_PATH), strlen(RUNTIME_TEXT));
    MP_CHECK(quick_ok(TMP "/own.exfat"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/own.exfat"));

    // a .p5z packed with a runtime, converted with another
    if (mpt_pack(MPT_BASIC, TMP "/rt.p5z", 1, RUNTIME) != 0) return;
    mpt_put_text(TMP "/newer.sprx", "AMPRZPK1 a newer runtime");
    c = convert(TMP "/rt.p5z", TMP "/newer.exfat", LIMIT, TMP "/newer.sprx");
    if (converted(&c, "another runtime")) {
        img = open_src(TMP "/newer.exfat");
        b = img ? mpt_source_whole(img, MP_RUNTIME_PATH, &n) : NULL;
        MP_CHECK(b && n == strlen("AMPRZPK1 a newer runtime"));
        free(b);
        mp_source_close(img);
        MP_CHECK_EQ_U64(idx3_row_size(TMP "/newer.exfat", MP_RUNTIME_PATH), strlen("AMPRZPK1 a newer runtime"));
        MP_CHECK(mpt_idx3_matches_image(TMP "/newer.exfat"));
    }
    mpt_clear(TMP "/own");
    mpt_clear(TMP "/own.p5z");
    mpt_clear(TMP "/own.exfat");
    mpt_clear(TMP "/own_kept.exfat");
    mpt_clear(TMP "/rt.p5z");
    mpt_clear(TMP "/rt.exfat");
    mpt_clear(TMP "/newer.exfat");
}

// The mini game with a DLC with data and a license: the image holds addcont0/ and dlc_emu.ini as unpack
// --folder writes them.
MP_TEST(with_dlc) {
    const char *dlc[] = {FX "/dlc_data.pkg", FX "/dlc_license"};
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.dlc = dlc;
    o.ndlc = 2;
    mpt_clear(TMP "/dlc.p5z");
    mp_pack_out out;
    mp_pack_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_pack_out_p5z(TMP "/dlc.p5z", 4, &out, &e) == 0);
    int rc = mp_pack_run(FX "/mini", &out, &o, &r, &e);
    out.destroy(out.ctx);
    if (rc != 0) {
        MP_FAIL_("the .p5z: %s", e.msg);
        return;
    }
    conv c = convert(TMP "/dlc.p5z", TMP "/dlc.exfat", LIMIT, NULL);
    if (!converted(&c, "mini with its DLC")) return;
    if (unpack_folder(TMP "/dlc.p5z", TMP "/dlc_folder", LIMIT) != 0) return;
    MP_CHECK(image_is_folder(TMP "/dlc.exfat", TMP "/dlc_folder"));
    mp_source *img = open_src(TMP "/dlc.exfat");
    MP_CHECK(img && mp_source_find(img, "dlc_emu.ini") >= 0);
    MP_CHECK(img && mp_source_find(img, "addcont0/sce_sys/param.json") >= 0);
    mp_source_close(img);
    MP_CHECK(mpt_idx3_matches_image(TMP "/dlc.exfat"));
    mpt_clear(TMP "/dlc.p5z");
    mpt_clear(TMP "/dlc_folder");
    mpt_clear(TMP "/dlc.exfat");
}

// Two conversions of a .p5z give the same bytes.
MP_TEST(deterministic) {
    if (need_v1() != 0) return;
    conv a = convert(V1, TMP "/a.exfat", LIMIT, NULL), b = convert(V1, TMP "/b.exfat", LIMIT, NULL);
    if (!converted(&a, "first") || !converted(&b, "second")) return;
    size_t na = 0, nb = 0;
    uint8_t *x = mpt_slurp(TMP "/a.exfat", &na), *y = mpt_slurp(TMP "/b.exfat", &nb);
    MP_CHECK(x && y && na > 0 && na == nb && memcmp(x, y, na) == 0);
    free(x);
    free(y);
    mpt_clear(TMP "/a.exfat");
    mpt_clear(TMP "/b.exfat");
}

// A .p5z without packs (its manifest says the level it would have packed at): the image's maxpack.sums says
// level 0 and an archive_id of zeros, as the format wants for an image without packs.
MP_TEST(no_packs_level_0) {
    mpt_clear(TMP "/loose");
    mpt_put_text(TMP "/loose/eboot.bin", "the eboot of a game with no packs");
    mpt_put_text(TMP "/loose/sce_sys/param.json", MPT_XF_PARAM);
    mpt_put_text(TMP "/loose/sce_module/libc.prx", "a module");
    if (mpt_pack(TMP "/loose", TMP "/loose.p5z", 1, NULL) != 0) return;
    mp_p5z *p = open_p5z(TMP "/loose.p5z");
    MP_CHECK(p && mp_p5z_manifest(p)->level == 19);
    mp_p5z_close(p);
    conv c = convert(TMP "/loose.p5z", TMP "/loose.exfat", LIMIT, NULL);
    if (!converted(&c, "no packs")) return;
    mp_sums s;
    static const uint8_t no_id[16] = {0};
    if (read_sums(TMP "/loose.exfat", &s)) {
        MP_CHECK_EQ_U64(s.man.level, 0);
        MP_CHECK(memcmp(s.man.archive_id, no_id, 16) == 0);
        for (size_t i = 0; i < s.nstored; i++)
            if (s.stored[i].kind == MP_SUMS_VOLUME) MP_FAIL_("%s is a volume", s.stored[i].path);
        mp_sums_free(&s);
    }
    MP_CHECK(quick_ok(TMP "/loose.exfat"));
    mpt_clear(TMP "/loose");
    mpt_clear(TMP "/loose.p5z");
    mpt_clear(TMP "/loose.exfat");
}

// The names an image cannot hold: refused before anything is written.
MP_TEST(bad_names) {
    if (mpt_pack(FX "/badnames.exfat", TMP "/bad.p5z", 1, NULL) != 0) return;
    conv c = convert(TMP "/bad.p5z", TMP "/bad.exfat", LIMIT, NULL);
    MP_CHECK(c.rc == -1);
    MP_CHECK_STR(c.code, "bad_names");
    MP_CHECK_CONTAINS(c.e.msg, "3 names an exFAT image cannot hold");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/bad.exfat"), 0);
    mpt_clear(TMP "/bad.p5z");
}

int main(void) {
    mpt_clear(TMP);
    MP_RUN(v1_packs_identical);
    MP_RUN(grown_relaid);
    MP_RUN(grown_damaged_refused);
    MP_RUN(with_runtime);
    MP_RUN(with_dlc);
    MP_RUN(deterministic);
    MP_RUN(no_packs_level_0);
    MP_RUN(bad_names);
    MP_TEST_MAIN_END();
}
