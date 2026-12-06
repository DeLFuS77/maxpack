// SPDX-License-Identifier: GPL-3.0-or-later
// Kraken encoder for the bare halves of a PS5 package's inner image (see mp_kraken_enc.h). An LZ
// half is one Kraken chunk body:
//
//   [8-byte seed]            even half only: the block's first 8 bytes, raw
//   [0x80 | excess count]    the newer "excess" framing (count in 6 bits + a continuation byte)
//   [literals array] [commands array] [offsets array] [lengths array]
//   [offset bits: forward stream, then the backward stream byte-reversed]
//   [excess: long-length escapes, forward stream, then the backward stream byte-reversed]
//
// Upstream's module doc still shows a 0x80 "offsets scaled by 1" byte before the offsets array; its
// encoder no longer writes it and neither does this one (the console rejected scaled offsets, IOD
// ec 0x7c/0x7f). A command byte is `offset kind << 6 | (match length - 2) << 2 | literal run`, where
// kind 0-2 reuses one of the three recent offsets and 3 takes the next new one, in the traditional
// code; a run of 3 or a length code of 15 takes its value from the lengths array (value - 3, 255
// escaping to the excess streams). Literals are stored as they are (literal mode 1) or, where that
// codes smaller, less the byte at the last match distance (literal mode 0, flagged in the block's
// layout record, not in the bitstream).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken.rs at
// 0341b87: its encoder (BitWriter, put_array, traditional_offset, Matcher, gain, choose, parse_lazy,
// streams, coded_size, Costs, priced_lengths, all_candidates, parse_optimal, encode_half,
// encode_block_at), not its decoder (the engine's is mp_kraken.c). ps5upload's encoder is written from
// powzix/ooz (GPL-3.0-or-later, Copyright (C) 2016, Powzix). Where this port differs:
//  * the optimal parse prices in 1/1024 bit from an integer log2, where kraken.rs uses f32 and
//    log2; the bytes then depend on nothing but the input and the level (Fast, integer-only
//    upstream too, follows it exactly);
//  * a half's match candidates are capped at 4M pairs, past which a position keeps only its longest
//    (upstream has no cap; real data stays far below it);
//  * array sizes are planned without writing the arrays, and only the winning literal mode is written;
//  * every block is decoded with mp_kraken_decode and compared, and every LZ half passes a strict form
//    check (kraken.rs's test halves_use_only_the_accepted_forms, made complete), before it is kept.
#include "mp_kraken_enc.h"

#include <stdlib.h>
#include <string.h>

#include "mp_kraken.h"
#include "mp_kraken_huff_enc.h"

#define HALF MP_KENC_HALF
#define SEED 8u
#define MIN_DISTANCE 8u                    // the decoder copies matches 8 bytes at a time
#define MIN_MATCH 4u                       // the shortest new-offset match worth a command
#define MAX_DISTANCE ((15u << 26) - 16u)   // the largest distance the offset code carries
#define HASH_BITS 16
#define LIT_BITS 8                         // a literal's approximate cost once Huffman-coded
#define NICE_LEN 96u                       // matches this long are taken whole, no search inside
#define SHORT_CUTS 18u                     // match lengths up to this are each priced
#define MAX_ESCAPES 512u                   // ooz's buffer: 128 KiB / 256
#define MAX_EXCESS (0x1Fu + 0xFFu * 0x20u)
#define MAX_CMDS (HALF / 2)                // every match is 2 bytes or more
#define ESC_CAP 1024u                      // escapes kept (more than MAX_ESCAPES makes the half raw)
#define CAND_CAP (4u << 20)                // candidate pairs before a position keeps only its longest
#define SCRATCH (3u * HALF)
#define ONE 1024u                          // the optimal parse's unit: 1/1024 bit
#define INF UINT32_MAX

typedef struct {
    uint32_t lit, len, dist;
} cmd;   // kraken.rs Cmd: `lit` literals, then a match of `len` bytes at `dist` back

typedef struct {
    uint32_t len, dist;
} cand;

typedef struct {
    uint32_t cost;        // the cheapest way found to reach this position
    uint32_t len, dist;   // the match that ends here (len 0: a literal)
    uint32_t recent[3];
    uint32_t run;         // literals since the last match on this path
} node;   // kraken.rs Node

typedef struct {
    uint32_t lit[256], cmd[256], offs[256], lens[256];
    int delta;   // literals priced as literal mode 0 codes them
} costs;   // kraken.rs Costs, in 1/1024 bit

struct mp_kenc {
    int32_t head[1u << HASH_BITS];   // kraken.rs Matcher: hash chains over the whole block
    int32_t *prev;
    uint32_t chain;
    uint32_t *starts;   // all_candidates: position i's are cands[starts[i] .. starts[i + 1])
    cand *cands;
    size_t ncands, cands_cap;
    node *nodes;
    cmd *cmds[2];       // the best parse so far and the one being tried
    // kraken.rs Streams
    uint8_t *lits, *delta_lits, *cmd_bytes, *offs_codes, *offs_nbits, *lens;
    uint32_t *offs_bits, *escapes;
    size_t n_lits, n_cmds, n_offs, n_lens, n_esc;
    costs costs;
    mp_khuff huff;
    mp_kraken *dec;
    uint8_t *check;     // the block decoded back
    uint8_t *scratch;   // the backward streams before they are reversed; the form check's arrays
};

void mp_kenc_free(mp_kenc *k) {
    if (!k) return;
    free(k->prev);
    free(k->starts);
    free(k->cands);
    free(k->nodes);
    free(k->cmds[0]);
    free(k->cmds[1]);
    free(k->lits);
    free(k->delta_lits);
    free(k->cmd_bytes);
    free(k->offs_codes);
    free(k->offs_nbits);
    free(k->lens);
    free(k->offs_bits);
    free(k->escapes);
    mp_kraken_free(k->dec);
    free(k->check);
    free(k->scratch);
    free(k);
}

mp_kenc *mp_kenc_new(void) {
    mp_kenc *k = calloc(1, sizeof *k);
    if (!k) return NULL;
    k->prev = calloc(MP_KENC_BLOCK, sizeof *k->prev);
    k->starts = calloc(HALF + 1, sizeof *k->starts);
    k->nodes = calloc(HALF + 1, sizeof *k->nodes);
    k->cmds[0] = calloc(MAX_CMDS, sizeof(cmd));
    k->cmds[1] = calloc(MAX_CMDS, sizeof(cmd));
    k->lits = calloc(HALF, 1);
    k->delta_lits = calloc(HALF, 1);
    k->cmd_bytes = calloc(MAX_CMDS, 1);
    k->offs_codes = calloc(MAX_CMDS, 1);
    k->offs_nbits = calloc(MAX_CMDS, 1);
    k->lens = calloc(HALF, 1);   // at most two per command
    k->offs_bits = calloc(MAX_CMDS, sizeof *k->offs_bits);
    k->escapes = calloc(ESC_CAP, sizeof *k->escapes);
    k->dec = mp_kraken_new();
    k->check = calloc(MP_KENC_BLOCK, 1);
    k->scratch = calloc(SCRATCH, 1);
    if (!k->prev || !k->starts || !k->nodes || !k->cmds[0] || !k->cmds[1] || !k->lits || !k->delta_lits ||
        !k->cmd_bytes || !k->offs_codes || !k->offs_nbits || !k->lens || !k->offs_bits || !k->escapes || !k->dec ||
        !k->check || !k->scratch) {
        mp_kenc_free(k);
        return NULL;
    }
    return k;
}

static unsigned bitlen(uint32_t v) {
    unsigned n = 0;
    if (v >= 1u << 16) n += 16, v >>= 16;
    if (v >= 1u << 8) n += 8, v >>= 8;
    if (v >= 1u << 4) n += 4, v >>= 4;
    if (v >= 1u << 2) n += 2, v >>= 2;
    if (v >= 1u << 1) n += 1, v >>= 1;
    return n + v;
}

// kraken.rs traditional_offset: a new match distance d as `d + 248 = (1n·x)·16 + low`, the code
// byte `(n - 4) << 4 | low` and x in n extra bits. Any d from 8 up to a block fits in 4..14 bits.
static uint32_t offset_code(uint32_t d, uint32_t *extra, unsigned *nbits) {
    uint32_t t = d + 248, low = t & 0xF, hi = t >> 4;
    unsigned n = bitlen(hi) - 1;
    *extra = hi - (1u << n);
    *nbits = n;
    return (n - 4) << 4 | low;
}

// ---- match finder -------------------------------------------------------------------------------

static uint32_t hash4(const uint8_t *b) {
    uint32_t v = (uint32_t)b[0] | (uint32_t)b[1] << 8 | (uint32_t)b[2] << 16 | (uint32_t)b[3] << 24;
    return (v * 0x9E3779B1u) >> (32 - HASH_BITS);
}

// Matcher::insert; blen is the block's length (positions near a half's end hash bytes past it).
static void insert(mp_kenc *k, const uint8_t *buf, size_t blen, size_t i) {
    if (i + 4 <= blen) {
        uint32_t h = hash4(buf + i);
        k->prev[i] = k->head[h];
        k->head[h] = (int32_t)i;
    }
}

// kraken.rs match_len: how many bytes at buf[i..limit) repeat those at buf[c..] (c < i).
static size_t match_len(const uint8_t *buf, size_t c, size_t i, size_t limit) {
    size_t l = 0;
    while (i + l + 8 <= limit) {
        uint64_t a, b;
        memcpy(&a, buf + c + l, 8);
        memcpy(&b, buf + i + l, 8);
        if (a != b) break;
        l += 8;
    }
    while (i + l < limit && buf[c + l] == buf[i + l]) l++;
    return l;
}

// Matcher::best: the longest match for buf[i..limit) against earlier bytes, at least 8 back.
static void best(const mp_kenc *k, const uint8_t *buf, size_t i, size_t limit, size_t *bl, size_t *bd) {
    size_t blen = 0, bdist = 0;
    if (i + 4 <= limit) {
        int32_t cnd = k->head[hash4(buf + i)];
        for (uint32_t depth = 0; cnd >= 0 && depth < k->chain; depth++) {
            size_t c = (size_t)cnd, dist = i - c;
            if (dist > MAX_DISTANCE) break;
            // a candidate can only win if it matches one byte past the best so far
            size_t probe = blen < limit - i - 1 ? blen : limit - i - 1;
            if (dist >= MIN_DISTANCE && buf[c + probe] == buf[i + probe]) {
                size_t l = match_len(buf, c, i, limit);
                if (l > blen) {
                    blen = l;
                    bdist = dist;
                    if (i + l == limit) break;
                }
            }
            cnd = k->prev[c];
        }
    }
    *bl = blen;
    *bd = bdist;
}

// Matcher::candidates: every hash-chain match at i longer than the ones before it, into out (at
// most chain); their count.
static size_t candidates(const mp_kenc *k, const uint8_t *buf, size_t i, size_t limit, cand *out) {
    size_t n = 0, longest = MIN_MATCH - 1;
    if (i + 4 > limit) return 0;
    int32_t cnd = k->head[hash4(buf + i)];
    for (uint32_t depth = 0; cnd >= 0 && depth < k->chain; depth++) {
        size_t c = (size_t)cnd, dist = i - c;
        if (dist > MAX_DISTANCE) break;
        size_t probe = longest < limit - i - 1 ? longest : limit - i - 1;
        if (dist >= MIN_DISTANCE && buf[c + probe] == buf[i + probe]) {
            size_t l = match_len(buf, c, i, limit);
            if (l > longest) {
                longest = l;
                out[n].len = (uint32_t)l;
                out[n].dist = (uint32_t)dist;
                n++;
                if (i + l == limit) break;
            }
        }
        cnd = k->prev[c];
    }
    return n;
}

// ---- the lazy parse -----------------------------------------------------------------------------

static int recent_kind(const uint32_t r[3], uint32_t d) { return r[0] == d ? 0 : r[1] == d ? 1 : r[2] == d ? 2 : 3; }

// kraken.rs remember: the decoder's recent-offset update for a match at d.
static void remember(uint32_t r[3], uint32_t d) {
    int k = recent_kind(r, d);
    for (int j = k < 3 ? k : 2; j >= 1; j--) r[j] = r[j - 1];
    r[0] = d;
}

// kraken.rs gain: roughly how many bits a match saves over sending its bytes as literals.
static long gain(size_t len, uint32_t dist, int recent) {
    long cost = 7;
    if (len > 16) cost += 8;
    if (!recent) cost += 7 + (long)(bitlen((dist + 248) >> 4) - 1);
    return (long)len * LIT_BITS - cost;
}

typedef struct {
    long gain;
    size_t len;
    uint32_t dist;
} pick;

// kraken.rs choose: the match at i that saves the most, one of the recent distances or the hash
// chain's longest (hl, hd).
static pick choose(const uint8_t *buf, size_t i, size_t limit, const uint32_t recent[3], size_t hl, size_t hd) {
    pick b = {0, 0, 0};
    for (int r = 0; r < 3; r++) {
        uint32_t d = recent[r];
        if (d > i || (r > 0 && recent[0] == d) || (r > 1 && recent[1] == d)) continue;   // a repeat gains no more
        size_t l = match_len(buf, i - d, i, limit);
        if (l >= 2) {
            long g = gain(l, d, 1);
            if (g > b.gain) b = (pick){g, l, d};
        }
    }
    if (hl >= MIN_MATCH) {
        long g = gain(hl, (uint32_t)hd, recent_kind(recent, (uint32_t)hd) < 3);
        if (g > b.gain) b = (pick){g, hl, (uint32_t)hd};
    }
    return b;
}

// parse_lazy's `longest(i)`: Fast inserts every position up to i and searches the chain; the other
// levels take the last (longest) of i's candidates.
static void longest(mp_kenc *k, const uint8_t *buf, size_t blen, size_t from, size_t end, int fast, size_t *inserted,
                    size_t i, size_t *l, size_t *d) {
    if (fast) {
        while (*inserted < i) insert(k, buf, blen, (*inserted)++);
        best(k, buf, i, end, l, d);
        return;
    }
    uint32_t a = k->starts[i - from], b = k->starts[i - from + 1];
    *l = b > a ? k->cands[b - 1].len : 0;
    *d = b > a ? k->cands[b - 1].dist : 0;
}

// kraken.rs parse_lazy: at each position the match that saves the most bits, unless the one
// starting a byte later saves more. The commands into out; their count.
static size_t parse_lazy(mp_kenc *k, const uint8_t *buf, size_t blen, size_t from, size_t end, int fast, cmd *out) {
    size_t n = 0, anchor = from, i = from, inserted = from, hl, hd;
    uint32_t recent[3] = {8, 8, 8};
    while (i + 2 <= end) {
        longest(k, buf, blen, from, end, fast, &inserted, i, &hl, &hd);
        pick p = choose(buf, i, end, recent, hl, hd);
        size_t at = i;
        if (p.gain > 0 && i + 3 <= end) {
            longest(k, buf, blen, from, end, fast, &inserted, i + 1, &hl, &hd);
            pick q = choose(buf, i + 1, end, recent, hl, hd);
            if (q.gain > p.gain) {
                p = q;
                at = i + 1;
            }
        }
        if (p.gain > 0) {
            out[n].lit = (uint32_t)(at - anchor);
            out[n].len = (uint32_t)p.len;
            out[n].dist = p.dist;
            n++;
            remember(recent, p.dist);
            i = at + p.len;
            anchor = i;
        } else {
            i++;
        }
    }
    return n;
}

// ---- streams and sizes --------------------------------------------------------------------------

static void put_lits(mp_kenc *k, const uint8_t *buf, size_t from, size_t to, uint32_t last) {
    for (size_t q = from; q < to; q++) {
        k->lits[k->n_lits] = buf[q];
        k->delta_lits[k->n_lits] = (uint8_t)(buf[q] - buf[q - last]);
        k->n_lits++;
    }
}

// A lengths-array entry for a run or match value v (>= 3): v - 3, past 254 as 255 and an escape.
static void push_len(mp_kenc *k, size_t v) {
    size_t p = v - 3;
    if (p < 255) {
        k->lens[k->n_lens++] = (uint8_t)p;
        return;
    }
    k->lens[k->n_lens++] = 255;
    if (k->n_esc < ESC_CAP) k->escapes[k->n_esc] = (uint32_t)(p - 255);
    k->n_esc++;
}

// kraken.rs streams: commands, offsets, lengths and both literal modes for c over buf[from..end),
// the recent offsets tracked as the decoder does.
static void make_streams(mp_kenc *k, const uint8_t *buf, size_t from, size_t end, const cmd *c, size_t nc) {
    k->n_lits = k->n_cmds = k->n_offs = k->n_lens = k->n_esc = 0;
    uint32_t recent[3] = {8, 8, 8};
    size_t p = from;
    for (size_t j = 0; j < nc; j++) {
        put_lits(k, buf, p, p + c[j].lit, recent[0]);
        p += (size_t)c[j].lit + c[j].len;
        unsigned lit_code = 3;
        if (c[j].lit < 3)
            lit_code = c[j].lit;
        else
            push_len(k, c[j].lit);
        int kind = recent_kind(recent, c[j].dist);
        if (kind == 3) {
            // the traditional code, never the scaled one (0x80 marker): the console's decoder
            // rejected scaled offsets, and no accepted package uses them
            unsigned nbits;
            k->offs_codes[k->n_offs] = (uint8_t)offset_code(c[j].dist, &k->offs_bits[k->n_offs], &nbits);
            k->offs_nbits[k->n_offs] = (uint8_t)nbits;
            k->n_offs++;
        }
        remember(recent, c[j].dist);
        unsigned len_code = 15;
        if (c[j].len - 2 < 15)
            len_code = c[j].len - 2;
        else
            push_len(k, (size_t)c[j].len - 14);
        k->cmd_bytes[k->n_cmds++] = (uint8_t)((unsigned)kind << 6 | len_code << 2 | lit_code);
    }
    put_lits(k, buf, p, end, recent[0]);
}

// What put_array writes for data[0..n): Huffman (type 2, 5-byte header) when that is smaller,
// raw (type 0, 3-byte header) otherwise. Leaves k->huff planned for data.
static size_t array_size(mp_kenc *k, const uint8_t *data, size_t n) {
    size_t body = mp_khuff_plan(&k->huff, data, n);
    return body && body + 5 < n + 3 ? body + 5 : n + 3;
}

// kraken.rs put_array (with put_raw_array): the array into out; its length.
static size_t put_array(mp_kenc *k, uint8_t *out, const uint8_t *data, size_t n) {
    size_t body = mp_khuff_plan(&k->huff, data, n);
    if (body && body + 5 < n + 3) {
        size_t d = n - 1;
        uint32_t v = (uint32_t)((d & 0x3FFF) << 18 | body);
        out[0] = (uint8_t)(0x20 | (d >> 14));
        for (int i = 0; i < 4; i++) out[1 + i] = (uint8_t)(v >> (24 - 8 * i));
        mp_khuff_write(&k->huff, data, n, out + 5);
        return body + 5;
    }
    // Kraken also has a 2-byte raw header for arrays under 4 KiB; the console's decoder never sees
    // it from the encoders it accepts, so it is never written.
    out[0] = (uint8_t)(n >> 16);
    out[1] = (uint8_t)(n >> 8);
    out[2] = (uint8_t)n;
    if (n) memcpy(out + 3, data, n);
    return n + 3;
}

static uint64_t offset_bits(const mp_kenc *k) {
    uint64_t bits = 0;
    for (size_t j = 0; j < k->n_offs; j++) bits += k->offs_nbits[j];
    return bits;
}

// kraken.rs coded_size: roughly the bytes the streams code to.
static size_t coded_size(mp_kenc *k) {
    size_t raw = array_size(k, k->lits, k->n_lits), sub = array_size(k, k->delta_lits, k->n_lits);
    return (sub < raw ? sub : raw) + array_size(k, k->cmd_bytes, k->n_cmds) + array_size(k, k->offs_codes, k->n_offs) +
           array_size(k, k->lens, k->n_lens) + (size_t)((offset_bits(k) + 7) / 8) + k->n_esc * 3;
}

// ---- prices -------------------------------------------------------------------------------------

// log2(x) for x >= 1 in 16.16 fixed point, by squaring (integers only, so the same everywhere).
static uint32_t log2_q16(uint32_t x) {
    unsigned k = bitlen(x) - 1;
    uint64_t m = (uint64_t)x << (31 - k);   // x / 2^k in [1, 2), 31 fraction bits
    uint32_t r = (uint32_t)k << 16;
    for (int i = 15; i >= 0; i--) {
        m = (m * m) >> 31;
        if (m >= 1ull << 32) {
            m >>= 1;
            r |= 1u << i;
        }
    }
    return r;
}

// kraken.rs symbol_bits: bits per symbol as the array coder will spend them, in 1/1024 bit: `def`
// for an empty array, 8 for one too short to be Huffman-coded, else the order-0 entropy smoothed,
// log2((n + 128) / (count + 0.5)) clamped to 1..11.
static void symbol_bits(const uint8_t *data, size_t n, uint32_t def, uint32_t out[256]) {
    if (n == 0 || n < MP_KHUFF_MIN_ARRAY) {
        for (int s = 0; s < 256; s++) out[s] = n == 0 ? def : 8 * ONE;
        return;
    }
    uint32_t hist[256] = {0};
    for (size_t i = 0; i < n; i++) hist[data[i]]++;
    int32_t top = (int32_t)log2_q16((uint32_t)(2 * n + 256));
    for (int s = 0; s < 256; s++) {
        int32_t b = top - (int32_t)log2_q16(2 * hist[s] + 1);
        if (b < 1 << 16) b = 1 << 16;
        if (b > 11 << 16) b = 11 << 16;
        out[s] = ((uint32_t)b + 32) >> 6;
    }
}

// Costs::measured: prices from what a parse actually produced.
static void measured(mp_kenc *k) {
    costs *c = &k->costs;
    uint32_t sub[256];
    symbol_bits(k->lits, k->n_lits, 8 * ONE, c->lit);
    symbol_bits(k->delta_lits, k->n_lits, 8 * ONE, sub);
    uint64_t raw_sum = 0, sub_sum = 0;
    for (size_t i = 0; i < k->n_lits; i++) {
        raw_sum += c->lit[k->lits[i]];
        sub_sum += sub[k->delta_lits[i]];
    }
    c->delta = sub_sum < raw_sum;
    if (c->delta) memcpy(c->lit, sub, sizeof sub);
    symbol_bits(k->cmd_bytes, k->n_cmds, 6 * ONE, c->cmd);
    symbol_bits(k->offs_codes, k->n_offs, 5 * ONE, c->offs);
    symbol_bits(k->lens, k->n_lens, 6 * ONE, c->lens);
}

// Costs::len_value: a lengths-array value v, escaping past 254.
static uint32_t len_value(const costs *c, size_t v) {
    if (v < 255) return c->lens[v];
    return c->lens[255] + (2 * bitlen((uint32_t)(v - 255 + 64)) - 7) * ONE;
}

// Costs::matched: a match's command and lengths entries after `run` literals, reusing recent
// distance `kind` (0-2) or a new one (3; the caller adds the offset).
static uint32_t matched(const costs *c, uint32_t run, size_t len, unsigned kind) {
    unsigned lit_code = run < 3 ? run : 3, len_code = len - 2 < 15 ? (unsigned)(len - 2) : 15;
    uint32_t bits = c->cmd[kind << 6 | len_code << 2 | lit_code];
    if (run >= 3) bits += len_value(c, run - 3);
    if (len_code == 15) bits += len_value(c, len - 17);
    return bits;
}

// ---- the optimal parse --------------------------------------------------------------------------

static int reserve(mp_kenc *k, size_t need) {
    if (need <= k->cands_cap) return 0;
    size_t cap = k->cands_cap ? k->cands_cap : 1u << 19;
    while (cap < need) cap *= 2;
    if (cap > CAND_CAP + HALF) cap = CAND_CAP + HALF;
    cand *c = realloc(k->cands, cap * sizeof *c);
    if (!c) return -1;
    k->cands = c;
    k->cands_cap = cap;
    return 0;
}

// kraken.rs all_candidates: each position's hash-chain candidates, searched before the position
// is inserted. Positions inside a match of NICE_LEN or more found earlier get none. 0, or -1 out of
// memory.
static int all_candidates(mp_kenc *k, const uint8_t *buf, size_t blen, size_t from, size_t end) {
    cand found[128];
    size_t skip_until = from;
    k->ncands = 0;
    for (size_t p = from; p < end; p++) {
        k->starts[p - from] = (uint32_t)k->ncands;
        if (p >= skip_until) {
            size_t nf = candidates(k, buf, p, end, found);
            if (nf) {
                if (k->ncands + nf > CAND_CAP) {   // past the cap: only the longest (the last)
                    found[0] = found[nf - 1];
                    nf = 1;
                }
                if (reserve(k, k->ncands + nf) != 0) return -1;
                memcpy(k->cands + k->ncands, found, nf * sizeof *found);
                k->ncands += nf;
                size_t l = found[nf - 1].len;   // the longest, so the farthest any of them reaches
                if (l >= NICE_LEN && p + l > skip_until) skip_until = p + l;
            }
        }
        insert(k, buf, blen, p);
    }
    k->starts[end - from] = (uint32_t)k->ncands;
    return 0;
}

static void relax(node *to, uint32_t cost, size_t len, uint32_t dist, const uint32_t recent[3]) {
    if (cost < to->cost) {
        to->cost = cost;
        to->len = (uint32_t)len;
        to->dist = dist;
        memcpy(to->recent, recent, sizeof to->recent);
        to->run = 0;
    }
}

// The lengths of a match of l bytes worth pricing from lo (kraken.rs priced_lengths): each short
// one, whose command byte differs, and the whole match; past 18 a cut saves only a lengths-array
// difference, and a match of NICE_LEN or more is priced whole only.
static void price(node *nodes, size_t i, const costs *c, uint32_t run, size_t lo, size_t l, uint32_t dist,
                  const uint32_t recent[3], unsigned kind, uint32_t extra) {
    uint32_t base = nodes[i].cost;
    size_t short_end = l >= NICE_LEN ? lo : (l < SHORT_CUTS ? l : SHORT_CUTS) + 1;
    for (size_t len = lo; len < short_end; len++)
        relax(&nodes[i + len], base + matched(c, run, len, kind) + extra, len, dist, recent);
    if (l >= lo && l >= short_end) relax(&nodes[i + l], base + matched(c, run, l, kind) + extra, l, dist, recent);
}

// kraken.rs parse_optimal: the cheapest path through every literal and match choice at k->costs.
// Each position keeps the recent distances of the cheapest path reaching it, so recent-distance
// matches and delta literals are priced as the decoder will see them. The commands into out; their
// count.
static size_t parse_optimal(mp_kenc *k, const uint8_t *buf, size_t from, size_t end, cmd *out) {
    const costs *c = &k->costs;
    node *nodes = k->nodes;
    size_t n = end - from, skip_until = 0;
    for (size_t i = 1; i <= n; i++) nodes[i].cost = INF;
    nodes[0] = (node){0, 0, 0, {8, 8, 8}, 0};
    for (size_t i = 0; i < n; i++) {
        size_t p = from + i;
        node nd = nodes[i];
        uint8_t byte = c->delta ? (uint8_t)(buf[p] - buf[p - nd.recent[0]]) : buf[p];
        uint32_t lit = nd.cost + c->lit[byte];
        if (lit < nodes[i + 1].cost) {
            nodes[i + 1] = nd;
            nodes[i + 1].cost = lit;
            nodes[i + 1].len = nodes[i + 1].dist = 0;
            nodes[i + 1].run = nd.run + 1;
        }
        // inside a long match already priced, searching again would find the same match from every
        // position (quadratic on long runs); literals still relax
        if (p + 2 > end || p < skip_until) continue;
        // recent distances: no offset to send, so every length from 2 is worth pricing
        for (unsigned kind = 0; kind < 3; kind++) {
            uint32_t d = nd.recent[kind];
            if (d > p || (kind > 0 && nd.recent[0] == d) || (kind > 1 && nd.recent[1] == d)) continue;
            size_t l = match_len(buf, p - d, p, end);
            if (l < 2) continue;
            if (l >= NICE_LEN && p + l > skip_until) skip_until = p + l;
            uint32_t recent[3] = {nd.recent[0], nd.recent[1], nd.recent[2]};
            remember(recent, d);
            price(nodes, i, c, nd.run, 2, l, d, recent, kind, 0);
        }
        // new distances: the chain's candidates grow longer as they grow farther, so each length is
        // priced only with the nearest candidate that reaches it, the cheapest offset
        size_t next_len = MIN_MATCH;
        for (uint32_t j = k->starts[i]; j < k->starts[i + 1]; j++) {
            size_t l = k->cands[j].len;
            uint32_t d = k->cands[j].dist;
            if (l >= NICE_LEN && p + l > skip_until) skip_until = p + l;
            if (recent_kind(nd.recent, d) < 3) {
                if (l + 1 > next_len) next_len = l + 1;
                continue;
            }
            uint32_t x;
            unsigned nbits;
            uint32_t code = offset_code(d, &x, &nbits);
            uint32_t recent[3] = {d, nd.recent[0], nd.recent[1]};
            price(nodes, i, c, nd.run, next_len, l, d, recent, 3, c->offs[code] + nbits * ONE);
            if (l + 1 > next_len) next_len = l + 1;
        }
    }
    // walk the cheapest path back from the end, then turn it around
    size_t m = 0;
    for (size_t i = n; i > 0;) {
        const node *nd = &nodes[i];
        if (nd->len == 0) {
            i--;
        } else {
            out[m].lit = (uint32_t)(i - nd->len);   // where the match starts, for now
            out[m].len = nd->len;
            out[m].dist = nd->dist;
            m++;
            i -= nd->len;
        }
    }
    for (size_t a = 0, b = m; a + 1 < b; a++, b--) {
        cmd t = out[a];
        out[a] = out[b - 1];
        out[b - 1] = t;
    }
    uint32_t anchor = 0;
    for (size_t j = 0; j < m; j++) {
        uint32_t at = out[j].lit;
        out[j].lit = at - anchor;
        anchor = at + out[j].len;
    }
    return m;
}

// ---- one half -----------------------------------------------------------------------------------

// BitWriter::put_length: a length escape, v + 64 in b bits after b - 7 zero bits.
static void put_length(mp_kbits *w, uint32_t v) {
    uint32_t y = v + 64;
    unsigned b = bitlen(y);
    mp_kbits_put(w, 0, b - 7);
    mp_kbits_put(w, y, b);
}

// kraken.rs encode_half: the half buf[start..end) of a block of blen bytes (matches may reach back
// into the block's even half), with the seed for the block's first half, into out (room for
// end - start bytes). *stored is its length, 0 when the half is to be stored raw (it would not save
// 2%, or breaks a limit); *delta is its literal mode. 0, -1 out of memory, -2 an internal error.
static int encode_half(mp_kenc *k, mp_kenc_level level, const uint8_t *buf, size_t blen, size_t start, size_t end,
                       int seed, uint8_t *out, size_t *stored, int *delta) {
    size_t data_start = seed ? start + SEED : start;
    *stored = 0;
    *delta = 0;
    if (end < data_start + 16) return 0;
    for (size_t i = start; i < data_start; i++) insert(k, buf, blen, i);
    cmd *win = k->cmds[0];
    size_t nwin;
    if (level == MP_KENC_FAST) {
        nwin = parse_lazy(k, buf, blen, data_start, end, 1, win);
    } else {
        // Seed the prices from a lazy parse, re-price from each optimal pass, and keep whichever
        // parse codes smallest: prices from one parse can mislead the next (delta literals look
        // nearly free where a recent-distance match would have fit).
        int passes = level == MP_KENC_SMALLEST ? 3 : 2;
        if (all_candidates(k, buf, blen, data_start, end) != 0) return -1;
        nwin = parse_lazy(k, buf, blen, data_start, end, 0, win);
        make_streams(k, buf, data_start, end, win, nwin);
        size_t win_size = coded_size(k);
        measured(k);
        for (int pass = 0; pass < passes; pass++) {
            cmd *t = win == k->cmds[0] ? k->cmds[1] : k->cmds[0];
            size_t nt = parse_optimal(k, buf, data_start, end, t);
            make_streams(k, buf, data_start, end, t, nt);
            size_t size = coded_size(k);
            measured(k);   // re-priced from this pass, even if it lost
            if (size < win_size) {
                win_size = size;
                win = t;
                nwin = nt;
            }
        }
    }
    make_streams(k, buf, data_start, end, win, nwin);
    if (k->n_esc > MAX_ESCAPES) return 0;
    // the offset bits and the escapes alternate between a forward and a backward stream
    uint64_t of = 0, ob = 0, ef = 0, eb = 0;
    for (size_t j = 0; j < k->n_offs; j++) *(j % 2 ? &ob : &of) += k->offs_nbits[j];
    for (size_t j = 0; j < k->n_esc; j++) *(j % 2 ? &eb : &ef) += 2 * bitlen(k->escapes[j] + 64) - 7;
    size_t excess = (size_t)((ef + 7) / 8 + (eb + 7) / 8);
    if (excess > MAX_EXCESS) return 0;
    // Literal mode 0 when delta-coding makes the literals smaller: structured data (vertices,
    // tables) often repeats with small differences at the distance it last matched.
    size_t lit_raw = array_size(k, k->lits, k->n_lits), lit_sub = array_size(k, k->delta_lits, k->n_lits);
    int dl = lit_sub < lit_raw;
    size_t total = (seed ? SEED : 0) + (excess > 0x1F ? 2 : 1) + (dl ? lit_sub : lit_raw) +
                   array_size(k, k->cmd_bytes, k->n_cmds) + array_size(k, k->offs_codes, k->n_offs) +
                   array_size(k, k->lens, k->n_lens) + (size_t)((of + 7) / 8 + (ob + 7) / 8) + excess;
    // Compressed only when it saves at least 2%: below that the console would decode a half to gain
    // almost nothing, where a raw half is a plain copy. (The decoder also wants 13 bytes of chunk.)
    size_t raw = end - start;
    if (total + raw / 50 >= raw || total < 13) return 0;

    size_t p = 0;
    if (seed) {
        memcpy(out, buf + start, SEED);
        p = SEED;
    }
    if (excess > 0x1F) {
        // count = lo (0x20..0x3F) + hi * 0x20, lo > 0x1F signalling the continuation byte
        size_t hi = (excess - 0x20) / 0x20;
        out[p++] = (uint8_t)(0x80 | (excess - hi * 0x20));
        out[p++] = (uint8_t)hi;
    } else {
        out[p++] = (uint8_t)(0x80 | excess);
    }
    p += put_array(k, out + p, dl ? k->delta_lits : k->lits, k->n_lits);
    p += put_array(k, out + p, k->cmd_bytes, k->n_cmds);
    p += put_array(k, out + p, k->offs_codes, k->n_offs);
    p += put_array(k, out + p, k->lens, k->n_lens);
    for (int s = 0; s < 2; s++) {   // the offset bits, then the escapes
        mp_kbits f = {out + p, 0, 0, 0}, b = {k->scratch, 0, 0, 0};
        size_t count = s == 0 ? k->n_offs : k->n_esc;
        for (size_t j = 0; j < count; j++) {
            mp_kbits *w = j % 2 ? &b : &f;
            if (s == 0)
                mp_kbits_put(w, k->offs_bits[j], k->offs_nbits[j]);
            else
                put_length(w, k->escapes[j]);
        }
        p += mp_kbits_finish(&f);
        size_t nb = mp_kbits_finish(&b);
        for (size_t j = 0; j < nb; j++) out[p++] = k->scratch[nb - 1 - j];
    }
    if (p != total) return -2;
    *stored = total;
    *delta = dl;
    return 0;
}

// ---- the form check -----------------------------------------------------------------------------

static int refuse(const char **why, const char *w) {
    if (why) *why = w;
    return 0;
}

// One array at h[*p .. main_end): raw with the 3-byte header or Huffman type 2 with the 5-byte one
// and the accepted table; its bytes into out (at most cap). The decoded length, or -1 with *why.
static long read_array(const uint8_t *h, size_t *p, size_t main_end, size_t cap, int offsets, uint8_t *out,
                       const char **why) {
    if (*p + 3 > main_end) return refuse(why, "truncated") - 1;
    uint8_t b0 = h[*p];
    // before the offsets array a byte of 0x80 or more is the scaling marker; elsewhere it is the
    // 2-byte raw or 3-byte Huffman header
    if (b0 & 0x80) return refuse(why, offsets ? "scaled_offsets" : "short_header") - 1;
    if (b0 >> 4 == 0) {
        size_t n = (size_t)b0 << 16 | (size_t)h[*p + 1] << 8 | h[*p + 2];
        if (n > 0x3FFFF || n > cap) return refuse(why, "array_size") - 1;
        if (*p + 3 + n > main_end) return refuse(why, "truncated") - 1;
        if (n) memcpy(out, h + *p + 3, n);
        *p += 3 + n;
        return (long)n;
    }
    if (b0 >> 4 != 2) return refuse(why, "array_type") - 1;
    if (*p + 5 > main_end) return refuse(why, "truncated") - 1;
    uint32_t v = (uint32_t)h[*p + 1] << 24 | (uint32_t)h[*p + 2] << 16 | (uint32_t)h[*p + 3] << 8 | h[*p + 4];
    size_t src = v & 0x3FFFF, dst = (((v >> 18) | (uint32_t)b0 << 14) & 0x3FFFF) + 1;
    if (dst < MP_KHUFF_MIN_ARRAY) return refuse(why, "small_huffman") - 1;
    if (src >= dst || dst > cap) return refuse(why, "array_size") - 1;
    if (*p + 5 + src > main_end) return refuse(why, "truncated") - 1;
    if (!mp_khuff_check(h + *p + 5, src, dst, out, why)) return -1;
    *p += 5 + src;
    return (long)dst;
}

// Bit `at` of an MSB-first stream over h[lo..hi), forward or (stored reversed) backward.
static unsigned stream_bit(const uint8_t *h, size_t lo, size_t hi, int back, size_t at) {
    size_t byte = at >> 3;
    if (byte >= hi - lo) return 0;
    return (unsigned)((back ? h[hi - 1 - byte] : h[lo + byte]) >> (7 - (at & 7))) & 1u;
}

// mp_kenc_form_ok with its working space (2.25 * HALF bytes).
static int form(const uint8_t *h, size_t len, size_t raw_len, int even, const char **why, uint8_t *scratch) {
    if (why) *why = NULL;
    if (len < 13) return refuse(why, "too_short");
    if (raw_len == 0 || raw_len > HALF || (even && raw_len <= SEED)) return refuse(why, "bad_length");
    size_t p = even ? SEED : 0;
    uint8_t flag = h[p++];
    if ((flag & 0xC0) != 0x80) return refuse(why, "excess_framing");
    size_t e = flag & 0x3Fu;
    if (e > 0x1F) e += (size_t)h[p++] * 0x20;
    if (e > MAX_EXCESS) return refuse(why, "excess_framing");
    if (e > len - p) return refuse(why, "truncated");
    size_t main_end = len - e;
    uint8_t *tmp = scratch, *offs = scratch + HALF, *lens = scratch + 2 * HALF;
    long n_lits = read_array(h, &p, main_end, raw_len, 0, tmp, why);
    if (n_lits < 0) return 0;
    long n_cmds = read_array(h, &p, main_end, raw_len, 0, tmp, why);
    if (n_cmds < 0) return 0;
    // a new offset (kind 3) never carries a match under 4 bytes; a recent one may be 2 (the check's
    // own bound, apart from the parsers' MIN_MATCH)
    for (long i = 0; i < n_cmds; i++)
        if (tmp[i] >> 6 == 3 && ((tmp[i] >> 2) & 15) + 2 < 4) return refuse(why, "short_new_offset");
    long n_offs = read_array(h, &p, main_end, (size_t)n_cmds, 1, offs, why);
    if (n_offs < 0) return 0;
    long n_lens = read_array(h, &p, main_end, raw_len / 4, 0, lens, why);
    if (n_lens < 0) return 0;
    // the offsets' extra bits, alternately forward and backward, fill what is left exactly
    uint64_t f = 0, b = 0;
    for (long i = 0; i < n_offs; i++) {
        if (offs[i] >= 0xF0) return refuse(why, "offset_code");   // the large-distance form
        *(i % 2 ? &b : &f) += (unsigned)(offs[i] >> 4) + 4;
    }
    if ((f + 7) / 8 + (b + 7) / 8 != main_end - p) return refuse(why, "offset_seam");
    // the escapes, one per 255 in the lengths array, alternately forward and backward
    size_t esc = 0;
    for (long i = 0; i < n_lens; i++) esc += lens[i] == 255;
    if (esc > MAX_ESCAPES) return refuse(why, "escapes");
    size_t at[2] = {0, 0};
    for (size_t i = 0; i < esc; i++) {
        int back = (int)(i % 2);
        unsigned z = 0;
        while (z <= 12 && stream_bit(h, main_end, len, back, at[back] + z) == 0) z++;
        if (z > 12) return refuse(why, "excess_seam");
        at[back] += 2 * z + 7;
    }
    if ((at[0] + 7) / 8 + (at[1] + 7) / 8 != e) return refuse(why, "excess_seam");
    if (len + raw_len / 50 >= raw_len) return refuse(why, "not_smaller");
    return 1;
}

int mp_kenc_form_ok(const uint8_t *half, size_t len, size_t raw_len, int even, const char **why) {
    if (!half) return refuse(why, "too_short");
    uint8_t *scratch = malloc(SCRATCH);
    if (!scratch) return refuse(why, "out_of_memory");
    int ok = form(half, len, raw_len, even, why, scratch);
    free(scratch);
    return ok;
}

// ---- a block ------------------------------------------------------------------------------------

int mp_kenc_flags(const mp_kenc_info *b) {
    int f = (b->h[0].lz ? MP_KRAKEN_NEWLZ0 : 0) | (b->h[0].delta ? MP_KRAKEN_SUB0 : 0);
    if (b->halves == 2) f |= (b->h[1].lz ? MP_KRAKEN_NEWLZ1 : 0) | (b->h[1].delta ? MP_KRAKEN_SUB1 : 0);
    return f;
}

size_t mp_kenc_first(const mp_kenc_info *b) { return b->h[0].len; }

// kraken.rs encode_block_at, then the decode and the form check kraken_image.rs makes before a block
// is kept.
int mp_kenc_block(mp_kenc *k, mp_kenc_level level, const uint8_t *src, size_t len, uint8_t *out, size_t *out_len,
                  mp_kenc_info *info, mp_err *e) {
    if (!k || !src || !out || !out_len || !info || len == 0 || len > MP_KENC_BLOCK || (unsigned)level > 3) {
        mp_err_set(e, "Kraken encoder: bad arguments (a block of %zu bytes, level %d)", len, (int)level);
        return -1;
    }
    memset(info, 0, sizeof *info);
    size_t even_end = len < HALF ? len : HALF, at = 0;
    info->halves = len > HALF ? 2 : 1;
    k->chain = level == MP_KENC_FAST ? 16 : level == MP_KENC_BALANCED ? 32 : 128;
    for (int h = 0; h < info->halves; h++) {
        size_t start = h ? HALF : 0, end = h ? len : even_end, stored = 0;
        int delta = 0;
        if (level != MP_KENC_STORED) {
            memset(k->head, 0xFF, sizeof k->head);
            // the odd half may reach back into the even half, so its matcher starts out knowing it
            if (h)
                for (size_t i = 0; i < even_end; i++) insert(k, src, len, i);
            int rc = encode_half(k, level, src, len, start, end, h == 0, out + at, &stored, &delta);
            if (rc == -1) {
                mp_err_set(e, "out of memory");
                return -1;
            }
            if (rc != 0) {
                mp_err_set(e, "Kraken encoder: half %d of a block of %zu bytes came out the wrong length", h, len);
                return -1;
            }
        }
        if (stored == 0) {   // raw: the logical bytes as they are
            memcpy(out + at, src + start, end - start);
            stored = end - start;
        } else {
            info->h[h].lz = 1;
            info->h[h].delta = (uint8_t)delta;
        }
        info->h[h].len = (uint32_t)stored;
        at += stored;
    }
    *out_len = at;

    // Every block is decoded and compared before it is kept, and every LZ half uses only the forms
    // the console accepts (the engine's decoder reads more than those).
    int rc = mp_kraken_decode(k->dec, out, at, mp_kenc_flags(info), mp_kenc_first(info), k->check, len);
    if (rc != MP_KRAKEN_OK || memcmp(k->check, src, len) != 0) {
        mp_err_set(e, "Kraken encoder: a block of %zu bytes at level %d does not decode back (%d)", len, (int)level,
                   rc);
        return -1;
    }
    at = 0;
    for (int h = 0; h < info->halves; h++) {
        const char *why = NULL;
        size_t raw = h ? len - HALF : even_end;
        if (info->h[h].lz && !form(out + at, info->h[h].len, raw, h == 0, &why, k->scratch)) {
            mp_err_set(e, "Kraken encoder: half %d of a block of %zu bytes uses a form the console refuses (%s)", h,
                       len, why ? why : "?");
            return -1;
        }
        at += info->h[h].len;
    }
    return 0;
}
