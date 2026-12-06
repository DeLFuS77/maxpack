// SPDX-License-Identifier: GPL-3.0-or-later
// The Kraken encoder (mp_kraken_enc.c): every level round-trips through the engine's decoder
// (mp_kraken.c) over text, records, noise, zeros and a mix at the lengths around a half; stored
// halves are the bytes as they are; noise stays raw and zeros and text shrink; the Huffman arrays
// use the "old, full" table; the strict form check refuses each form the console refuses (halves
// built by hand, most of which the engine's decoder still reads) and passes every half the encoder
// wrote; the bytes do not depend on the run, the object or the machine (digests pinned from this
// encoder's own output).
//
// Several cases are ported from phantomptr/ps5upload (GPL-3.0-or-later), the tests of
// engine/crates/ps5upload-fpkg/src/kraken.rs at 0341b87: its `records` and mixed block,
// delta_literals_are_chosen_where_they_help, slower_levels_are_not_larger, the walk of
// halves_use_only_the_accepted_forms and its 13-byte odd half. ps5upload's encoder is written from
// powzix/ooz (GPL-3.0-or-later, Copyright (C) 2016, Powzix).
//
// No byte-for-byte vectors from upstream at Fast: ps5upload's own tests hold no encoder output, only
// decoder inputs (its all-zero entropy half and the 13-byte odd half with 2-byte headers, the latter
// reused below as a refusal).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_kraken.h"
#include "mp_kraken_enc.h"
#include "mp_test.h"

#define HALF MP_KENC_HALF
#define BLOCK MP_KENC_BLOCK

enum { IN_TEXT, IN_RECORDS, IN_NOISE, IN_ZEROS, IN_MIX, IN_COUNT };
static const char *const IN_NAME[IN_COUNT] = {"text", "records", "noise", "zeros", "mix"};
static const size_t LENS[] = {1, 13, 4096, HALF - 1, HALF, HALF + 1, BLOCK};
static const mp_kenc_level LEVELS[] = {MP_KENC_STORED, MP_KENC_FAST, MP_KENC_BALANCED, MP_KENC_SMALLEST};

static uint8_t *g_in[IN_COUNT];   // each input, a whole block; a length takes its prefix
static uint8_t *g_out, *g_dec;
static mp_kraken *g_dk;
static mp_kenc *g_k;
static size_t g_form_checked, g_form_failed;   // the LZ halves enc_round_trip passed to the form check

static uint32_t xorshift(uint32_t *s) {
    *s ^= *s << 13;
    *s ^= *s >> 17;
    *s ^= *s << 5;
    return *s;
}

static void noise(uint8_t *d, size_t n, uint32_t seed) {
    for (size_t i = 0; i < n; i++) d[i] = (uint8_t)xorshift(&seed);
}

static void le32(uint8_t *p, uint32_t v) {
    for (int i = 0; i < 4; i++) p[i] = (uint8_t)(v >> (8 * i));
}

// Repeated English sentences, numbered.
static void text(uint8_t *d, size_t n) {
    static const char *const S[] = {
        "The quick brown fox jumps over the lazy dog. ",
        "A journey of a thousand miles begins with a single step. ",
        "All that glitters is not gold, and not all who wander are lost. ",
        "The rain in the valley falls mainly on the fields of wheat.\n",
        "Every morning the baker opens the shop before the sun rises. ",
    };
    size_t at = 0;
    for (unsigned i = 0; at < n; i++) {
        char line[160];
        int w = snprintf(line, sizeof line, "%u. %s", i, S[i % 5]);
        for (int j = 0; j < w && at < n; j++) d[at++] = (uint8_t)line[j];
    }
}

// A 37-byte struct with a counter.
static void records37(uint8_t *d, size_t n) {
    uint8_t r[37];
    size_t at = 0;
    for (uint32_t i = 0; at < n; i++) {
        le32(r, i);
        le32(r + 4, i * 13u + 1000u);
        r[8] = (uint8_t)(i / 5);
        r[9] = (uint8_t)(i / 1280);
        memcpy(r + 10, "record name ", 12);
        le32(r + 22, 0x3F800000u + i * 256u);
        for (int j = 26; j < 37; j++) r[j] = (uint8_t)(j == 26 ? i % 7 : j == 30 ? 0xAA : 0);
        for (int j = 0; j < 37 && at < n; j++) d[at++] = r[j];
    }
}

// ps5upload's `records`: 32-bit fields stepping by small amounts, what delta literals are for.
static void records12(uint8_t *d, size_t n) {
    uint8_t r[12];
    size_t at = 0;
    for (uint32_t i = 0; at < n; i++) {
        le32(r, i * 3u);
        le32(r + 4, 1000u + i / 7u);
        r[8] = (uint8_t)(i % 5);
        r[9] = 0x40;
        r[10] = r[11] = 0;
        for (int j = 0; j < 12 && at < n; j++) d[at++] = r[j];
    }
}

// ps5upload's mixed block: noise, records, a run of zeros, and a copy of the even half in the odd.
static void mix(uint8_t *d) {
    noise(d, BLOCK, 3);
    records37(d + 5000, 55000);
    memset(d + HALF + 100, 0, 39900);
    memcpy(d + HALF + 50000, d + 1000, 20000);
}

static int setup(void) {
    if (g_k) return 1;
    for (int i = 0; i < IN_COUNT; i++)
        if (!(g_in[i] = calloc(BLOCK, 1))) return 0;
    g_out = malloc(MP_KENC_OUT_MAX);
    g_dec = malloc(BLOCK);
    g_dk = mp_kraken_new();
    g_k = mp_kenc_new();
    if (!g_out || !g_dec || !g_dk || !g_k) return 0;
    text(g_in[IN_TEXT], BLOCK);
    records37(g_in[IN_RECORDS], BLOCK);
    noise(g_in[IN_NOISE], BLOCK, 7);
    mix(g_in[IN_MIX]);
    return 1;
}

// Encodes src[0..len) and checks what every block must be: 0 back, the halves it should have and
// lengths that add up, and the decoder giving the input back.
static int enc(mp_kenc *k, mp_kenc_level level, const uint8_t *src, size_t len, size_t *out_len,
               mp_kenc_info *info) {
    mp_err e = {{0}};
    memset(info, 0xEE, sizeof *info);
    int rc = mp_kenc_block(k, level, src, len, g_out, out_len, info, &e);
    if (rc != 0) {
        MP_FAIL_("level %d, %zu bytes: %s", (int)level, len, e.msg);
        return 0;
    }
    int ok = 1;
    if (info->halves != (len > HALF ? 2 : 1)) ok = 0;
    size_t sum = info->h[0].len + (info->halves == 2 ? info->h[1].len : 0);
    if (sum != *out_len || *out_len > len) ok = 0;
    memset(g_dec, 0xAA, BLOCK);
    if (ok && (mp_kraken_decode(g_dk, g_out, *out_len, mp_kenc_flags(info), mp_kenc_first(info), g_dec, len) !=
                   MP_KRAKEN_OK ||
               memcmp(g_dec, src, len) != 0))
        ok = 0;
    if (!ok) MP_FAIL_("level %d, %zu bytes: %zu stored, halves %d, does not decode back", (int)level, len, *out_len,
                      info->halves);
    return ok;
}

MP_TEST(enc_round_trip) {
    if (!setup()) {
        MP_FAIL_("out of memory");
        return;
    }
    size_t lz = 0, delta = 0, blocks = 0;
    for (size_t l = 0; l < sizeof LEVELS / sizeof LEVELS[0]; l++)
        for (int in = 0; in < IN_COUNT; in++)
            for (size_t n = 0; n < sizeof LENS / sizeof LENS[0]; n++) {
                size_t len = LENS[n], out_len = 0;
                mp_kenc_info info;
                if (!enc(g_k, LEVELS[l], g_in[in], len, &out_len, &info)) {
                    fprintf(stderr, "      (%s)\n", IN_NAME[in]);
                    continue;
                }
                blocks++;
                size_t at = 0;
                for (int h = 0; h < info.halves; h++) {
                    size_t raw = h == 0 ? (len < HALF ? len : HALF) : len - HALF;
                    if (info.h[h].lz) {
                        const char *why = NULL;
                        g_form_checked++;
                        lz++;
                        delta += info.h[h].delta;
                        if (mp_kenc_form_ok(g_out + at, info.h[h].len, raw, h == 0, &why) != 1) {
                            g_form_failed++;
                            MP_FAIL_("%s, level %d, %zu bytes, half %d: form %s", IN_NAME[in], (int)LEVELS[l], len,
                                     h, why ? why : "?");
                        }
                    } else if (info.h[h].len != raw || info.h[h].delta) {
                        MP_FAIL_("%s, level %d, %zu bytes, half %d: raw half of %u bytes", IN_NAME[in],
                                 (int)LEVELS[l], len, h, info.h[h].len);
                    }
                    at += info.h[h].len;
                }
            }
    MP_CHECK(lz > 0);
    fprintf(stderr, "      (%zu blocks, %zu LZ halves, %zu with delta literals)\n", blocks, lz, delta);
}

MP_TEST(enc_stored) {
    if (!setup()) return;
    for (int in = 0; in < IN_COUNT; in++)
        for (size_t n = 0; n < sizeof LENS / sizeof LENS[0]; n++) {
            size_t len = LENS[n], out_len = 0;
            mp_kenc_info info;
            if (!enc(g_k, MP_KENC_STORED, g_in[in], len, &out_len, &info)) continue;
            MP_CHECK_EQ_U64(out_len, len);
            MP_CHECK(memcmp(g_out, g_in[in], len) == 0);
            for (int h = 0; h < info.halves; h++) MP_CHECK(info.h[h].lz == 0 && info.h[h].delta == 0);
            MP_CHECK_EQ_U64(mp_kenc_flags(&info), 0);
        }
}

static size_t enc_size(mp_kenc_level level, const uint8_t *src, size_t len, mp_kenc_info *info) {
    size_t out_len = 0;
    return enc(g_k, level, src, len, &out_len, info) ? out_len : 0;
}

MP_TEST(enc_rules) {
    if (!setup()) return;
    mp_kenc_info info;
    // noise stays raw at every level
    for (size_t l = 1; l < sizeof LEVELS / sizeof LEVELS[0]; l++) {
        MP_CHECK_EQ_U64(enc_size(LEVELS[l], g_in[IN_NOISE], BLOCK, &info), BLOCK);
        MP_CHECK(info.h[0].lz == 0 && info.h[1].lz == 0);
    }
    // zeros: both halves LZ
    size_t z = enc_size(MP_KENC_BALANCED, g_in[IN_ZEROS], BLOCK, &info);
    MP_CHECK(z > 0 && z < 200);
    for (int h = 0; h < 2; h++) MP_CHECK(info.h[h].lz == 1 && info.h[h].len >= 13);
    // text: under half its size, delta flags well formed
    size_t t = enc_size(MP_KENC_BALANCED, g_in[IN_TEXT], BLOCK, &info);
    MP_CHECK(t > 0 && t < BLOCK / 2);
    for (int h = 0; h < 2; h++) MP_CHECK(info.h[h].lz == 1 && info.h[h].delta <= 1);
    // ps5upload's delta_literals_are_chosen_where_they_help
    uint8_t *rec = malloc(BLOCK);
    records12(rec, BLOCK);
    MP_CHECK(enc_size(MP_KENC_BALANCED, rec, BLOCK, &info) > 0);
    MP_CHECK(info.h[0].delta || info.h[1].delta);
    // ps5upload's slower_levels_are_not_larger
    for (size_t k = 0; k < BLOCK; k += 11) rec[k] ^= (uint8_t)(k / 13);
    size_t fast = enc_size(MP_KENC_FAST, rec, BLOCK, &info);
    size_t balanced = enc_size(MP_KENC_BALANCED, rec, BLOCK, &info);
    size_t smallest = enc_size(MP_KENC_SMALLEST, rec, BLOCK, &info);
    MP_CHECK(balanced <= fast);
    MP_CHECK(smallest <= balanced + balanced / 200);
    fprintf(stderr, "      (zeros %zu, text %zu; records: fast %zu, balanced %zu, smallest %zu of %u)\n", z, t,
            fast, balanced, smallest, BLOCK);
    free(rec);
}

// Steps over the four arrays of an LZ half, as ps5upload's halves_use_only_the_accepted_forms does,
// counting the type-2 ones whose table starts "old, full" (bits 0, 1).
static int huffman_arrays(const uint8_t *b, size_t len, int even, int *full) {
    size_t p = even ? 8 : 0;
    int count = 0;
    if ((b[p] & 0x3F) > 0x1F) p++;
    p++;
    for (int k = 0; k < 4 && p + 5 <= len; k++) {
        uint8_t b0 = b[p];
        size_t body;
        if (b0 >> 4 == 2) {
            body = ((size_t)b[p + 1] << 24 | (size_t)b[p + 2] << 16 | (size_t)b[p + 3] << 8 | b[p + 4]) & 0x3FFFF;
            count++;
            *full += (b[p + 5] & 0xC0) == 0x40;
            p += 5 + body;
        } else {
            p += 3 + ((size_t)b[p] << 16 | (size_t)b[p + 1] << 8 | b[p + 2]);
        }
    }
    return count;
}

MP_TEST(enc_huffman_full_table) {
    if (!setup()) return;
    size_t out_len = 0;
    mp_kenc_info info;
    if (!enc(g_k, MP_KENC_BALANCED, g_in[IN_TEXT], BLOCK, &out_len, &info)) return;
    int huff = 0, full = 0;
    size_t at = 0;
    for (int h = 0; h < info.halves; h++) {
        if (info.h[h].lz) huff += huffman_arrays(g_out + at, info.h[h].len, h == 0, &full);
        at += info.h[h].len;
    }
    MP_CHECK(huff > 0);
    MP_CHECK_EQ_U64(full, huff);
    fprintf(stderr, "      (%d type-2 arrays, all with the full table)\n", huff);
}

// ---- hand-built halves -------------------------------------------------------------------------

typedef struct {
    uint8_t b[1024];
    size_t n;
    uint64_t acc;
    int bits;
} wbuf;

static void put(wbuf *w, const void *p, size_t n) {
    memcpy(w->b + w->n, p, n);
    w->n += n;
}
static void put1(wbuf *w, uint8_t v) { w->b[w->n++] = v; }
static void put_raw_hdr(wbuf *w, size_t n) {
    put1(w, (uint8_t)(n >> 16));
    put1(w, (uint8_t)(n >> 8));
    put1(w, (uint8_t)n);
}
// MSB-first bits into w->b, then flushed with zero padding
static void bits_msb(wbuf *w, uint32_t v, int n) {
    for (int i = n - 1; i >= 0; i--) {
        w->acc = w->acc << 1 | ((v >> i) & 1);
        if (++w->bits == 8) {
            put1(w, (uint8_t)w->acc);
            w->acc = 0;
            w->bits = 0;
        }
    }
}
static void bits_flush(wbuf *w) {
    if (w->bits) bits_msb(w, 0, 8 - w->bits);
}

// The base half: an even half of 279 zeros, its seed and one recent-offset match of 271 bytes.
static size_t base_half(wbuf *w, int scaled, int short_header) {
    static const uint8_t seed[8] = {0};
    memset(w, 0, sizeof *w);
    put(w, seed, 8);
    put1(w, 0x80);                                  // excess framing, no excess bytes
    if (short_header) put(w, "\x80\x00", 2);        // no literals, the 2-byte raw header
    else put_raw_hdr(w, 0);                         // no literals
    put(w, "\x00\x00\x01\x3C", 4);                  // one command: recent offset 0, length code 15
    if (scaled) put1(w, 0x80);                      // offsets "scaled by 1"
    put_raw_hdr(w, 0);                              // no new offsets
    put(w, "\x00\x00\x01\xFE", 4);                  // lengths: 254, a match of 17 + 254
    return 279;
}

// An even half of n literals 0, 1, 0, 1… as one Huffman array, two symbols of one bit each, with
// the full table or the sparse one (old form both).
static size_t huffman_half(wbuf *w, size_t n, int sparse) {
    static const uint8_t seed[8] = {0};
    wbuf t;
    memset(w, 0, sizeof *w);
    memset(&t, 0, sizeof t);
    bits_msb(&t, 0, 1);   // old table
    if (sparse) {
        bits_msb(&t, 0, 1);
        bits_msb(&t, 2, 8);   // two symbols
        bits_msb(&t, 0, 3);   // lengths in 0 bits: all 1
        bits_msb(&t, 0, 8);
        bits_msb(&t, 1, 8);
    } else {
        bits_msb(&t, 1, 1);    // full
        bits_msb(&t, 0, 2);    // forced bits 0
        bits_msb(&t, 1, 1);    // starts with used symbols
        bits_msb(&t, 3, 2);    // gamma(2): symbols 0 and 1
        bits_msb(&t, 0, 13);   // length 1 against an average of 8: zigzag 13
        bits_msb(&t, 1, 1);
        bits_msb(&t, 0, 9);    // length 1 against 6: zigzag 9
        bits_msb(&t, 1, 1);
        bits_msb(&t, 0, 6);    // gamma(254): the rest unused
        bits_msb(&t, 255, 8);
    }
    bits_flush(&t);
    // three LSB-first streams; symbol i goes to i % 3; symbol s is the 1-bit code s
    uint8_t s[3][64] = {{0}};
    size_t sn[3] = {0};
    for (size_t i = 0; i < n; i++) {
        size_t k = i % 3, bit = sn[k]++;
        s[k][bit / 8] |= (uint8_t)((i & 1) << (bit % 8));
    }
    size_t a = (sn[0] + 7) / 8, b = (sn[1] + 7) / 8, c = (sn[2] + 7) / 8;
    size_t body = t.n + 2 + a + b + c, d = n - 1;
    put(w, seed, 8);
    put1(w, 0x80);
    put1(w, (uint8_t)(0x20 | (d >> 14)));
    uint32_t v = (uint32_t)((d & 0x3FFF) << 18 | body);
    for (int i = 3; i >= 0; i--) put1(w, (uint8_t)(v >> (8 * i)));
    put(w, t.b, t.n);
    put1(w, (uint8_t)a);
    put1(w, (uint8_t)(a >> 8));
    put(w, s[0], a);
    put(w, s[2], c);
    for (size_t i = 0; i < b; i++) put1(w, s[1][b - 1 - i]);
    for (int k = 0; k < 3; k++) put_raw_hdr(w, 0);   // no commands, offsets or lengths
    return 8 + n;
}

// An even half with a new-offset match of mlen bytes 10 back, then a recent-offset match of 271
// bytes: "ABCDEFGH" (the seed), "IJ", then copies of those 10 bytes. Its decoded bytes into want.
static size_t new_offset_half(wbuf *w, unsigned mlen, uint8_t *want) {
    memset(w, 0, sizeof *w);
    put(w, "ABCDEFGH", 8);
    put1(w, 0x80);                                       // excess framing, no excess bytes
    put_raw_hdr(w, 2);                                   // literals "IJ"
    put(w, "IJ", 2);
    put_raw_hdr(w, 2);                                   // two commands:
    put1(w, (uint8_t)(3u << 6 | (mlen - 2) << 2 | 2));  // 2 literals, a new offset, mlen bytes
    put1(w, 0x3C);                                       // recent offset 0, length code 15
    put_raw_hdr(w, 1);                                   // the new offset: 10 + 248 = 16 * 16 + 2,
    put1(w, 0x02);                                       // code 0x02 and 4 extra bits 0000
    put_raw_hdr(w, 1);                                   // lengths: 254, a match of 17 + 254
    put1(w, 0xFE);
    put1(w, 0x00);                                       // the forward offset stream: 0000, padded
    size_t raw = 10 + mlen + 271;
    for (size_t i = 0; i < raw; i++) want[i] = i < 10 ? (uint8_t)"ABCDEFGHIJ"[i] : want[i - 10];
    return raw;
}

// An odd half whose lengths array holds `count` escapes (each 255 with an escape of 0 in the excess
// streams) and nothing else: the form check counts escapes, the decoder would refuse the rest.
static void escapes_half(uint8_t *h, size_t *len, size_t count) {
    size_t f = (count + 1) / 2, b = count / 2;
    size_t fb = (f * 7 + 7) / 8, bb = (b * 7 + 7) / 8, e = fb + bb, p = 0;
    size_t hi = (e - 0x20) / 0x20;
    h[p++] = (uint8_t)(0x80 | (e - hi * 0x20));
    h[p++] = (uint8_t)hi;
    memset(h + p, 0, 9);   // no literals, commands or offsets
    p += 9;
    h[p++] = (uint8_t)(count >> 16);
    h[p++] = (uint8_t)(count >> 8);
    h[p++] = (uint8_t)count;
    memset(h + p, 0xFF, count);
    p += count;
    // an escape of 0 is 64 in 7 bits, 1000000; forward stream, then the backward one reversed
    wbuf fw, bw;
    memset(&fw, 0, sizeof fw);
    memset(&bw, 0, sizeof bw);
    for (size_t i = 0; i < f; i++) bits_msb(&fw, 64, 7);
    for (size_t i = 0; i < b; i++) bits_msb(&bw, 64, 7);
    bits_flush(&fw);
    bits_flush(&bw);
    memcpy(h + p, fw.b, fw.n);
    p += fw.n;
    for (size_t i = 0; i < bw.n; i++) h[p++] = bw.b[bw.n - 1 - i];
    *len = p;
}

static void expect_refusal(const uint8_t *h, size_t len, size_t raw, int even, const char *want) {
    const char *why = NULL;
    int ok = mp_kenc_form_ok(h, len, raw, even, &why);
    if (ok != 0 || !why || strcmp(why, want) != 0)
        MP_FAIL_("expected a refusal \"%s\", got %d \"%s\"", want, ok, why ? why : "(null)");
}

// What the engine's decoder makes of an even half on its own.
static int decodes(const uint8_t *h, size_t len, size_t raw, int flags, const uint8_t *want) {
    memset(g_dec, 0xAA, raw);
    return mp_kraken_decode(g_dk, h, len, flags, 0, g_dec, raw) == MP_KRAKEN_OK && memcmp(g_dec, want, raw) == 0;
}

MP_TEST(enc_form_refusals) {
    if (!setup()) return;
    static uint8_t zeros[512], alt[512];
    for (size_t i = 0; i < sizeof alt; i++) alt[i] = (uint8_t)(i < 8 ? 0 : (i - 8) & 1);
    wbuf w;
    const char *why = NULL;

    // the base half passes, and decodes
    size_t raw = base_half(&w, 0, 0);
    MP_CHECK(mp_kenc_form_ok(w.b, w.n, raw, 1, &why) == 1);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, zeros));
    // the same with an offsets array scaled by 1 (0x80): the engine reads it, the console does not
    raw = base_half(&w, 1, 0);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, zeros));
    expect_refusal(w.b, w.n, raw, 1, "scaled_offsets");
    // a 2-byte raw header
    raw = base_half(&w, 0, 1);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, zeros));
    expect_refusal(w.b, w.n, raw, 1, "short_header");

    // a Huffman array of 300 bytes with the full table passes; under 256 bytes, or with the sparse
    // table, it decodes but is refused
    raw = huffman_half(&w, 300, 0);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, alt));
    MP_CHECK(mp_kenc_form_ok(w.b, w.n, raw, 1, &why) == 1);
    raw = huffman_half(&w, 240, 0);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, alt));
    expect_refusal(w.b, w.n, raw, 1, "small_huffman");
    raw = huffman_half(&w, 300, 1);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, alt));
    expect_refusal(w.b, w.n, raw, 1, "sparse_table");

    // ps5upload's 13-byte odd half ("xyz" with 2-byte headers) after a raw even half, and 12 bytes
    static const uint8_t odd[13] = {0x80, 0x80, 0x03, 'x', 'y', 'z', 0x80, 0x00, 0x00, 0x00, 0x00, 0x80, 0x00};
    uint8_t *blk = malloc(HALF + 13);
    memset(blk, 1, HALF);
    memcpy(blk + HALF, odd, 13);
    MP_CHECK(mp_kraken_decode(g_dk, blk, HALF + 13, MP_KRAKEN_NEWLZ1, HALF, g_dec, HALF + 3) == MP_KRAKEN_OK &&
             memcmp(g_dec + HALF, "xyz", 3) == 0);
    free(blk);
    expect_refusal(odd, 13, 3, 0, "short_header");
    expect_refusal(odd, 12, 3, 0, "too_short");

    // a new offset never carries a match under 4 bytes: a 3-byte one decodes but is refused, 4 passes
    static uint8_t want[512];
    raw = new_offset_half(&w, 3, want);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, want));
    expect_refusal(w.b, w.n, raw, 1, "short_new_offset");
    raw = new_offset_half(&w, 4, want);
    MP_CHECK(decodes(w.b, w.n, raw, MP_KRAKEN_NEWLZ0, want));
    MP_CHECK(mp_kenc_form_ok(w.b, w.n, raw, 1, &why) == 1);

    // 512 escapes are within the rule; 513 are not
    uint8_t *h = malloc(4096);
    size_t len = 0;
    escapes_half(h, &len, 512);
    MP_CHECK(mp_kenc_form_ok(h, len, HALF, 0, &why) == 1);
    escapes_half(h, &len, 513);
    expect_refusal(h, len, HALF, 0, "escapes");
    free(h);

    // a half that saves under 2% of its bytes is not kept compressed
    base_half(&w, 0, 0);
    expect_refusal(w.b, w.n, w.n, 1, "not_smaller");

    // and every half the encoder wrote in enc_round_trip passed
    MP_CHECK(g_form_checked > 0);
    MP_CHECK_EQ_U64(g_form_failed, 0);
}

// FNV-1a over a block's stored bytes and its halves' lengths and modes.
static uint64_t digest(const uint8_t *p, size_t n, const mp_kenc_info *info) {
    uint64_t h = 0xCBF29CE484222325ull;
    for (size_t i = 0; i < n; i++) h = (h ^ p[i]) * 0x100000001B3ull;
    for (int k = 0; k < 2; k++) {
        uint32_t v[3] = {info->h[k].len, info->h[k].lz, info->h[k].delta};
        for (int j = 0; j < 3; j++) h = (h ^ v[j]) * 0x100000001B3ull;
    }
    return h;
}

MP_TEST(enc_deterministic) {
    if (!setup()) return;
    // The same bytes on every machine: the text and mix blocks at fast, balanced and smallest, as
    // this encoder first wrote them (a change to the encoder's output must update these).
    static const uint64_t PINNED[2][3] = {
        {0x38699CC63EEBEEE4ull, 0x16D0065A2CF8FBF9ull, 0xBD9F9EE9AF3D46D9ull},
        {0xADA22DB190CC8A3Eull, 0x2758CE08829F744Eull, 0x2758CE08829F744Eull},
    };
    for (int in = 0; in < 2; in++)
        for (size_t l = 1; l < sizeof LEVELS / sizeof LEVELS[0]; l++) {
            size_t n = 0;
            mp_kenc_info info;
            if (!enc(g_k, LEVELS[l], g_in[in == 0 ? IN_TEXT : IN_MIX], BLOCK, &n, &info)) continue;
            uint64_t d = digest(g_out, n, &info);
            if (d != PINNED[in][l - 1])
                MP_FAIL_("%s at level %d: digest 0x%016" PRIx64 ", pinned 0x%016" PRIx64, in == 0 ? "text" : "mix",
                         (int)LEVELS[l], d, PINNED[in][l - 1]);
        }
    uint8_t *first = malloc(MP_KENC_OUT_MAX);
    mp_kenc *k2 = mp_kenc_new();
    if (!first || !k2) {
        MP_FAIL_("out of memory");
        return;
    }
    for (size_t l = 1; l < sizeof LEVELS / sizeof LEVELS[0]; l++) {
        size_t n1 = 0, n2 = 0, n3 = 0;
        mp_kenc_info i1, i2, i3;
        if (!enc(g_k, LEVELS[l], g_in[IN_MIX], BLOCK, &n1, &i1)) continue;
        memcpy(first, g_out, n1);
        if (!enc(g_k, LEVELS[l], g_in[IN_MIX], BLOCK, &n2, &i2)) continue;
        MP_CHECK(n1 == n2 && memcmp(first, g_out, n1) == 0 && memcmp(&i1, &i2, sizeof i1) == 0);
        // another object, after other work
        if (!enc(k2, LEVELS[l], g_in[IN_TEXT], BLOCK, &n3, &i3)) continue;
        if (!enc(k2, LEVELS[l], g_in[IN_MIX], BLOCK, &n3, &i3)) continue;
        MP_CHECK(n1 == n3 && memcmp(first, g_out, n1) == 0 && memcmp(&i1, &i3, sizeof i1) == 0);
    }
    mp_kenc_free(k2);
    free(first);
}

MP_TEST(enc_edges) {
    if (!setup()) return;
    uint8_t *d = calloc(BLOCK, 1);
    size_t out_len = 0;
    mp_kenc_info info;
    for (size_t l = 0; l < sizeof LEVELS / sizeof LEVELS[0]; l++) {
        // one 0xFF byte
        d[0] = 0xFF;
        if (enc(g_k, LEVELS[l], d, 1, &out_len, &info)) MP_CHECK(out_len == 1 && info.h[0].lz == 0);
        // eight distinct bytes, then zeros: the nearest match is 8 back
        for (int i = 0; i < 8; i++) d[i] = (uint8_t)(i + 1);
        memset(d + 8, 0, BLOCK - 8);
        if (enc(g_k, LEVELS[l], d, 4096, &out_len, &info) && LEVELS[l] != MP_KENC_STORED)
            MP_CHECK(info.h[0].lz == 1);
        enc(g_k, LEVELS[l], d, BLOCK, &out_len, &info);
        // an odd half that repeats the even half: its matches reach back 128 KiB
        noise(d, HALF, 11);
        memcpy(d + HALF, d, HALF);
        if (enc(g_k, LEVELS[l], d, BLOCK, &out_len, &info) && LEVELS[l] != MP_KENC_STORED)
            MP_CHECK(info.h[0].lz == 0 && info.h[1].lz == 1 && info.h[1].len < 64);
    }
    // what is not a block
    mp_err e = {{0}};
    MP_CHECK(mp_kenc_block(g_k, MP_KENC_FAST, d, 0, g_out, &out_len, &info, &e) == -1);
    MP_CHECK(mp_kenc_block(g_k, MP_KENC_FAST, d, BLOCK + 1, g_out, &out_len, &info, &e) == -1);
    free(d);
}

int main(void) {
    MP_RUN(enc_round_trip);
    MP_RUN(enc_stored);
    MP_RUN(enc_rules);
    MP_RUN(enc_huffman_full_table);
    MP_RUN(enc_form_refusals);
    MP_RUN(enc_deterministic);
    MP_RUN(enc_edges);
    for (int i = 0; i < IN_COUNT; i++) free(g_in[i]);
    free(g_out);
    free(g_dec);
    mp_kraken_free(g_dk);
    mp_kenc_free(g_k);
    MP_TEST_MAIN_END();
}
