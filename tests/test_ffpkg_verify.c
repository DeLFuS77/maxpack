// SPDX-License-Identifier: GPL-3.0-or-later
// The quick verify of a MaxPack .ffpkg (mp_ffpkg_verify_quick), the read-back finish runs, and the dispatch of
// mp_maximg_verify_quick to it. Each case writes its own image and flips one byte, at the place the layout gives.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpkg.h"
#include "mp_ffpkg_fixture.h"
#include "mp_fixture.h"
#include "mp_maximg.h"
#include "mp_test.h"

#define FV MP_TEST_TMP "/ffpkg_verify"
#define FX MP_FIXTURES_DIR
#define BS 65536ull

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }
static uint32_t rd32(const uint8_t *p) { return mpt_ff_rd32(p); }
static uint64_t rd64(const uint8_t *p) { return mpt_ff_rd64(p); }
#define DI_DB(d, k) rd64((d) + 112 + 8 * (k))

// n bytes of the file at off, malloc'd (zeros past its end).
static uint8_t *read_at(const char *path, uint64_t off, size_t n) {
    uint8_t *b = calloc(1, n ? n : 1);
    mp_file *f = NULL;
    size_t got = 0;
    if (!b || mp_file_open_read(path, &f, NULL) != 0) {
        MP_FAIL_("cannot read %s", path);
        return b;
    }
    mp_file_pread(f, b, n, off, &got, NULL);
    mp_file_close(f);
    return b;
}

static void put_byte(const char *path, uint64_t off, uint8_t v) {
    mp_wfile *f = NULL;
    if (mp_wfile_reopen(path, &f, NULL) != 0) {
        MP_FAIL_("cannot reopen %s", path);
        return;
    }
    if (mp_wfile_pwrite(f, &v, 1, off, NULL) != 0) MP_FAIL_("cannot write %s", path);
    mp_wfile_close(f, NULL);
}

// Flips the byte at off (xor 0x01).
static void flip(const char *path, uint64_t off) {
    uint8_t *b = read_at(path, off, 1);
    put_byte(path, off, (uint8_t)(b[0] ^ 1));
    free(b);
}

// The byte offset of block k of the file or folder with inode ino (its direct blocks only).
static uint64_t block_of(const char *img, uint32_t ino, unsigned k) {
    uint8_t di[256];
    if (mpt_ffpkg_inode(img, ino, di) != 0 || DI_DB(di, k) == 0) {
        MP_FAIL_("no block %u in inode %u of %s", k, ino, img);
        return 0;
    }
    return DI_DB(di, k) * BS;
}

// The inode named name in the first 4 KiB of the folder with inode dir, and where its entry's name starts.
static uint32_t lookup(const char *img, uint32_t dir, const char *name, uint64_t *name_at) {
    uint64_t base = block_of(img, dir, 0);
    uint8_t *d = read_at(img, base, 4096);
    uint32_t ino = 0;
    for (size_t at = 0; at + 8 <= 4096;) {
        unsigned reclen = rd16(d + at + 4), namlen = d[at + 7];
        if (reclen < 8) break;
        if (rd32(d + at) && namlen == strlen(name) && !memcmp(d + at + 8, name, namlen)) {
            ino = rd32(d + at);
            if (name_at) *name_at = base + at + 8;
            break;
        }
        at += reclen;
    }
    free(d);
    return ino;
}

// The tiny image at FV/<name>.ffpkg.
static const char *tiny_at(const char *name, char *buf, size_t n) {
    snprintf(buf, n, FV "/%s.ffpkg", name);
    if (mpt_ffpkg_tiny(buf, NULL, 0) != 0) MP_FAIL_("the tiny image could not be written");
    return buf;
}

// The offset in the image at p of byte at of the first block of the file path (a root file, or one in data/).
static uint64_t where(const char *p, const char *path, uint64_t at) {
    const char *slash = strchr(path, '/');
    uint32_t ino = slash ? lookup(p, lookup(p, 2, "data", NULL), slash + 1, NULL) : lookup(p, 2, path, NULL);
    MP_CHECK(ino != 0);
    return ino ? block_of(p, ino, 0) + at : 0;
}

static int cancel_now(void *ctx) {
    (void)ctx;
    return 1;
}

typedef struct {
    size_t calls;
    uint64_t done, total;
} prog_log;

static void log_progress(void *ctx, uint64_t done, uint64_t total) {
    prog_log *g = ctx;
    g->calls++;
    g->done = done;
    g->total = total;
}

MP_TEST(quick_ok) {
    char p[512];
    tiny_at("ok", p, sizeof p);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_ffpkg_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 1);
    MP_CHECK_EQ_U64(r.nbad, 0);
    MP_CHECK_EQ_U64(r.volumes, 2);
    MP_CHECK_EQ_U64(r.files, 9);
    MP_CHECK_EQ_U64(r.version, 1);
    MP_CHECK_EQ_U64(r.bytes, r.total);
    // the stored records' sizes: 9 files, 2 volumes with their headers
    MP_CHECK_EQ_U64(r.total, 65536 + 1 + 196613 + 4096 + 10000 + (sizeof MPT_XF_PARAM - 1) + 200 + 300 + 164 + 70064);
    mp_qv_report_free(&r);
}

// The report after flipping byte at of file path in the tiny image called name.
static void bad_one(const char *name, const char *path, uint64_t at, mp_qv_report *r, mp_err *e) {
    char p[512];
    tiny_at(name, p, sizeof p);
    flip(p, where(p, path, at));
    MP_CHECK_EQ_U64(mp_ffpkg_verify_quick(p, NULL, NULL, r, e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r->ok, 0);
}

MP_TEST(quick_file_byte) {
    mp_qv_report r;
    mp_err e = {{0}};
    bad_one("file_byte", "data/three.bin", 5, &r, &e);
    MP_CHECK_EQ_U64(r.nbad, 1);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_FILE);
        MP_CHECK_STR(r.bad[0].path, "data/three.bin");
        MP_CHECK_STR(r.bad[0].why, "sha256");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 1);
        MP_CHECK(memcmp(r.bad[0].found, r.bad[0].expected, 32) != 0);
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_volume_header) {
    mp_qv_report r;
    mp_err e = {{0}};
    bad_one("vol_header", "ampr_zstd-000.pak", 20, &r, &e);   // the volume count
    MP_CHECK_EQ_U64(r.nbad, 1);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_VOLUME);
        MP_CHECK_EQ_U64(r.bad[0].volume, 0);
        MP_CHECK_STR(r.bad[0].path, "ampr_zstd-000.pak");
        MP_CHECK_STR(r.bad[0].why, "header");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 1);
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_volume_body) {
    mp_qv_report r;
    mp_err e = {{0}};
    bad_one("vol_body", "ampr_zstd-001.pak", 74, &r, &e);
    MP_CHECK_EQ_U64(r.nbad, 1);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_VOLUME);
        MP_CHECK_EQ_U64(r.bad[0].volume, 1);
        MP_CHECK_STR(r.bad[0].why, "sha256");
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_renamed) {
    char p[512];
    tiny_at("renamed", p, sizeof p);
    uint64_t at = 0;
    MP_CHECK(lookup(p, 2, "empty.txt", &at) != 0);
    if (!at) return;
    put_byte(p, at + 3, 'x');   // the 4th letter: empxy.txt
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_ffpkg_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 0);
    MP_CHECK_EQ_U64(r.nbad, 2);
    if (r.nlisted == 2) {
        MP_CHECK_STR(r.bad[0].path, "empty.txt");
        MP_CHECK_STR(r.bad[0].why, "missing");
        MP_CHECK_STR(r.bad[1].path, "empxy.txt");
        MP_CHECK_STR(r.bad[1].why, "extra");
        MP_CHECK_EQ_U64(r.bad[1].has_found, 0);
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_not_maxpack) {
    static const char *const other[] = {FX "/basic.ffpkg", FX "/profile.ffpkg"};
    for (size_t i = 0; i < 2; i++) {
        mp_qv_report r;
        mp_err e = {{0}};
        MP_CHECK(mp_ffpkg_verify_quick(other[i], NULL, NULL, &r, &e) == MP_QV_NOT_MAXPACK);
        MP_CHECK_CONTAINS(e.msg, "not made by MaxPack (it has no maxpack.sums)");
        MP_CHECK_EQ_U64(r.ok, 0);
        mp_qv_report_free(&r);
    }
}

// An image of several cylinder groups: the tiny tree with data/exact.bin grown to 150 MB (the groups come to
// about 2000 blocks, 130 MB, each).
#define GROW 150000000ull
#define PIECE (4u << 20)
static int multi_group(const char *path) {
    mpt_tiny t;
    mp_err e = {{0}};
    if (mpt_tiny_build(&t, 0) != 0) {
        mpt_tiny_free(&t);
        return -1;
    }
    uint8_t *pat = mpt_xf_pattern(PIECE, 7, 3);
    uint8_t *grown = pat ? malloc((size_t)GROW) : NULL;
    if (!grown) {
        free(pat);
        mpt_tiny_free(&t);
        return -1;
    }
    for (uint64_t off = 0; off < GROW; off += PIECE) memcpy(grown + off, pat, GROW - off < PIECE ? (size_t)(GROW - off) : PIECE);
    free(pat);
    t.it[0].data = grown;
    t.it[0].size = GROW;
    for (size_t k = 0; k < t.man.n; k++)
        if (!strcmp(t.mv[k].path, "data/exact.bin")) {
            t.mv[k].size = GROW;
            mpt_xf_sha(grown, GROW, t.mv[k].sha);
        }
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    int rc = mpt_ff_image(path, NULL, t.it, t.n, &p, &t.man, &e);
    if (rc != 0) fprintf(stderr, "multi_group: %s\n", e.msg);
    free(grown);
    mpt_tiny_free(&t);
    return rc;
}

MP_TEST(quick_layout) {
    char p[512];
    snprintf(p, sizeof p, FV "/layout.ffpkg");
    if (multi_group(p) != 0) {
        MP_FAIL_("the image of several groups could not be written");
        return;
    }
    mp_ffpkg_layout l;
    mp_err e = {{0}};
    memset(&l, 0, sizeof l);
    if (mp_ffpkg_check_layout(p, &l, &e) != 0 || l.ncg < 2) {
        MP_FAIL_("the image has no cylinder group 1 (ncg %u): %s", l.ncg, e.msg);
        return;
    }
    mp_qv_report r;
    MP_CHECK_EQ_U64(mp_ffpkg_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 1);
    mp_qv_report_free(&r);
    flip(p, ((uint64_t)l.fpg + 3) * BS + 4);   // cg 1's magic
    e.msg[0] = 0;
    MP_CHECK(mp_ffpkg_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "cylinder group 1");
    mp_qv_report_free(&r);
}

MP_TEST(quick_damaged_sums) {
    char p[512];
    tiny_at("sums", p, sizeof p);
    uint32_t ino = lookup(p, 2, "maxpack.sums", NULL);
    MP_CHECK_EQ_U64(ino, 21);
    flip(p, block_of(p, ino, 0) + 40);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpkg_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "maxpack.sums");
    mp_qv_report_free(&r);
}

MP_TEST(quick_cancel) {
    char p[512];
    tiny_at("cancel", p, sizeof p);
    mp_qv_cancel c = {cancel_now, NULL};
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpkg_verify_quick(p, NULL, &c, &r, &e) == MP_QV_CANCELLED);
    MP_CHECK_EQ_U64(r.ok, 0);
    mp_qv_report_free(&r);
}

MP_TEST(read_back_in_finish) {
    char p[512];
    prog_log g;
    memset(&g, 0, sizeof g);
    mp_ffpkg_opts o;
    memset(&o, 0, sizeof o);
    o.verify_progress.fn = log_progress;
    o.verify_progress.ctx = &g;
    snprintf(p, sizeof p, FV "/finish.ffpkg");
    MP_CHECK(mpt_ffpkg_tiny(p, &o, 0) == 0);
    MP_CHECK(g.calls >= 1);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpkg_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_CHECKED);
    MP_CHECK_EQ_U64(g.done, g.total);
    MP_CHECK_EQ_U64(g.total, r.total);
    mp_qv_report_free(&r);
    // a read-back that is cancelled stops the image, and the file goes
    mp_ffpkg_opts oc;
    memset(&oc, 0, sizeof oc);
    oc.verify_cancel.fn = cancel_now;
    snprintf(p, sizeof p, FV "/finish_fail.ffpkg");
    MP_CHECK(mpt_ffpkg_tiny(p, &oc, 0) == -1);
    MP_CHECK_EQ_U64(mp_path_kind(p), 0);
}

// The sink's own vol_header, which damage_header calls with volume 0's CRC flipped.
static int (*real_header)(void *ctx, uint32_t vol, const uint8_t hdr[64], mp_err *e);

static int damage_header(void *ctx, uint32_t vol, const uint8_t hdr[64], mp_err *e) {
    uint8_t h[64];
    memcpy(h, hdr, 64);
    if (vol == 0) h[60] ^= 1;
    return real_header(ctx, vol, h, e);
}

// The tiny tree into the image at path with o, volume 0's header damaged on its way when damage: the result, and
// the output's code and error.
static int tiny_codes(const char *path, const mp_ffpkg_opts *o, int damage, const char **code, mp_err *e) {
    mpt_tiny t;
    *code = NULL;
    if (mpt_tiny_build(&t, 0) != 0) {
        mpt_tiny_free(&t);
        return -2;
    }
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    int rc = -2;
    if (mp_pack_out_ffpkg(path, o, &out, e) == 0) {
        real_header = out.zpk.vol_header;
        if (damage) out.zpk.vol_header = damage_header;
        rc = out.plan(out.ctx, &p, e) == 0 && mpt_xf_write(&out, t.it, t.n, &t.man, e) == 0 ? 0 : -1;
        *code = mp_pack_out_ffpkg_code(&out);
        out.destroy(out.ctx);
    }
    mpt_tiny_free(&t);
    return rc;
}

// A read-back that finds the image is not what was written is verify_failed; a cancelled one is a cancel, as any
// pack's: "cancelled" and no code. Both remove the file.
MP_TEST(read_back_codes) {
    char p[512];
    const char *code = NULL;
    mp_err e = {{0}};
    snprintf(p, sizeof p, FV "/codes_bad.ffpkg");
    MP_CHECK(tiny_codes(p, NULL, 1, &code, &e) == -1);
    MP_CHECK_STR(code, "verify_failed");
    MP_CHECK_CONTAINS(e.msg, "the image does not read back as it was written: ");
    MP_CHECK_CONTAINS(e.msg, "ampr_zstd-000.pak: header");
    MP_CHECK_EQ_U64(mp_path_kind(p), 0);
    snprintf(p, sizeof p, FV "/codes_good.ffpkg");
    MP_CHECK(tiny_codes(p, NULL, 0, &code, &e) == 0);
    MP_CHECK(code == NULL);
    MP_CHECK_EQ_U64(mp_path_kind(p), 1);
    mp_ffpkg_opts oc;
    memset(&oc, 0, sizeof oc);
    oc.verify_cancel.fn = cancel_now;
    snprintf(p, sizeof p, FV "/codes_cancel.ffpkg");
    e.msg[0] = 0;
    MP_CHECK(tiny_codes(p, &oc, 0, &code, &e) == -1);
    MP_CHECK(code == NULL);
    MP_CHECK_STR(e.msg, "cancelled");
    MP_CHECK_EQ_U64(mp_path_kind(p), 0);
}

MP_TEST(dispatch) {
    char p[512];
    tiny_at("dispatch", p, sizeof p);
    mp_qv_report a, b;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_maximg_verify_quick(p, NULL, NULL, &a, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(mp_ffpkg_verify_quick(p, NULL, NULL, &b, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(a.ok, 1);
    MP_CHECK_EQ_U64(a.ok, b.ok);
    MP_CHECK_EQ_U64(a.total, b.total);
    MP_CHECK_EQ_U64(a.files, b.files);
    MP_CHECK_EQ_U64(a.volumes, b.volumes);
    mp_qv_report_free(&a);
    mp_qv_report_free(&b);
    // another tool's image goes through the same door
    MP_CHECK(mp_maximg_verify_quick(FX "/basic.ffpkg", NULL, NULL, &a, &e) == MP_QV_NOT_MAXPACK);
    mp_qv_report_free(&a);
}

int main(void) {
    MP_RUN(quick_ok);
    MP_RUN(quick_file_byte);
    MP_RUN(quick_volume_header);
    MP_RUN(quick_volume_body);
    MP_RUN(quick_renamed);
    MP_RUN(quick_not_maxpack);
    MP_RUN(quick_layout);
    MP_RUN(quick_damaged_sums);
    MP_RUN(quick_cancel);
    MP_RUN(read_back_in_finish);
    MP_RUN(read_back_codes);
    MP_RUN(dispatch);
    MP_TEST_MAIN_END();
}
