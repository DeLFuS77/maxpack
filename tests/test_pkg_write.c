// SPDX-License-Identifier: GPL-3.0-or-later
// The package writer (mp_pkg_out.c): a game built in memory (param.json, keystone, a licence pair,
// SELF executables, the art, an NP file, data) is written at each level, read back by the writer
// itself and then by the engine's reader, which gives every file back byte for byte with date 0;
// the layout of what was written (FIH, outer superblock, CNT, layout map, pfs_image.dat's inode);
// the edges of the block cutting (empty, 1-byte, 128 KiB, 256 KiB, 256 KiB + 1, 3 MiB + 7 files,
// zeros, noise, and noise alternating with copies, which takes the encoder's excess framing and its
// raw fallback past 512 escapes); 3,000 small files and a run of 240 empty ones; the same bytes
// twice and with 1 or 16 threads; a corrupt byte the read-back catches; a cancel; the refusals.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_fpkg.h"
#include "mp_hash.h"
#include "mp_pkg_cnt.h"
#include "mp_pkg_inner.h"
#include "mp_pkg_naps.h"
#include "mp_pkg_outer.h"
#include "mp_pkg_out.h"
#include "mp_platform.h"
#include "mp_source.h"
#include "mp_test.h"

#define BLK 0x10000ull
#define CID "UP0000-PPSA01234_00-COPPERVALE000000"
#define TMP MP_TEST_TMP "/pkg_write"

static const char PARAM[] = "{\"contentId\":\"" CID "\",\"titleId\":\"PPSA01234\",\"applicationCategoryType\":0,"
                            "\"applicationDrmType\":\"standard\",\"contentVersion\":\"01.000.000\","
                            "\"localizedParameters\":{\"defaultLanguage\":\"en-US\",\"en-US\":{\"titleName\":"
                            "\"Copper Vale\"}}}";

static uint64_t le(const uint8_t *p, int n) {
    uint64_t v = 0;
    for (int i = n - 1; i >= 0; i--) v = v << 8 | p[i];
    return v;
}

static void sha256(const void *p, size_t n, uint8_t out[32]) {
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, p, n);
    mp_sha256_final(&s, out);
}

// Bytes from a seed (splitmix64).
static void seeded(uint8_t *p, size_t n, uint64_t seed) {
    for (size_t i = 0; i < n; i++) {
        uint64_t x = seed + 0x9E3779B97F4A7C15ull * (i + 1);
        x = (x ^ (x >> 30)) * 0xBF58476D1CE4E5B9ull;
        x = (x ^ (x >> 27)) * 0x94D049BB133111EBull;
        p[i] = (uint8_t)(x ^ (x >> 31));
    }
}

// Numbered English sentences.
static void text(uint8_t *p, size_t n, unsigned seed) {
    static const char *const S[] = {"The copper vale lies quiet under the morning fog. ",
                                    "A lantern swings by the old mill, and the river answers. ",
                                    "Every gear in the clock tower turns for a reason. ",
                                    "She counted the steps to the gate: forty-two, as always. "};
    size_t at = 0;
    unsigned k = seed;
    while (at < n) {
        char line[96];
        int m = snprintf(line, sizeof line, "%u. %s", k, S[(k * 7 + seed) % 4]);
        for (int i = 0; i < m && at < n; i++) p[at++] = (uint8_t)line[i];
        k++;
    }
}

// Fixed-size records with counters and a few names.
static void records(uint8_t *p, size_t n) {
    for (size_t i = 0; i < n; i++) {
        size_t r = i / 32, f = i % 32;
        p[i] = f < 4 ? (uint8_t)(r >> (8 * f)) : f < 12 ? (uint8_t)("vale_obj"[f - 4]) : (uint8_t)((r * f) & 0x0F);
    }
}

// About 300 bytes of noise, then about 300 bytes copied from earlier, again and again: a match per
// copy, many literals between, so the halves need excess framing and run past 512 length escapes.
static void alternating(uint8_t *p, size_t n) {
    uint64_t s = 1;
    size_t at = 0;
    while (at < n) {
        s = s * 6364136223846793005ull + 1442695040888963407ull;
        size_t lit = 280 + (size_t)(s >> 59), cp = 290 + (size_t)((s >> 40) & 31);
        for (size_t i = 0; i < lit && at < n; i++, at++) {
            s = s * 6364136223846793005ull + 1442695040888963407ull;
            p[at] = (uint8_t)(s >> 56);
        }
        size_t from = at > 4096 ? at - 1024 - (size_t)((s >> 20) % 3000) : 0;
        for (size_t i = 0; i < cp && at < n; i++, at++) p[at] = at > 4096 ? p[from + i] : (uint8_t)i;
    }
}

// ---- a game in memory --------------------------------------------------------------------------

typedef struct {
    char path[64];
    uint8_t *data;
    uint64_t size;
    int whole;   // given to the writer as bytes
    uint8_t module;
} gfile;

typedef struct {
    gfile *f;
    size_t n, cap;
} game;

static gfile *add(game *g, const char *path, uint64_t size, int whole) {
    if (g->n == g->cap) {
        size_t cap = g->cap ? 2 * g->cap : 64;
        gfile *f = realloc(g->f, cap * sizeof *f);
        if (!f) return NULL;
        g->f = f;
        g->cap = cap;
    }
    gfile *x = &g->f[g->n++];
    memset(x, 0, sizeof *x);
    snprintf(x->path, sizeof x->path, "%s", path);
    x->size = size;
    x->data = malloc(size ? (size_t)size : 1);
    x->whole = whole;
    return x;
}

static void game_free(game *g) {
    for (size_t i = 0; i < g->n; i++) free(g->f[i].data);
    free(g->f);
    memset(g, 0, sizeof *g);
}

// A well-formed licence (D10): RIF\0, the content ID at 0x20, SHA-256(cid48)[0:16] at 0x260.
static void licence(uint8_t lic[1024]) {
    seeded(lic, 1024, 77);
    memcpy(lic, "RIF\0", 4);
    memcpy(lic + 0x20, CID, 36);
    uint8_t cid48[48] = {0}, d[32];
    memcpy(cid48, CID, 36);
    sha256(cid48, sizeof cid48, d);
    memcpy(lic + 0x260, d, 16);
}

// A SELF: 54 14 F5 EE, then text.
static void self(gfile *x, unsigned seed) {
    text(x->data, (size_t)x->size, seed);
    memcpy(x->data, "\x54\x14\xF5\xEE", 4);
    x->module = 1;
}

static void base_game(game *g) {
    gfile *x = add(g, "sce_sys/param.json", sizeof PARAM - 1, 1);
    memcpy(x->data, PARAM, sizeof PARAM - 1);
    seeded(add(g, "sce_sys/keystone", 96, 0)->data, 96, 1);
    licence(add(g, "sce_sys/license.dat", 1024, 1)->data);
    seeded(add(g, "sce_sys/license.info", 512, 1)->data, 512, 2);
    seeded(add(g, "sce_sys/icon0.png", 3000, 1)->data, 3000, 3);
    seeded(add(g, "sce_sys/trophy2/npbind.dat", 777, 1)->data, 777, 4);
    self(add(g, "eboot.bin", 300000, 0), 1);
    self(add(g, "sce_module/libc.prx", 70000, 0), 2);
    x = add(g, "data/text.txt", 1500000, 0);
    text(x->data, (size_t)x->size, 3);
    records(add(g, "data/records.bin", 700000, 1)->data, 700000);
    seeded(add(g, "data/noise.bin", 300000, 0)->data, 300000, 5);
    add(g, "data/empty.bin", 0, 0);
}

// ---- writing -----------------------------------------------------------------------------------

typedef struct {
    unsigned calls, stop_after;
} cancel_ctx;

static int cancel_cb(void *ctx) {
    cancel_ctx *c = ctx;
    return ++c->calls > c->stop_after;
}

// before_read_back: the next call of cancel_cb says stop.
static void arm_cancel(void *ctx, const char *dst) {
    cancel_ctx *c = ctx;
    (void)dst;
    c->stop_after = c->calls;
}

static void opts_of(mp_pkg_opts *o, mp_kenc_level level, unsigned threads) {
    memset(o, 0, sizeof *o);
    o->content_id = CID;
    o->level = level;
    o->threads = threads;
    o->gen_mtime = 1700000000;
    o->chunks = 1;
    o->content_version = 0x01000000;
}

// Writes g to dst: the streamed files in pieces of varying length. 0, or -1 with *code (may be NULL)
// and e. The SHA-256 mp_pkg_out_file_end gives is checked.
static int write_game(const char *dst, const game *g, const mp_pkg_opts *o, const char **code, mp_err *e) {
    if (code) *code = NULL;
    mp_pkg_file *pf = calloc(g->n ? g->n : 1, sizeof *pf);
    if (!pf) return -1;
    for (size_t i = 0; i < g->n; i++)
        pf[i] = (mp_pkg_file){g->f[i].path, g->f[i].size, 1600000000 + (int64_t)i, g->f[i].module,
                              g->f[i].whole ? g->f[i].data : NULL};
    mp_pkg_out *w = NULL;
    int rc = mp_pkg_out_open(dst, pf, g->n, o, &w, e);
    static const size_t PIECES[] = {1, 4093, 65536, 300001, 17, 131072};
    unsigned turn = 0;
    while (rc == 0) {
        size_t i = mp_pkg_out_next(w);
        if (i == (size_t)-1) break;
        if (i >= g->n || g->f[i].whole) {
            MP_FAIL_("next gave %zu", i);
            rc = -1;
            break;
        }
        const gfile *x = &g->f[i];
        uint64_t at = 0;
        while (rc == 0 && at < x->size) {
            size_t k = PIECES[turn++ % 6];
            if (k > x->size - at) k = (size_t)(x->size - at);
            rc = mp_pkg_out_write(w, x->data + at, k, e);
            at += k;
        }
        uint8_t got[32], want[32];
        if (rc == 0) rc = mp_pkg_out_file_end(w, got, e);
        if (rc == 0) {
            sha256(x->data, (size_t)x->size, want);
            if (memcmp(got, want, 32) != 0) MP_FAIL_("file_end's SHA-256 of %s", x->path);
        }
    }
    if (rc == 0) rc = mp_pkg_out_finish(w, e);
    if (rc == 0 && mp_pkg_out_size(w) == 0) MP_FAIL_("no size after finish");
    if (code && w) *code = mp_pkg_out_code(w);
    mp_pkg_out_close(w);
    free(pf);
    return rc;
}

// The engine's reader gives back every file of g with its size, SHA-256 and date 0; the files it
// adds are the PlayGo tables and empty icons only.
static void check_reads(const char *dst, const game *g, int compressed) {
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mp_source_open(dst, &s, &e) != 0) {
        MP_FAIL_("open %s: %s", dst, e.msg);
        return;
    }
    MP_CHECK_STR(mp_source_kind_name(s), "fpkg");
    MP_CHECK_EQ_U64(mp_source_compressed(s), compressed);
    MP_CHECK_STR(mp_source_package_id(s), CID);
    size_t matched = 0;
    for (size_t i = 0; i < g->n; i++) {
        const gfile *x = &g->f[i];
        long k = mp_source_find(s, x->path);
        if (k < 0) {
            MP_FAIL_("%s did not come back", x->path);
            continue;
        }
        matched++;
        const mp_entry *en = mp_source_entry(s, (size_t)k);
        MP_CHECK_EQ_U64(en->size, x->size);
        MP_CHECK_EQ_U64(en->mtime, 0);
        if (en->size != x->size) continue;
        uint8_t *b = malloc(x->size ? (size_t)x->size : 1);
        if (!b) continue;
        if (mp_source_read(s, (size_t)k, 0, b, (size_t)x->size, &e) != 0)
            MP_FAIL_("read %s: %s", x->path, e.msg);
        else if (x->size && memcmp(b, x->data, (size_t)x->size) != 0)
            MP_FAIL_("%s came back different", x->path);
        free(b);
    }
    for (size_t k = 0; k < mp_source_count(s); k++) {
        const mp_entry *en = mp_source_entry(s, k);
        int ours = 0;
        for (size_t i = 0; i < g->n && !ours; i++) ours = !strcmp(g->f[i].path, en->path);
        if (ours) continue;
        // the generated PlayGo tables, and an empty icon the game has none of: nothing else
        if (!strcmp(en->path, "sce_sys/playgo-chunk.dat") || !strcmp(en->path, "sce_sys/playgo-hash-table.dat") ||
            !strcmp(en->path, "sce_sys/playgo-ficm.dat") || !strcmp(en->path, "sce_sys/playgo-scenario.json"))
            continue;
        if ((!strcmp(en->path, "sce_sys/icon0.png") || !strcmp(en->path, "sce_sys/icon0.dds")) && en->size == 0)
            continue;
        MP_FAIL_("the reader gives %s, which did not go in", en->path);
    }
    MP_CHECK_EQ_U64(matched, g->n);
    mp_source_close(s);
}

static int exists(const char *path) { return mp_path_kind(path) != 0; }

static uint8_t *slurp(const char *path, uint64_t *size) {
    mp_file *f = NULL;
    *size = 0;
    if (mp_file_open_read(path, &f, NULL) != 0) return NULL;
    uint8_t *b = NULL;
    size_t got = 0;
    if (mp_file_size(f, size, NULL) == 0 && (b = malloc(*size ? (size_t)*size : 1)) &&
        (mp_file_pread(f, b, (size_t)*size, 0, &got, NULL) != 0 || got != *size)) {
        free(b);
        b = NULL;
    }
    mp_file_close(f);
    return b;
}

// ---- the tests ---------------------------------------------------------------------------------

MP_TEST(pkg_round_trip) {
    static const mp_kenc_level L[3] = {MP_KENC_STORED, MP_KENC_FAST, MP_KENC_BALANCED};
    game g = {0};
    base_game(&g);
    for (int l = 0; l < 3; l++) {
        char dst[256];
        snprintf(dst, sizeof dst, TMP "/round-%d.pkg", l);
        mp_remove_file(dst);
        mp_pkg_opts o;
        opts_of(&o, L[l], 4);
        mp_err e = {{0}};
        const char *code = NULL;
        if (write_game(dst, &g, &o, &code, &e) != 0) {
            MP_FAIL_("level %d: %s (%s)", l, e.msg, code ? code : "-");
            continue;
        }
        check_reads(dst, &g, L[l] != MP_KENC_STORED);
        mp_remove_file(dst);
    }
    game_free(&g);
}

// needle[0..n) somewhere in hay[0..len).
static int contains(const uint8_t *hay, size_t len, const uint8_t *needle, size_t n) {
    for (size_t i = 0; n && i + n <= len; i++)
        if (hay[i] == needle[0] && memcmp(hay + i, needle, n) == 0) return 1;
    return 0;
}

MP_TEST(pkg_layout_checks) {
    game g = {0};
    base_game(&g);
    // past the 16 write buffers of 1 MiB, so their ring turns over more than once
    seeded(add(&g, "data/noise24.bin", 24 * 1024 * 1024, 0)->data, 24 * 1024 * 1024, 24);
    const char *dst = TMP "/layout.pkg";
    mp_remove_file(dst);
    mp_pkg_opts o;
    opts_of(&o, MP_KENC_FAST, 4);
    mp_err e = {{0}};
    if (write_game(dst, &g, &o, NULL, &e) != 0) {
        MP_FAIL_("write: %s", e.msg);
        game_free(&g);
        return;
    }
    uint64_t size = 0;
    uint8_t *p = slurp(dst, &size);
    MP_CHECK(p != NULL);
    if (!p || size < 0x20000) {
        free(p);
        game_free(&g);
        return;
    }
    // the FIH
    MP_CHECK(memcmp(p, "\x7F" "FIH", 4) == 0);
    MP_CHECK_EQ_U64(le(p + 0x10, 8), BLK);
    MP_CHECK_EQ_U64(le(p + 0x28, 8), BLK);
    MP_CHECK_EQ_U64(le(p + 0x60, 8), BLK);
    const uint64_t outer_size = le(p + 0x18, 8), sb_at = le(p + 0x20, 8), cnt_at = le(p + 0x58, 8),
                   inner_blocks = le(p + 0x90, 4), mount = le(p + 0xA0, 8), naps_len = le(p + 0xA8, 8);
    MP_CHECK_EQ_U64(cnt_at, BLK + outer_size);
    MP_CHECK(sb_at % BLK == 0 && sb_at + BLK <= cnt_at && cnt_at < size);
    MP_CHECK(mount % BLK == 0 && inner_blocks > 0 && naps_len > 0);
    if (sb_at + 2 * BLK > size || cnt_at + 0x1000 > size || BLK + inner_blocks * BLK + naps_len > size) {
        free(p);
        game_free(&g);
        return;
    }
    // the outer superblock: mode 0x0D, the marker
    const uint8_t *sb = p + sb_at;
    MP_CHECK_EQ_U64(le(sb + 0x1C, 2), 0x0D);
    MP_CHECK(memcmp(sb + 0x370, MP_PKG_MARKER, 16) == 0);
    uint8_t d[32];
    mp_sha3_256(sb, BLK, d);
    MP_CHECK(memcmp(p + 0x30, d, 32) == 0);   // the game digest
    // the CNT
    MP_CHECK(memcmp(p + cnt_at, "\x7F" "CNT", 4) == 0);
    MP_CHECK(memcmp(p + cnt_at + 0x4A0, MP_PKG_MARKER, 16) == 0);
    // the layout map, right after the stored image
    const uint8_t *naps = p + BLK + inner_blocks * BLK;
    mp_err ne = {{0}};
    MP_CHECK(mp_pkg_naps_check(naps, (size_t)naps_len, &ne) == 0);
    if (ne.msg[0]) MP_FAIL_("map: %s", ne.msg);
    mp_sha3_256(naps, (size_t)naps_len, d);
    MP_CHECK(memcmp(p + 0xB0, d, 32) == 0);
    // pfs_image.dat's inode (the inode table follows the superblock; inode 3): the stored image's
    // length, then the mount
    const uint8_t *img = sb + BLK + 3 * 0x2C8;
    MP_CHECK_EQ_U64(le(img + 0x08, 8), inner_blocks * BLK);
    MP_CHECK_EQ_U64(le(img + 0x10, 8), mount);
    // the SI follows the CNT (its offset at CNT+0x428, big-endian), a ZIP that ends the package
    uint64_t si_at = 0;
    for (int i = 0; i < 8; i++) si_at = si_at << 8 | p[cnt_at + 0x428 + i];
    MP_CHECK(si_at > cnt_at && si_at % BLK == 0 && si_at + 22 <= size);
    if (si_at + 22 <= size) {
        MP_CHECK(memcmp(p + si_at, "PK\x03\x04", 4) == 0);
        MP_CHECK(memcmp(p + size - 22, "PK\x05\x06", 4) == 0);
    }
    // every outer block's SHA3 as the CNT's image digests carry them (entry 0x040A: each byte-reversed,
    // in block order), and the CRC-32C table of everything before the SI as the SI stores it
    const uint64_t blocks = outer_size / BLK;
    MP_CHECK(blocks > 16 * 16);
    uint8_t *digs = malloc((size_t)blocks * 32), *crc = NULL;
    size_t crc_len = 0;
    if (digs) {
        for (uint64_t i = 0; i < blocks; i++) {
            mp_sha3_256(p + BLK + i * BLK, BLK, d);
            for (int k = 0; k < 32; k++) digs[32 * i + (size_t)k] = d[31 - k];
        }
        MP_CHECK(contains(p + cnt_at, (size_t)(si_at - cnt_at), digs, (size_t)blocks * 32));
    }
    MP_CHECK(si_at <= size && mp_pkg_chunk_crc(p, (size_t)si_at, &crc, &crc_len) == 0);
    MP_CHECK_EQ_U64(crc_len, 4 * (si_at / BLK));
    if (crc) MP_CHECK(contains(p + si_at, (size_t)(size - si_at), crc, crc_len));
    free(digs);
    free(crc);
    free(p);
    mp_remove_file(dst);
    game_free(&g);
}

MP_TEST(pkg_edges) {
    static const mp_kenc_level L[4] = {MP_KENC_STORED, MP_KENC_FAST, MP_KENC_BALANCED, MP_KENC_SMALLEST};
    static const uint64_t SIZES[6] = {0, 1, 128 * 1024, 256 * 1024, 256 * 1024 + 1, 3 * 1024 * 1024 + 7};
    game g = {0};
    base_game(&g);
    for (int i = 0; i < 6; i++) {
        char path[64];
        snprintf(path, sizeof path, "edge/size%d.bin", i);
        gfile *x = add(&g, path, SIZES[i], i % 2);
        text(x->data, (size_t)SIZES[i], (unsigned)i);
    }
    memset(add(&g, "edge/zeros.bin", 2 * 1024 * 1024, 0)->data, 0, 2 * 1024 * 1024);
    seeded(add(&g, "edge/noise.bin", 600 * 1024, 0)->data, 600 * 1024, 9);
    add(&g, "zz/last.bin", 0, 0);   // the last file in afid order, empty: no block of its own
    uint8_t *alt = add(&g, "edge/alternating.bin", 700 * 1024, 0)->data;
    alternating(alt, 700 * 1024);
    // Its blocks take the two-byte excess framing: both halves LZ, the byte after the even half's
    // 8-byte seed and the odd half's first byte 0x80 | 0x20..0x3F. (The raw fallback past 512 length
    // escapes cannot be reached: an escape takes a run of 258 bytes or a match of 272, so a 128 KiB
    // half holds at most 508.)
    {
        mp_kenc *k = mp_kenc_new();
        uint8_t *out = malloc(MP_KENC_OUT_MAX);
        MP_CHECK(k && out);
        for (int l = 1; l < 4 && k && out; l++) {
            mp_kenc_info info;
            size_t n = 0;
            mp_err ke = {{0}};
            MP_CHECK(mp_kenc_block(k, L[l], alt + 256 * 1024, 256 * 1024, out, &n, &info, &ke) == 0);
            MP_CHECK(info.halves == 2 && info.h[0].lz && info.h[1].lz);
            if (info.h[0].lz) MP_CHECK((out[8] & 0x80) && (out[8] & 0x7F) > 0x1F);
            if (info.h[1].lz) MP_CHECK((out[info.h[0].len] & 0x80) && (out[info.h[0].len] & 0x7F) > 0x1F);
        }
        mp_kenc_free(k);
        free(out);
    }
    for (int l = 0; l < 4; l++) {
        char dst[256];
        snprintf(dst, sizeof dst, TMP "/edges-%d.pkg", l);
        mp_remove_file(dst);
        mp_pkg_opts o;
        opts_of(&o, L[l], 8);
        mp_err e = {{0}};
        if (write_game(dst, &g, &o, NULL, &e) != 0) {
            MP_FAIL_("level %d: %s", l, e.msg);
            continue;
        }
        check_reads(dst, &g, L[l] != MP_KENC_STORED);
        mp_remove_file(dst);
    }
    game_free(&g);
}

MP_TEST(pkg_many_small_files) {
    game g = {0};
    base_game(&g);
    for (int i = 0; i < 3000; i++) {
        char path[64];
        snprintf(path, sizeof path, "small/d%02d/f%04d.bin", i % 37, i);
        size_t n = 1 + (size_t)((i * 7919u) % 300);
        gfile *x = add(&g, path, n, i % 3 == 0);
        text(x->data, n, (unsigned)i);
    }
    const char *dst = TMP "/small.pkg";
    mp_remove_file(dst);
    mp_pkg_opts o;
    opts_of(&o, MP_KENC_FAST, 8);
    mp_err e = {{0}};
    if (write_game(dst, &g, &o, NULL, &e) != 0) {
        MP_FAIL_("write: %s", e.msg);
    } else {
        check_reads(dst, &g, 1);
        uint64_t size = 0;
        uint8_t *p = slurp(dst, &size);
        if (p && size > 0x100) {
            const uint64_t inner_blocks = le(p + 0x90, 4), naps_len = le(p + 0xA8, 8);
            mp_err ne = {{0}};
            if (BLK + inner_blocks * BLK + naps_len <= size)
                MP_CHECK(mp_pkg_naps_check(p + BLK + inner_blocks * BLK, (size_t)naps_len, &ne) == 0);
            if (ne.msg[0]) MP_FAIL_("map: %s", ne.msg);
        }
        free(p);
    }
    mp_remove_file(dst);

    // 240 empty files in a row, all in one ublock: each its own block of zeros, so the group of 8
    // ublocks holding them spans more than the 255 records a u2c delta holds. The layout map refuses
    // them, and the writer says so at open, before a byte is written: "too_big", the writer given back
    // stopped for its code.
    for (int i = 0; i < 240; i++) {
        char path[64];
        snprintf(path, sizeof path, "small/empty/e%03d.bin", i);
        add(&g, path, 0, i % 2);
    }
    mp_pkg_file *pf = calloc(g.n, sizeof *pf);
    MP_CHECK(pf != NULL);
    if (pf) {
        for (size_t i = 0; i < g.n; i++)
            pf[i] = (mp_pkg_file){g.f[i].path, g.f[i].size, 0, g.f[i].module, g.f[i].whole ? g.f[i].data : NULL};
        mp_pkg_out *w = NULL;
        memset(&e, 0, sizeof e);
        MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == -1 && w);
        MP_CHECK_CONTAINS(e.msg, "layout map would refuse this game");
        MP_CHECK_STR(mp_pkg_out_code(w), "too_big");
        MP_CHECK(mp_pkg_out_next(w) == (size_t)-1);
        MP_CHECK(mp_pkg_out_write(w, "x", 1, &e) == -1);
        MP_CHECK(mp_pkg_out_finish(w, &e) == -1);
        MP_CHECK(!exists(dst));
        mp_pkg_out_close(w);
        free(pf);
    }
    game_free(&g);
}

static int any_plan(void *ctx, const mp_naps_plan *plan, mp_err *e) {
    (void)ctx;
    (void)plan;
    (void)e;
    return 0;
}

// PlayGo maps each file by where its blocks are stored (stream.rs mount_files), not by its place in
// the mount: the package's tables are those built from the stored extents its layout map gives, and
// not those of the logical offsets.
MP_TEST(pkg_playgo_extents) {
    game g = {0};
    base_game(&g);
    for (int i = 0; i < 6; i++) {
        char path[64];
        snprintf(path, sizeof path, "data/part%d.txt", i);
        gfile *x = add(&g, path, 400000 + 70000 * (uint64_t)i, 0);
        text(x->data, (size_t)x->size, 20 + (unsigned)i);
    }
    const char *dst = TMP "/playgo.pkg";
    mp_remove_file(dst);
    mp_pkg_opts o;
    opts_of(&o, MP_KENC_FAST, 4);
    o.chunks = 4;
    mp_err e = {{0}};
    if (write_game(dst, &g, &o, NULL, &e) != 0) {
        MP_FAIL_("write: %s", e.msg);
        game_free(&g);
        return;
    }
    uint64_t size = 0;
    uint8_t *p = slurp(dst, &size);
    // the plan again (every date 0), and the blocks the map gives
    mp_pkg_in_file in[64];
    const char *paths[64];
    size_t ni = 0;
    for (size_t i = 0; i < g.n && ni < 64; i++) {
        int role = mp_pkg_cnt_role(g.f[i].path);
        if (role == MP_PKG_IMAGE || role == MP_PKG_BOTH)
            in[ni++] = (mp_pkg_in_file){g.f[i].path, g.f[i].size, 0, g.f[i].module};
    }
    mp_pkg_inner *pl = NULL;
    mp_naps_plan np;
    memset(&np, 0, sizeof np);
    MP_CHECK(p && mp_pkg_inner_plan(in, ni, 0, &pl, &e) == 0);
    const uint64_t inner_blocks = p ? le(p + 0x90, 4) : 0, naps_len = p ? le(p + 0xA8, 8) : 0,
                   cnt_at = p ? le(p + 0x58, 8) : 0;
    MP_CHECK(p && BLK + inner_blocks * BLK + naps_len <= size &&
             mp_naps_plan_of(p + BLK + inner_blocks * BLK, (size_t)naps_len, inner_blocks * BLK, any_plan, NULL, &np,
                             &e) == 0);
    uint64_t at[64], len[64], lat[64], llen[64];
    for (size_t a = 0; pl && np.b && a < ni; a++) {
        const mp_pkg_placed *f = mp_pkg_inner_file(pl, mp_pkg_inner_by_afid(pl, a));
        paths[a] = in[mp_pkg_inner_by_afid(pl, a)].path;
        uint64_t lo = UINT64_MAX, hi = 0;
        for (size_t k = 0; k < np.n; k++)
            if (np.b[k].off >= f->logical && np.b[k].off < f->logical + f->span) {
                if (np.b[k].coff < lo) lo = np.b[k].coff;
                if (np.b[k].coff + np.b[k].clen > hi) hi = np.b[k].coff + np.b[k].clen;
            }
        MP_CHECK(f->span == 0 || lo != UINT64_MAX);
        at[a] = BLK + (lo == UINT64_MAX ? 0 : lo);
        len[a] = hi > lo && lo != UINT64_MAX ? hi - lo : 0;
        lat[a] = BLK + f->logical;
        llen[a] = mp_pkg_inner_file_size(pl, mp_pkg_inner_by_afid(pl, a));
    }
    mp_pkg_playgo want, logical;
    memset(&want, 0, sizeof want);
    memset(&logical, 0, sizeof logical);
    if (pl && np.b) {
        MP_CHECK(mp_pkg_playgo_build(CID, paths, at, len, ni, cnt_at, 4, NULL, 0, NULL, 0, (const uint8_t *)PARAM,
                                     sizeof PARAM - 1, &want, &e) == 0);
        MP_CHECK(mp_pkg_playgo_build(CID, paths, lat, llen, ni, cnt_at, 4, NULL, 0, NULL, 0, (const uint8_t *)PARAM,
                                     sizeof PARAM - 1, &logical, &e) == 0);
    }
    // what the package carries
    mp_source *s = NULL;
    if (want.chunk_dat && mp_source_open(dst, &s, &e) == 0) {
        static const char *const NAME[2] = {"sce_sys/playgo-chunk.dat", "sce_sys/playgo-ficm.dat"};
        const uint8_t *wb[2] = {want.chunk_dat, want.ficm}, *lb[2] = {logical.chunk_dat, logical.ficm};
        const size_t wl[2] = {want.chunk_dat_len, want.ficm_len}, ll[2] = {logical.chunk_dat_len, logical.ficm_len};
        int differs = 0;
        for (int t = 0; t < 2; t++) {
            long k = mp_source_find(s, NAME[t]);
            MP_CHECK(k >= 0);
            if (k < 0) continue;
            const mp_entry *en = mp_source_entry(s, (size_t)k);
            uint8_t *b = malloc(en->size ? (size_t)en->size : 1);
            MP_CHECK(b && mp_source_read(s, (size_t)k, 0, b, (size_t)en->size, &e) == 0);
            MP_CHECK(b && en->size == wl[t] && memcmp(b, wb[t], wl[t]) == 0);
            differs |= en->size != ll[t] || (b && memcmp(b, lb[t], ll[t]) != 0);
            free(b);
        }
        MP_CHECK(differs);
        mp_source_close(s);
    } else {
        MP_FAIL_("no tables to compare: %s", e.msg);
    }
    mp_pkg_playgo_free(&want);
    mp_pkg_playgo_free(&logical);
    mp_naps_plan_free(&np);
    mp_pkg_inner_free(pl);
    free(p);
    mp_remove_file(dst);
    game_free(&g);
}

MP_TEST(pkg_deterministic) {
    game g = {0};
    base_game(&g);
    alternating(add(&g, "data/alt.bin", 400 * 1024, 0)->data, 400 * 1024);
    static const unsigned T[3] = {1, 16, 16};
    uint8_t *bytes[3] = {NULL, NULL, NULL};
    uint64_t sizes[3] = {0, 0, 0};
    for (int r = 0; r < 3; r++) {
        char dst[256];
        snprintf(dst, sizeof dst, TMP "/det-%d.pkg", r);
        mp_remove_file(dst);
        mp_pkg_opts o;
        opts_of(&o, MP_KENC_BALANCED, T[r]);
        mp_err e = {{0}};
        if (write_game(dst, &g, &o, NULL, &e) != 0) {
            MP_FAIL_("run %d: %s", r, e.msg);
            continue;
        }
        bytes[r] = slurp(dst, &sizes[r]);
        mp_remove_file(dst);
    }
    MP_CHECK(bytes[0] && bytes[1] && bytes[2]);
    if (bytes[0] && bytes[1] && bytes[2]) {
        MP_CHECK_EQ_U64(sizes[0], sizes[1]);
        MP_CHECK_EQ_U64(sizes[1], sizes[2]);
        MP_CHECK(sizes[0] == sizes[1] && memcmp(bytes[0], bytes[1], (size_t)sizes[0]) == 0);
        MP_CHECK(sizes[1] == sizes[2] && memcmp(bytes[1], bytes[2], (size_t)sizes[1]) == 0);
    }
    for (int r = 0; r < 3; r++) free(bytes[r]);
    game_free(&g);
}

// What before_read_back changes in the package, which is written at the stored level: every block raw
// and stored where it is in the mount, so pfs_image.dat (from 0x10000) is the mount byte for byte.
//   T_BYTE    flips a byte of keystone's (the first file, at mount 0)
//   T_SIZE    the inode's size at mount offset `at` (8 bytes, equal to `size`) one less
//   T_RENAME  the one name `from` in the inner metadata becomes `to` (as long)
enum { T_BYTE, T_SIZE, T_RENAME };
typedef struct {
    int mode;
    uint64_t at, size;
    const char *from, *to;
    int done;
} tamper;

static void tamper_hook(void *ctx, const char *dst) {
    tamper *t = ctx;
    uint64_t size = 0;
    uint8_t *p = slurp(dst, &size), patch[64];
    size_t n = 0;
    uint64_t at = 0;
    if (!p || size < 2 * BLK) {
        free(p);
        return;
    }
    const uint64_t image_end = BLK + le(p + 0x90, 4) * BLK;
    if (t->mode == T_BYTE) {
        at = BLK + 10;
        patch[0] = p[at] ^ 0x5A;
        n = 1;
    } else if (t->mode == T_SIZE) {
        at = BLK + t->at;
        if (at + 8 <= image_end && le(p + at, 8) == t->size) {
            for (int k = 0; k < 8; k++) patch[k] = (uint8_t)((t->size - 1) >> (8 * k));
            n = 8;
        }
    } else {
        size_t len = strlen(t->from), hits = 0;
        for (uint64_t i = BLK; i + len <= image_end; i++)
            if (p[i] == (uint8_t)t->from[0] && memcmp(p + i, t->from, len) == 0) {
                hits++;
                at = i;
            }
        if (hits == 1 && strlen(t->to) == len && len <= sizeof patch) {
            memcpy(patch, t->to, len);
            n = len;
        }
    }
    free(p);
    mp_wfile *w = NULL;
    if (!n || mp_wfile_reopen(dst, &w, NULL) != 0) return;
    if (mp_wfile_pwrite(w, patch, n, at, NULL) == 0) t->done = 1;
    mp_wfile_close(w, NULL);
}

// Where the inner image's inode of g's file `path` keeps its size, in the mount (the plan again, every
// date 0: the inode table follows the metadata's superblock block, 390 inodes of 0xA8 to 64 KiB).
static uint64_t inode_size_at(const game *g, const char *path) {
    mp_pkg_in_file in[64];
    size_t ni = 0, want = (size_t)-1;
    for (size_t i = 0; i < g->n && ni < 64; i++) {
        int role = mp_pkg_cnt_role(g->f[i].path);
        if (role != MP_PKG_IMAGE && role != MP_PKG_BOTH) continue;
        if (!strcmp(g->f[i].path, path)) want = ni;
        in[ni++] = (mp_pkg_in_file){g->f[i].path, g->f[i].size, 0, g->f[i].module};
    }
    mp_pkg_inner *pl = NULL;
    uint64_t at = 0;
    if (want != (size_t)-1 && mp_pkg_inner_plan(in, ni, 0, &pl, NULL) == 0) {
        uint64_t ino = mp_pkg_inner_file(pl, want)->inode;
        at = mp_pkg_inner_meta_base(pl) + BLK + ino / 390 * BLK + ino % 390 * 0xA8 + 8;
    }
    mp_pkg_inner_free(pl);
    return at;
}

// The read-back is the last check before a package counts: each way a package can come back other
// than what went in is verify_failed, and nothing is left at dst. The package's bytes are changed in
// place between the writing and the read-back (before_read_back): a file's bytes, an inode's size, a
// name in the inner metadata so that the reader gives a file that did not go in, and one so that a
// file that went in is not given (renamed to sce_sys/icon0.dds, empty, which the reader may add).
MP_TEST(pkg_verify_failed) {
    game g = {0};
    base_game(&g);
    add(&g, "sce_sys/icon0.ddx", 0, 0);   // an empty file, named as long as icon0.dds
    tamper cases[4] = {
        {T_BYTE, 0, 0, NULL, NULL, 0},
        {T_SIZE, inode_size_at(&g, "data/text.txt"), 1500000, NULL, NULL, 0},
        {T_RENAME, 0, 0, "empty.bin", "empty.biz", 0},
        {T_RENAME, 0, 0, "icon0.ddx", "icon0.dds", 0},
    };
    static const char *const WHY[4] = {"sce_sys/keystone comes back different",
                                       "data/text.txt comes back another size",
                                       "it has data/empty.biz, which did not go in",
                                       "sce_sys/icon0.ddx is not in it"};
    MP_CHECK(cases[1].at != 0);
    for (int c = 0; c < 4; c++) {
        const char *dst = TMP "/corrupt.pkg";
        mp_remove_file(dst);
        mp_pkg_opts o;
        opts_of(&o, MP_KENC_STORED, 2);
        o.before_read_back = tamper_hook;
        o.hook_ctx = &cases[c];
        mp_err e = {{0}};
        const char *code = NULL;
        MP_CHECK(write_game(dst, &g, &o, &code, &e) == -1);
        if (!cases[c].done) MP_FAIL_("case %d: the package was not changed", c);
        MP_CHECK_STR(code, "verify_failed");
        MP_CHECK_CONTAINS(e.msg, WHY[c]);
        MP_CHECK(!exists(dst));
    }
    // and untouched, the same game reads back
    const char *dst = TMP "/untouched.pkg";
    mp_remove_file(dst);
    mp_pkg_opts o;
    opts_of(&o, MP_KENC_STORED, 2);
    mp_err e = {{0}};
    MP_CHECK(write_game(dst, &g, &o, NULL, &e) == 0);
    mp_remove_file(dst);
    game_free(&g);
}

MP_TEST(pkg_cancel) {
    game g = {0};
    base_game(&g);
    seeded(add(&g, "data/big.bin", 4 * 1024 * 1024, 0)->data, 4 * 1024 * 1024, 11);
    const char *dst = TMP "/cancel.pkg";
    mp_remove_file(dst);
    mp_pkg_opts o;
    opts_of(&o, MP_KENC_FAST, 2);
    cancel_ctx c = {0, 6};
    o.cancelled = cancel_cb;
    o.cancel_ctx = &c;
    mp_err e = {{0}};
    const char *code = NULL;
    MP_CHECK(write_game(dst, &g, &o, &code, &e) == -1);
    MP_CHECK_STR(code, "cancelled");
    MP_CHECK_CONTAINS(e.msg, "cancelled");
    MP_CHECK(!exists(dst));
    // and in the read-back: armed once the package is written
    c = (cancel_ctx){0, UINT32_MAX};
    o.before_read_back = arm_cancel;
    o.hook_ctx = &c;
    memset(&e, 0, sizeof e);
    MP_CHECK(write_game(dst, &g, &o, &code, &e) == -1);
    MP_CHECK(c.stop_after != UINT32_MAX);
    MP_CHECK_STR(code, "cancelled");
    MP_CHECK_CONTAINS(e.msg, "cancelled");
    MP_CHECK(!exists(dst));
    game_free(&g);
}

MP_TEST(pkg_refusals) {
    game g = {0};
    base_game(&g);
    mp_pkg_file *pf = calloc(g.n, sizeof *pf);
    if (!pf) return;
    for (size_t i = 0; i < g.n; i++)
        pf[i] = (mp_pkg_file){g.f[i].path, g.f[i].size, 0, g.f[i].module, g.f[i].whole ? g.f[i].data : NULL};
    const char *dst = TMP "/refused.pkg";
    mp_remove_file(dst);
    mp_pkg_opts o;
    mp_err e = {{0}};
    mp_pkg_out *w = NULL;
    // an output that exists
    MP_CHECK(mp_write_file(dst, "x", 1, &e) == 0);
    opts_of(&o, MP_KENC_FAST, 1);
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == -1 && !w);
    MP_CHECK_CONTAINS(e.msg, "exists");
    mp_remove_file(dst);
    // a CNT file not given whole
    pf[2].bytes = NULL;   // sce_sys/license.dat
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == -1 && !w);
    MP_CHECK_CONTAINS(e.msg, "sce_sys/license.dat");
    pf[2].bytes = g.f[2].data;
    // no param.json
    MP_CHECK(mp_pkg_out_open(dst, pf + 1, g.n - 1, &o, &w, &e) == -1 && !w);
    MP_CHECK_CONTAINS(e.msg, "param.json");
    // no chunks, a bad content ID, a bad passcode
    o.chunks = 0;
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == -1 && !w);
    opts_of(&o, MP_KENC_FAST, 1);
    o.content_id = "UP0000-PPSA01234_00-COPPERVALE00000";
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == -1 && !w);
    opts_of(&o, MP_KENC_FAST, 1);
    o.passcode = "short";
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == -1 && !w);
    MP_CHECK(!exists(dst));
    // a file shorter or longer than planned
    opts_of(&o, MP_KENC_FAST, 1);
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == 0 && w);
    if (w) {
        size_t i = mp_pkg_out_next(w);
        MP_CHECK(i < g.n);
        if (i < g.n) {
            MP_CHECK(mp_pkg_out_write(w, g.f[i].data, (size_t)g.f[i].size - 1, &e) == 0);
            MP_CHECK(mp_pkg_out_file_end(w, NULL, &e) == -1);
            MP_CHECK_CONTAINS(e.msg, "shorter");
        }
        mp_pkg_out_close(w);
        w = NULL;
    }
    MP_CHECK(!exists(dst));
    MP_CHECK(mp_pkg_out_open(dst, pf, g.n, &o, &w, &e) == 0 && w);
    if (w) {
        size_t i = mp_pkg_out_next(w);
        if (i < g.n) {
            MP_CHECK(mp_pkg_out_write(w, g.f[i].data, (size_t)g.f[i].size, &e) == 0);
            MP_CHECK(mp_pkg_out_write(w, "x", 1, &e) == -1);
            MP_CHECK_CONTAINS(e.msg, "longer");
        }
        MP_CHECK(mp_pkg_out_finish(w, &e) == -1);
        mp_pkg_out_close(w);
    }
    MP_CHECK(!exists(dst));
    free(pf);
    game_free(&g);
}

int main(void) {
    mp_err e = {{0}};
    mp_make_dirs(TMP, &e);
    MP_RUN(pkg_round_trip);
    MP_RUN(pkg_layout_checks);
    MP_RUN(pkg_edges);
    MP_RUN(pkg_many_small_files);
    MP_RUN(pkg_playgo_extents);
    MP_RUN(pkg_deterministic);
    MP_RUN(pkg_verify_failed);
    MP_RUN(pkg_cancel);
    MP_RUN(pkg_refusals);
    MP_TEST_MAIN_END();
}
