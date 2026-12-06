// SPDX-License-Identifier: GPL-3.0-or-later
// Kraken's Huffman-coded arrays (type 2) for the encoder (see mp_kraken_huff_enc.h):
//
//   table (MSB-first)   0 (old form), 1 (full), forced_bits:2, first-symbol-used:1, then
//                       alternating gamma-coded runs of unused / used symbols; each used symbol's
//                       code length is a zigzag delta from a running average (avg_x4), written as
//                       `lz` zeros, a 1, and `forced_bits` low bits of the delta code
//   split (LE16)        the byte length of stream A
//   A | C | B reversed  three LSB-first streams; symbol i goes to A, B, C for i % 3 = 0, 1, 2
//
// Codes are canonical: lengths 1-11, shortest first, symbols of one length in table order, and the
// code must be complete (it fills the decoder's 2048-entry table exactly).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken/huff.rs
// at 0341b87. ps5upload's encoder is written from powzix/ooz (GPL-3.0-or-later, Copyright (C) 2016,
// Powzix). As there, the code lengths come from a Huffman tree whose merges take the lightest
// (weight, node index) first, flattened (each frequency halved, rounding up) until no code passes
// 11 bits; the tree is built with two queues instead of a heap, which merges in the same order
// because the keys are unique. The array's size is planned without writing it (huff.rs encodes it
// to measure it).
#include "mp_kraken_huff_enc.h"

#include <stdlib.h>
#include <string.h>

#define MAX_LEN 11u
#define LUT (1u << MAX_LEN)

// ---- encoder -----------------------------------------------------------------------------------

typedef struct {
    uint32_t w;
    uint32_t idx;
} leaf;

static int leaf_cmp(const void *a, const void *b) {
    const leaf *x = a, *y = b;
    if (x->w != y->w) return x->w < y->w ? -1 : 1;
    return x->idx < y->idx ? -1 : x->idx > y->idx;
}

// huff.rs huffman_lengths: the depth of each used symbol in the Huffman tree of f, merging the two
// nodes of least (weight, index) first; leaves are indexed in symbol order, each internal node
// takes the next index. Returns the deepest length.
static unsigned huffman_lengths(const uint32_t f[256], uint8_t lens[256]) {
    leaf q1[256];
    uint32_t w[512];
    uint16_t sym[256], parent[512], depth[512];
    uint32_t nl = 0;
    for (uint32_t s = 0; s < 256; s++)
        if (f[s]) {
            sym[nl] = (uint16_t)s;
            w[nl] = f[s];
            q1[nl].w = f[s];
            q1[nl].idx = nl;
            nl++;
        }
    memset(lens, 0, 256);
    if (nl < 2) return 0;
    qsort(q1, nl, sizeof q1[0], leaf_cmp);
    // Leaves in (weight, index) order and the internal nodes in the order they are made (their
    // weights never fall): the lighter head of the two is the heap's minimum, a leaf on a tie
    // (every leaf's index is below every internal node's).
    uint32_t h1 = 0, h2 = nl, next = nl;
    while (next < 2 * nl - 1) {
        uint32_t pick[2];
        for (int k = 0; k < 2; k++) {
            if (h1 < nl && (h2 == next || q1[h1].w <= w[h2]))
                pick[k] = q1[h1++].idx;
            else
                pick[k] = h2++;
        }
        w[next] = w[pick[0]] + w[pick[1]];
        parent[pick[0]] = parent[pick[1]] = (uint16_t)next;
        next++;
    }
    unsigned deepest = 0;
    depth[next - 1] = 0;
    for (uint32_t x = next - 1; x-- > 0;) depth[x] = (uint16_t)(depth[parent[x]] + 1);
    for (uint32_t i = 0; i < nl; i++) {
        unsigned d = depth[i];
        lens[sym[i]] = (uint8_t)(d > 255 ? 255 : d);
        if (d > deepest) deepest = d;
    }
    return deepest;
}

// huff.rs code_lengths: flatten the frequencies until the tree is no deeper than 11.
static void code_lengths(const uint32_t freq[256], uint8_t lens[256]) {
    uint32_t f[256];
    memcpy(f, freq, sizeof f);
    while (huffman_lengths(f, lens) > MAX_LEN)
        for (int s = 0; s < 256; s++) f[s] = (f[s] + 1) / 2;   // div_ceil; 0 stays 0
}

// huff.rs put_gamma: Elias gamma as the table uses it, for a run of r >= 1.
static void put_gamma(mp_kbits *w, uint32_t r) {
    uint32_t v = r + 1, b = 0;
    while (v >> b) b++;
    mp_kbits_put(w, 0, b - 2);
    mp_kbits_put(w, v, b);
}

// huff.rs table: the old, full code-length table with forced_bits = fb into w; 0, or -1 when some
// length's delta needs more leading zeros than the decoder allows for that fb.
static int table(const uint8_t lens[256], unsigned fb, mp_kbits *w) {
    mp_kbits_put(w, 0, 1);
    mp_kbits_put(w, 1, 1);
    mp_kbits_put(w, fb, 2);
    int first = lens[0] != 0;
    mp_kbits_put(w, (uint32_t)first, 1);
    uint32_t limit = 20u >> fb;
    uint32_t sym = 0;
    int avg = 32;
    for (;;) {
        if (!(sym == 0 && first)) {
            uint32_t z = 0;
            while (sym + z < 256 && lens[sym + z] == 0) z++;
            put_gamma(w, z);
            sym += z;
            if (sym >= 256) break;
        }
        uint32_t n = 0;
        while (sym + n < 256 && lens[sym + n] != 0) n++;
        put_gamma(w, n);
        for (uint32_t s = sym; s < sym + n; s++) {
            int delta = (int)lens[s] - ((avg + 2) >> 2);
            uint32_t v = (uint32_t)(delta >= 0 ? 2 * delta : -2 * delta - 1);
            uint32_t lz = v >> fb;
            if (lz > limit) return -1;
            mp_kbits_put(w, 0, lz);
            mp_kbits_put(w, 1, 1);
            mp_kbits_put(w, v & ((1u << fb) - 1), fb);
            avg = (int)lens[s] + ((3 * avg + 2) >> 2);
        }
        sym += n;
        if (sym == 256) break;
    }
    mp_kbits_finish(w);
    return 0;
}

// huff.rs encode, its size only.
size_t mp_khuff_plan(mp_khuff *h, const uint8_t *data, size_t n) {
    h->body = 0;
    if (n < MP_KHUFF_MIN_ARRAY || n > MP_KHUFF_MAX_ARRAY) return 0;
    memset(h->hist, 0, sizeof h->hist);
    size_t i = 0;
    for (; i + 3 <= n; i += 3) {
        h->hist[0][data[i]]++;
        h->hist[1][data[i + 1]]++;
        h->hist[2][data[i + 2]]++;
    }
    for (int k = 0; i < n; i++, k++) h->hist[k][data[i]]++;
    uint32_t freq[256];
    int used = 0;
    for (int s = 0; s < 256; s++) {
        freq[s] = h->hist[0][s] + h->hist[1][s] + h->hist[2][s];
        used += freq[s] != 0;
    }
    // The full table needs two symbols; one symbol gets a never-used partner.
    if (used < 2) freq[data[0] == 0 ? 1 : 0] = 1;
    code_lengths(freq, h->lens);
    // The shortest table in bytes; on a tie the smallest forced_bits (min_by_key keeps the first).
    size_t best = 0;
    int found = 0;
    for (unsigned fb = 0; fb < 4; fb++) {
        mp_kbits w = {NULL, 0, 0, 0};
        if (table(h->lens, fb, &w) == 0 && (!found || w.n < best)) {
            best = w.n;
            h->fb = fb;
            found = 1;
        }
    }
    if (!found) return 0;
    uint64_t bits[3] = {0, 0, 0};
    for (int k = 0; k < 3; k++)
        for (int s = 0; s < 256; s++) bits[k] += (uint64_t)h->hist[k][s] * h->lens[s];
    h->table = best;
    h->a = (size_t)((bits[0] + 7) / 8);
    h->b = (size_t)((bits[1] + 7) / 8);
    h->c = (size_t)((bits[2] + 7) / 8);
    if (h->a > 0xFFFF) return 0;
    h->body = h->table + 2 + h->a + h->b + h->c;
    return h->body;
}

// An LSB-first bit writer (huff.rs LsbWriter).
typedef struct {
    uint8_t *p;
    size_t n;
    uint64_t acc;
    unsigned bits;
} lsbw;

static void lsb_put(lsbw *w, uint32_t v, unsigned bits) {
    w->acc |= (uint64_t)v << w->bits;
    w->bits += bits;
    while (w->bits >= 8) {
        w->p[w->n++] = (uint8_t)w->acc;
        w->acc >>= 8;
        w->bits -= 8;
    }
}

static size_t lsb_finish(lsbw *w) {
    if (w->bits > 0) w->p[w->n++] = (uint8_t)w->acc;
    w->bits = 0;
    return w->n;
}

// huff.rs encode, its writing: table | LE16(len A) | A | C | B reversed.
void mp_khuff_write(const mp_khuff *h, const uint8_t *data, size_t n, uint8_t *out) {
    mp_kbits t = {out, 0, 0, 0};
    table(h->lens, h->fb, &t);
    // huff.rs canonical: as the decoder assigns them, bit-reversed for the LSB-first streams
    uint32_t code[256] = {0};
    uint32_t slot = 0;
    for (unsigned l = 1; l <= MAX_LEN; l++)
        for (int s = 0; s < 256; s++)
            if ((unsigned)h->lens[s] == l) {
                uint32_t c = slot >> (MAX_LEN - l), r = 0;
                for (unsigned k = 0; k < l; k++) r |= ((c >> k) & 1u) << (l - 1 - k);
                code[s] = r;
                slot += 1u << (MAX_LEN - l);
            }
    uint8_t *p = out + t.n;
    p[0] = (uint8_t)h->a;
    p[1] = (uint8_t)(h->a >> 8);
    lsbw a = {p + 2, 0, 0, 0}, c = {p + 2 + h->a, 0, 0, 0}, b = {p + 2 + h->a + h->c, 0, 0, 0};
    size_t i = 0;
    for (; i + 3 <= n; i += 3) {
        lsb_put(&a, code[data[i]], h->lens[data[i]]);
        lsb_put(&b, code[data[i + 1]], h->lens[data[i + 1]]);
        lsb_put(&c, code[data[i + 2]], h->lens[data[i + 2]]);
    }
    if (i < n) lsb_put(&a, code[data[i]], h->lens[data[i]]);
    if (i + 1 < n) lsb_put(&b, code[data[i + 1]], h->lens[data[i + 1]]);
    lsb_finish(&a);
    lsb_finish(&c);
    lsb_finish(&b);
    // B, written forward in its place, is stored reversed
    for (size_t lo = 0, hi = b.n; lo + 1 < hi; lo++, hi--) {
        uint8_t x = b.p[lo];
        b.p[lo] = b.p[hi - 1];
        b.p[hi - 1] = x;
    }
}

// ---- the form check's reader --------------------------------------------------------------------

// MSB-first over src[0..len), zeros past its end (kraken.rs BitReader, forward).
typedef struct {
    const uint8_t *p;
    size_t len, pos;
} msbr;

static uint32_t msb_bit(const msbr *r, size_t at) {
    size_t byte = at >> 3;
    return byte < r->len ? (uint32_t)(r->p[byte] >> (7 - (at & 7))) & 1u : 0u;
}

static uint32_t msb_get(msbr *r, unsigned n) {
    uint32_t v = 0;
    for (unsigned k = 0; k < n; k++) v = v << 1 | msb_bit(r, r->pos++);
    return v;
}

static unsigned msb_zeros(const msbr *r) {   // leading zeros ahead, at most 32
    unsigned z = 0;
    while (z < 32 && msb_bit(r, r->pos + z) == 0) z++;
    return z;
}

// huff.rs get_gamma; -1 for a run the table cannot hold.
static int msb_gamma(msbr *r) {
    unsigned lz = msb_zeros(r);
    if (lz > 7) return -1;
    return (int)msb_get(r, 2 * (lz + 1)) - 1;
}

// huff.rs LsbReader: forward from start or backward from end over [start, end), zeros past it.
typedef struct {
    const uint8_t *p;
    size_t next, left, used;
    int back;
    uint64_t acc;
    unsigned n;
} lsbr;

static unsigned lsb_peek(lsbr *r) {
    while (r->n < MAX_LEN) {
        uint8_t byte = 0;
        if (r->left) {
            r->left--;
            byte = r->back ? r->p[--r->next] : r->p[r->next++];
        }
        r->acc |= (uint64_t)byte << r->n;
        r->n += 8;
    }
    return (unsigned)(r->acc & (LUT - 1));
}

static void lsb_skip(lsbr *r, unsigned bits) {
    r->acc >>= bits;
    r->n -= bits;
    r->used += bits;
}

static int refuse(const char **why, const char *w) {
    if (why) *why = w;
    return 0;
}

// huff.rs decode, the full-table form only, with its checks.
int mp_khuff_check(const uint8_t *src, size_t len, size_t n, uint8_t *out, const char **why) {
    msbr r = {src, len, 0};
    if (msb_get(&r, 1) != 0) return refuse(why, "new_table");
    if (msb_get(&r, 1) != 1) return refuse(why, "sparse_table");
    unsigned fb = msb_get(&r, 2), limit = 20u >> fb;
    int skip = msb_get(&r, 1) == 1, avg = 32;
    uint8_t lens[256] = {0};
    size_t sym = 0, count = 0;
    while (sym != 256) {
        if (skip) {
            skip = 0;
        } else {
            int z = msb_gamma(&r);
            if (z < 0) return refuse(why, "code_length");
            sym += (size_t)z;
            if (sym >= 256) break;
        }
        int run = msb_gamma(&r);
        if (run < 0 || sym + (size_t)run > 256) return refuse(why, "code_length");
        count += (size_t)run;
        for (int k = 0; k < run; k++) {
            unsigned lz = msb_zeros(&r);
            if (lz > limit) return refuse(why, "code_length");
            msb_get(&r, lz + 1);
            int v = (int)(lz << fb | msb_get(&r, fb));
            int l = (-(v & 1) ^ (v >> 1)) + ((avg + 2) >> 2);
            if (l < 1 || l > (int)MAX_LEN) return refuse(why, "code_length");
            avg = l + ((3 * avg + 2) >> 2);
            lens[sym++] = (uint8_t)l;
        }
    }
    if (sym != 256 || count < 2) return refuse(why, "code_length");
    // The decoder's table: each code fills 2^(11 - len) slots, indexed by the reversed bits.
    uint8_t lut_sym[LUT], lut_len[LUT];
    uint32_t slot = 0;
    for (unsigned l = 1; l <= MAX_LEN; l++)
        for (int s = 0; s < 256; s++)
            if ((unsigned)lens[s] == l) {
                uint32_t step = 1u << (MAX_LEN - l);
                if (slot + step > LUT) return refuse(why, "incomplete_code");
                for (uint32_t k = slot; k < slot + step; k++) {
                    uint32_t rk = 0;
                    for (unsigned j = 0; j < MAX_LEN; j++) rk |= ((k >> j) & 1u) << (MAX_LEN - 1 - j);
                    lut_sym[rk] = (uint8_t)s;
                    lut_len[rk] = (uint8_t)l;
                }
                slot += step;
            }
    if (slot != LUT) return refuse(why, "incomplete_code");

    size_t start = (r.pos + 7) / 8;
    if (start + 3 > len) return refuse(why, "truncated");
    size_t split = (size_t)src[start] | (size_t)src[start + 1] << 8, a0 = start + 2;
    if (a0 + split > len) return refuse(why, "truncated");
    size_t rest = len - a0 - split;
    lsbr st[3] = {{src, a0, split, 0, 0, 0, 0},
                  {src, len, rest, 0, 1, 0, 0},
                  {src, a0 + split, rest, 0, 0, 0, 0}};
    for (size_t i = 0; i < n; i++) {
        lsbr *s = &st[i % 3];
        unsigned k = lsb_peek(s);
        out[i] = lut_sym[k];
        lsb_skip(s, lut_len[k]);
    }
    if ((st[0].used + 7) / 8 != split || (st[1].used + 7) / 8 + (st[2].used + 7) / 8 != rest)
        return refuse(why, "huffman_streams");
    return 1;
}
