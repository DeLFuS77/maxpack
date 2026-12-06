// SPDX-License-Identifier: GPL-3.0-or-later
// The layout map of a PS5 package (mp_pkg_naps.c): the engine's reader (mp_naps.c) reads what it
// writes as native-span-v1 and its mount gives every file back, over blocks the real encoder made
// raw, LZ, and raw in one half and LZ in the other; the 16-record window rule at the edges
// ps5upload v13.1.8 closed (the terminator at 16k+15 and at 16k, a jump's anchor at 16k+15), read in
// the engine's numbering (bit 18, RUN; bit 19 on the final STD); fidx, u2c and the length; the
// refusals; and what the check catches.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken_image.rs at 0341b87.
// naps_against_rust, the sweeps of naps_window_edges and the damage of naps_check_catches come from
// its tests: records_and_tables_follow_the_decoded_format (the Web Browser's record bytes),
// a_compressed_image_walks_back_to_its_blocks, the_layout_length_is_known_before_the_layout,
// a_jump_never_takes_a_windows_last_record, the_terminator_never_ends_or_opens_a_window,
// random_jumps_and_holes_pass_every_check (without its holes: mp_pkg_naps_build lists no sparse
// stretch), the_descriptor_check_refuses_each_broken_section, a_truncated_descriptor_is_an_error and
// damaged_descriptors_never_panic. Their blocks are stored here as the encoder stores them (a block
// over 128 KiB has two halves; an LZ half saves 2% and is 13 bytes or more), which upstream's
// hand-made ones need not be. The Web Browser's vector keeps its mount (0x6c98) for the byte check;
// the engine's reader mounts the same geometry with real bytes and the mount at 0x6ca0, a multiple
// of 16 (web_browser_mounts says why).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_fpkg.h"
#include "mp_kraken_enc.h"
#include "mp_pkg_inner.h"
#include "mp_pkg_naps.h"
#include "mp_platform.h"
#include "mp_test.h"

#define UB 0x40000ull
#define BLK 0x10000ull
#define HALF ((uint64_t)MP_KENC_HALF)
#define TIB (1ull << 40)
#define NATIVE "native-span-v1"

static uint64_t up(uint64_t v, uint64_t a) { return (v + a - 1) / a * a; }

static uint64_t le(const uint8_t *p, int n) {
    uint64_t v = 0;
    for (int i = n - 1; i >= 0; i--) v = v << 8 | p[i];
    return v;
}

// ---- blocks by hand ----

static uint64_t stored_len(const mp_pkg_block *b) {
    return b->enc.h[0].len + (b->enc.halves == 2 ? b->enc.h[1].len : 0);
}

// A block of len bytes at logical, stored at at: each half raw (its own length) or LZ (the length
// given).
static mp_pkg_block blk(uint64_t logical, uint32_t len, uint64_t at, int even_lz, uint32_t even_len, int odd_lz,
                        uint32_t odd_len) {
    mp_pkg_block b;
    memset(&b, 0, sizeof b);
    b.logical = logical;
    b.len = len;
    b.stored_at = at;
    b.enc.halves = len > HALF ? 2 : 1;
    b.enc.h[0].lz = (uint8_t)even_lz;
    b.enc.h[0].len = even_lz ? even_len : (uint32_t)(len < HALF ? len : HALF);
    if (b.enc.halves == 2) {
        b.enc.h[1].lz = (uint8_t)odd_lz;
        b.enc.h[1].len = odd_lz ? odd_len : (uint32_t)(len - HALF);
    }
    return b;
}
static mp_pkg_block raw(uint64_t logical, uint32_t len, uint64_t at) { return blk(logical, len, at, 0, 0, 0, 0); }
// upstream's tests' compressed 256 KiB block: both halves LZ, 0x100 bytes each.
static mp_pkg_block lz(uint64_t logical, uint32_t len, uint64_t at) { return blk(logical, len, at, 1, 0x100, 1, 0x100); }

static uint64_t image_len_of(const mp_pkg_block *b, size_t n) {
    uint64_t end = 0;
    for (size_t i = 0; i < n; i++)
        if (b[i].stored_at + stored_len(&b[i]) > end) end = b[i].stored_at + stored_len(&b[i]);
    end = up(end, BLK);
    return end ? end : BLK;
}

// mp_pkg_naps_build over blocks stored where they say, the image padded to 64 KiB.
static int build(const mp_pkg_block *b, size_t n, const uint64_t *starts, size_t ns, uint64_t data_end, uint64_t meta_base,
                 uint64_t mount, uint8_t **map, size_t *len, mp_err *e) {
    return mp_pkg_naps_build(b, n, starts, ns, data_end, meta_base, mount, image_len_of(b, n), map, len, e);
}

// ---- the map as the engine reads it ----

typedef struct {
    uint64_t files, ublocks, outer, shuffle, records, groups;
    size_t fidx_at, u2c_at;
    size_t cbi_at;   // the engine's record array, align8(u2c end); ps5upload's records start 3 bytes on
} view;

static view view_of(const uint8_t *m) {
    view v;
    uint64_t w0 = le(m, 8), w1 = le(m + 8, 8);
    v.files = (w0 & 0xFFFFFF) + 1;
    v.shuffle = (w0 >> 28) & 0xF;
    v.ublocks = (w0 >> 32) & 0xFFFFFF;
    v.outer = w1 & 0xFFFFFF;
    v.records = ((w1 >> 24) & 0xFFFFFF) + 2;
    v.groups = v.ublocks / 8 + 1;
    v.fidx_at = (size_t)(16 + (v.outer + v.shuffle) * 8);
    v.u2c_at = (size_t)(v.fidx_at + v.files * 6);
    v.cbi_at = (size_t)up(v.u2c_at + v.groups * 10, 8);
    return v;
}

// Record k in the engine's numbering (mp_naps.c parse): bit 18 RUN, bit 19 the final STD's mark.
static int run_at(const uint8_t *m, const view *v, uint64_t k) { return (int)((le(m + v->cbi_at + k * 9, 8) >> 18) & 1); }
static int final_at(const uint8_t *m, const view *v, uint64_t k) { return (int)((le(m + v->cbi_at + k * 9, 8) >> 19) & 1); }

// ps5upload's record k (kraken_image.rs layout_entries): byte b of it.
static uint8_t *rec_byte(uint8_t *m, const view *v, uint64_t k, unsigned b) { return m + v->cbi_at + 3 + k * 9 + b; }

// The window rule in the engine's numbering (research-kraken-start.md §3, §4.3): every record 16k
// is a RUN, no two RUNs follow each other, the final STD (bit 19) is not at 16k; and ps5upload's own
// placement of the terminator (the last RUN): neither 16k+15 nor 16k, so 2 to 14 within its window.
static int windows_hold(const uint8_t *m, const char *what) {
    view v = view_of(m);
    for (uint64_t k = 0; k < v.records; k++) {
        int run = run_at(m, &v, k);
        if (k % 16 == 0 && !run) {
            MP_FAIL_("%s: record %" PRIu64 " opens a window but is no RUN", what, k);
            return 0;
        }
        if (k > 0 && run && run_at(m, &v, k - 1)) {
            MP_FAIL_("%s: RUNs at records %" PRIu64 " and %" PRIu64, what, k - 1, k);
            return 0;
        }
    }
    uint64_t last = v.records - 1, term = v.records - 2;
    if (run_at(m, &v, last) || !final_at(m, &v, last) || last % 16 == 0) {
        MP_FAIL_("%s: the last record (%" PRIu64 ") is not a final STD off a window's start", what, last);
        return 0;
    }
    for (uint64_t k = 0; k < last; k++)
        if (final_at(m, &v, k) && !run_at(m, &v, k)) {
            MP_FAIL_("%s: record %" PRIu64 " is a final STD before the last", what, k);
            return 0;
        }
    if (!run_at(m, &v, term) || term % 16 < 2 || term % 16 > 14) {
        MP_FAIL_("%s: the terminator is at record %" PRIu64 " (%" PRIu64 " in its window)", what, term, term % 16);
        return 0;
    }
    return 1;
}

// u2c: each ublock's first block record (in the engine's numbering, the records that are no RUN),
// and past the mount's end the sentinel. How many entries lie past the mount, or -1.
static long u2c_holds(const uint8_t *m, const mp_pkg_block *b, size_t nb, const char *what) {
    view v = view_of(m);
    uint64_t *recs = malloc((size_t)v.records * sizeof *recs);
    size_t nrec = 0;
    if (!recs) abort();
    for (uint64_t k = 0; k + 1 < v.records; k++)
        if (!run_at(m, &v, k)) recs[nrec++] = k;
    long past = 0;
    if (nrec != nb) {
        MP_FAIL_("%s: %zu block records for %zu blocks", what, nrec, nb);
        past = -1;
    }
    uint64_t sentinel = v.records - 1;
    size_t p = 0;
    for (uint64_t u = 0; past >= 0 && u < v.groups * 8; u++) {
        const uint8_t *grp = m + v.u2c_at + (u / 8) * 10;
        uint64_t got = le(grp, 3) + (u % 8 ? grp[2 + u % 8] : 0);
        while (p < nb && b[p].logical < u * UB) p++;
        uint64_t want = p < nb ? recs[p] : sentinel;
        if (u >= v.ublocks && want != sentinel) {
            MP_FAIL_("%s: ublock %" PRIu64 " past the mount has a block", what, u);
            past = -1;
        } else if (got != want) {
            MP_FAIL_("%s: ublock %" PRIu64 " names record %" PRIu64 ", not %" PRIu64, what, u, got, want);
            past = -1;
        } else if (u >= v.ublocks) {
            past++;
        }
    }
    free(recs);
    return past;
}

// A stand-in for the engine source's probe (mp_source_fpkg.c, which keeps the reading whose mount
// holds a PFS): the native-span-v1 reading, the one this layout is.
static int native_only(void *ctx, const mp_naps_plan *plan, mp_err *e) {
    (void)ctx;
    if (plan->dialect && !strcmp(plan->dialect, NATIVE)) return 0;
    mp_err_set(e, "not the native-span-v1 reading");
    return -1;
}

// The engine's reader gives back blocks b[0..n): each block's place in the mount, where it is
// stored, and its codec. The native-span-v1 reading is compared field by field; another reading the
// reader keeps because it says the same (a raw block's stored length aside) is compared on what its
// mount reads.
static int reader_agrees(const uint8_t *m, size_t len, uint64_t image_len, const mp_pkg_block *b, size_t n,
                         mp_naps_probe probe, const char *dialect, const char *what) {
    mp_naps_plan plan;
    mp_err e = {{0}};
    if (mp_naps_plan_of(m, len, image_len, probe, NULL, &plan, &e) != 0) {
        MP_FAIL_("%s: the engine's reader refuses the map: %s", what, e.msg);
        return 0;
    }
    int ok = 1;
    if (dialect && (!plan.dialect || strcmp(plan.dialect, dialect) != 0)) {
        MP_FAIL_("%s: read as %s, not %s", what, plan.dialect ? plan.dialect : "(none)", dialect);
        ok = 0;
    }
    int strict = plan.dialect && !strcmp(plan.dialect, NATIVE);
    if (plan.n != n) {
        MP_FAIL_("%s: the reader gives %zu blocks, not %zu", what, plan.n, n);
        ok = 0;
    }
    for (size_t i = 0; ok && i < n; i++) {
        const mp_naps_block *r = &plan.b[i];
        const mp_pkg_block *x = &b[i];
        int kr = x->enc.h[0].lz || (x->enc.halves == 2 && x->enc.h[1].lz);
        int same = r->off == x->logical && r->len == x->len && r->coff == x->stored_at && r->kraken == kr && !r->zero &&
                   !r->alias && r->kflags == (kr ? mp_kenc_flags(&x->enc) : 0);
        if (strict || kr)
            same = same && r->clen == stored_len(x) && r->even_len == mp_kenc_first(&x->enc);
        else
            same = same && r->clen >= r->len;
        if (!same) {
            MP_FAIL_("%s: block %zu (at 0x%" PRIx64 ") reads as off 0x%" PRIx64 " len 0x%x stored 0x%" PRIx64
                     "+0x%x even 0x%x kraken %d flags 0x%x",
                     what, i, x->logical, r->off, r->len, r->coff, r->clen, r->even_len, r->kraken, r->kflags);
            ok = 0;
        }
    }
    mp_naps_plan_free(&plan);
    return ok;
}

// The record index the terminator would take, and the jump anchor before block `jump` (if any)
// would take, laid out without 13.1.8's redundant anchors: an anchor at each jump and one opening
// every window.
static uint64_t naive_terminator(const mp_pkg_block *b, size_t n, size_t jump, uint64_t *jump_anchor) {
    uint64_t r = 1, cursor = b[0].stored_at;
    for (size_t i = 0; i < n; i++) {
        int anchored = 0;
        if (b[i].stored_at != cursor) {
            if (i == jump && jump_anchor) *jump_anchor = r;
            r++;
            anchored = 1;
        }
        if (r % 16 == 0 && !anchored) r++;
        r++;
        cursor = b[i].stored_at + stored_len(&b[i]);
    }
    return r;
}

// ---- a game encoded by the real encoder ----

typedef struct {
    const char *path;
    uint64_t size;
    const char *chunks;   // per 128 KiB of the file: N noise, T text, R records
} spec;

static const spec GAME[] = {
    {"sce_sys/keystone", 96, "N"},
    {"data/0empty", 0, ""},   // an empty file before others: a zero block of 16 bytes
    {"data/a1", 1, "T"},
    {"data/b100", 100, "T"},
    {"data/c64k", 0x10000, "R"},
    {"data/d256k", 0x40000, "NN"},            // a block both halves raw: native-span-v1 only reads it
    {"data/e256k1", 0x40001, "TNN"},          // even half LZ, odd raw; then a 1-byte block
    {"data/f1m3", 0x100003, "NTTTNNRRT"},     // even raw, odd LZ; LZ both; raw both; records; 3 bytes
};
#define NGAME (sizeof GAME / sizeof GAME[0])

static const char *const WORDS[] = {"copper", "vale", "lantern", "river", "stone", "the", "of", "and",
                                    "a", "quiet", "harbour", "north", "wind", "over", "fields", "light"};

static void fill(uint8_t *p, size_t n, char kind, uint32_t seed) {
    if (kind == 'N') {
        uint32_t x = seed * 2654435761u + 1u;
        for (size_t i = 0; i < n; i++) {
            x ^= x << 13;
            x ^= x >> 17;
            x ^= x << 5;
            p[i] = (uint8_t)(x >> 24);
        }
    } else if (kind == 'T') {
        uint32_t x = seed + 7u;
        size_t i = 0;
        while (i < n) {
            x = x * 1103515245u + 12345u;
            const char *w = WORDS[(x >> 16) & 15];
            for (size_t k = 0; w[k] && i < n; k++) p[i++] = (uint8_t)w[k];
            if (i < n) p[i++] = ((x >> 8) & 15) == 0 ? '\n' : ' ';
        }
    } else {   // 'R': 32-byte records
        for (size_t i = 0; i < n; i++) {
            uint32_t r = (uint32_t)(i / 32) + seed, k = (uint32_t)(i % 32);
            p[i] = k < 4 ? (uint8_t)(r >> (8 * k)) : k < 8 ? (uint8_t)((r * 7) >> (8 * (k - 4))) : (uint8_t)"Copper Vale PPSA01234 rec"[k - 8 < 25 ? k - 8 : 0];
        }
    }
}

typedef struct {
    int built, ok;
    mp_pkg_in_file in[NGAME];
    uint8_t *data[NGAME];
    mp_pkg_inner *plan;
    uint64_t data_end, meta_base, mount;
    uint8_t *meta;
    size_t meta_len;
    mp_pkg_block *b;
    size_t nb;
    uint8_t *image;
    uint64_t image_len;
    uint64_t starts[NGAME];
    uint8_t *map;
    size_t map_len;
} game;

static game g;

// The bytes of [at, at + len) of the mount.
static void mount_bytes(uint64_t at, size_t len, uint8_t *out) {
    memset(out, 0, len);
    for (size_t i = 0; i < NGAME; i++) {
        const mp_pkg_placed *pl = mp_pkg_inner_file(g.plan, i);
        uint64_t lo = pl->logical, hi = pl->logical + g.in[i].size;
        uint64_t a = at > lo ? at : lo, z = at + len < hi ? at + len : hi;
        if (a < z) memcpy(out + (a - at), g.data[i] + (a - lo), (size_t)(z - a));
    }
    if (at + len > g.meta_base) {
        uint64_t a = at > g.meta_base ? at : g.meta_base;
        memcpy(out + (a - at), g.meta + (a - g.meta_base), (size_t)(at + len - a));
    }
}

static int add_block(mp_kenc *k, uint64_t logical, uint32_t len, uint8_t *src, uint8_t *enc, size_t *cap) {
    mp_err e = {{0}};
    size_t out_len = 0;
    mp_pkg_block *b = &g.b[g.nb];
    memset(b, 0, sizeof *b);
    mount_bytes(logical, len, src);
    if (mp_kenc_block(k, MP_KENC_FAST, src, len, enc, &out_len, &b->enc, &e) != 0) {
        MP_FAIL_("encoding the block at 0x%" PRIx64 ": %s", logical, e.msg);
        return 0;
    }
    uint64_t at = g.nb ? g.b[g.nb - 1].stored_at + stored_len(&g.b[g.nb - 1]) : 0;
    while (at + out_len > *cap) {
        *cap *= 2;
        g.image = realloc(g.image, *cap);
        if (!g.image) abort();
    }
    memcpy(g.image + at, enc, out_len);
    b->logical = logical;
    b->len = len;
    b->stored_at = at;
    g.nb++;
    return 1;
}

// The game of GAME, planned by mp_pkg_inner_plan and cut as kraken_image.rs plan_blocks cuts it:
// each file from its start to the next file's start, then the gap from the data end and the
// metadata from meta_base, in blocks of at most 256 KiB; each block encoded at fast and stored
// back to back.
static int game_ready(void) {
    if (g.built) return g.ok;
    g.built = 1;
    for (size_t i = 0; i < NGAME; i++) {
        g.in[i].path = GAME[i].path;
        g.in[i].size = GAME[i].size;
        g.in[i].mtime = 1700000000;
        g.in[i].module = 0;
        g.data[i] = malloc(GAME[i].size ? (size_t)GAME[i].size : 1);
        if (!g.data[i]) abort();
        for (uint64_t off = 0, c = 0; off < GAME[i].size; off += HALF, c++) {
            size_t n = (size_t)(GAME[i].size - off < HALF ? GAME[i].size - off : HALF);
            fill(g.data[i] + off, n, GAME[i].chunks[c], (uint32_t)(i * 31 + c));
        }
    }
    mp_err e = {{0}};
    if (mp_pkg_inner_plan(g.in, NGAME, 1700000000, &g.plan, &e) != 0) {
        MP_FAIL_("plan: %s", e.msg);
        return 0;
    }
    g.data_end = mp_pkg_inner_data_end(g.plan);
    g.meta_base = mp_pkg_inner_meta_base(g.plan);
    g.mount = mp_pkg_inner_mount(g.plan);
    if (mp_pkg_inner_metadata(g.plan, &g.meta, &g.meta_len, &e) != 0 || g.meta_len != g.mount - g.meta_base) {
        MP_FAIL_("metadata: %s", e.msg);
        return 0;
    }
    size_t maxb = (size_t)(g.mount / 16 + 64), cap = 1 << 20;
    g.b = calloc(maxb, sizeof *g.b);
    g.image = malloc(cap);
    uint8_t *src = malloc(UB), *enc = malloc(MP_KENC_OUT_MAX);
    mp_kenc *k = mp_kenc_new();
    if (!g.b || !g.image || !src || !enc || !k) abort();
    int ok = 1;
    for (size_t afid = 0; ok && afid < NGAME; afid++) {
        const mp_pkg_placed *pl = mp_pkg_inner_file(g.plan, mp_pkg_inner_by_afid(g.plan, afid));
        g.starts[afid] = pl->logical;
        for (uint64_t off = 0; ok && off < pl->span; off += UB)
            ok = add_block(k, pl->logical + off, (uint32_t)(pl->span - off < UB ? pl->span - off : UB), src, enc, &cap);
    }
    for (uint64_t at = g.data_end; ok && at < g.meta_base; at += UB)
        ok = add_block(k, at, (uint32_t)(g.meta_base - at < UB ? g.meta_base - at : UB), src, enc, &cap);
    for (uint64_t at = g.meta_base; ok && at < g.mount; at += UB)
        ok = add_block(k, at, (uint32_t)(g.mount - at < UB ? g.mount - at : UB), src, enc, &cap);
    mp_kenc_free(k);
    free(src);
    free(enc);
    if (!ok) return 0;
    uint64_t end = g.b[g.nb - 1].stored_at + stored_len(&g.b[g.nb - 1]);
    g.image_len = up(end, BLK);
    if (g.image_len > cap) {
        g.image = realloc(g.image, (size_t)g.image_len);
        if (!g.image) abort();
    }
    memset(g.image + end, 0, (size_t)(g.image_len - end));
    if (mp_pkg_naps_build(g.b, g.nb, g.starts, NGAME, g.data_end, g.meta_base, g.mount, g.image_len, &g.map, &g.map_len,
                          &e) != 0) {
        MP_FAIL_("build: %s", e.msg);
        return 0;
    }
    g.ok = 1;
    return 1;
}

static void game_free(void) {
    for (size_t i = 0; i < NGAME; i++) free(g.data[i]);
    mp_pkg_inner_free(g.plan);
    free(g.meta);
    free(g.b);
    free(g.image);
    free(g.map);
    memset(&g, 0, sizeof g);
}

// ---- an image in memory ----

static int mem_read(mp_image *m, void *buf, size_t len, uint64_t off, mp_err *e) {
    (void)e;
    memcpy(buf, (const uint8_t *)m->impl + off, len);
    return 0;
}
static void mem_close(mp_image *m) { (void)m; }

static mp_image *mem_image(const uint8_t *p, uint64_t n) {
    mp_image *m = calloc(1, sizeof *m);
    if (!m) abort();
    m->size = n;
    m->name = mp_strdup("(memory)");
    m->read = mem_read;
    m->close = mem_close;
    m->impl = (void *)p;
    return m;
}

// ---- the tests ----

MP_TEST(naps_reader_agrees) {
    if (!game_ready()) return;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_naps_check(g.map, g.map_len, &e) == 0);
    MP_CHECK_STR(e.msg, "");
    // The encoder gave every kind of block this is meant to cover.
    size_t raw2 = 0, lz_raw = 0, raw_lz = 0, lz2 = 0, lz1 = 0, raw1 = 0, tiny = 0;
    for (size_t i = 0; i < g.nb; i++) {
        const mp_kenc_info *x = &g.b[i].enc;
        if (x->halves == 2) {
            raw2 += !x->h[0].lz && !x->h[1].lz && g.b[i].len == UB;
            lz_raw += x->h[0].lz && !x->h[1].lz;
            raw_lz += !x->h[0].lz && x->h[1].lz;
            lz2 += x->h[0].lz && x->h[1].lz;
        } else {
            lz1 += x->h[0].lz;
            raw1 += !x->h[0].lz;
            tiny += g.b[i].len <= 16;
        }
    }
    MP_CHECK(raw2 >= 2 && lz_raw >= 1 && raw_lz >= 1 && lz2 >= 1 && lz1 >= 1 && raw1 >= 1 && tiny >= 2);
    // Read with no probe: the raw 256 KiB blocks leave native-span-v1 the only reading.
    MP_CHECK(reader_agrees(g.map, g.map_len, g.image_len, g.b, g.nb, NULL, NATIVE, "the game"));
    mp_naps_plan plan;
    if (mp_naps_plan_of(g.map, g.map_len, g.image_len, NULL, NULL, &plan, &e) != 0) return;
    MP_CHECK_EQ_U64(plan.mount_size, g.mount);
    MP_CHECK(plan.kraken);
    mp_image *inner = mem_image(g.image, g.image_len), *mnt = NULL;
    if (mp_naps_mount(inner, &plan, 0, "(the game)", &mnt, &e) != 0) {
        MP_FAIL_("mount: %s", e.msg);
        mp_naps_plan_free(&plan);
        mp_image_close(inner);
        return;
    }
    MP_CHECK_EQ_U64(mnt->size, g.mount);
    // Every file, then the gap and the metadata, as they went in.
    uint8_t *got = malloc((size_t)g.mount), *want = malloc((size_t)g.mount);
    if (!got || !want) abort();
    for (size_t i = 0; i < NGAME; i++) {
        const mp_pkg_placed *pl = mp_pkg_inner_file(g.plan, i);
        if (!g.in[i].size) continue;
        if (mnt->read(mnt, got, (size_t)g.in[i].size, pl->logical, &e) != 0) {
            MP_FAIL_("reading %s: %s", g.in[i].path, e.msg);
            continue;
        }
        if (memcmp(got, g.data[i], (size_t)g.in[i].size) != 0) MP_FAIL_("%s does not read back", g.in[i].path);
    }
    MP_CHECK(mnt->read(mnt, got, (size_t)g.mount, 0, &e) == 0);
    mount_bytes(0, (size_t)g.mount, want);
    MP_CHECK(memcmp(got, want, (size_t)g.mount) == 0);
    MP_CHECK(memcmp(got + g.meta_base, g.meta, g.meta_len) == 0);
    free(got);
    free(want);
    mp_image_close(mnt);
    mp_naps_plan_free(&plan);
    mp_image_close(inner);
}

MP_TEST(naps_fidx_u2c) {
    if (!game_ready()) return;
    const uint8_t *m = g.map;
    view v = view_of(m);
    uint64_t w0 = le(m, 8);
    MP_CHECK_EQ_U64((w0 >> 24) & 3, 2);   // compType 2
    MP_CHECK_EQ_U64((w0 >> 26) & 3, 0);   // keys - 1
    MP_CHECK_EQ_U64(v.shuffle, 0);
    MP_CHECK_EQ_U64(v.ublocks, (g.mount + UB - 1) / UB);
    MP_CHECK_EQ_U64(v.outer, g.image_len / BLK);
    for (size_t i = 16; i < v.fidx_at; i++)
        if (m[i]) {
            MP_FAIL_("an outer digest byte is not zero at %zu", i);
            break;
        }
    // fidx: one entry per afid, then the data end, meta_base, and the mount with 0x40.
    MP_CHECK_EQ_U64(v.files, NGAME + 3);
    for (size_t afid = 0; afid < NGAME; afid++) {
        const mp_pkg_placed *pl = mp_pkg_inner_file(g.plan, mp_pkg_inner_by_afid(g.plan, afid));
        MP_CHECK_EQ_U64(le(m + v.fidx_at + afid * 6, 5), pl->logical);
        MP_CHECK_EQ_U64(m[v.fidx_at + afid * 6 + 5], 0);
    }
    const uint8_t *tail = m + v.fidx_at + NGAME * 6;
    MP_CHECK_EQ_U64(le(tail, 5), g.data_end);
    MP_CHECK_EQ_U64(tail[5], 0);
    MP_CHECK_EQ_U64(le(tail + 6, 5), g.meta_base);
    MP_CHECK_EQ_U64(tail[11], 0);
    MP_CHECK_EQ_U64(le(tail + 12, 5), g.mount);
    MP_CHECK_EQ_U64(tail[17], 0x40);
    MP_CHECK(u2c_holds(m, g.b, g.nb, "the game") >= 1);
    // The 3-byte field before the records, and the length.
    const uint8_t *field = m + v.cbi_at;
    MP_CHECK(field[0] == 0 && field[1] == 0 && field[2] == 4);
    uint64_t u2c_end = v.u2c_at + v.groups * 10;
    MP_CHECK_EQ_U64(g.map_len, up(up(u2c_end, 8) + 3 + 9 * v.records, 8));
    uint64_t bound = mp_pkg_naps_len_bound(NGAME, g.mount, g.image_len, g.nb);
    MP_CHECK(g.map_len <= bound);
    MP_CHECK_EQ_U64(g.map_len, bound);   // back to back, layout_len is exact
}

MP_TEST(naps_window_edges) {
    // The counts and the jumps 13.1.8 is about, checked against the schedule without it.
    static const struct {
        size_t n, jump1, jump2;
        uint64_t terminator_mod, jump_mod;
    } edge[] = {
        {14, 0, 0, 15, 0}, {29, 0, 0, 15, 0},   // the terminator would end a window
        {15, 0, 0, 0, 0},  {30, 0, 0, 0, 0},    // the terminator would open one
        {20, 14, 0, 99, 15},                    // a jump's anchor would end the first window
        {40, 14, 29, 99, 15},                   // and the second
    };
    mp_pkg_block b[200];
    for (size_t c = 0; c < sizeof edge / sizeof edge[0]; c++) {
        size_t n = edge[c].n;
        uint64_t at = 0;
        for (size_t i = 0; i < n; i++) {
            if (i && (i == edge[c].jump1 || i == edge[c].jump2)) at = up(at, BLK) + BLK;
            b[i] = lz(i * UB, (uint32_t)UB, at);
            at += stored_len(&b[i]);
        }
        uint64_t ja = 0, term = naive_terminator(b, n, edge[c].jump1 ? edge[c].jump1 : (size_t)-1, &ja);
        if (edge[c].terminator_mod != 99) MP_CHECK_EQ_U64(term % 16, edge[c].terminator_mod);
        if (edge[c].jump_mod) MP_CHECK_EQ_U64(ja % 16, edge[c].jump_mod);
        if (edge[c].jump2) {
            uint64_t ja2 = 0;
            naive_terminator(b, n, edge[c].jump2, &ja2);
            MP_CHECK_EQ_U64(ja2 % 16, 15);
        }
        uint8_t *map = NULL;
        size_t len = 0;
        mp_err e = {{0}};
        uint64_t start = 0;
        char what[64];
        snprintf(what, sizeof what, "%zu blocks, jumps %zu %zu", n, edge[c].jump1, edge[c].jump2);
        if (build(b, n, &start, 1, n * UB, n * UB, n * UB, &map, &len, &e) != 0) {
            MP_FAIL_("%s: %s", what, e.msg);
            continue;
        }
        MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
        MP_CHECK(windows_hold(map, what));
        MP_CHECK(reader_agrees(map, len, image_len_of(b, n), b, n, native_only, NULL, what));
        if (!edge[c].jump1) MP_CHECK_EQ_U64(len, mp_pkg_naps_len_bound(1, n * UB, image_len_of(b, n), n));
        free(map);
    }

    // a_jump_never_takes_a_windows_last_record: jumps on blocks `before` and `before + 5`.
    for (size_t before = 1; before < 40; before++) {
        size_t n = before + 20;
        uint64_t at = 0;
        for (size_t i = 0; i < n; i++) {
            if (i == before || i == before + 5) at = up(at, BLK) + BLK;
            b[i] = lz(i * UB, (uint32_t)UB, at);
            at += 0x200;
        }
        uint8_t *map = NULL;
        size_t len = 0;
        mp_err e = {{0}};
        uint64_t start = 0;
        char what[64];
        snprintf(what, sizeof what, "jumps before %zu", before);
        if (build(b, n, &start, 1, n * UB, n * UB, n * UB, &map, &len, &e) != 0) {
            MP_FAIL_("%s: %s", what, e.msg);
            continue;
        }
        MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
        MP_CHECK(windows_hold(map, what));
        MP_CHECK(reader_agrees(map, len, image_len_of(b, n), b, n, native_only, NULL, what));
        free(map);
    }

    // the_terminator_never_ends_or_opens_a_window: every count to 79, the stored position jumping
    // at or just before the last blocks or not at all.
    static const size_t jumps[][4] = {{0}, {1, 1}, {1, 2}, {1, 3}, {2, 1, 3}, {2, 2, 4}, {3, 1, 2, 5}};
    for (size_t count = 1; count < 80; count++) {
        for (size_t j = 0; j < sizeof jumps / sizeof jumps[0]; j++) {
            size_t nj = jumps[j][0], skip = 0;
            for (size_t q = 1; q <= nj; q++) skip |= jumps[j][q] >= count;
            if (skip) continue;
            uint64_t at = 0;
            for (size_t i = 0; i < count; i++) {
                for (size_t q = 1; q <= nj; q++)
                    if (i == count - jumps[j][q]) at = up(at, BLK) + BLK;
                b[i] = lz(i * UB, (uint32_t)UB, at);
                at += 0x200;
            }
            uint8_t *map = NULL;
            size_t len = 0;
            mp_err e = {{0}};
            uint64_t start = 0;
            char what[64];
            snprintf(what, sizeof what, "%zu blocks, jump set %zu", count, j);
            if (build(b, count, &start, 1, count * UB, count * UB, count * UB, &map, &len, &e) != 0) {
                MP_FAIL_("%s: %s", what, e.msg);
                continue;
            }
            MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
            MP_CHECK(windows_hold(map, what));
            MP_CHECK(reader_agrees(map, len, image_len_of(b, count), b, count, native_only, NULL, what));
            if (!nj) MP_CHECK_EQ_U64(len, mp_pkg_naps_len_bound(1, count * UB, image_len_of(b, count), count));
            free(map);
        }
    }
}

// random_jumps_and_holes_pass_every_check, without the holes: stored jumps anywhere (two or more
// blocks apart), files of every length, halves raw or LZ.
static uint64_t rng_state;
static uint64_t below(uint64_t n) {
    rng_state ^= rng_state << 13;
    rng_state ^= rng_state >> 7;
    rng_state ^= rng_state << 17;
    return (rng_state * 0x2545F4914F6CDD1Dull) % (n ? n : 1);
}
static mp_pkg_block random_block(uint64_t logical, uint32_t len, uint64_t at) {
    int all_raw = below(3) == 0;
    uint32_t part[2] = {len < HALF ? len : (uint32_t)HALF, len > HALF ? len - (uint32_t)HALF : 0}, s[2] = {0, 0};
    int z[2] = {0, 0};
    for (int h = 0; h < 2 && part[h]; h++) {
        uint32_t most = part[h] - part[h] / 50 - 1;   // an LZ half saves 2% and is 13 bytes or more
        if (!all_raw && part[h] >= 16 && most >= 13) {
            z[h] = 1;
            s[h] = 13 + (uint32_t)below(most - 12);
        }
    }
    return blk(logical, len, at, z[0], s[0], z[1], s[1]);
}

MP_TEST(naps_random_layouts) {
    rng_state = 0xD1B54A32D192ED03ull;
    size_t cap = 1024;
    mp_pkg_block *b = malloc(cap * sizeof *b);
    uint64_t *starts = malloc(64 * sizeof *starts);
    if (!b || !starts) abort();
    for (int c = 0; c < 1500; c++) {
        size_t n = 0, ns = 0, since_jump = 2;
        uint64_t logical = 0, at = 0;
        uint64_t files = 1 + below(30);
        for (uint64_t fi = 0; fi < files; fi++) {
            starts[ns++] = logical;
            uint64_t size;
            switch (below(4)) {
            case 0: size = 16; break;
            case 1: size = UB * (1 + below(3)); break;
            default: size = 16 + below(3 * UB) / 16 * 16; break;
            }
            for (uint64_t off = 0; off < size; off += UB) {
                uint32_t len = (uint32_t)(size - off < UB ? size - off : UB);
                if (since_jump >= 2 && below(4) == 0) {
                    at = up(at, BLK) + BLK * below(2);
                    since_jump = 0;
                }
                if (n == cap) {
                    cap *= 2;
                    b = realloc(b, cap * sizeof *b);
                    if (!b) abort();
                }
                b[n] = random_block(logical + off, len, at);
                at += stored_len(&b[n++]);
                since_jump++;
            }
            logical += size;
        }
        uint64_t data_end = logical, mount = data_end + BLK * (1 + below(8));
        at = up(at, BLK);
        for (uint64_t off = data_end; off < mount; off += UB) {
            uint32_t len = (uint32_t)(mount - off < UB ? mount - off : UB);
            if (n == cap) {
                cap *= 2;
                b = realloc(b, cap * sizeof *b);
                if (!b) abort();
            }
            b[n] = random_block(off, len, at);
            at += stored_len(&b[n++]);
        }
        uint8_t *map = NULL;
        size_t len = 0;
        mp_err e = {{0}};
        char what[32];
        snprintf(what, sizeof what, "case %d", c);
        if (build(b, n, starts, ns, data_end, data_end, mount, &map, &len, &e) != 0) {
            MP_FAIL_("%s: %s", what, e.msg);
            break;
        }
        int ok = mp_pkg_naps_check(map, len, &e) == 0 && windows_hold(map, what) &&
                 reader_agrees(map, len, image_len_of(b, n), b, n, native_only, NULL, what);
        free(map);
        if (!ok) {
            MP_FAIL_("%s fails: %s", what, e.msg);
            break;
        }
    }
    free(b);
    free(starts);
}

// Wide values, which every other map here stays below (4 GiB, a few hundred records); a 540 GiB
// game's mount passes them all. 70,000 blocks of 256 KiB (a mount of 17 GiB), each stored in 64 KiB (two
// LZ halves of 32 KiB) so the stored image passes 4 GiB too, with a stored jump past 4 GiB whose
// anchor the schedule without 13.1.8 would put at 16k+15, and files starting past 4 GiB: fidx
// offsets use their 5th byte, anchors lie past 4 GiB, u2c bases and record indexes pass 16 bits. No
// bytes: the reader's plan needs only image_len.
MP_TEST(naps_wide_values) {
    const size_t n = 70000;
    mp_pkg_block *b = malloc(n * sizeof *b);
    if (!b) abort();
    // The jump: the first block from 66,000 on whose anchor would land at 16k+15 (before it, block j
    // sits at record j + j/15 + 1).
    size_t jump = 66000;
    while (((jump - 1) + (jump - 1) / 15 + 2) % 16 != 15) jump++;
    uint64_t at = 0, jump_to = 0;
    for (size_t i = 0; i < n; i++) {
        if (i == jump) at = jump_to = up(at, BLK) + BLK;
        b[i] = blk(i * UB, (uint32_t)UB, at, 1, 0x8000, 1, 0x8000);
        at += 0x10000;
    }
    uint64_t ja = 0;
    naive_terminator(b, n, jump, &ja);
    MP_CHECK_EQ_U64(ja % 16, 15);
    MP_CHECK(jump_to > (1ull << 32));
    static const uint64_t starts[] = {0, 17000 * UB, 40000 * UB};   // the second and third past 4 GiB
    const uint64_t data_end = 60000 * UB, meta_base = 62000 * UB, mount = n * UB, image_len = image_len_of(b, n);
    uint8_t *map = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    if (build(b, n, starts, 3, data_end, meta_base, mount, &map, &len, &e) != 0) {
        MP_FAIL_("wide: %s", e.msg);
        free(b);
        return;
    }
    view v = view_of(map);
    MP_CHECK(v.records > 0x10000);
    MP_CHECK_EQ_U64(v.outer, image_len / BLK);
    MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
    MP_CHECK(windows_hold(map, "wide"));
    MP_CHECK(reader_agrees(map, len, image_len, b, n, native_only, NULL, "wide"));
    MP_CHECK(u2c_holds(map, b, n, "wide") >= 1);
    MP_CHECK(le(map + v.u2c_at + (v.groups - 2) * 10, 3) > 0xFFFF);   // a group's base past 16 bits
    // fidx: the offsets as 40 bits, the 5th byte in use.
    const uint64_t fidx[6] = {starts[0], starts[1], starts[2], data_end, meta_base, mount};
    MP_CHECK_EQ_U64(v.files, 6);
    for (size_t i = 0; i < 6; i++) MP_CHECK_EQ_U64(le(map + v.fidx_at + i * 6, 5), fidx[i]);
    MP_CHECK(map[v.fidx_at + 6 + 4] != 0 && map[v.fidx_at + 5 * 6 + 4] != 0);
    // Every anchor's position three ways (anchor_record: 1 MiB units in bits 0-25, 256 KiB windows
    // in 26-47, the offset within the window in 48-65), the jump's past 4 GiB among them; the
    // terminator carries no 1 MiB position.
    size_t seen = 0;
    for (uint64_t k = 0; k + 2 < v.records; k++) {
        if (!run_at(map, &v, k)) continue;
        const uint8_t *r = map + v.cbi_at + 3 + k * 9;
        uint64_t lo = le(r, 8), pos = ((lo >> 26) & 0x3FFFFF) << 18 | lo >> 48 | (uint64_t)(r[8] & 3) << 16;
        if ((lo & 0x3FFFFFF) != pos >> 20) {
            MP_FAIL_("wide: the anchor at record %" PRIu64 " (0x%" PRIx64 ") has 1 MiB units 0x%" PRIx64, k, pos,
                     lo & 0x3FFFFFF);
            break;
        }
        seen += pos == jump_to;
    }
    MP_CHECK_EQ_U64(seen, 1);
    free(map);
    free(b);
}

// records_and_tables_follow_the_decoded_format and a_compressed_image_walks_back_to_its_blocks.
static size_t sample(mp_pkg_block *b) {
    b[0] = blk(0, 0x40000, 0, 1, 0x100, 1, 0x80);
    b[1] = raw(0x40000, 0x1234, 0x180);
    b[2] = blk(0x41234, 0x1000, 0x13b4, 1, 0x40, 0, 0);
    b[3] = blk(0x42234, 0x3ddcc, 0x13f4, 1, 0x30, 1, 0x30);
    b[4] = blk(0x80000, 0x40000, 0x10000, 1, 0x200, 1, 0x200);
    return 5;
}
static uint8_t *sample_map(size_t *len) {
    mp_pkg_block b[5];
    size_t n = sample(b);
    static const uint64_t starts[] = {0, 0x41234};
    uint8_t *map = NULL;
    mp_err e = {{0}};
    if (build(b, n, starts, 2, 0x42234, 0x80000, 0xc0000, &map, len, &e) != 0) MP_FAIL_("sample: %s", e.msg);
    return map;
}

// The Web Browser's geometry with real bytes, mounted by the engine's reader: noise for the three
// files Sony stores raw and text for the last (the encoder compresses it), each block stored where
// Sony's are (jumps to 0x10000 and 0x20000), and the mount moved from 0x6c98 to 0x6ca0, the last file
// 8 bytes longer. The reader caps the last block at the sentinel's mount, which holds the mount's end
// only to 16 bytes (the terminator carries no nibble), so it reads a mount that is not a multiple of
// 16 short, where ps5upload's describe takes fidx's exact end. Our packages' mounts are always 64 KiB
// multiples (mp_pkg_inner_mount: ndblock x 64 KiB); only upstream's vector has one that is not.
static void web_browser_mounts(void) {
    static const uint64_t lo[4] = {0, 0x60, 0x3230, 0x323a}, at[4] = {0, 0x10000, 0x20000, 0x2000a};
    const uint64_t mount = 0x6ca0, image_len = 0x30000;
    uint8_t *data = malloc((size_t)mount), *image = calloc((size_t)image_len, 1), *enc = malloc(MP_KENC_OUT_MAX),
            *got = malloc((size_t)mount);
    mp_kenc *k = mp_kenc_new();
    if (!data || !image || !enc || !got || !k) abort();
    fill(data, 0x323a, 'N', 5);
    fill(data + 0x323a, (size_t)(mount - 0x323a), 'T', 6);
    mp_pkg_block b[4];
    mp_err e = {{0}};
    int ok = 1;
    for (int i = 0; i < 4 && ok; i++) {
        size_t out_len = 0;
        memset(&b[i], 0, sizeof b[i]);
        b[i].logical = lo[i];
        b[i].len = (uint32_t)((i < 3 ? lo[i + 1] : mount) - lo[i]);
        b[i].stored_at = at[i];
        if (mp_kenc_block(k, MP_KENC_FAST, data + lo[i], b[i].len, enc, &out_len, &b[i].enc, &e) != 0 ||
            at[i] + out_len > image_len) {
            MP_FAIL_("the Web Browser's block %d: %s", i, e.msg);
            ok = 0;
            break;
        }
        memcpy(image + at[i], enc, out_len);
    }
    if (ok) {
        // As Sony stores them: the first three raw (each exactly as long as the next one's jump
        // leaves room for), the last LZ.
        MP_CHECK(!b[0].enc.h[0].lz && !b[1].enc.h[0].lz && !b[2].enc.h[0].lz && b[3].enc.h[0].lz);
        uint8_t *map = NULL;
        size_t len = 0;
        if (build(b, 4, lo, 4, mount, mount, mount, &map, &len, &e) != 0) {
            MP_FAIL_("the Web Browser at 0x6ca0: %s", e.msg);
        } else {
            MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
            MP_CHECK(reader_agrees(map, len, image_len, b, 4, native_only, NULL, "the Web Browser at 0x6ca0"));
            mp_naps_plan plan;
            mp_image *inner = mem_image(image, image_len), *mnt = NULL;
            if (mp_naps_plan_of(map, len, image_len, native_only, NULL, &plan, &e) != 0) {
                MP_FAIL_("the Web Browser at 0x6ca0: %s", e.msg);
            } else {
                if (mp_naps_mount(inner, &plan, 0, "(the Web Browser)", &mnt, &e) != 0) {
                    MP_FAIL_("mount: %s", e.msg);
                } else {
                    for (int i = 0; i < 4; i++)   // every file's bytes back
                        if (mnt->read(mnt, got, b[i].len, lo[i], &e) != 0 || memcmp(got, data + lo[i], b[i].len) != 0)
                            MP_FAIL_("the Web Browser's file %d does not read back %s", i, e.msg);
                    mp_image_close(mnt);
                }
                mp_naps_plan_free(&plan);
            }
            mp_image_close(inner);
            free(map);
        }
    }
    mp_kenc_free(k);
    free(data);
    free(image);
    free(enc);
    free(got);
}

MP_TEST(naps_against_rust) {
    // The Web Browser's first four files as a mount of their own: Sony's own record bytes, the next
    // record's key nibble in bits 68-71 included (0x14, 0x25 and 0xa2 are Sony's).
    mp_pkg_block b[200];
    b[0] = raw(0, 0x60, 0);
    b[1] = raw(0x60, 0x31d0, 0x10000);
    b[2] = raw(0x3230, 0xa, 0x20000);
    b[3] = blk(0x323a, 0x3a5e, 0x2000a, 1, 0x6cc, 0, 0);
    static const uint64_t wb_starts[] = {0, 0x60, 0x3230, 0x323a};
    uint8_t *map = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    if (build(b, 4, wb_starts, 4, 0x6c98, 0x6c98, 0x6c98, &map, &len, &e) != 0) {
        MP_FAIL_("the Web Browser: %s", e.msg);
    } else {
        MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
        size_t rec_at = (size_t)up(16 + 3 * 8 + 7 * 6 + 10, 8) + 3;
        static const uint8_t want[7][9] = {
            {0, 0, 0, 0, 0, 0, 0, 0, 0},
            {0x00, 0xc0, 0x17, 0x80, 0x00, 0x00, 0x60, 0x00, 0x14},
            {0, 0, 0, 0, 0, 0, 0, 0, 0x01},
            {0x06, 0xc0, 0x73, 0x8c, 0x00, 0x00, 0xd0, 0x31, 0x25},
            {0, 0, 0, 0, 0, 0, 0, 0, 0x02},
            {0x23, 0x43, 0x02, 0x80, 0x00, 0x00, 0x0a, 0x00, 0xa2},
            // the LZ block: flags 0x02 (even half LZ, literal mode 1), end 0x206d6 (the 9th byte
            // is not Sony's)
            {0x23, 0xc3, 0xb2, 0x81, 0x02, 0x00, 0xd6, 0x06, 0},
        };
        MP_CHECK(len >= rec_at + 7 * 9);
        for (size_t k = 0; k < 7 && len >= rec_at + 7 * 9; k++)
            if (memcmp(map + rec_at + k * 9, want[k], k == 6 ? 8 : 9) != 0) MP_FAIL_("the Web Browser's record %zu", k);
        // No engine read of this one: its mount, 0x6c98, is not a multiple of 16 (see
        // web_browser_mounts, which reads the same geometry with the mount at 0x6ca0).
        free(map);
    }
    web_browser_mounts();

    // Two files and a metadata region, stored with a jump: laid out and walked back.
    size_t n = sample(b);
    map = sample_map(&len);
    if (map) {
        MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
        MP_CHECK(windows_hold(map, "the sample"));
        MP_CHECK(reader_agrees(map, len, image_len_of(b, n), b, n, native_only, NULL, "the sample"));
        free(map);
    }

    // the_layout_length_is_known_before_the_layout: blocks back to back at every window boundary.
    static const size_t counts[] = {1, 2, 14, 15, 16, 29, 30, 31, 100};
    uint64_t starts[100];
    for (size_t c = 0; c < sizeof counts / sizeof counts[0]; c++) {
        size_t count = counts[c];
        uint64_t at = 0, logical = 0;
        for (size_t i = 0; i < count; i++) {
            uint32_t blen = i % 3 == 0 ? 0x1000 : 0x40000;
            b[i] = raw(logical, blen, at);
            starts[i] = logical;
            logical += blen;
            at += stored_len(&b[i]);
        }
        if (build(b, count, starts, count, logical, logical, logical, &map, &len, &e) != 0) {
            MP_FAIL_("%zu blocks: %s", count, e.msg);
            continue;
        }
        MP_CHECK_EQ_U64(len, mp_pkg_naps_len_bound(count, logical, image_len_of(b, count), count));
        MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
        MP_CHECK(reader_agrees(map, len, image_len_of(b, count), b, count, native_only, NULL, "back to back"));
        free(map);
    }
}

MP_TEST(naps_refusals) {
    // u2c's one-byte deltas: in a group of eight ublocks, block n sits at record n + n/15 + 1, so
    // the first block of ublock 7 after 239 blocks is 254 records past ublock 0's (it holds), and
    // after 240 it is 256 (refused). Ublocks 1-6 hold one block each, ublock 7 three.
    for (size_t before = 239; before <= 240; before++) {
        mp_pkg_block *b = calloc(before + 3, sizeof *b);
        uint64_t *starts = calloc(before + 3, sizeof *starts);
        if (!b || !starts) abort();
        size_t n = 0, tiny = before - 6 - 1;
        uint64_t at = 0;
        for (size_t i = 0; i < tiny; i++) b[n++] = raw(i * 16, 16, 0);
        b[n++] = raw(tiny * 16, (uint32_t)(UB - tiny * 16), 0);
        for (uint64_t u = 1; u < 7; u++) b[n++] = raw(u * UB, (uint32_t)UB, 0);
        b[n++] = raw(7 * UB, 16, 0);
        b[n++] = raw(7 * UB + 16, 16, 0);
        b[n++] = raw(7 * UB + 32, (uint32_t)(UB - 32), 0);
        for (size_t i = 0; i < n; i++) {
            b[i].stored_at = at;
            at += stored_len(&b[i]);
            starts[i] = b[i].logical;
        }
        uint8_t *map = NULL;
        size_t len = 0;
        mp_err e = {{0}};
        int rc = build(b, n, starts, n, 8 * UB, 8 * UB, 8 * UB, &map, &len, &e);
        if (before == 239) {
            MP_CHECK(rc == 0);
            if (rc == 0) {
                view v = view_of(map);
                MP_CHECK_EQ_U64(le(map + v.u2c_at, 3), 1);
                MP_CHECK_EQ_U64(map[v.u2c_at + 3 + 6], 254);
                MP_CHECK(mp_pkg_naps_check(map, len, &e) == 0);
            }
        } else {
            MP_CHECK(rc != 0);
            MP_CHECK(map == NULL && len == 0);
            MP_CHECK_CONTAINS(e.msg, "too many blocks");
        }
        free(map);
        free(b);
        free(starts);
    }

    // A mount of 1 TiB + 64 KiB, and of 1 TiB: past the 40-bit offsets of the map.
    mp_pkg_block one = raw(0, 0x1000, 0);
    uint64_t start = 0;
    static const uint64_t mounts[] = {TIB + BLK, TIB};
    for (size_t i = 0; i < 2; i++) {
        uint8_t *map = (uint8_t *)&one;
        size_t len = 1;
        mp_err e = {{0}};
        MP_CHECK(mp_pkg_naps_build(&one, 1, &start, 1, 0x1000, 0x1000, mounts[i], BLK, &map, &len, &e) != 0);
        MP_CHECK(map == NULL && len == 0);
        MP_CHECK_CONTAINS(e.msg, "1 TiB");
    }
    // Not tested: the record limit (the sentinel's index, records - 1, must fit u2c's 3-byte base,
    // so at most 16,777,215 records). Reaching it takes about 15.7 million blocks, over a gigabyte
    // of blocks and records; naps_wide_values takes the record indexes past 16 bits instead.
    // A boundary past 40 bits under a smaller mount.
    {
        uint8_t *map = NULL;
        size_t len = 0;
        mp_err e = {{0}};
        uint64_t far = TIB + 5;
        MP_CHECK(mp_pkg_naps_build(&one, 1, &far, 1, 0x1000, 0x1000, 0x1000, BLK, &map, &len, &e) != 0);
        MP_CHECK_CONTAINS(e.msg, "40 bits");
    }
    // Blocks that do not tile the mount, a raw half that is not its bytes, a block stored past the
    // image: refused before anything is laid out.
    {
        mp_pkg_block two[2] = {raw(0, 0x1000, 0), raw(0x1010, 0x1000, 0x1000)};
        uint64_t s2[2] = {0, 0x1010};
        uint8_t *map = NULL;
        size_t len = 0;
        mp_err e = {{0}};
        MP_CHECK(mp_pkg_naps_build(two, 2, s2, 2, 0x2010, 0x2010, 0x2010, BLK, &map, &len, &e) != 0);
        MP_CHECK(e.msg[0] != 0);
        mp_pkg_block bad = raw(0, 0x1000, 0);
        bad.enc.h[0].len = 0x800;
        e.msg[0] = 0;
        MP_CHECK(mp_pkg_naps_build(&bad, 1, &start, 1, 0x1000, 0x1000, 0x1000, BLK, &map, &len, &e) != 0);
        MP_CHECK(e.msg[0] != 0);
        mp_pkg_block past = raw(0, 0x1000, 0xF800);
        e.msg[0] = 0;
        MP_CHECK(mp_pkg_naps_build(&past, 1, &start, 1, 0x1000, 0x1000, 0x1000, BLK, &map, &len, &e) != 0);
        MP_CHECK(e.msg[0] != 0);
        MP_CHECK(map == NULL);
    }
}

static int check_fails(const uint8_t *m, size_t len, const char *needle, const char *what) {
    mp_err e = {{0}};
    if (mp_pkg_naps_check(m, len, &e) == 0) {
        MP_FAIL_("%s: the check passes", what);
        return 0;
    }
    if (needle && !strstr(e.msg, needle)) {
        MP_FAIL_("%s: \"%s\" does not say \"%s\"", what, e.msg, needle);
        return 0;
    }
    return 1;
}

MP_TEST(naps_check_catches) {
    if (!game_ready()) return;
    view v = view_of(g.map);
    uint8_t *m = malloc(g.map_len);
    if (!m) abort();
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_naps_check(g.map, g.map_len, &e) == 0);
    MP_CHECK(v.records > 32);
    // RUN (bit 18 of the engine's record 16) off.
    memcpy(m, g.map, g.map_len);
    MP_CHECK(m[v.cbi_at + 16 * 9 + 2] & 0x04);
    m[v.cbi_at + 16 * 9 + 2] &= (uint8_t)~0x04;
    check_fails(m, g.map_len, "opens a window", "RUN off at record 16");
    // Two fidx entries swapped (afids 1 and 2).
    memcpy(m, g.map, g.map_len);
    uint8_t t[6];
    memcpy(t, m + v.fidx_at + 6, 6);
    memcpy(m + v.fidx_at + 6, m + v.fidx_at + 12, 6);
    memcpy(m + v.fidx_at + 12, t, 6);
    MP_CHECK(memcmp(m, g.map, g.map_len) != 0);
    check_fails(m, g.map_len, "goes back", "fidx swapped");
    // The terminator's type (bits 66-67) zeroed.
    memcpy(m, g.map, g.map_len);
    MP_CHECK_EQ_U64(*rec_byte(m, &v, v.records - 2, 8) & 0x0C, 0x08);
    *rec_byte(m, &v, v.records - 2, 8) &= (uint8_t)~0x0C;
    check_fails(m, g.map_len, "terminator", "the terminator's type zeroed");
    // The data end marked as a stretch with no stored data: the walk steps over the gap's blocks.
    memcpy(m, g.map, g.map_len);
    m[v.fidx_at + NGAME * 6 + 5] = 0x40;
    check_fails(m, g.map_len, NULL, "the data end marked 0x40");
    // Every truncation.
    for (size_t cut = 0; cut < g.map_len; cut++) {
        mp_err ce = {{0}};
        if (mp_pkg_naps_check(g.map, cut, &ce) == 0 || !ce.msg[0]) {
            MP_FAIL_("cut at %zu passes", cut);
            break;
        }
    }
    free(m);

    // the_descriptor_check_refuses_each_broken_section, on upstream's sample.
    size_t len = 0;
    uint8_t *good = sample_map(&len);
    if (!good) return;
    v = view_of(good);
    m = malloc(len);
    if (!m) abort();
    memcpy(m, good, len);
    m[v.u2c_at + 3]++;   // a ublock's index entry one record off
    check_fails(m, len, "index entry", "u2c off by one");
    memcpy(m, good, len);
    m[v.fidx_at + (v.files - 1) * 6 + 5] = 0;   // the mount's end without its type
    check_fails(m, len, "0x40", "the mount's type");
    memcpy(m, good, len);
    *rec_byte(m, &v, v.records - 2, 0) |= 1;   // the terminator carrying a tweak index
    check_fails(m, len, "terminator", "the terminator's tweak");
    memcpy(m, good, len);
    *rec_byte(m, &v, v.records - 1, 1) ^= 0x10;   // the sentinel past the mount's end
    {
        mp_err se = {{0}};
        MP_CHECK(mp_pkg_naps_check(m, len, &se) != 0);
        MP_CHECK(strstr(se.msg, "sentinel") || strstr(se.msg, "tile"));
    }
    memcpy(m, good, len);
    memset(m + v.fidx_at + (v.files - 2) * 6, 0, 5);   // the metadata base before the data end
    {
        mp_err oe = {{0}};
        MP_CHECK(mp_pkg_naps_check(m, len, &oe) != 0);
        MP_CHECK(strstr(oe.msg, "out of order") || strstr(oe.msg, "goes back"));
    }
    // damaged_descriptors_never_panic: random damage is an error or a pass, never a crash.
    uint64_t seed = 0x9E3779B97F4A7C15ull;
    for (int i = 0; i < 4000; i++) {
        memcpy(m, good, len);
        seed ^= seed << 13, seed ^= seed >> 7, seed ^= seed << 17;
        for (uint64_t k = 0, nk = 1 + seed % 4; k < nk; k++) {
            seed ^= seed << 13, seed ^= seed >> 7, seed ^= seed << 17;
            size_t at = (size_t)(seed % len);
            seed ^= seed << 13, seed ^= seed >> 7, seed ^= seed << 17;
            m[at] = (uint8_t)seed;
        }
        mp_err de = {{0}};
        if (mp_pkg_naps_check(m, len, &de) != 0 && !de.msg[0]) {
            MP_FAIL_("a damaged map fails without a message");
            break;
        }
    }
    free(m);
    free(good);
}

int main(void) {
    MP_RUN(naps_reader_agrees);
    MP_RUN(naps_window_edges);
    MP_RUN(naps_fidx_u2c);
    MP_RUN(naps_refusals);
    MP_RUN(naps_check_catches);
    MP_RUN(naps_against_rust);
    MP_RUN(naps_random_layouts);
    MP_RUN(naps_wide_values);
    game_free();
    MP_TEST_MAIN_END();
}
