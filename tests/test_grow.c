// SPDX-License-Identifier: GPL-3.0-or-later
// Growing a .p5z by appending: index version 2, the journal that undoes an append that stopped, the
// grow engine (add, update), compact, and every reader of a .p5z that grew.
#define ZSTD_STATIC_LINKING_ONLY
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <zstd.h>

#include "mp_describe.h"
#include "mp_fixture.h"
#include "mp_grow.h"
#include "mp_hash.h"
#include "mp_idx3.h"
#include "mp_p5z_icon.h"
#include "mp_p5z_internal.h"
#include "mp_play.h"
#include "mp_inst.h"

#define TMP MP_TEST_TMP "/grow"
#define GAME MP_FIXTURES_DIR "/game"

static uint32_t rd32(const uint8_t *p) { return p[0] | p[1] << 8 | p[2] << 16 | (uint32_t)p[3] << 24; }
static uint64_t rd64(const uint8_t *p) { return rd32(p) | (uint64_t)rd32(p + 4) << 32; }
static void wr32(uint8_t *p, uint32_t v) {
    for (int i = 0; i < 4; i++) p[i] = (uint8_t)(v >> (8 * i));
}
static void wr64(uint8_t *p, uint64_t v) {
    for (int i = 0; i < 8; i++) p[i] = (uint8_t)(v >> (8 * i));
}

static int same_bytes(const char *a, const char *b) {
    size_t la = 0, lb = 0;
    uint8_t *x = mpt_slurp(a, &la), *y = mpt_slurp(b, &lb);
    int same = x && y && la == lb && !memcmp(x, y, la);
    free(x);
    free(y);
    return same;
}

// 1 if the file at path starts with the n bytes of want.
static int starts_with(const char *path, const uint8_t *want, size_t n) {
    size_t l = 0;
    uint8_t *x = mpt_slurp(path, &l);
    int ok = x && l >= n && !memcmp(x, want, n);
    free(x);
    return ok;
}

// The decompressed index of a .p5z (malloc), with where it starts and its compressed length.
static uint8_t *read_index(const char *path, size_t *ulen, uint64_t *ioff) {
    size_t l = 0;
    uint8_t *b = mpt_slurp(path, &l), *ix = NULL;
    if (!b || l < 96) {
        free(b);
        return NULL;
    }
    const uint8_t *ft = b + l - 32;
    uint64_t off = rd64(ft + 8), clen = rd64(ft + 16);
    unsigned long long us = ZSTD_getFrameContentSize(b + off, (size_t)clen);
    if (us != ZSTD_CONTENTSIZE_ERROR && us != ZSTD_CONTENTSIZE_UNKNOWN && (ix = malloc((size_t)us)) &&
        ZSTD_decompress(ix, (size_t)us, b + off, (size_t)clen) != us) {
        free(ix);
        ix = NULL;
    }
    *ulen = (size_t)us;
    *ioff = off;
    free(b);
    return ix;
}

// dst: src with its index replaced by ix (n bytes), compressed again, and a new footer.
static void put_index(const char *src, const char *dst, const uint8_t *ix, size_t n) {
    size_t l = 0;
    uint8_t *b = mpt_slurp(src, &l);
    uint64_t off = rd64(b + l - 32 + 8);
    size_t cap = ZSTD_compressBound(n);
    uint8_t *out = malloc((size_t)off + cap + 32);
    memcpy(out, b, (size_t)off);
    size_t c = ZSTD_compress(out + off, cap, ix, n, 3);
    uint8_t *ft = out + off + c;
    memset(ft, 0, 32);
    memcpy(ft, "P5ZFOOT1", 8);
    wr64(ft + 8, off);
    wr64(ft + 16, c);
    wr32(ft + 24, mp_crc32(out + off, c, 0));
    wr32(ft + 28, mp_crc32(ft, 28, 0));
    mpt_clear(dst);
    mpt_put(dst, out, (size_t)off + c + 32);
    free(out);
    free(b);
}

static int cmp_entry(const void *a, const void *b) {
    return strcmp(((const mp_manifest_entry *)a)->path, ((const mp_manifest_entry *)b)->path);
}

static void sha_of(const void *p, size_t n, uint8_t d[32]) {
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, p, n);
    mp_sha256_final(&s, d);
}

// ---- index version 2 -----------------------------------------------------------------------------

#define A_P5Z TMP "/a.p5z"
#define EXTRA "extra/new.txt"
static const char extra_text[] = "a file added to a .p5z already made, by appending to it\n";

// A .p5z of the game with one more loose file appended: every old record kept, index version 2.
static int make_appended(const char *dst, uint8_t **orig, size_t *orig_len) {
    mp_err e = {{0}};
    mpt_clear(TMP);
    if (mpt_pack(GAME, dst, 1, NULL) != 0) return -1;
    *orig = mpt_slurp(dst, orig_len);
    mp_p5z *p = NULL;
    mp_wfile *f = NULL;
    int busy = 0, rc = -1;
    mp_pack_out out;
    memset(&out, 0, sizeof out);
    if (mp_p5z_open(dst, &p, &e) != 0 || mp_wfile_reopen_locked(dst, &f, &busy, &e) != 0 ||
        p5z_out_append(f, 2, 0, 1, &out, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    for (size_t i = 0; i < p->nfiles; i++)
        if (p5z_out_keep(&out, p, i, p->files[i].mtime, &e) != 0) goto fail;
    uint8_t sha[32];
    size_t n = sizeof extra_text - 1;
    sha_of(extra_text, n, sha);
    if (out.file_begin(out.ctx, EXTRA, MP_ROLE_LOOSE, n, 1700000123, &e) != 0 ||
        out.file_write(out.ctx, extra_text, n, &e) != 0 || out.file_end(out.ctx, sha, &e) != 0)
        goto fail;
    mp_pack_manifest m = p->man;
    m.v = calloc(p->man.n + 1, sizeof *m.v);
    memcpy(m.v, p->man.v, p->man.n * sizeof *m.v);
    m.v[m.n].path = EXTRA;
    m.v[m.n].size = n;
    m.v[m.n].mtime = 1700000123;
    memcpy(m.v[m.n].sha, sha, 32);
    m.n++;
    qsort(m.v, m.n, sizeof *m.v, cmp_entry);
    rc = out.finish(out.ctx, &m, &e);
    free(m.v);
    if (rc != 0) goto fail;
    goto done;
fail:
    MP_FAIL_("append: %s", e.msg);
    rc = -1;
done:
    if (out.destroy) out.destroy(out.ctx);
    if (f) mp_wfile_close(f, NULL);
    mp_p5z_close(p);
    return rc;
}

MP_TEST(p5z_append_one_file) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (make_appended(A_P5Z, &orig, &olen) != 0) return;
    MP_CHECK(starts_with(A_P5Z, orig, olen));   // nothing before the old end written again
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(A_P5Z, &p, &e) == 0);
    if (p) {
        MP_CHECK_EQ_U64(mp_p5z_version(p), 2);
        MP_CHECK_EQ_U64(mp_p5z_grown(p), 1);
        MP_CHECK_EQ_U64(p->prev_size, olen);
        MP_CHECK(p->index_off >= olen);
        MP_CHECK(mp_unpack_folder(p, TMP "/a_folder", 2, 0, &e) == 0);
        mp_p5z_close(p);
    }
    size_t n = 0;
    uint8_t *b = mpt_slurp(TMP "/a_folder/" EXTRA, &n);
    MP_CHECK(b && n == sizeof extra_text - 1 && !memcmp(b, extra_text, n));
    free(b);
    mp_verify_result r;
    MP_CHECK(mp_verify_p5z(A_P5Z, 2, 0, &r, &e) == 0);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK(r.files_ok > 10);
    free(orig);
}

// Every record copied, as it is stored, into a new .p5z: the same file, byte for byte.
MP_TEST(p5z_copy_all_is_identical) {
    mp_err e = {{0}};
    mpt_clear(TMP "/b.p5z");
    mpt_clear(TMP "/c.p5z");
    if (mpt_pack(GAME, TMP "/b.p5z", 1, NULL) != 0) return;
    mp_p5z *p = NULL;
    mp_pack_out out;
    MP_CHECK(mp_p5z_open(TMP "/b.p5z", &p, &e) == 0);
    MP_CHECK(mp_pack_out_p5z(TMP "/c.p5z", 2, &out, &e) == 0);
    for (size_t i = 0; p && i < p->nfiles; i++) MP_CHECK(p5z_out_copy(&out, p, i, &e) == 0);
    if (p) MP_CHECK(out.finish(out.ctx, &p->man, &e) == 0);
    out.destroy(out.ctx);
    mp_p5z_close(p);
    MP_CHECK(same_bytes(TMP "/b.p5z", TMP "/c.p5z"));
}

// A reader of version 1 (MP_P5Z_OPEN_V1, and the check 1.0.6 makes) refuses version 2 cleanly.
MP_TEST(p5z_v1_only_refuses_v2) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (make_appended(A_P5Z, &orig, &olen) != 0) return;
    free(orig);
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open_ex(A_P5Z, MP_P5Z_OPEN_V1, &p, &e) != 0 && !p);
    MP_CHECK_CONTAINS(e.msg, "index version 2");
    if (mpt_pack(GAME, TMP "/v1.p5z", 1, NULL) != 0) return;
    MP_CHECK(mp_p5z_open_ex(TMP "/v1.p5z", MP_P5Z_OPEN_V1, &p, &e) == 0);
    mp_p5z_close(p);
    size_t n = 0;
    uint64_t ioff = 0;
    uint8_t *ix = read_index(A_P5Z, &n, &ioff);
    MP_CHECK(ix && n > 72);
    // 1.0.6: memcmp(ix, "P5ZIDX01", 8) != 0 || rd32(ix + 8) != 1 -> "invalid .p5z: index"
    int old_reader_takes = ix && n >= 56 && memcmp(ix, "P5ZIDX01", 8) == 0 && rd32(ix + 8) == 1;
    MP_CHECK(!old_reader_takes);
    MP_CHECK(ix && memcmp(ix, "P5ZIDX01", 8) == 0 && rd32(ix + 8) == 2);
    free(ix);
}

MP_TEST(p5z_v2_damaged) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (make_appended(A_P5Z, &orig, &olen) != 0) return;
    free(orig);
    size_t n = 0;
    uint64_t ioff = 0;
    uint8_t *ix = read_index(A_P5Z, &n, &ioff);
    if (!ix) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    // the same index written again opens
    put_index(A_P5Z, TMP "/d.p5z", ix, n);
    MP_CHECK(mp_p5z_open(TMP "/d.p5z", &p, &e) == 0);
    mp_p5z_close(p);
    // prev_size past the index, or below a .p5z's least
    uint8_t *x = malloc(n);
    memcpy(x, ix, n);
    wr64(x + 56, ioff + 1);
    put_index(A_P5Z, TMP "/d.p5z", x, n);
    MP_CHECK(mp_p5z_open(TMP "/d.p5z", &p, &e) != 0);
    wr64(x + 56, 95);
    put_index(A_P5Z, TMP "/d.p5z", x, n);
    MP_CHECK(mp_p5z_open(TMP "/d.p5z", &p, &e) != 0);
    // grown 0, the reserved field
    memcpy(x, ix, n);
    wr32(x + 64, 0);
    put_index(A_P5Z, TMP "/d.p5z", x, n);
    MP_CHECK(mp_p5z_open(TMP "/d.p5z", &p, &e) != 0);
    memcpy(x, ix, n);
    wr32(x + 68, 1);
    put_index(A_P5Z, TMP "/d.p5z", x, n);
    MP_CHECK(mp_p5z_open(TMP "/d.p5z", &p, &e) != 0);
    // a volume named out of the ids 0..n-1
    memcpy(x, ix, n);
    uint64_t slen = rd64(x + 24);
    uint8_t *strings = x + n - slen, *hit = NULL;
    for (uint64_t k = 0; k + 17 <= slen && !hit; k++)
        if (!memcmp(strings + k, "ampr_zstd-000.pak", 17)) hit = strings + k;
    MP_CHECK(hit != NULL);
    if (hit) hit[12] = '1';
    put_index(A_P5Z, TMP "/d.p5z", x, n);
    e.msg[0] = 0;
    MP_CHECK(mp_p5z_open(TMP "/d.p5z", &p, &e) != 0);
    MP_CHECK_CONTAINS(e.msg, "volume");
    free(x);
    free(ix);
}

static int mem_at(void *ctx, void *buf, size_t n, uint64_t off) {
    const uint8_t *b = ((const uint8_t **)ctx)[0];
    uint64_t size = (uint64_t)(uintptr_t)((void **)ctx)[1];
    if (off > size || n > size - off) return -1;
    memcpy(buf, b + off, n);
    return 0;
}

// The thumbnails' icon reader takes a .p5z that grew.
MP_TEST(p5z_icon_of_v2) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (make_appended(A_P5Z, &orig, &olen) != 0) return;
    free(orig);
    size_t n = 0, want = 0;
    uint8_t *b = mpt_slurp(A_P5Z, &n), *icon = mpt_slurp(GAME "/sce_sys/icon0.png", &want);
    void *ctx[2] = {b, (void *)(uintptr_t)n};
    mp_icon_src src = {mem_at, n, ctx};
    uint8_t *png = NULL;
    size_t len = 0;
    char err[256] = "";
    MP_CHECK(mp_p5z_icon_read(&src, &png, &len, err, sizeof err) == 0);
    MP_CHECK(png && icon && len == want && !memcmp(png, icon, len));
    free(png);
    free(icon);
    free(b);
}

// ---- the journal of an append --------------------------------------------------------------------

#define J_P5Z TMP "/j.p5z"
#define J_FILE J_P5Z MP_P5Z_JOURNAL

// A .p5z with 5000 bytes appended to it (as an append that stopped would leave it), and its bytes
// before (malloc) in *orig.
static int half_appended(uint8_t **orig, size_t *olen) {
    mpt_clear(TMP);
    if (mpt_pack(GAME, J_P5Z, 1, NULL) != 0) return -1;
    *orig = mpt_slurp(J_P5Z, olen);
    mp_err e = {{0}};
    mp_wfile *f = NULL;
    uint8_t junk[5000];
    for (int i = 0; i < 5000; i++) junk[i] = (uint8_t)(i * 13 + 5);
    if (mp_wfile_reopen(J_P5Z, &f, &e) != 0 || mp_wfile_write(f, junk, sizeof junk, &e) != 0 ||
        mp_wfile_close(f, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return -1;
    }
    return 0;
}

static uint64_t size_of(const char *path) {
    uint64_t s = 0;
    return mp_stat(path, &s, NULL) == 0 ? s : 0;
}

MP_TEST(journal_view_and_restore) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (half_appended(&orig, &olen) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(J_P5Z, &p, &e) != 0);   // without the journal: no footer at its end
    MP_CHECK(p5z_journal_write(J_P5Z, olen, orig + olen - 32, &e) == 0);
    MP_CHECK(mp_path_kind(J_FILE) == 1 && mp_path_kind(J_FILE ".tmp") == 0);
    // a reader sees it as it was, and writes nothing
    MP_CHECK(mp_p5z_open(J_P5Z, &p, &e) == 0);
    if (p) MP_CHECK_EQ_U64(p->size, olen);
    mp_p5z_close(p);
    MP_CHECK_EQ_U64(size_of(J_P5Z), olen + 5000);
    int what = -1;
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0);
    MP_CHECK_EQ_U64(what, MP_RECOVER_RESTORED);
    MP_CHECK(starts_with(J_P5Z, orig, olen) && size_of(J_P5Z) == olen);
    MP_CHECK(mp_path_kind(J_FILE) == 0);
    what = -1;
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_NONE);
    free(orig);
}

MP_TEST(recover_busy_leaves_everything) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (half_appended(&orig, &olen) != 0) return;
    mp_err e = {{0}};
    MP_CHECK(p5z_journal_write(J_P5Z, olen, orig + olen - 32, &e) == 0);
    mp_wfile *f = NULL;
    int busy = 0, what = -1;
    MP_CHECK(mp_wfile_reopen_locked(J_P5Z, &f, &busy, &e) == 0);   // an append at work
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0);
    MP_CHECK_EQ_U64(what, MP_RECOVER_BUSY);
    MP_CHECK_EQ_U64(size_of(J_P5Z), olen + 5000);
    MP_CHECK(mp_path_kind(J_FILE) == 1);
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(J_P5Z, &p, &e) == 0);   // readers read it as it was meanwhile
    mp_p5z_close(p);
    mp_wfile_close(f, NULL);
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_RESTORED);
    MP_CHECK(starts_with(J_P5Z, orig, olen) && size_of(J_P5Z) == olen);
    free(orig);
}

MP_TEST(recover_stale_journal) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (half_appended(&orig, &olen) != 0) return;
    size_t blen = 0;
    uint8_t *before = mpt_slurp(J_P5Z, &blen), foot[32];
    mp_err e = {{0}};
    int what = -1;
    // a footer that is not the one there: not this file's journal, the file is not touched
    memcpy(foot, orig + olen - 32, 32);
    foot[3] ^= 1;
    MP_CHECK(p5z_journal_write(J_P5Z, olen, foot, &e) == 0);
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_STALE);
    MP_CHECK(mp_path_kind(J_FILE) == 0);
    MP_CHECK(starts_with(J_P5Z, before, blen) && size_of(J_P5Z) == blen);
    // a size past the file's end
    MP_CHECK(p5z_journal_write(J_P5Z, blen + 1, orig + olen - 32, &e) == 0);
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_STALE);
    MP_CHECK(starts_with(J_P5Z, before, blen) && size_of(J_P5Z) == blen);
    // the .p5z is gone: its journal goes too
    MP_CHECK(p5z_journal_write(J_P5Z, olen, orig + olen - 32, &e) == 0);
    mpt_clear(J_P5Z);
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_STALE);
    MP_CHECK(mp_path_kind(J_FILE) == 0);
    free(before);
    free(orig);
}

MP_TEST(recover_damaged_or_tmp) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (half_appended(&orig, &olen) != 0) return;
    mp_err e = {{0}};
    int what = -1;
    MP_CHECK(p5z_journal_write(J_P5Z, olen, orig + olen - 32, &e) == 0);
    size_t jl = 0;
    uint8_t *j = mpt_slurp(J_FILE, &jl);
    MP_CHECK(j && jl == 64 && !memcmp(j, "P5ZJRNL1", 8));
    if (j && jl == 64) {
        j[20] ^= 1;   // the CRC no longer matches
        mpt_clear(J_FILE);
        mpt_put(J_FILE, j, jl);
    }
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(J_P5Z, &p, &e) != 0);   // a damaged journal tells a reader nothing
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_STALE);
    MP_CHECK(mp_path_kind(J_FILE) == 0 && size_of(J_P5Z) == olen + 5000);
    // a journal half written (only its .tmp): no append began, it goes
    mpt_put(J_FILE ".tmp", "P5ZJ", 4);
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_NONE);
    MP_CHECK(mp_path_kind(J_FILE ".tmp") == 0 && size_of(J_P5Z) == olen + 5000);
    free(j);
    free(orig);
}

// ---- the grow engine -----------------------------------------------------------------------------

#define V1 TMP "/v1"
#define V2 TMP "/v2"

typedef struct {
    const char *from, *to;
} tree_copy;

static int copy_cb(void *ctx, const char *rel, int is_dir, uint64_t size, int64_t mtime) {
    const tree_copy *t = ctx;
    (void)size;
    if (is_dir) return 0;
    char a[2048], b[2048];
    snprintf(a, sizeof a, "%s/%s", t->from, rel);
    snprintf(b, sizeof b, "%s/%s", t->to, rel);
    mpt_copy_file(a, b);
    mp_set_mtime(b, mtime, NULL);
    return 0;
}

// A copy of a folder, dates kept.
static void copy_tree(const char *from, const char *to) {
    tree_copy t = {from, to};
    mpt_clear(to);
    mp_err e = {{0}};
    mp_make_dirs(to, &e);
    mp_dir_walk(from, copy_cb, &t, &e);
}

static void put_dated(const char *path, const void *data, size_t n, int64_t mtime) {
    mpt_clear(path);
    mpt_put(path, data, n);
    mp_set_mtime(path, mtime, NULL);
}

// v1: the game; v2: its next version: param.json and data/big.bin changed (big.bin keeps its size),
// data/noise.bin gone, data/new1.bin and sce_sys/new.txt new, small/s00.txt only dated again.
static void make_versions(void) {
    copy_tree(GAME, V1);
    copy_tree(GAME, V2);
    const char *pj = "{\"contentId\": \"UP0000-PPSA00000_00-MAXPACKTEST00000\", \"titleId\": \"PPSA00000\", "
                     "\"contentVersion\": \"01.001.000\", \"localizedParameters\": {\"defaultLanguage\": \"en-US\", "
                     "\"en-US\": {\"titleName\": \"MaxPack Test Game\"}}}";
    put_dated(V2 "/sce_sys/param.json", pj, strlen(pj), 1700100000);
    size_t n = 0;
    uint8_t *b = mpt_slurp(V1 "/data/big.bin", &n);
    if (b && n > 1000) {
        for (size_t i = 0; i < n; i += 4096) b[i] ^= 0x5A;
        put_dated(V2 "/data/big.bin", b, n, 1700100001);
    }
    free(b);
    mpt_clear(V2 "/data/noise.bin");
    uint8_t *t = malloc(300000);
    for (size_t i = 0; i < 300000; i++) t[i] = (uint8_t)("new data for the second version "[i % 32]);
    put_dated(V2 "/data/new1.bin", t, 300000, 1700100002);
    free(t);
    put_dated(V2 "/sce_sys/new.txt", "a loose file new in version 2\n", 30, 1700100003);
    int64_t m = 0;
    mp_stat(V2 "/small/s00.txt", NULL, &m);
    mp_set_mtime(V2 "/small/s00.txt", m + 100, NULL);
}

static int grow_with(const char *p5z, const char *dump, const mp_grow_opts *o, mp_grow_result *r, mp_err *e) {
    mp_source *s = NULL;
    if (mp_source_open(dump, &s, e) != 0) return -1;
    int rc = mp_grow_run(p5z, s, NULL, NULL, o, r, e);
    mp_source_close(s);
    return rc;
}

static mp_grow_opts quiet_opts(void) {
    mp_grow_opts o;
    mp_grow_opts_default(&o);
    o.threads = 2;
    o.progress = 0;
    o.force = 1;
    return o;
}

#define G_P5Z TMP "/g.p5z"

MP_TEST(grow_unpack_original_is_v2) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(starts_with(G_P5Z, orig, olen));
    MP_CHECK(mp_path_kind(G_P5Z MP_P5Z_JOURNAL) == 0);
    MP_CHECK_EQ_U64(r.new_files, 2);
    MP_CHECK_EQ_U64(r.changed_files, 2);
    MP_CHECK_EQ_U64(r.removed_files, 1);
    MP_CHECK_EQ_U64(r.grown, 1);
    MP_CHECK(r.same_files > 10 && !r.nothing);
    MP_CHECK_EQ_U64(r.p5z_size, size_of(G_P5Z));
    MP_CHECK_EQ_U64(r.added_bytes, size_of(G_P5Z) - olen);
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    if (p) {
        MP_CHECK_EQ_U64(mp_p5z_version(p), 2);
        MP_CHECK_STR(p->man.content_version, "01.001.000");
        MP_CHECK(mp_unpack_original(p, TMP "/g_orig", 2, 0, &e) == 0);
        mp_p5z_close(p);
    }
    MP_CHECK(mpt_dirs_equal(V2, TMP "/g_orig", NULL));
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(G_P5Z, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
    free(orig);
}

// The volumes maxpack.image lists: every one, old and new, by id 0..n-1.
MP_TEST(grow_play_lists_every_volume) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack_vol(V1, G_P5Z, 1, NULL, 262208) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    uint32_t before = 0;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    for (size_t i = 0; p && i < p->nfiles; i++) before += p->files[i].role == MP_ROLE_VOLUME;
    mp_p5z_close(p);
    MP_CHECK(before > 2);
    mp_grow_opts o = quiet_opts();
    o.volume_limit = 262208;
    mp_grow_result r;
    MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) == 0);
    MP_CHECK(r.volumes_added > 0 && r.volumes == before + r.volumes_added);
    char err[256] = "";
    mp_play *pl = mp_play_open(G_P5Z, err, sizeof err);
    MP_CHECK(pl != NULL);
    if (!pl) {
        fprintf(stderr, "  %s\n", err);
        return;
    }
    char *j = mp_play_json(pl);
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    size_t nvol = 0;
    for (size_t i = 0; p && i < p->nfiles; i++) {
        const p5z_file *f = &p->files[i];
        if (f->role != MP_ROLE_VOLUME) continue;
        char want[128];
        snprintf(want, sizeof want, "{\"id\":%u,\"offset\":%llu,\"length\":%llu}", (unsigned)nvol,
                 (unsigned long long)f->data_off, (unsigned long long)f->size);
        MP_CHECK_CONTAINS(j, want);
        nvol++;
    }
    MP_CHECK_EQ_U64(nvol, r.volumes);
    char none[64];
    snprintf(none, sizeof none, "{\"id\":%u,", (unsigned)nvol);
    MP_CHECK(j && !strstr(j, none));
    mp_p5z_close(p);
    mp_play_free_str(j);
    mp_play_close(pl);
}

// The game's .p5z with k volume records appended that its packs do not have, as a crafted file would
// have them: index version 2, every old record kept as it is.
static int with_extra_volumes(const char *dst, uint32_t k) {
    mp_err e = {{0}};
    mpt_clear(TMP);
    if (mpt_pack(GAME, dst, 1, NULL) != 0) return -1;
    mp_p5z *p = NULL;
    mp_wfile *f = NULL;
    int busy = 0, rc = -1;
    mp_pack_out out;
    memset(&out, 0, sizeof out);
    if (mp_p5z_open(dst, &p, &e) != 0 || mp_wfile_reopen_locked(dst, &f, &busy, &e) != 0 ||
        p5z_out_append(f, 2, 0, 1, &out, &e) != 0)
        goto done;
    uint32_t nvol = 0;
    for (size_t i = 0; i < p->nfiles; i++) {
        nvol += p->files[i].role == MP_ROLE_VOLUME;
        if (p5z_out_keep(&out, p, i, p->files[i].mtime, &e) != 0) goto done;
    }
    static const uint8_t body[64] = {0};
    for (uint32_t v = nvol; v < nvol + k; v++) {
        uint8_t h[64] = {0};
        if (out.zpk.vol_begin(out.zpk.ctx, v, &e) != 0 || out.zpk.vol_write(out.zpk.ctx, body, sizeof body, &e) != 0 ||
            out.zpk.vol_end(out.zpk.ctx, v, &e) != 0 || out.zpk.vol_header(out.zpk.ctx, v, h, &e) != 0)
            goto done;
    }
    rc = out.finish(out.ctx, &p->man, &e);
done:
    if (rc) MP_FAIL_("extra volumes: %s", e.msg);
    if (out.destroy) out.destroy(out.ctx);
    if (f) mp_wfile_close(f, NULL);
    mp_p5z_close(p);
    return rc;
}

// What maxpack.image is made of on the console: the volumes of the .p5z's packs, every one and no other,
// and no more than the console takes. A .p5z with a volume its packs do not have, or with more volumes
// than that, is refused by the console's gatekeeper, though the engine reads its packs.
MP_TEST(play_refuses_volumes_not_its_packs) {
    const uint32_t extra[] = {1, P5Z_PLAY_MAX_VOLUMES + 1};
    for (size_t c = 0; c < sizeof extra / sizeof *extra; c++) {
        if (with_extra_volumes(A_P5Z, extra[c]) != 0) return;
        mp_err e = {{0}};
        mp_p5z *p = NULL;
        mp_zpk *z = NULL;
        MP_CHECK(mp_p5z_open(A_P5Z, &p, &e) == 0 && mp_p5z_zpk(p, &z, &e) == 0);   // the engine reads it
        mp_zpk_close(z);
        mp_p5z_close(p);
        char err[256] = "";
        mp_play *pl = mp_play_open(A_P5Z, err, sizeof err);
        if (pl) MP_FAIL_("%u volumes more: played", (unsigned)extra[c]);
        MP_CHECK_CONTAINS(err, "volumes");
        mp_play_close(pl);
    }
}

// The same for a .p5z as packed (version 1): one volume record more than its packs have, a copy of the
// first one's record, with its CRCs right.
MP_TEST(play_refuses_v1_volume_not_its_packs) {
    mpt_clear(TMP);
    if (mpt_pack(GAME, TMP "/v1.p5z", 1, NULL) != 0) return;
    size_t n = 0;
    uint64_t ioff = 0;
    uint8_t *ix = read_index(TMP "/v1.p5z", &n, &ioff);
    if (!ix) return;
    uint32_t nf = rd32(ix + 12), nvol = 0;
    uint64_t slen = rd64(ix + 24);
    const uint8_t *first = NULL;
    for (uint32_t i = 0; i < nf; i++) {
        const uint8_t *rec = ix + 56 + 88 * i;
        if (rec[8] != MP_ROLE_VOLUME) continue;
        if (!first) first = rec;
        nvol++;
    }
    MP_CHECK(rd32(ix + 8) == 1 && first);
    if (!first) {
        free(ix);
        return;
    }
    // the record goes after the others, its name after the other strings: no other offset moves
    char name[32];
    size_t nl = (size_t)snprintf(name, sizeof name, "ampr_zstd-%03u.pak", nvol), end = 56 + 88ull * nf;
    uint8_t *out = malloc(n + 88 + nl);
    memcpy(out, ix, end);
    memcpy(out + end, first, 88);
    memcpy(out + end + 88, ix + end, n - end);
    memcpy(out + n + 88, name, nl);
    wr32(out + 12, nf + 1);
    wr64(out + 24, slen + nl);
    wr32(out + end, (uint32_t)slen);
    wr32(out + end + 4, (uint32_t)nl);
    put_index(TMP "/v1.p5z", TMP "/v1_extra.p5z", out, n + 88 + nl);
    free(out);
    free(ix);
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(TMP "/v1_extra.p5z", &p, &e) == 0);   // the engine reads it
    mp_p5z_close(p);
    char err[256] = "";
    mp_play *pl = mp_play_open(TMP "/v1_extra.p5z", err, sizeof err);
    if (pl) MP_FAIL_("played");
    MP_CHECK_CONTAINS(err, "volumes are not those of its packs");
    mp_play_close(pl);
}

// A .p5z with more volumes than the console takes, all of them its packs' (pack with a small volume
// limit): the engine plays it, so that the console can say what is wrong with it (too many volumes, not
// damaged), and info --play refuses it (test_cli).
MP_TEST(play_opens_more_volumes_than_the_console_takes) {
    mpt_clear(TMP);
    const uint32_t nvol = P5Z_PLAY_MAX_VOLUMES + 1;
    mpt_put_text(TMP "/many/sce_sys/param.json", "{\"titleId\":\"PPSA00000\",\"contentVersion\":\"01.000.000\"}");
    mpt_put_text(TMP "/many/eboot.bin", "eboot");
    // one block of the packs that does not compress per volume
    size_t big = (size_t)nvol * MP_BLOCK_V1;
    uint8_t *b = malloc(big);
    if (!b) return;
    uint32_t x = 2463534242u;
    for (size_t i = 0; i < big; i++) {
        x ^= x << 13;
        x ^= x >> 17;
        x ^= x << 5;
        b[i] = (uint8_t)x;
    }
    mpt_put(TMP "/many/data/big.bin", b, big);
    free(b);
    mp_err e = {{0}};
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.level = 1;
    o.threads = 4;
    o.progress = 0;
    o.volume_limit = MP_ZPK_VOL_HEADER + MP_BLOCK_V1;
    mp_pack_out out;
    mp_pack_result r;
    if (mp_pack_out_p5z(TMP "/many.p5z", 4, &out, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    int rc = mp_pack_run(TMP "/many", &out, &o, &r, &e);
    out.destroy(out.ctx);
    if (rc) {
        MP_FAIL_("pack: %s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(r.volumes, nvol);
    char err[256] = "";
    mp_play *pl = mp_play_open(TMP "/many.p5z", err, sizeof err);
    if (!pl) {
        MP_FAIL_("refused: %s", err);
        return;
    }
    char *j = mp_play_json(pl);
    char last[64];
    snprintf(last, sizeof last, "{\"id\":%u,", nvol - 1);
    MP_CHECK(j && strstr(j, last));
    mp_play_free_str(j);
    mp_play_close(pl);
}

// The test hook: fails (mode 1) or stops as a power cut would (mode 2) at its call number `at`, and
// keeps the name of that step.
static int fault_at, fault_mode, fault_calls;
static char fault_step[32];
static int fault_hook(const char *step) {
    if (++fault_calls != fault_at) return 0;
    snprintf(fault_step, sizeof fault_step, "%s", step);
    return fault_mode;
}

// The steps at which the append has ended: its index and footer are written, so what is cut there (a
// power cut, a journal that cannot be deleted) is a .p5z that grew, which the next open keeps.
static int after_commit(const char *step) {
    return !strcmp(step, "footer") || !strcmp(step, "synced") || !strcmp(step, "journal delete");
}

static int same_file_bytes(const char *path, const uint8_t *want, size_t n) { return starts_with(path, want, n) && size_of(path) == n; }

MP_TEST(grow_fault_every_step) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack_vol(V1, G_P5Z, 1, NULL, 262208) != 0) return;
    size_t olen = 0, glen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen), *grown = NULL;
    mp_grow_opts o = quiet_opts();
    o.volume_limit = 262208;
    {   // the .p5z the append gives when nothing stops it
        mp_grow_result r;
        mp_err e = {{0}};
        MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) == 0);
        grown = mpt_slurp(G_P5Z, &glen);
        mpt_clear(G_P5Z);
        mpt_put(G_P5Z, orig, olen);
    }
    mp_grow_set_fault(fault_hook);
    int steps = 0, kept = 0;
    for (int mode = 1; mode <= 2; mode++) {
        for (fault_at = 1;; fault_at++) {
            fault_mode = mode;
            fault_calls = 0;
            fault_step[0] = 0;
            mp_grow_result r;
            mp_err e = {{0}};
            int rc = grow_with(G_P5Z, V2, &o, &r, &e);
            if (fault_calls < fault_at) {   // the run did not reach that step: it went to the end
                MP_CHECK(rc == 0 && !r.journal_left);
                break;
            }
            int deleting = !strcmp(fault_step, "journal delete"), committed = after_commit(fault_step);
            int keep = committed && (mode == 2 || deleting);
            if (deleting) {
                // the journal could not be deleted after the append ended: done, and said so
                MP_CHECK(rc == 0 && r.journal_left);
                MP_CHECK(mp_path_kind(G_P5Z MP_P5Z_JOURNAL) == 1);
            } else {
                MP_CHECK(rc != 0);
            }
            if (mode == 2 || deleting) {
                // as after a power cut: a reader sees it as it was or, once it had ended, as it grew;
                // a later open undoes the append, or keeps the one that had ended
                mp_p5z *p = NULL;
                MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
                if (p) MP_CHECK(mp_p5z_version(p) == (uint32_t)(keep ? 2 : 1));
                mp_p5z_close(p);
                int what = -1;
                MP_CHECK(mp_p5z_recover(G_P5Z, &what, &e) == 0 && what != MP_RECOVER_BUSY);
                if (keep) MP_CHECK_EQ_U64(what, MP_RECOVER_COMMITTED);
            }
            if (keep) kept++;
            if (!same_file_bytes(G_P5Z, keep ? grown : orig, keep ? glen : olen))
                MP_FAIL_("mode %d, step %d (%s): the .p5z is not as it %s", mode, fault_at, fault_step,
                         keep ? "grew" : "was");
            MP_CHECK(mp_path_kind(G_P5Z MP_P5Z_JOURNAL) == 0 && mp_path_kind(G_P5Z MP_P5Z_JOURNAL ".tmp") == 0);
            if (!same_file_bytes(G_P5Z, orig, olen)) {
                mpt_clear(G_P5Z);
                mpt_put(G_P5Z, orig, olen);
            }
            if (mode == 1) steps++;
            if (fault_at > 400) {
                MP_FAIL_("too many steps");
                break;
            }
        }
        // the run that went to the end grew it: start again from the original
        mpt_clear(G_P5Z);
        mpt_put(G_P5Z, orig, olen);
    }
    mp_grow_set_fault(NULL);
    fprintf(stderr, "  %d steps, %d kept as grown\n", steps, kept);
    MP_CHECK(steps > 10);
    MP_CHECK(kept >= 4);   // footer and synced as power cuts, journal delete in both modes
    free(orig);
    free(grown);
}

MP_TEST(grow_refuses) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack_vol(V1, G_P5Z, 1, NULL, 262208) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    mp_grow_opts o = quiet_opts();
    o.volume_limit = 262208;
    mp_grow_result r;
    mp_err e = {{0}};
    // a dump already packed
    copy_tree(V2, TMP "/v2packed");
    put_dated(TMP "/v2packed/ampr_zstd.index", "x", 1, 1700000000);
    MP_CHECK(grow_with(G_P5Z, TMP "/v2packed", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "already_packed");
    // a cap the .p5z would go over
    o.max_size = olen + 1000;
    MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "too_big");
    o.max_size = 0;
    // more volumes than it may have
    mp_p5z *p = NULL;
    uint32_t nvol = 0;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    for (size_t i = 0; p && i < p->nfiles; i++) nvol += p->files[i].role == MP_ROLE_VOLUME;
    mp_p5z_close(p);
    // one more volume may be added, and a new file that does not compress needs three: the third stops it
    copy_tree(V2, TMP "/v2b");
    uint8_t *noise = malloc(600000);
    uint32_t x = 2463534242u;
    for (size_t i = 0; i < 600000; i++) {
        x ^= x << 13;
        x ^= x >> 17;
        x ^= x << 5;
        noise[i] = (uint8_t)(x >> 24);
    }
    put_dated(TMP "/v2b/data/rand.bin", noise, 600000, 1700300000);
    free(noise);
    o.max_volumes = nvol + 1;
    MP_CHECK(grow_with(G_P5Z, TMP "/v2b", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "too_many_volumes");
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    o.max_volumes = nvol;   // none may be added: refused before anything is written
    MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "too_many_volumes");
    o.max_volumes = 0;
    // more than half of it changed, without force
    o.force = 0;
    copy_tree(V2, TMP "/v3");
    size_t n = 0;
    uint8_t *b = mpt_slurp(V1 "/data/big.bin", &n);
    for (int k = 0; k < 3; k++) {
        char path[256];
        snprintf(path, sizeof path, TMP "/v3/data/more%d.bin", k);
        put_dated(path, b, n, 1700200000 + k);
    }
    free(b);
    MP_CHECK(grow_with(G_P5Z, TMP "/v3", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "mostly_changed");
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    MP_CHECK(mp_path_kind(G_P5Z MP_P5Z_JOURNAL) == 0);
    // another MaxPack growing it: busy
    mp_wfile *f = NULL;
    int busy = 0;
    o.force = 1;
    MP_CHECK(mp_wfile_reopen_locked(G_P5Z, &f, &busy, &e) == 0);
    MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "busy");
    // what may hold it is said, not only another MaxPack: the Explorer making its cover, an antivirus
    MP_CHECK_CONTAINS(e.msg, "another MaxPack");
    MP_CHECK_CONTAINS(e.msg, "Explorer");
    MP_CHECK_CONTAINS(e.msg, "antivirus");
    MP_CHECK_CONTAINS(e.msg, "try again in a moment");
    mp_wfile_close(f, NULL);
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    free(orig);
}

MP_TEST(grow_nothing_changed) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(grow_with(G_P5Z, V1, &o, &r, &e) == 0);
    MP_CHECK(r.nothing && r.new_files == 0 && r.changed_files == 0 && r.removed_files == 0);
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    free(orig);
}

// ---- the readers of a .p5z that grew -------------------------------------------------------------

// v1 packed with small volumes and grown to v2 at G_P5Z.
static int grown_v2(uint64_t limit, uint8_t **orig, size_t *olen) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack_vol(V1, G_P5Z, 1, NULL, limit) != 0) return -1;
    if (orig) *orig = mpt_slurp(G_P5Z, olen);
    mp_grow_opts o = quiet_opts();
    o.volume_limit = limit;
    mp_grow_result r;
    mp_err e = {{0}};
    if (grow_with(G_P5Z, V2, &o, &r, &e) != 0) {
        MP_FAIL_("grow: %s", e.msg);
        return -1;
    }
    return 0;
}

// unpack --folder of a .p5z that grew lays its volumes out again: the folder pack --folder makes of v2,
// which ampr-emu-ng mounts outside p5z mode too.
MP_TEST(grown_unpack_folder_equals_pack_dir) {
    if (grown_v2(262208, NULL, NULL) != 0) return;
    if (mpt_pack_vol(V2, TMP "/v2_folder", 0, NULL, 262208) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    if (!p) return;
    MP_CHECK(mp_unpack_folder_ex(p, TMP "/g_folder", 262208, 2, 0, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    mp_p5z_close(p);
    MP_CHECK(mpt_dirs_equal(TMP "/v2_folder", TMP "/g_folder", "*.pak"));
    mp_verify_result vr;
    MP_CHECK(mp_verify_folder(TMP "/g_folder", V2, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
    // and with the volumes of a real game (4 GiB), what unpack --folder gives: one here
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    MP_CHECK(p && mp_unpack_folder(p, TMP "/g_folder4", 2, 0, &e) == 0);
    mp_p5z_close(p);
    MP_CHECK(mp_path_kind(TMP "/g_folder4/ampr_zstd-000.pak") == 1 && mp_path_kind(TMP "/g_folder4/ampr_zstd-001.pak") == 0);
    MP_CHECK(mp_verify_folder(TMP "/g_folder4", V2, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
}

// The progress of unpack --folder of a .p5z that grew (what the window's bar shows): it counts what is
// written, the chunks laid out again and not the room between them, so it ends at its total.
static uint64_t folder_done, folder_total;
static int folder_calls;
static void folder_progress(void *ctx, const char *phase, uint64_t done, uint64_t total) {
    (void)ctx;
    if (strcmp(phase, "Extracting the folder")) return;
    folder_done = done;
    folder_total = total;
    folder_calls++;
}

MP_TEST(grown_unpack_folder_progress_ends_at_total) {
    if (grown_v2(262208, NULL, NULL) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    uint64_t unused = 0;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0 && mp_p5z_unused(p, &unused, &e) == 0);
    if (!p) return;
    MP_CHECK(unused > 0);   // it has room between its chunks
    folder_done = folder_total = 0;
    folder_calls = 0;
    mp_progress_hook h = {folder_progress, NULL};
    mp_progress_set_hook(&h);
    MP_CHECK(mp_unpack_folder_ex(p, TMP "/progress_folder", 262208, 2, 0, &e) == 0);
    mp_progress_set_hook(NULL);
    mp_p5z_close(p);
    MP_CHECK(folder_calls > 0);
    MP_CHECK(folder_total > 0);
    MP_CHECK_EQ_U64(folder_done, folder_total);
}

MP_TEST(grown_verify_catches_damage) {
    if (grown_v2(262208, NULL, NULL) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    uint64_t at = 0;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    for (size_t i = 0; p && i < p->nfiles; i++)   // the last volume, a new one
        if (p->files[i].role == MP_ROLE_VOLUME) at = p->files[i].data_off + 100;
    mp_p5z_close(p);
    size_t n = 0;
    uint8_t *b = mpt_slurp(G_P5Z, &n);
    if (!b || at >= n) return;
    b[at] ^= 0x40;
    mpt_clear(TMP "/bad.p5z");
    mpt_put(TMP "/bad.p5z", b, n);
    free(b);
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(TMP "/bad.p5z", 2, 0, &vr, &e) == 0);
    MP_CHECK(vr.files_bad > 0);
}

MP_TEST(grown_unused) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (grown_v2(MP_ZPK_VOLUME_LIMIT, &orig, &olen) != 0) return;
    mp_err e = {{0}};
    mp_p5z *v1 = NULL, *p = NULL;
    uint64_t u1 = 1, u = 0;
    mpt_clear(TMP "/orig.p5z");
    mpt_put(TMP "/orig.p5z", orig, olen);
    MP_CHECK(mp_p5z_open(TMP "/orig.p5z", &v1, &e) == 0 && mp_p5z_unused(v1, &u1, &e) == 0);
    MP_CHECK_EQ_U64(u1, 0);
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0 && mp_p5z_unused(p, &u, &e) == 0);
    // what v2 no longer uses of v1: its index and footer, the regions of the loose files and originals it
    // changed or removed (and the old ampr_emu.index, ampr_zstd.index), the chunks of the packed ones
    uint64_t want = v1 ? v1->index_len + P5Z_FOOTER : 0;
    for (size_t i = 0; v1 && p && i < v1->nfiles; i++) {
        const p5z_file *f = &v1->files[i];
        if (f->role == MP_ROLE_VOLUME) continue;
        int kept = 0;
        for (size_t k = 0; k < p->nfiles; k++) kept |= p->files[k].data_off == f->data_off && p->files[k].role == f->role;
        if (!kept) want += f->data_len;
    }
    mp_zpk *z1 = NULL, *z2 = NULL;
    if (v1 && p && mp_p5z_zpk(v1, &z1, &e) == 0 && mp_p5z_zpk(p, &z2, &e) == 0) {
        for (size_t i = 0; i < mp_zpk_count(z1); i++) {
            uint64_t cnt = 0, cnt2 = 0;
            const uint64_t *c = mp_zpk_file_chunks(z1, i, &cnt);
            long j = mp_zpk_find(z2, mp_zpk_path(z1, i));
            const uint64_t *c2 = j >= 0 ? mp_zpk_file_chunks(z2, (size_t)j, &cnt2) : NULL;
            if (c && !(c2 && cnt2 == cnt && !memcmp(c, c2, cnt * 8)))
                for (uint64_t k = 0; k < cnt; k++) want += ((c[k] >> 44) & 0x3FFFF) + 1;
        }
    }
    mp_zpk_close(z1);
    mp_zpk_close(z2);
    MP_CHECK(u > 0);
    MP_CHECK_EQ_U64(u, want);
    mp_p5z_close(v1);
    mp_p5z_close(p);
    free(orig);
}

MP_TEST(play_json_says_index_version) {
    if (grown_v2(262208, NULL, NULL) != 0) return;
    char err[256] = "";
    mp_play *pl = mp_play_open(G_P5Z, err, sizeof err);
    char *j = pl ? mp_play_json(pl) : NULL;
    MP_CHECK(j && strstr(j, ",\"index_version\":2,\"grown\":1}"));
    mp_play_free_str(j);
    mp_play_close(pl);
    // a .p5z as packed says what it said before
    if (mpt_pack(V1, TMP "/plain.p5z", 1, NULL) != 0) return;
    pl = mp_play_open(TMP "/plain.p5z", err, sizeof err);
    j = pl ? mp_play_json(pl) : NULL;
    MP_CHECK(j && !strstr(j, "index_version") && !strstr(j, "grown") && strstr(j, "]}"));
    mp_play_free_str(j);
    mp_play_close(pl);
}

MP_TEST(p5z_info_says_grown) {
    if (grown_v2(MP_ZPK_VOLUME_LIMIT, NULL, NULL) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    if (!p) return;
    mpt_clear(TMP "/info.txt");
    FILE *f = fopen(TMP "/info.txt", "w");
    MP_CHECK(f && mp_p5z_info(p, f) == 0);
    if (f) fclose(f);
    mp_p5z_close(p);
    size_t n = 0;
    char *t = (char *)mpt_slurp(TMP "/info.txt", &n);
    if (t) t[n] = 0;
    MP_CHECK_CONTAINS(t, "Grown:      1 time");
    MP_CHECK_CONTAINS(t, "Unused:     ");
    MP_CHECK_CONTAINS(t, "maxpack compact");
    free(t);
}

static void inst_note(void *ctx, const char *msg) {
    (void)ctx;
    (void)msg;
}

// The installer leaves the packs of a .p5z as a folder, which a grown one's are not: it refuses it.
MP_TEST(install_refuses_grown) {
    if (grown_v2(MP_ZPK_VOLUME_LIMIT, NULL, NULL) != 0) return;
    static uint8_t rt[4096];
    memcpy(rt + 64, "AMPRZPK1", 8);
    static const char *drives[] = {TMP "/usb1"};
    mp_inst_env env;
    mp_inst_env_default(&env);
    env.internal = TMP "/internal";
    env.drive_candidates = drives;
    env.ndrive_candidates = 1;
    env.runtime.data = rt;
    env.runtime.len = sizeof rt;
    env.runtime.mtime = 1700000000;
    env.runtime.version = "test";
    env.notify = inst_note;
    mp_err e = {{0}};
    mp_make_dirs(TMP "/internal", &e);
    mp_inst_req q;
    memset(&q, 0, sizeof q);
    q.p5z_path = G_P5Z;
    q.dest_root = TMP "/internal";
    mp_inst_result r;
    memset(&r, 0, sizeof r);
    MP_CHECK(mp_inst_install(&env, &q, &r, &e) != 0);
    MP_CHECK(r.status == MP_INST_FAILED);
    MP_CHECK_STR(r.code, "grown_p5z");
    MP_CHECK_CONTAINS(e.msg, "maxpack compact");
    mp_inst_result_free(&r);
}

// ---- add: DLC into a .p5z already made ------------------------------------------------------------

#define DLC_DATA MP_FIXTURES_DIR "/dlc_data"
#define DLC_LICENSE MP_FIXTURES_DIR "/dlc_license"
#define DLC2 TMP "/dlc2"

// Packs game with the DLC dlc[0..n) into a .p5z at out (level 19, as mpt_pack).
static int pack_dlc_p5z(const char *game, const char *const *dlc, size_t n, const char *out, uint64_t limit) {
    mp_err e = {{0}};
    mpt_clear(out);
    mpt_parent_dirs(out);
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.dlc = dlc;
    o.ndlc = n;
    o.volume_limit = limit;
    mp_pack_out po;
    mp_pack_result r;
    if (mp_pack_out_p5z(out, 4, &po, &e) != 0) return -1;
    int rc = mp_pack_run(game, &po, &o, &r, &e);
    po.destroy(po.ctx);
    if (rc) MP_FAIL_("pack --dlc: %s", e.msg);
    return rc;
}

static int unpack_original_to(const char *p5z, const char *dir) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    mpt_clear(dir);
    int rc = mp_p5z_open(p5z, &p, &e);
    if (!rc) rc = mp_unpack_original(p, dir, 2, 0, &e);
    if (rc) MP_FAIL_("unpack --original %s: %s", p5z, e.msg);
    mp_p5z_close(p);
    return rc;
}

// A second DLC with files of its own: dlc_data with another content ID.
static void make_dlc2(void) {
    copy_tree(DLC_DATA, DLC2);
    const char *pj = "{\"contentId\": \"UP0000-PPSA00000_00-MAXPACKDLCDATA02\", \"contentVersion\": \"01.000.000\", "
                     "\"localizedParameters\": {\"defaultLanguage\": \"en-US\", \"en-US\": {\"titleName\": \"Two\"}}}";
    put_dated(DLC2 "/sce_sys/param.json", pj, strlen(pj), 1700400000);
    put_dated(DLC2 "/data/two.bin", "the second DLC's own file\n", 26, 1700400001);
}

static char *read_text(const char *path) {
    size_t n = 0;
    char *t = (char *)mpt_slurp(path, &n);
    if (t) t[n] = 0;
    return t;
}

MP_TEST(add_dlc_unpack_original) {
    mpt_clear(TMP);
    if (mpt_pack(GAME, A_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(A_P5Z, &olen);
    const char *dlc[] = {DLC_DATA, DLC_LICENSE};
    mp_grow_opts o = quiet_opts();
    o.force = 0;   // add never asks, however much the DLC take
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_add(A_P5Z, dlc, 2, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(starts_with(A_P5Z, orig, olen));
    MP_CHECK_EQ_U64(r.dlc_data, 1);
    MP_CHECK_EQ_U64(r.dlc_license, 1);
    MP_CHECK(r.dlc_bytes > 0 && r.new_files > 3 && r.changed_files == 0 && r.removed_files == 0);
    if (pack_dlc_p5z(GAME, dlc, 2, TMP "/fresh.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    if (unpack_original_to(A_P5Z, TMP "/a_orig") != 0 || unpack_original_to(TMP "/fresh.p5z", TMP "/f_orig") != 0)
        return;
    MP_CHECK(mpt_dirs_equal(TMP "/f_orig", TMP "/a_orig", NULL));
    char *ini = read_text(TMP "/a_orig/dlc_emu.ini");
    MP_CHECK_STR(ini, "[PSAC]\ncontent_id=UP0000-PPSA00000_00-MAXPACKDLCDATA01\nmount_point=/app0/addcont0\n\n[PSAL]\n"
                      "content_id=UP0000-PPSA00000_00-MAXPACKLICENSE01\ndownload_status=NO_EXTRA_DATA\n");
    free(ini);
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(A_P5Z, 2, 0, &vr, &e) == 0 && vr.files_bad == 0);
    free(orig);
}

MP_TEST(add_second_dlc_numbering) {
    mpt_clear(TMP);
    make_dlc2();
    const char *one[] = {DLC_DATA}, *both[] = {DLC_DATA, DLC2}, *two[] = {DLC2};
    if (pack_dlc_p5z(GAME, one, 1, A_P5Z, MP_ZPK_VOLUME_LIMIT) != 0) return;
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_add(A_P5Z, two, 1, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.dlc_data, 1);
    if (pack_dlc_p5z(GAME, both, 2, TMP "/fresh.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    if (unpack_original_to(A_P5Z, TMP "/a_orig") != 0 || unpack_original_to(TMP "/fresh.p5z", TMP "/f_orig") != 0)
        return;
    MP_CHECK(mpt_dirs_equal(TMP "/f_orig", TMP "/a_orig", NULL));
    MP_CHECK(mp_path_kind(TMP "/a_orig/addcont1/data/two.bin") == 1);
    char *ini = read_text(TMP "/a_orig/dlc_emu.ini");
    MP_CHECK_STR(ini, "[PSAC]\ncontent_id=UP0000-PPSA00000_00-MAXPACKDLCDATA01\nmount_point=/app0/addcont0\n\n[PSAC]\n"
                      "content_id=UP0000-PPSA00000_00-MAXPACKDLCDATA02\nmount_point=/app0/addcont1\n");
    free(ini);
}

MP_TEST(add_refusals) {
    mpt_clear(TMP);
    const char *one[] = {DLC_DATA};
    if (pack_dlc_p5z(GAME, one, 1, A_P5Z, MP_ZPK_VOLUME_LIMIT) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(A_P5Z, &olen);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    // the same DLC again
    MP_CHECK(mp_grow_add(A_P5Z, one, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "dlc_refused");
    MP_CHECK_CONTAINS(e.msg, "already");
    // another game's DLC
    const char *other[] = {MP_FIXTURES_DIR "/dlc_other.pkg"};
    MP_CHECK(mp_grow_add(A_P5Z, other, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "dlc_refused");
    MP_CHECK(starts_with(A_P5Z, orig, olen) && size_of(A_P5Z) == olen);
    // a game with a dlc_emu.ini of its own, written by hand
    copy_tree(GAME, TMP "/hand");
    const char *mine = "; mine\n[PSAL]\ncontent_id=UP0000-PPSA00000_00-MAXPACKLICENSE01\n";
    put_dated(TMP "/hand/dlc_emu.ini", mine, strlen(mine), 1700000000);
    if (mpt_pack(TMP "/hand", TMP "/hand.p5z", 1, NULL) != 0) return;
    const char *lic[] = {DLC_DATA};
    MP_CHECK(mp_grow_add(TMP "/hand.p5z", lic, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "dlc_has_ini");
    free(orig);
}

// ---- add: a dlc_emu setup (dlc_emu.ini and its .sprx) into a .p5z already made --------------------

#define EMU TMP "/emu"
static const char emu_ini[] = "# license-only DLC, written by hand\n[PSAL]\ncontent_id=UP0000-PPSA00000_00-MAXPACKLICENSE01\n"
                              "download_status=NO_EXTRA_DATA\n";

// A dlc_emu setup as it is downloaded: dlc_emu.ini, one .sprx at the top and two in fakelib/ (anything
// else there, a readme, is not the game's).
static void make_emu(void) {
    mpt_clear(EMU);
    put_dated(EMU "/dlc_emu.ini", emu_ini, strlen(emu_ini), 1700500000);
    put_dated(EMU "/libSceNpEntitlementAccess.sprx", "entitlement access stand-in\n", 28, 1700500001);
    put_dated(EMU "/fakelib/libSceAppContent.sprx", "app content stand-in\n", 21, 1700500002);
    put_dated(EMU "/fakelib/libSceGameUpdate.sprx", "game update stand-in\n", 21, 1700500003);
    put_dated(EMU "/README.md", "how to use dlc_emu\n", 19, 1700500004);
}

static int file_is(const char *path, const char *want) {
    size_t n = 0;
    uint8_t *got = mpt_slurp(path, &n);
    int ok = got && n == strlen(want) && !memcmp(got, want, n);
    free(got);
    return ok;
}

MP_TEST(add_dlc_emu_folder) {
    mpt_clear(TMP);
    make_emu();
    if (mpt_pack(GAME, A_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(A_P5Z, &olen);
    const char *emu[] = {EMU};
    mp_grow_opts o = quiet_opts();
    o.force = 0;
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_add(A_P5Z, emu, 1, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(starts_with(A_P5Z, orig, olen));   // only appended to
    MP_CHECK_EQ_U64(r.emu_files, 4);
    MP_CHECK_EQ_U64(r.dlc_data, 0);
    MP_CHECK_EQ_U64(r.dlc_license, 0);
    MP_CHECK_EQ_U64(r.new_files, 4);
    if (unpack_original_to(A_P5Z, TMP "/a_orig") != 0) return;
    MP_CHECK(file_is(TMP "/a_orig/dlc_emu.ini", emu_ini));
    MP_CHECK(file_is(TMP "/a_orig/fakelib/libSceNpEntitlementAccess.sprx", "entitlement access stand-in\n"));
    MP_CHECK(file_is(TMP "/a_orig/fakelib/libSceAppContent.sprx", "app content stand-in\n"));
    MP_CHECK(file_is(TMP "/a_orig/fakelib/libSceGameUpdate.sprx", "game update stand-in\n"));
    MP_CHECK(mp_path_kind(TMP "/a_orig/README.md") == 0);
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(A_P5Z, 2, 0, &vr, &e) == 0 && vr.files_bad == 0);
    // the same again: nothing to add
    MP_CHECK(mp_grow_add(A_P5Z, emu, 1, &o, &r, &e) == 0);
    MP_CHECK(r.nothing);
    free(orig);
}

MP_TEST(add_dlc_emu_loose_files) {
    mpt_clear(TMP);
    make_emu();
    if (mpt_pack(GAME, A_P5Z, 1, NULL) != 0) return;
    const char *files[] = {EMU "/fakelib/libSceAppContent.sprx", EMU "/dlc_emu.ini"};
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_add(A_P5Z, files, 2, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.emu_files, 2);
    if (unpack_original_to(A_P5Z, TMP "/a_orig") != 0) return;
    MP_CHECK(file_is(TMP "/a_orig/dlc_emu.ini", emu_ini));
    MP_CHECK(file_is(TMP "/a_orig/fakelib/libSceAppContent.sprx", "app content stand-in\n"));
    // the .sprx alone, with a DLC of its own: MaxPack writes the dlc_emu.ini of the DLC as ever
    mpt_clear(TMP "/b.p5z");
    if (mpt_pack(GAME, TMP "/b.p5z", 1, NULL) != 0) return;
    const char *mixed[] = {DLC_LICENSE, EMU "/fakelib/libSceGameUpdate.sprx"};
    MP_CHECK(mp_grow_add(TMP "/b.p5z", mixed, 2, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.emu_files, 1);
    MP_CHECK_EQ_U64(r.dlc_license, 1);
    if (unpack_original_to(TMP "/b.p5z", TMP "/b_orig") != 0) return;
    MP_CHECK(file_is(TMP "/b_orig/fakelib/libSceGameUpdate.sprx", "game update stand-in\n"));
    char *ini = read_text(TMP "/b_orig/dlc_emu.ini");
    MP_CHECK_STR(ini, "[PSAL]\ncontent_id=UP0000-PPSA00000_00-MAXPACKLICENSE01\ndownload_status=NO_EXTRA_DATA\n");
    free(ini);
}

MP_TEST(add_dlc_emu_taken) {
    mpt_clear(TMP);
    make_emu();
    // a game whose fakelib/ already has a libSceAppContent.sprx of its own (a backport's)
    copy_tree(GAME, TMP "/own");
    // as long as the user's, so only its bytes tell them apart
    put_dated(TMP "/own/fakelib/libSceAppContent.sprx", "the backport's own!!\n", 21, 1700000000);
    if (mpt_pack(TMP "/own", A_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(A_P5Z, &olen);
    const char *emu[] = {EMU};
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_add(A_P5Z, emu, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_taken");
    MP_CHECK_STR(r.file, "fakelib/libSceAppContent.sprx");
    MP_CHECK_CONTAINS(e.msg, "fakelib/libSceAppContent.sprx");
    MP_CHECK(same_file_bytes(A_P5Z, orig, olen));   // nothing written
    // told to, it puts the user's in its place
    o.replace = 1;
    MP_CHECK(mp_grow_add(A_P5Z, emu, 1, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.emu_files, 4);
    if (unpack_original_to(A_P5Z, TMP "/a_orig") != 0) return;
    MP_CHECK(file_is(TMP "/a_orig/fakelib/libSceAppContent.sprx", "app content stand-in\n"));
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(A_P5Z, 2, 0, &vr, &e) == 0 && vr.files_bad == 0);
    // the same file the game has already is no clash
    copy_tree(GAME, TMP "/same");
    put_dated(TMP "/same/fakelib/libSceAppContent.sprx", "app content stand-in\n", 21, 1700000000);
    if (mpt_pack(TMP "/same", TMP "/same.p5z", 1, NULL) != 0) return;
    o.replace = 0;
    MP_CHECK(mp_grow_add(TMP "/same.p5z", emu, 1, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.emu_files, 3);
    // a dlc_emu.ini of another list (MaxPack's, for the DLC it carries) is a clash too
    const char *lic[] = {DLC_LICENSE};
    if (pack_dlc_p5z(GAME, lic, 1, TMP "/dlc.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    const char *ini_only[] = {EMU "/dlc_emu.ini"};
    MP_CHECK(mp_grow_add(TMP "/dlc.p5z", ini_only, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_taken");
    MP_CHECK_CONTAINS(e.msg, "dlc_emu.ini");
    o.replace = 1;
    MP_CHECK(mp_grow_add(TMP "/dlc.p5z", ini_only, 1, &o, &r, &e) == 0);   // a license only: no files left behind
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    // one that lists a DLC with files the user's does not: those would be left with nothing to show them
    const char *data[] = {DLC_DATA};
    if (pack_dlc_p5z(GAME, data, 1, TMP "/data.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    size_t dlen = 0;
    uint8_t *dorig = mpt_slurp(TMP "/data.p5z", &dlen);
    MP_CHECK(mp_grow_add(TMP "/data.p5z", ini_only, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_drops_dlc");
    MP_CHECK_CONTAINS(e.msg, "addcont0");
    MP_CHECK(same_file_bytes(TMP "/data.p5z", dorig, dlen));
    free(dorig);
    free(orig);
}

// A game whose own dlc_emu.ini lists DLC in folders that hold nothing (one with an empty file, one with
// none) carries no DLC with data: info says them licenses, and the user's ini may replace that one
// (issue #4). A folder with bytes in it still keeps its DLC.
static const char empty_ini[] = "[PSAC]\ncontent_id=EP0000-PPSA00000_00-WRONGREGION00001\nmount_point=/app0/addcont0\n"
                                "[PSAC]\ncontent_id=EP0000-PPSA00000_00-WRONGREGION00002\nmount_point=/app0/addcont1\n";
static const char fixed_ini[] = "[PSAC]\ncontent_id=UP0000-PPSA00000_00-WRONGREGION00001\nmount_point=/app0/addcont2\n"
                                "[PSAL]\ncontent_id=UP0000-PPSA00000_00-WRONGREGION00002\n";

MP_TEST(add_dlc_emu_empty_folders) {
    mpt_clear(TMP);
    copy_tree(GAME, TMP "/empty");
    put_dated(TMP "/empty/dlc_emu.ini", empty_ini, strlen(empty_ini), 1700600000);
    put_dated(TMP "/empty/addcont0/placeholder.bin", "", 0, 1700600001);
    if (mpt_pack(TMP "/empty", TMP "/empty.p5z", 1, NULL) != 0) return;
    mp_err e = {{0}};
    mp_describe d;
    mp_complete c;
    mp_dlc_list dl;
    MP_CHECK(mp_describe_full(TMP "/empty.p5z", &d, &c, &dl, &e) == 0);
    mp_complete_free(&c);
    MP_CHECK_EQ_U64(dl.n, 2);
    for (size_t k = 0; k < dl.n; k++) MP_CHECK(!dl.v[k].data && dl.v[k].bytes == 0);
    mp_dlc_list_free(&dl);
    mpt_clear(TMP "/fix");
    put_dated(TMP "/fix/dlc_emu.ini", fixed_ini, strlen(fixed_ini), 1700600002);
    const char *fix[] = {TMP "/fix"};
    mp_grow_opts o = quiet_opts();
    o.replace = 1;
    mp_grow_result r;
    MP_CHECK(mp_grow_add(TMP "/empty.p5z", fix, 1, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.emu_files, 1);
    if (unpack_original_to(TMP "/empty.p5z", TMP "/empty_orig") != 0) return;
    MP_CHECK(file_is(TMP "/empty_orig/dlc_emu.ini", fixed_ini));
    // with bytes in addcont1/, that DLC has data, and an ini that leaves it out changes nothing
    copy_tree(GAME, TMP "/full");
    put_dated(TMP "/full/dlc_emu.ini", empty_ini, strlen(empty_ini), 1700600000);
    put_dated(TMP "/full/addcont0/placeholder.bin", "", 0, 1700600001);
    put_dated(TMP "/full/addcont1/data.bin", "dlc bytes\n", 10, 1700600003);
    if (mpt_pack(TMP "/full", TMP "/full.p5z", 1, NULL) != 0) return;
    MP_CHECK(mp_describe_full(TMP "/full.p5z", &d, &c, &dl, &e) == 0);
    mp_complete_free(&c);
    MP_CHECK(dl.n == 2 && !dl.v[0].data && dl.v[1].data);
    mp_dlc_list_free(&dl);
    size_t flen = 0;
    uint8_t *forig = mpt_slurp(TMP "/full.p5z", &flen);
    MP_CHECK(mp_grow_add(TMP "/full.p5z", fix, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_drops_dlc");
    MP_CHECK_CONTAINS(e.msg, "addcont1");
    MP_CHECK(same_file_bytes(TMP "/full.p5z", forig, flen));
    free(forig);
}

MP_TEST(add_dlc_emu_refusals) {
    mpt_clear(TMP);
    make_emu();
    if (mpt_pack(GAME, A_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(A_P5Z, &olen);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    // a dlc_emu.ini of the user's and a DLC MaxPack would write its own for
    const char *both[] = {EMU, DLC_LICENSE};
    MP_CHECK(mp_grow_add(A_P5Z, both, 2, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_with_dlc");
    // a dlc_emu.ini that lists nothing dlc_emu takes
    put_dated(TMP "/bad/dlc_emu.ini", "[PSAL]\ncontent_id=short\n", 24, 1700500000);
    const char *bad[] = {TMP "/bad/dlc_emu.ini"};
    MP_CHECK(mp_grow_add(A_P5Z, bad, 1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_ini_bad");
    // two different files for the same place
    put_dated(TMP "/two/libSceAppContent.sprx", "another one\n", 12, 1700500000);
    const char *twice[] = {EMU, TMP "/two/libSceAppContent.sprx"};
    MP_CHECK(mp_grow_add(A_P5Z, twice, 2, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "emu_twice");
    MP_CHECK(same_file_bytes(A_P5Z, orig, olen));
    free(orig);
}

// ---- update: a new dump of the game --------------------------------------------------------------

static int pack_folder_to(const char *src, const char *dst) { return mpt_pack(src, dst, 0, NULL); }

MP_TEST(update_same_as_fresh_pack) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0 || mpt_pack(V2, TMP "/fresh.p5z", 1, NULL) != 0) return;
    mp_grow_opts o = quiet_opts();
    // v2 changes most of this small game: asked for (the rule is update_refusals')
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_update(G_P5Z, V2, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_STR(r.old_version, "01.000.000");
    MP_CHECK_STR(r.new_version, "01.001.000");
    MP_CHECK_STR(r.title_id, "PPSA00000");
    if (unpack_original_to(G_P5Z, TMP "/g_orig") != 0 || unpack_original_to(TMP "/fresh.p5z", TMP "/f_orig") != 0)
        return;
    MP_CHECK(mpt_dirs_equal(V2, TMP "/g_orig", NULL));
    MP_CHECK(mpt_dirs_equal(TMP "/f_orig", TMP "/g_orig", NULL));
    // the console folder of the updated .p5z is the one pack --folder makes of v2, packs and all
    if (pack_folder_to(V2, TMP "/v2_folder") != 0) return;
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    MP_CHECK(p && mp_unpack_folder(p, TMP "/g_folder", 2, 0, &e) == 0);
    mp_p5z_close(p);
    MP_CHECK(mpt_dirs_equal(TMP "/v2_folder", TMP "/g_folder", "*.pak"));
}

MP_TEST(update_keeps_dlc) {
    mpt_clear(TMP);
    make_versions();
    const char *one[] = {DLC_DATA};
    if (pack_dlc_p5z(V1, one, 1, G_P5Z, MP_ZPK_VOLUME_LIMIT) != 0) return;
    if (pack_dlc_p5z(V2, one, 1, TMP "/fresh.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_update(G_P5Z, V2, &o, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    if (unpack_original_to(G_P5Z, TMP "/g_orig") != 0 || unpack_original_to(TMP "/fresh.p5z", TMP "/f_orig") != 0)
        return;
    MP_CHECK(mpt_dirs_equal(TMP "/f_orig", TMP "/g_orig", NULL));
    MP_CHECK(mp_path_kind(TMP "/g_orig/addcont0/data/dlc1.bin") == 1 && mp_path_kind(TMP "/g_orig/dlc_emu.ini") == 1);
    // a new dump with files where the DLC are: refused, not mixed
    copy_tree(V2, TMP "/v2dlc");
    put_dated(TMP "/v2dlc/addcont0/mine.bin", "x", 1, 1700000000);
    if (pack_dlc_p5z(V1, one, 1, TMP "/h.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    MP_CHECK(mp_grow_update(TMP "/h.p5z", TMP "/v2dlc", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "dlc_refused");
}

MP_TEST(update_refusals) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    mp_grow_opts o = quiet_opts();
    o.force = 0;
    mp_grow_result r;
    mp_err e = {{0}};
    // the same version
    MP_CHECK(mp_grow_update(G_P5Z, V1, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "same_version");
    // another game
    copy_tree(V2, TMP "/other");
    const char *pj = "{\"titleId\": \"PPSA99999\", \"contentVersion\": \"01.001.000\"}";
    put_dated(TMP "/other/sce_sys/param.json", pj, strlen(pj), 1700000000);
    MP_CHECK(mp_grow_update(G_P5Z, TMP "/other", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "other_game");
    // no title ID
    const char *pn = "{\"contentVersion\": \"01.001.000\"}";
    put_dated(TMP "/other/sce_sys/param.json", pn, strlen(pn), 1700000000);
    MP_CHECK(mp_grow_update(G_P5Z, TMP "/other", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "no_title_id");
    // more than half of it changed: refused, then done when asked
    copy_tree(V2, TMP "/v3");
    size_t n = 0;
    uint8_t *b = mpt_slurp(V1 "/data/big.bin", &n);
    for (int k = 0; k < 3; k++) {
        char path[256];
        snprintf(path, sizeof path, TMP "/v3/data/more%d.bin", k);
        put_dated(path, b, n, 1700200000 + k);
    }
    free(b);
    MP_CHECK(mp_grow_update(G_P5Z, TMP "/v3", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "mostly_changed");
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    o.force = 1;
    MP_CHECK(mp_grow_update(G_P5Z, TMP "/v3", &o, &r, &e) == 0);
    MP_CHECK(unpack_original_to(G_P5Z, TMP "/g_orig") == 0 && mpt_dirs_equal(TMP "/v3", TMP "/g_orig", NULL));
    free(orig);
}

// ---- compact ---------------------------------------------------------------------------------------

static int compact_to(const char *in, const char *out, uint64_t limit) {
    mp_err e = {{0}};
    mpt_clear(out);
    uint64_t size = 0;
    int rc = mp_compact(in, out, 2, limit, 0, &size, &e);
    if (rc) MP_FAIL_("compact: %s", e.msg);
    else MP_CHECK_EQ_U64(size, size_of(out));
    return rc;
}

// A .p5z as packed, compacted, is the same file: nothing is compressed again, and the order is a fresh pack's.
MP_TEST(compact_v1_is_identical) {
    mpt_clear(TMP);
    if (mpt_pack(GAME, TMP "/x.p5z", 1, NULL) != 0) return;
    if (compact_to(TMP "/x.p5z", TMP "/y.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    MP_CHECK(same_bytes(TMP "/x.p5z", TMP "/y.p5z"));
    if (mpt_pack_vol(GAME, TMP "/xs.p5z", 1, NULL, 262208) != 0) return;
    if (compact_to(TMP "/xs.p5z", TMP "/ys.p5z", 262208) != 0) return;
    MP_CHECK(same_bytes(TMP "/xs.p5z", TMP "/ys.p5z"));
}

// An updated .p5z, compacted, is the .p5z packing the new dump from scratch gives, byte for byte.
MP_TEST(compact_update_is_fresh) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack_vol(V1, G_P5Z, 1, NULL, 262208) != 0 || mpt_pack_vol(V2, TMP "/fresh.p5z", 1, NULL, 262208) != 0)
        return;
    mp_grow_opts o = quiet_opts();
    o.volume_limit = 262208;
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_update(G_P5Z, V2, &o, &r, &e) == 0);
    MP_CHECK(r.unused_bytes > 0);
    if (compact_to(G_P5Z, TMP "/c.p5z", 262208) != 0) return;
    MP_CHECK(same_bytes(TMP "/fresh.p5z", TMP "/c.p5z"));
    mp_p5z *p = NULL;
    uint64_t u = 1;
    MP_CHECK(mp_p5z_open(TMP "/c.p5z", &p, &e) == 0);
    if (p) MP_CHECK(mp_p5z_version(p) == 1 && mp_p5z_unused(p, &u, &e) == 0 && u == 0);
    mp_p5z_close(p);
}

MP_TEST(compact_add_is_fresh) {
    mpt_clear(TMP);
    const char *dlc[] = {DLC_DATA, DLC_LICENSE};
    if (mpt_pack(GAME, A_P5Z, 1, NULL) != 0 || pack_dlc_p5z(GAME, dlc, 2, TMP "/fresh.p5z", MP_ZPK_VOLUME_LIMIT) != 0)
        return;
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_add(A_P5Z, dlc, 2, &o, &r, &e) == 0);
    if (compact_to(A_P5Z, TMP "/c.p5z", MP_ZPK_VOLUME_LIMIT) != 0) return;
    MP_CHECK(same_bytes(TMP "/fresh.p5z", TMP "/c.p5z"));
}

MP_TEST(compact_refusals) {
    mpt_clear(TMP);
    if (mpt_pack(GAME, TMP "/x.p5z", 1, NULL) != 0) return;
    mpt_put(TMP "/there.p5z", "x", 1);
    mp_err e = {{0}};
    uint64_t size = 0;
    MP_CHECK(mp_compact(TMP "/x.p5z", TMP "/there.p5z", 2, MP_ZPK_VOLUME_LIMIT, 0, &size, &e) != 0);
    MP_CHECK(mp_compact(TMP "/x.p5z", TMP "/x.p5z", 2, MP_ZPK_VOLUME_LIMIT, 0, &size, &e) != 0);
    MP_CHECK(mp_compact(TMP "/none.p5z", TMP "/new.p5z", 2, MP_ZPK_VOLUME_LIMIT, 0, &size, &e) != 0);
    MP_CHECK(mp_path_kind(TMP "/new.p5z") == 0);
}

// A malformed .p5z (its CRCs right): volume records with no ampr_zstd.index, or packed files with no packs
// at all. A copy of it would leave its packed files out without a word: it is refused, nothing written.
MP_TEST(compact_refuses_volumes_without_packs) {
    mpt_clear(TMP);
    if (mpt_pack(GAME, TMP "/x.p5z", 1, NULL) != 0) return;
    for (int c = 0; c < 2; c++) {
        size_t n = 0;
        uint64_t ioff = 0;
        uint8_t *ix = read_index(TMP "/x.p5z", &n, &ioff);
        if (!ix) return;
        uint32_t nf = rd32(ix + 12);
        for (uint32_t i = 0; i < nf; i++) {   // ampr_zstd.index (and then the volumes) become loose files
            uint8_t *rec = ix + 56 + 88 * i;
            if (rec[8] == MP_ROLE_ZPK_INDEX || (c == 1 && rec[8] == MP_ROLE_VOLUME)) rec[8] = MP_ROLE_LOOSE;
        }
        put_index(TMP "/x.p5z", TMP "/bad.p5z", ix, n);
        free(ix);
        mp_err e = {{0}};
        uint64_t size = 0;
        mpt_clear(TMP "/copy.p5z");
        if (mp_compact(TMP "/bad.p5z", TMP "/copy.p5z", 2, MP_ZPK_VOLUME_LIMIT, 0, &size, &e) == 0)
            MP_FAIL_("case %d: compacted", c);
        MP_CHECK_CONTAINS(e.msg, "packs");
        MP_CHECK(mp_path_kind(TMP "/copy.p5z") == 0);
    }
}

// ---- info --json --------------------------------------------------------------------------------------

#include "mp_describe.h"

MP_TEST(describe_grown) {
    if (grown_v2(MP_ZPK_VOLUME_LIMIT, NULL, NULL) != 0) return;
    mp_describe d;
    mp_err e = {{0}};
    MP_CHECK(mp_describe_path(G_P5Z, &d, &e) == 0);
    MP_CHECK_STR(d.kind, "p5z");
    MP_CHECK_EQ_U64(d.grown, 1);
    mp_p5z *p = NULL;
    uint64_t u = 0;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0 && mp_p5z_unused(p, &u, &e) == 0);
    mp_p5z_close(p);
    MP_CHECK(u > 0);
    MP_CHECK_EQ_U64(d.unused_bytes, u);
    // what unpack --folder leaves: the volumes without the room they do not use (their headers counted)
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0 && mp_unpack_folder(p, TMP "/d_folder", 2, 0, &e) == 0);
    mp_p5z_close(p);
    uint64_t actual = mpt_dir_size(TMP "/d_folder");
    MP_CHECK(d.install_size >= actual && d.install_size <= actual + 72 * d.volumes);
    if (mpt_pack(V1, TMP "/plain.p5z", 1, NULL) != 0) return;
    MP_CHECK(mp_describe_path(TMP "/plain.p5z", &d, &e) == 0);
    MP_CHECK(d.grown == 0 && d.unused_bytes == 0);
}

// ---- review fixes --------------------------------------------------------------------------------

// A .p5z that grew and whose packs are damaged is still described (the window lists it, so it can be
// verified and repaired): only the room it does not use is not told.
MP_TEST(describe_grown_damaged_packs) {
    if (grown_v2(262208, NULL, NULL) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    uint64_t at = 0;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    for (size_t i = 0; p && i < p->nfiles; i++)   // the header of the last volume
        if (p->files[i].role == MP_ROLE_VOLUME) at = p->files[i].data_off + 30;
    mp_p5z_close(p);
    size_t n = 0;
    uint8_t *b = mpt_slurp(G_P5Z, &n);
    if (!b || !at || at >= n) return;
    b[at] ^= 0x01;
    mpt_clear(TMP "/badpacks.p5z");
    mpt_put(TMP "/badpacks.p5z", b, n);
    free(b);
    mp_describe d;
    MP_CHECK(mp_describe_path(TMP "/badpacks.p5z", &d, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_STR(d.kind, "p5z");
    MP_CHECK(d.grown == 1 && d.unused_bytes == 0);
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(TMP "/badpacks.p5z", 2, 0, &vr, &e) == 0 && vr.files_bad > 0);
}

// Recovery is of a .p5z: next to a folder, a file named as a journal is someone else's and stays.
MP_TEST(recover_never_touches_a_folder) {
    mpt_clear(TMP);
    mp_err e = {{0}};
    mp_make_dirs(TMP "/afolder", &e);
    mpt_put(TMP "/afolder" MP_P5Z_JOURNAL, "not ours", 8);
    int what = -1;
    MP_CHECK(mp_p5z_recover(TMP "/afolder", &what, &e) == 0);
    MP_CHECK_EQ_U64(what, MP_RECOVER_NONE);
    MP_CHECK(mp_path_kind(TMP "/afolder" MP_P5Z_JOURNAL) == 1);
}

// ---- fresh review fixes ------------------------------------------------------------------------------

// A journal whose rename did not reach the disk (only its .tmp is there, whole) is the journal: the
// append it began is undone, never forgotten.
MP_TEST(recover_lone_tmp_journal) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (half_appended(&orig, &olen) != 0) return;
    mp_err e = {{0}};
    MP_CHECK(p5z_journal_write(J_P5Z, olen, orig + olen - 32, &e) == 0);
    MP_CHECK(mp_rename(J_FILE, J_FILE ".tmp", &e) == 0);
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(J_P5Z, &p, &e) == 0);   // a reader sees it as it was
    if (p) MP_CHECK_EQ_U64(p->size, olen);
    mp_p5z_close(p);
    int what = -1;
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0);
    MP_CHECK_EQ_U64(what, MP_RECOVER_RESTORED);
    MP_CHECK(starts_with(J_P5Z, orig, olen) && size_of(J_P5Z) == olen);
    MP_CHECK(mp_path_kind(J_FILE ".tmp") == 0 && mp_path_kind(J_FILE) == 0);
    free(orig);
}

// A journal left after the append had ended (its delete failed, or the power went right after): the
// .p5z's end is the new index and footer, written after it: the next open keeps what grew. So does a
// grown copy put back over one that was cut.
MP_TEST(recover_keeps_committed) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (grown_v2(MP_ZPK_VOLUME_LIMIT, &orig, &olen) != 0) return;
    size_t glen = 0;
    uint8_t *grown = mpt_slurp(G_P5Z, &glen);
    mp_err e = {{0}};
    MP_CHECK(p5z_journal_write(G_P5Z, olen, orig + olen - 32, &e) == 0);
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);   // readers see what grew
    if (p) MP_CHECK(mp_p5z_version(p) == 2 && p->size == glen);
    mp_p5z_close(p);
    int what = -1;
    MP_CHECK(mp_p5z_recover(G_P5Z, &what, &e) == 0);
    MP_CHECK_EQ_U64(what, MP_RECOVER_COMMITTED);
    MP_CHECK(starts_with(G_P5Z, grown, glen) && size_of(G_P5Z) == glen);
    MP_CHECK(mp_path_kind(G_P5Z MP_P5Z_JOURNAL) == 0);
    // a journal of another append (its old size is not the new index's prev_size) is no proof: it is cut
    uint8_t junk[100] = {0};
    mp_wfile *f = NULL;
    MP_CHECK(mp_wfile_reopen(G_P5Z, &f, &e) == 0 && mp_wfile_write(f, junk, sizeof junk, &e) == 0);
    mp_wfile_close(f, NULL);
    MP_CHECK(p5z_journal_write(G_P5Z, glen, grown + glen - 32, &e) == 0);
    MP_CHECK(mp_p5z_recover(G_P5Z, &what, &e) == 0 && what == MP_RECOVER_RESTORED);
    MP_CHECK(starts_with(G_P5Z, grown, glen) && size_of(G_P5Z) == glen);
    free(grown);
    free(orig);
}

// A journal that cannot be read (held by another program, a drive waking up) is left alone with its
// .p5z, and the open fails saying why: only a journal read and not matching may go.
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#include <share.h>
static int hold_unreadable(const char *path) {
    int fd = -1;
    return _sopen_s(&fd, path, _O_RDONLY | _O_BINARY, _SH_DENYRW, 0) == 0 ? fd : -1;
}
static void release_unreadable(const char *path, int h) {
    (void)path;
    if (h >= 0) _close(h);
}
#else
#include <sys/stat.h>
#include <unistd.h>
static int hold_unreadable(const char *path) { return geteuid() != 0 && chmod(path, 0) == 0 ? 1 : -1; }
static void release_unreadable(const char *path, int h) {
    if (h >= 0) chmod(path, 0644);
}
#endif

#ifdef _WIN32
// A program that reads the .p5z letting others only read it (the Explorer's stream while it makes the cover, an
// antivirus) holds it as another MaxPack would: a grow is refused as busy, says so, and leaves it as it was.
MP_TEST(grow_held_by_a_reader) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    int fd = -1;
    MP_CHECK(_sopen_s(&fd, G_P5Z, _O_RDONLY | _O_BINARY, _SH_DENYWR, 0) == 0);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(grow_with(G_P5Z, V2, &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "busy");
    MP_CHECK_CONTAINS(e.msg, "Explorer");
    if (fd >= 0) _close(fd);
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    free(orig);
}
#endif

MP_TEST(recover_unreadable_journal_kept) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (half_appended(&orig, &olen) != 0) return;
    mp_err e = {{0}};
    MP_CHECK(p5z_journal_write(J_P5Z, olen, orig + olen - 32, &e) == 0);
    int h = hold_unreadable(J_FILE);
    if (h < 0) {
        fprintf(stderr, "  (the journal cannot be made unreadable here: skipped)\n");
        free(orig);
        return;
    }
    int what = -1;
    e.msg[0] = 0;
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) != 0);
    MP_CHECK_CONTAINS(e.msg, "journal");
    release_unreadable(J_FILE, h);
    MP_CHECK(mp_path_kind(J_FILE) == 1 && size_of(J_P5Z) == olen + 5000);
    MP_CHECK(mp_p5z_recover(J_P5Z, &what, &e) == 0 && what == MP_RECOVER_RESTORED);   // once it reads
    MP_CHECK(starts_with(J_P5Z, orig, olen) && size_of(J_P5Z) == olen);
    free(orig);
}

// An update's new dump is a game: a DLC folder or package given by mistake would leave the .p5z with
// only the DLC once forced.
MP_TEST(update_refuses_non_game) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    copy_tree(DLC_DATA, TMP "/dlcdump");
    const char *pj = "{\"contentId\": \"UP0000-PPSA00000_00-MAXPACKDLCDATA01\", \"titleId\": \"PPSA00000\", "
                     "\"contentVersion\": \"01.005.000\"}";
    put_dated(TMP "/dlcdump/sce_sys/param.json", pj, strlen(pj), 1700500000);
    mp_grow_opts o = quiet_opts();   // forced: the check is not the more-than-half one
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_grow_update(G_P5Z, TMP "/dlcdump", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "not_a_game");
    MP_CHECK(mp_grow_update(G_P5Z, MP_FIXTURES_DIR "/dlc_data.pkg", &o, &r, &e) != 0);
    MP_CHECK_STR(r.code, "not_a_game");
    MP_CHECK(starts_with(G_P5Z, orig, olen) && size_of(G_P5Z) == olen);
    free(orig);
}

// The console's verify of a game installed from a .p5z that grew later: the install is what the .p5z
// was then, not damaged; it is not compared with the records of what it grew into.
MP_TEST(install_verify_after_growth) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    static uint8_t rt[4096];
    memcpy(rt + 64, "AMPRZPK1", 8);
    static const char *drives[] = {TMP "/usb1"};
    mp_inst_env env;
    mp_inst_env_default(&env);
    env.internal = TMP "/internal";
    env.drive_candidates = drives;
    env.ndrive_candidates = 1;
    env.runtime.data = rt;
    env.runtime.len = sizeof rt;
    env.runtime.mtime = 1700000000;
    env.runtime.version = "test";
    env.notify = inst_note;
    mp_err e = {{0}};
    mp_make_dirs(TMP "/internal", &e);
    mp_inst_req q;
    memset(&q, 0, sizeof q);
    q.p5z_path = G_P5Z;
    q.dest_root = TMP "/internal";
    mp_inst_result ir;
    memset(&ir, 0, sizeof ir);
    MP_CHECK(mp_inst_install(&env, &q, &ir, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    mp_inst_result_free(&ir);
    mp_inst_verify_result vr;
    MP_CHECK(mp_inst_verify(&env, "PPSA00000", &vr, &e) == 0);
    MP_CHECK(vr.files_bad == 0 && vr.p5z_checked);   // against the .p5z it was made from
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    MP_CHECK(mp_grow_update(G_P5Z, V2, &o, &r, &e) == 0);
    MP_CHECK(mp_inst_verify(&env, "PPSA00000", &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
    MP_CHECK(!vr.p5z_checked);
}

// A crafted .p5z whose manifest says files are packed but that has no packs is refused, not followed.
MP_TEST(grow_refuses_packed_without_packs) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t n = 0;
    uint64_t ioff = 0;
    uint8_t *ix = read_index(G_P5Z, &n, &ioff);
    if (!ix) return;
    uint32_t nf = rd32(ix + 12);
    for (uint32_t i = 0; i < nf; i++) {   // the volumes and ampr_zstd.index become loose files
        uint8_t *rec = ix + 56 + 88 * i;
        if (rec[8] == MP_ROLE_VOLUME || rec[8] == MP_ROLE_ZPK_INDEX) rec[8] = MP_ROLE_LOOSE;
    }
    put_index(G_P5Z, TMP "/nopacks.p5z", ix, n);
    free(ix);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(grow_with(TMP "/nopacks.p5z", V2, &o, &r, &e) != 0);
    MP_CHECK_CONTAINS(e.msg, "packs");
}

// A .p5z whose header names another archive_id, or another level, than its packs (its CRCs right, as a
// crafted file has them): what it grows would be of the header's, which its old volumes do not match, so
// it is refused before anything is written.
MP_TEST(grow_refuses_packs_not_of_its_header) {
    mpt_clear(TMP);
    make_versions();
    for (int c = 0; c < 2; c++) {
        mpt_clear(G_P5Z);
        if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
        size_t n = 0;
        uint8_t *b = mpt_slurp(G_P5Z, &n);
        if (!b || n < 64) return;
        if (c == 0) b[24] ^= 0x5A;   // the archive_id
        else b[20] = (uint8_t)(b[20] == 3 ? 4 : 3);   // the level
        memset(b + 60, 0, 4);
        wr32(b + 60, mp_crc32(b, 64, 0));
        mpt_clear(G_P5Z);
        mpt_put(G_P5Z, b, n);
        mp_grow_opts o = quiet_opts();
        mp_grow_result r;
        mp_err e = {{0}};
        if (grow_with(G_P5Z, V2, &o, &r, &e) == 0) MP_FAIL_("case %d: grew", c);
        MP_CHECK_CONTAINS(e.msg, "header");
        MP_CHECK(same_file_bytes(G_P5Z, b, n));
        free(b);
    }
}

// ---- the sums of a .p5z's packs (what the console's pack prints, to compare) ------------------------

// The SHA-256 of bytes [64, n) of a file, in hex.
static int volume_sha_hex(const char *path, char hex[65], uint64_t *size) {
    size_t n = 0;
    uint8_t *b = mpt_slurp(path, &n), d[32];
    if (!b || n < 64) {
        free(b);
        return -1;
    }
    sha_of(b + 64, n - 64, d);
    mp_sha256_hex(d, hex);
    *size = n;
    free(b);
    return 0;
}

static void hex_of(const uint8_t *p, size_t n, char *out) {
    for (size_t i = 0; i < n; i++) sprintf(out + 2 * i, "%02x", p[i]);
}

// A fresh pack: the archive ID and level of its header, and for each volume what the index records, which
// is the size of the volume unpack --folder writes and the SHA-256 of its bytes after the 64-byte header.
MP_TEST(sums_fresh_pack) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack_vol(V1, G_P5Z, 1, NULL, 262208) != 0) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0);
    if (!p) return;
    mp_p5z_sums s;
    MP_CHECK(mp_p5z_sums_get(p, &s, &e) == 0);
    MP_CHECK(!memcmp(s.archive_id, mp_p5z_manifest(p)->archive_id, 16) && s.level == mp_p5z_manifest(p)->level);
    MP_CHECK(s.nvolumes >= 3);
    mp_zpk *z = NULL;
    MP_CHECK(mp_p5z_zpk(p, &z, &e) == 0);
    if (z) MP_CHECK(!memcmp(s.archive_id, mp_zpk_archive_id(z), 16) && mp_zpk_volume_count(z) == s.nvolumes);
    mp_zpk_close(z);
    MP_CHECK(mp_unpack_folder(p, TMP "/sums_folder", 2, 0, &e) == 0);
    for (size_t v = 0; v < s.nvolumes; v++) {
        char want[32], path[512], hex[65], got[65];
        snprintf(want, sizeof want, "ampr_zstd-%03u.pak", (unsigned)v);
        MP_CHECK_STR(s.volumes[v].name, want);
        snprintf(path, sizeof path, TMP "/sums_folder/%s", want);
        uint64_t size = 0;
        MP_CHECK(volume_sha_hex(path, hex, &size) == 0);
        hex_of(s.volumes[v].sha256, 32, got);
        MP_CHECK_STR(got, hex);
        MP_CHECK_EQ_U64(s.volumes[v].size, size);
    }
    mp_p5z_sums_free(&s);
    mp_p5z_close(p);
}

// A .p5z that grew: its old volumes keep their records, the new ones follow; each is the SHA-256 of that
// volume's bytes in the .p5z after its header (its header is the only part an append may write again).
MP_TEST(sums_grown) {
    uint8_t *orig = NULL;
    size_t olen = 0;
    if (grown_v2(262208, &orig, &olen) != 0) return;
    mpt_clear(TMP "/v1.p5z");
    mpt_put(TMP "/v1.p5z", orig, olen);
    mp_err e = {{0}};
    mp_p5z *p = NULL, *q = NULL;
    MP_CHECK(mp_p5z_open(G_P5Z, &p, &e) == 0 && mp_p5z_open(TMP "/v1.p5z", &q, &e) == 0);
    if (!p || !q) {
        mp_p5z_close(p);
        mp_p5z_close(q);
        free(orig);
        return;
    }
    MP_CHECK(mp_p5z_version(p) == 2);
    mp_p5z_sums s, s1;
    MP_CHECK(mp_p5z_sums_get(p, &s, &e) == 0 && mp_p5z_sums_get(q, &s1, &e) == 0);
    MP_CHECK(!memcmp(s.archive_id, s1.archive_id, 16) && s.level == s1.level && s.nvolumes > s1.nvolumes);
    for (size_t v = 0; v < s1.nvolumes && v < s.nvolumes; v++)
        MP_CHECK(!strcmp(s.volumes[v].name, s1.volumes[v].name) && s.volumes[v].size == s1.volumes[v].size &&
                 !memcmp(s.volumes[v].sha256, s1.volumes[v].sha256, 32));
    size_t glen = 0;
    uint8_t *g = mpt_slurp(G_P5Z, &glen);
    for (size_t v = 0; g && v < s.nvolumes; v++) {
        char want[32];
        snprintf(want, sizeof want, "ampr_zstd-%03u.pak", (unsigned)v);
        MP_CHECK_STR(s.volumes[v].name, want);
        uint64_t off = mp_p5z_volume_offset(p, (uint32_t)v);
        uint8_t d[32];
        MP_CHECK(off >= 64 && off + s.volumes[v].size <= glen);
        if (off + s.volumes[v].size > glen) break;
        sha_of(g + off + 64, (size_t)s.volumes[v].size - 64, d);
        MP_CHECK(!memcmp(d, s.volumes[v].sha256, 32));
    }
    free(g);
    mp_p5z_sums_free(&s);
    mp_p5z_sums_free(&s1);
    mp_p5z_close(p);
    mp_p5z_close(q);
    free(orig);
}

// As the console prints them (crates/maxpack-logic/src/pack.rs lines() after its # notes) and as its
// ps5/pack.c gives them in JSON: byte for byte.
MP_TEST(sums_lines_and_json) {
    mp_p5z_volume_sum v[2];
    memset(v, 0, sizeof v);
    strcpy(v[0].name, "ampr_zstd-000.pak");
    v[0].size = 4294901760ull;
    for (int i = 0; i < 32; i++) v[0].sha256[i] = (uint8_t)(i * 7 + 1);
    strcpy(v[1].name, "ampr_zstd-001.pak");
    v[1].size = 64;
    memset(v[1].sha256, 0xab, 32);
    mp_p5z_sums s;
    memset(&s, 0, sizeof s);
    for (int i = 0; i < 16; i++) s.archive_id[i] = (uint8_t)(0xf0 - i);
    s.level = 19;
    s.nvolumes = 2;
    s.volumes = v;
    char sha0[65], aid[33];
    hex_of(v[0].sha256, 32, sha0);
    hex_of(s.archive_id, 16, aid);
    char want[1024];
    snprintf(want, sizeof want,
             "level 19\narchive_id %s\nampr_zstd-000.pak 4294901760 %s\nampr_zstd-001.pak 64 "
             "abababababababababababababababababababababababababababababababab\n",
             aid, sha0);
    char *l = mp_p5z_sums_lines(&s);
    MP_CHECK_STR(l, want);
    free(l);
    snprintf(want, sizeof want,
             "{\"archive_id\":\"%s\",\"level\":19,\"volumes\":[{\"name\":\"ampr_zstd-000.pak\",\"size\":4294901760,"
             "\"sha256\":\"%s\"},{\"name\":\"ampr_zstd-001.pak\",\"size\":64,\"sha256\":"
             "\"abababababababababababababababababababababababababababababababab\"}]}",
             aid, sha0);
    char *j = mp_p5z_sums_json(&s);
    MP_CHECK_STR(j, want);
    free(j);
    // a .p5z without packs: the two lines alone, and no volumes
    s.nvolumes = 0;
    s.volumes = NULL;
    l = mp_p5z_sums_lines(&s);
    snprintf(want, sizeof want, "level 19\narchive_id %s\n", aid);
    MP_CHECK_STR(l, want);
    free(l);
    j = mp_p5z_sums_json(&s);
    snprintf(want, sizeof want, "{\"archive_id\":\"%s\",\"level\":19,\"volumes\":[]}", aid);
    MP_CHECK_STR(j, want);
    free(j);
}

// ---- compact --drop-backups (#9): a clean copy without the dump backups of the dump tool's list ----------------------

#define BK TMP "/bk"
#define BK_P5Z TMP "/bk.p5z"
#define BK_INDEX_MTIME 1700400000

// The rows of the dump tool's list of the dump at BK: its files, two backups it made and deleted (the ones to drop), one
// that is there (data/kept.bak), one in a decrypted/ folder (what a decryptor leaves: never a dump backup) and a real
// file that is gone (data/save.bak2: missing, not a backup).
static const mp_idx3_row bk_rows[] = {
    {"data/a.bin.bak", 20, 1700000001},
    {"data/big.bin", 600000, 1700000002},
    {"data/kept.bak", 3, 1700000003},
    {"data/save.bak2", 4, 1700000004},
    {"decrypted/eboot.bin.bak", 10, 1700000005},
    {"eboot.bin", 10, 1700000006},
    {"eboot_decrypted.self.bak_20261212_101500", 10, 1700000007},
    {"sce_sys/param.json", 0, 1700000008},   // its size is set once the file is written
};
#define BK_ROWS (sizeof bk_rows / sizeof *bk_rows)

// The dump at BK with its list, and the list without the two backups (malloc) in *kept.
static void make_backups_dump(uint8_t **kept, size_t *kept_len) {
    mpt_clear(BK);
    const char *pj = "{\"contentId\": \"UP0000-PPSA00000_00-MAXPACKTEST00000\", \"titleId\": \"PPSA00000\", "
                     "\"contentVersion\": \"01.000.000\", \"localizedParameters\": {\"defaultLanguage\": \"en-US\", "
                     "\"en-US\": {\"titleName\": \"MaxPack Test Game\"}}}";
    put_dated(BK "/sce_sys/param.json", pj, strlen(pj), 1700000008);
    put_dated(BK "/eboot.bin", "eboot.bin!", 10, 1700000006);
    put_dated(BK "/data/kept.bak", "bak", 3, 1700000003);
    uint8_t *big = malloc(600000);
    for (size_t i = 0; i < 600000; i++) big[i] = (uint8_t)((i * 31) ^ (i >> 9));
    put_dated(BK "/data/big.bin", big, 600000, 1700000002);
    free(big);
    mp_idx3_row rows[BK_ROWS], left[BK_ROWS];
    memcpy(rows, bk_rows, sizeof rows);
    rows[BK_ROWS - 1].size = strlen(pj);
    size_t nl = 0;
    for (size_t i = 0; i < BK_ROWS; i++)
        if (strcmp(rows[i].path, "data/a.bin.bak") && strcmp(rows[i].path, "eboot_decrypted.self.bak_20261212_101500"))
            left[nl++] = rows[i];
    uint8_t *ix = NULL;
    size_t n = 0;
    mp_err e = {{0}};
    if (mp_idx3_build(rows, BK_ROWS, &ix, &n, &e) != 0) MP_FAIL_("the list: %s", e.msg);
    put_dated(BK "/ampr_emu.index", ix, n, BK_INDEX_MTIME);
    free(ix);
    if (mp_idx3_build(left, nl, kept, kept_len, &e) != 0) MP_FAIL_("the list kept: %s", e.msg);
}

// The SHA-256 of the record of role in the .p5z (the first), and 1 when it has one.
static int record_sha(const char *p5z, int role, uint8_t sha[32]) {
    mp_p5z *p = NULL;
    mp_err e = {{0}};
    int found = 0;
    if (mp_p5z_open(p5z, &p, &e) != 0) return 0;
    for (size_t i = 0; i < p->nfiles && !found; i++)
        if (p->files[i].role == role) {
            memcpy(sha, p->files[i].sha, 32);
            found = 1;
        }
    mp_p5z_close(p);
    return found;
}

// compact --drop-backups to out (which goes first): 0, with the rows removed in *removed.
static int drop_to(const char *in, const char *out, uint64_t *removed, mp_err *e) {
    mpt_clear(out);
    uint64_t size = 0;
    int rc = mp_compact_ex(in, out, 2, MP_ZPK_VOLUME_LIMIT, 0, 1, &size, removed, e);
    if (rc == 0 && *removed) MP_CHECK_EQ_U64(size, size_of(out));
    return rc;
}

static uint32_t grown_of(const char *p5z) {
    mp_p5z *p = NULL;
    mp_err e = {{0}};
    uint32_t g = 99;
    if (mp_p5z_open(p5z, &p, &e) == 0) g = p->grown;
    mp_p5z_close(p);
    return g;
}

#define BK_OUT TMP "/bk_clean.p5z"

// The two backups go from the list, and nothing else: the one that is there, the decryptor's and the real file that is
// gone stay. The copy is a fresh .p5z (not grown), verify passes, the game is the same, MaxPack's own list (the
// runtime's) is the same, every packed file is still in it with its size, and the list comes back from unpack
// --original without them and with its date. It is the .p5z a fresh pack of the dump with that list gives.
MP_TEST(drop_backups_removes_only_them) {
    mpt_clear(TMP);
    uint8_t *kept = NULL;
    size_t kept_len = 0;
    make_backups_dump(&kept, &kept_len);
    if (!kept || mpt_pack(BK, BK_P5Z, 1, NULL) != 0) return;
    mp_err e = {{0}};
    mp_complete c;
    MP_CHECK(mp_describe_complete(BK_P5Z, &c, &e) == 0);
    MP_CHECK_STR(c.source, "dump_index");
    MP_CHECK_EQ_U64(c.dump_backups, 2);
    uint64_t listed = c.listed, missing = c.missing;
    mp_complete_free(&c);
    uint8_t runtime_before[32], runtime_after[32];
    MP_CHECK(record_sha(BK_P5Z, MP_ROLE_IDX3, runtime_before));
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(BK_P5Z, &olen);

    uint64_t removed = 0;
    MP_CHECK(drop_to(BK_P5Z, BK_OUT, &removed, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(removed, 2);
    MP_CHECK(orig && same_file_bytes(BK_P5Z, orig, olen));   // the .p5z given is never touched
    MP_CHECK_EQ_U64(grown_of(BK_OUT), 0);
    MP_CHECK(record_sha(BK_OUT, MP_ROLE_IDX3, runtime_after) && !memcmp(runtime_before, runtime_after, 32));

    MP_CHECK(mp_describe_complete(BK_OUT, &c, &e) == 0);
    MP_CHECK_STR(c.source, "dump_index");
    MP_CHECK_EQ_U64(c.dump_backups, 0);
    MP_CHECK_EQ_U64(c.listed, listed);
    MP_CHECK_EQ_U64(c.missing, missing);
    MP_CHECK(c.nmissing == 1 && !strcmp(c.missing_paths[0], "data/save.bak2"));
    mp_complete_free(&c);

    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(BK_OUT, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
    // the original dump, but its list without the two backups, with the date it had
    if (unpack_original_to(BK_OUT, TMP "/bk_orig") == 0) {
        MP_CHECK(same_file_bytes(TMP "/bk_orig/ampr_emu.index", kept, kept_len));
        int64_t m = 0;
        mp_stat(TMP "/bk_orig/ampr_emu.index", NULL, &m);
        MP_CHECK(m == BK_INDEX_MTIME);
        mpt_clear(TMP "/bk_orig/ampr_emu.index");
        mpt_clear(TMP "/bk_game");
        copy_tree(BK, TMP "/bk_game");
        mpt_clear(TMP "/bk_game/ampr_emu.index");
        MP_CHECK(mpt_dirs_equal(TMP "/bk_game", TMP "/bk_orig", ""));
    }
    // the folder for the console: every packed file in the runtime's list with its size
    mp_p5z *p = NULL;
    mpt_clear(TMP "/bk_folder");
    MP_CHECK(mp_p5z_open(BK_OUT, &p, &e) == 0 && mp_unpack_folder(p, TMP "/bk_folder", 2, 0, &e) == 0);
    size_t il = 0;
    uint8_t *ix = mpt_slurp(TMP "/bk_folder/ampr_emu.index", &il);
    mp_idx3_entry *v = NULL;
    size_t nv = 0;
    MP_CHECK(ix && mp_idx3_parse(ix, il, &v, &nv, &e) == 0);
    size_t packed = 0;
    for (size_t i = 0; p && v && i < p->man.n; i++) {
        if (!(p->man.v[i].flags & MP_MANIFEST_PACKED)) continue;
        packed++;
        long k = mp_idx3_find(v, nv, p->man.v[i].path);
        if (k < 0 || v[k].size != p->man.v[i].size) MP_FAIL_("%s is not in the runtime's list with its size", p->man.v[i].path);
    }
    MP_CHECK(packed > 0);
    mp_idx3_entries_free(v, nv);
    free(ix);
    mp_p5z_close(p);
    MP_CHECK(mp_verify_folder(TMP "/bk_folder", NULL, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);

    // a fresh pack of the dump with that list is the same file
    put_dated(BK "/ampr_emu.index", kept, kept_len, BK_INDEX_MTIME);
    if (mpt_pack(BK, TMP "/bk_fresh.p5z", 1, NULL) == 0) MP_CHECK(same_bytes(BK_OUT, TMP "/bk_fresh.p5z"));

    // the clean copy again: nothing to drop, nothing written
    uint64_t again = 9;
    MP_CHECK(drop_to(BK_OUT, TMP "/bk_again.p5z", &again, &e) == 0);
    MP_CHECK(again == 0 && mp_path_kind(TMP "/bk_again.p5z") == 0);
    free(orig);
    free(kept);
}

// A .p5z without dump backups, or with no list of the dump tool: nothing to drop, nothing written.
MP_TEST(drop_backups_none) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, G_P5Z, 1, NULL) != 0) return;
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(G_P5Z, &olen);
    uint64_t removed = 9;
    mp_err e = {{0}};
    MP_CHECK(drop_to(G_P5Z, TMP "/none_out.p5z", &removed, &e) == 0);
    MP_CHECK(removed == 0 && mp_path_kind(TMP "/none_out.p5z") == 0);
    MP_CHECK(orig && same_file_bytes(G_P5Z, orig, olen));
    free(orig);
}

// A .p5z that grew and has dump backups comes out compacted and clean at once: version 1, without the room the update
// left, the backups gone, and the game the updated one.
MP_TEST(drop_backups_of_grown) {
    mpt_clear(TMP);
    uint8_t *kept = NULL;
    size_t kept_len = 0;
    make_backups_dump(&kept, &kept_len);
    if (!kept || mpt_pack(BK, BK_P5Z, 1, NULL) != 0) return;
    // an update: data/big.bin changed
    copy_tree(BK, TMP "/bk2");
    size_t n = 0;
    uint8_t *b = mpt_slurp(BK "/data/big.bin", &n);
    if (b && n > 1000) {
        for (size_t i = 0; i < n; i += 4096) b[i] ^= 0x5A;
        put_dated(TMP "/bk2/data/big.bin", b, n, 1700100001);
    }
    free(b);
    mp_grow_opts o = quiet_opts();
    mp_grow_result r;
    mp_err e = {{0}};
    MP_CHECK(grow_with(BK_P5Z, TMP "/bk2", &o, &r, &e) == 0);
    MP_CHECK(grown_of(BK_P5Z) == 1);
    uint64_t unused = 0;
    mp_p5z *p = NULL;
    MP_CHECK(mp_p5z_open(BK_P5Z, &p, &e) == 0 && mp_p5z_unused(p, &unused, &e) == 0);
    mp_p5z_close(p);
    MP_CHECK(unused > 0);
    uint64_t removed = 0;
    MP_CHECK(drop_to(BK_P5Z, BK_OUT, &removed, &e) == 0);
    MP_CHECK_EQ_U64(removed, 2);
    MP_CHECK_EQ_U64(grown_of(BK_OUT), 0);
    MP_CHECK(size_of(BK_OUT) + unused / 2 < size_of(BK_P5Z));
    mp_complete c;
    MP_CHECK(mp_describe_complete(BK_OUT, &c, &e) == 0);
    MP_CHECK_EQ_U64(c.dump_backups, 0);
    mp_complete_free(&c);
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(BK_OUT, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
    if (unpack_original_to(BK_OUT, TMP "/bk2_orig") == 0) {
        MP_CHECK(same_file_bytes(TMP "/bk2_orig/ampr_emu.index", kept, kept_len));
        mpt_clear(TMP "/bk2_orig/ampr_emu.index");
        mpt_clear(TMP "/bk2/ampr_emu.index");
        MP_CHECK(mpt_dirs_equal(TMP "/bk2", TMP "/bk2_orig", ""));
    }
    free(kept);
}

// Issue #10: a dump tool's list Details reads for its dump backups but the runtime would not (no table of hashes after
// its rows), in a .p5z with several volumes and a DLC that is a license only, written under the name the window gives
// the copy: the backups go, the copy verifies, and the list comes back from unpack --original without them, as
// MaxPack writes it, with its date. The .p5z given is never touched.
MP_TEST(drop_backups_list_of_another_tool) {
    mpt_clear(TMP);
    uint8_t *kept = NULL;
    size_t kept_len = 0;
    make_backups_dump(&kept, &kept_len);
    size_t il = 0;
    uint8_t *ix = mpt_slurp(BK "/ampr_emu.index", &il);
    if (!kept || !ix || il < 48) return;
    size_t rows_end = 0;
    for (int i = 7; i >= 0; i--) rows_end = rows_end << 8 | ix[32 + i];   // where the table of hashes starts
    MP_CHECK(rows_end > 48 && rows_end < il);
    put_dated(BK "/ampr_emu.index", ix, rows_end, BK_INDEX_MTIME);
    free(ix);
    // data that does not compress, for packs over one volume of 256 KiB
    uint8_t *noise = malloc(700000);
    uint32_t x = 12345;
    for (size_t i = 0; noise && i < 700000; i++) {
        x = x * 1103515245u + 12345u;
        noise[i] = (uint8_t)(x >> 24);
    }
    if (noise) put_dated(BK "/data/noise.bin", noise, 700000, 1700000009);
    free(noise);
    const char *dlc[] = {DLC_LICENSE};
    if (pack_dlc_p5z(BK, dlc, 1, BK_P5Z, 262208) != 0) return;
    mp_err e = {{0}};
    mp_complete c;
    MP_CHECK(mp_describe_complete(BK_P5Z, &c, &e) == 0);
    MP_CHECK_STR(c.source, "dump_index");
    MP_CHECK_EQ_U64(c.dump_backups, 2);
    mp_complete_free(&c);
    size_t olen = 0;
    uint8_t *orig = mpt_slurp(BK_P5Z, &olen);
    const char *out = BK_P5Z ".maxpack-tmp";
    mpt_clear(out);
    uint64_t size = 0, removed = 0;
    int rc = mp_compact_ex(BK_P5Z, out, 2, 262208, 0, 1, &size, &removed, &e);
    if (rc) MP_FAIL_("compact --drop-backups: %s", e.msg);
    MP_CHECK_EQ_U64(removed, 2);
    MP_CHECK(orig && same_file_bytes(BK_P5Z, orig, olen));
    mp_p5z *p = NULL;
    uint32_t vols = 0;
    if (!rc && mp_p5z_open(out, &p, &e) == 0) {
        for (size_t i = 0; i < p->nfiles; i++) vols += p->files[i].role == MP_ROLE_VOLUME;
        mp_p5z_close(p);
    }
    MP_CHECK(vols > 1);
    if (rc) goto end;
    MP_CHECK(mp_describe_complete(out, &c, &e) == 0);
    MP_CHECK_EQ_U64(c.dump_backups, 0);
    mp_complete_free(&c);
    mp_verify_result vr;
    MP_CHECK(mp_verify_p5z(out, 2, 0, &vr, &e) == 0);
    MP_CHECK_EQ_U64(vr.files_bad, 0);
    if (unpack_original_to(out, TMP "/bk_orig") == 0) {
        MP_CHECK(same_file_bytes(TMP "/bk_orig/ampr_emu.index", kept, kept_len));
        int64_t m = 0;
        mp_stat(TMP "/bk_orig/ampr_emu.index", NULL, &m);
        MP_CHECK(m == BK_INDEX_MTIME);
    }
end:
    free(orig);
    free(kept);
}

int main(void) {
    MP_RUN(p5z_append_one_file);
    MP_RUN(p5z_copy_all_is_identical);
    MP_RUN(p5z_v1_only_refuses_v2);
    MP_RUN(p5z_v2_damaged);
    MP_RUN(p5z_icon_of_v2);
    MP_RUN(journal_view_and_restore);
    MP_RUN(recover_busy_leaves_everything);
    MP_RUN(recover_stale_journal);
    MP_RUN(recover_damaged_or_tmp);
    MP_RUN(grow_unpack_original_is_v2);
    MP_RUN(grow_play_lists_every_volume);
    MP_RUN(grow_fault_every_step);
    MP_RUN(grow_refuses);
    MP_RUN(grow_nothing_changed);
    MP_RUN(grown_unpack_folder_equals_pack_dir);
    MP_RUN(grown_verify_catches_damage);
    MP_RUN(grown_unused);
    MP_RUN(play_json_says_index_version);
    MP_RUN(p5z_info_says_grown);
    MP_RUN(install_refuses_grown);
    MP_RUN(add_dlc_unpack_original);
    MP_RUN(add_second_dlc_numbering);
    MP_RUN(add_refusals);
    MP_RUN(add_dlc_emu_folder);
    MP_RUN(add_dlc_emu_loose_files);
    MP_RUN(add_dlc_emu_taken);
    MP_RUN(add_dlc_emu_empty_folders);
    MP_RUN(add_dlc_emu_refusals);
    MP_RUN(update_same_as_fresh_pack);
    MP_RUN(update_keeps_dlc);
    MP_RUN(update_refusals);
    MP_RUN(compact_v1_is_identical);
    MP_RUN(compact_update_is_fresh);
    MP_RUN(compact_add_is_fresh);
    MP_RUN(compact_refusals);
    MP_RUN(describe_grown);
    MP_RUN(describe_grown_damaged_packs);
    MP_RUN(recover_never_touches_a_folder);
    MP_RUN(recover_lone_tmp_journal);
    MP_RUN(recover_keeps_committed);
    MP_RUN(recover_unreadable_journal_kept);
#ifdef _WIN32
    MP_RUN(grow_held_by_a_reader);
#endif
    MP_RUN(update_refuses_non_game);
    MP_RUN(install_verify_after_growth);
    MP_RUN(grow_refuses_packed_without_packs);
    MP_RUN(sums_fresh_pack);
    MP_RUN(sums_grown);
    MP_RUN(sums_lines_and_json);
    MP_RUN(play_refuses_volumes_not_its_packs);
    MP_RUN(play_refuses_v1_volume_not_its_packs);
    MP_RUN(play_opens_more_volumes_than_the_console_takes);
    MP_RUN(grow_refuses_packs_not_of_its_header);
    MP_RUN(compact_refuses_volumes_without_packs);
    MP_RUN(grown_unpack_folder_progress_ends_at_total);
    MP_RUN(drop_backups_removes_only_them);
    MP_RUN(drop_backups_none);
    MP_RUN(drop_backups_of_grown);
    MP_RUN(drop_backups_list_of_another_tool);
    MP_TEST_MAIN_END();
}
