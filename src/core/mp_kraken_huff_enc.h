// SPDX-License-Identifier: GPL-3.0-or-later
// Internal to mp_kraken_enc.c: Kraken's Huffman-coded arrays (type 2) in the one form the console's
// hardware decoder is known to accept (the "old, full" code-length table, code lengths 1-11, one
// split of three LSB-first streams), the MSB-first bit writer both files use, and the strict reader
// of that form for the encoder's form check.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken/huff.rs
// and kraken.rs (BitWriter) at 0341b87. ps5upload's encoder is written from powzix/ooz
// (GPL-3.0-or-later, Copyright (C) 2016, Powzix).
#ifndef MP_KRAKEN_HUFF_ENC_H
#define MP_KRAKEN_HUFF_ENC_H

#include <stddef.h>
#include <stdint.h>

// huff.rs MIN_ARRAY: on a FW 5.10 PS5, Huffman on arrays of every size froze the console at its
// first hardware-decoded read; with Huffman only on arrays of 256 bytes and up it played.
#define MP_KHUFF_MIN_ARRAY 256u
#define MP_KHUFF_MAX_ARRAY 0x40000u

// kraken.rs BitWriter: MSB-first, zero-padded to a byte at the end. p NULL only counts (n is then
// the byte count it would have written).
typedef struct {
    uint8_t *p;
    size_t n;
    uint64_t acc;
    unsigned bits;
} mp_kbits;

static inline void mp_kbits_put(mp_kbits *w, uint32_t v, unsigned bits) {
    if (bits == 0) return;
    w->acc = (w->acc << bits) | (v & (uint32_t)((1ull << bits) - 1));
    w->bits += bits;
    while (w->bits >= 8) {
        w->bits -= 8;
        if (w->p) w->p[w->n] = (uint8_t)(w->acc >> w->bits);
        w->n++;
    }
}

// finish: the last partial byte, its low bits zero. The length written.
static inline size_t mp_kbits_finish(mp_kbits *w) {
    if (w->bits > 0) {
        if (w->p) w->p[w->n] = (uint8_t)(w->acc << (8 - w->bits));
        w->n++;
        w->bits = 0;
    }
    return w->n;
}

// One array's coding, as huff.rs encode would write it.
typedef struct {
    uint32_t hist[3][256];   // the symbols of streams A, B and C (index i % 3)
    uint8_t lens[256];       // code lengths, 0 for an unused symbol
    unsigned fb;             // the table's forced_bits
    size_t table, a, b, c;   // the table's bytes and each stream's
    size_t body;             // what mp_khuff_write writes; 0 when the array is not Huffman-coded
} mp_khuff;

// Plans data[0..n) as a type-2 body (everything after the 5-byte header): its length, or 0 when
// huff.rs encode gives None (under MP_KHUFF_MIN_ARRAY, over MP_KHUFF_MAX_ARRAY, or stream A over
// 0xFFFF bytes). The caller keeps it only if it beats the raw array.
size_t mp_khuff_plan(mp_khuff *h, const uint8_t *data, size_t n);
// Writes the body h planned for the same data into out (h->body bytes).
void mp_khuff_write(const mp_khuff *h, const uint8_t *data, size_t n, uint8_t *out);

// Reads body[0..len), a type-2 body of n bytes, as only the accepted form: the old, full table
// with code lengths 1-11 filling the code space, and three streams that meet exactly. The bytes go
// to out (n bytes). 1, or 0 with *why ("new_table", "sparse_table", "code_length",
// "incomplete_code", "truncated", "huffman_streams").
int mp_khuff_check(const uint8_t *body, size_t len, size_t n, uint8_t *out, const char **why);

#endif
