// SPDX-License-Identifier: GPL-3.0-or-later
// Kraken encoder for the blocks of a PS5 package's inner image: each block of up to 256 KiB is two
// bare halves of up to 128 KiB (no Oodle stream or chunk headers; their lengths and modes go in the
// block's layout record), each raw or one Kraken LZ chunk body in the forms the console's hardware
// decoder accepts: the traditional offset code (never the 0x80 scaling byte), arrays raw with the
// 3-byte header or Huffman type 2 with the "old, full" code-length table only when the array is 256
// bytes or more, code lengths 1-11, no match closer than 8 bytes nor a new offset for one under 4,
// at most 512 length escapes, and a half kept compressed only when it saves 2% and is 13 bytes or
// more.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken.rs
// and kraken/huff.rs at 0341b87. ps5upload's encoder is written from powzix/ooz
// (GPL-3.0-or-later, Copyright (C) 2016, Powzix).
//
// No global state and no OS call: one mp_kenc per thread. The bytes depend only on the input and
// the level (the optimal parse prices in integer fixed point).
#ifndef MP_KRAKEN_ENC_H
#define MP_KRAKEN_ENC_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

#define MP_KENC_HALF 0x20000u
#define MP_KENC_BLOCK 0x40000u
#define MP_KENC_OUT_MAX (MP_KENC_BLOCK + 64u)

// ps5upload's Level: Stored (every half raw), Fast (a lazy parse), Balanced (an optimal parse
// priced twice; the default), Smallest (deeper match searches, priced three times).
typedef enum { MP_KENC_STORED = 0, MP_KENC_FAST = 1, MP_KENC_BALANCED = 2, MP_KENC_SMALLEST = 3 } mp_kenc_level;

// How one half is stored: its stored length; 1 if LZ (else raw, the logical bytes as they are); 1 if
// its literals are delta-coded (literal mode 0).
typedef struct {
    uint32_t len;
    uint8_t lz;
    uint8_t delta;
} mp_kenc_half;

// A block: halves is 1 (a block of 128 KiB or less) or 2; h[1] is zero when there is one.
typedef struct {
    mp_kenc_half h[2];
    uint8_t halves;
} mp_kenc_info;

typedef struct mp_kenc mp_kenc;
// About 9.5 MiB, and 4 to 33 MiB more for the match candidates once a block is encoded at balanced
// or smallest. NULL if out of memory.
mp_kenc *mp_kenc_new(void);
void mp_kenc_free(mp_kenc *k);   // k may be NULL

// Encodes src[0..len) (1 to 256 KiB) into out (MP_KENC_OUT_MAX bytes): the even half, then the odd
// half, back to back; *out_len is their sum (never more than len). Before it returns, the block is
// decoded with mp_kraken_decode and compared, and every LZ half passes mp_kenc_form_ok. 0, or -1
// with e set for bad arguments or an internal error (a half that does not round-trip or fails the
// form check; out then holds anything).
int mp_kenc_block(mp_kenc *k, mp_kenc_level level, const uint8_t *src, size_t len, uint8_t *out, size_t *out_len,
                  mp_kenc_info *info, mp_err *e);

// The flags mp_kraken_decode needs for the block (MP_KRAKEN_NEWLZ0/SUB0/NEWLZ1/SUB1, never
// MP_KRAKEN_RESTART1: the odd half has no seed and may reach into the even half).
int mp_kenc_flags(const mp_kenc_info *b);
// The first half's stored length (mp_kraken_decode's first_chunk).
size_t mp_kenc_first(const mp_kenc_info *b);

// 1 when half[0..len), an LZ half decoding to raw_len bytes (even: the block's first half, with the
// 8-byte seed), uses only the forms above; else 0 with *why (why may be NULL):
//   too_short       under 13 bytes;
//   bad_length      raw_len 0 or over 128 KiB, or an even half of 8 bytes or less;
//   excess_framing  no excess byte (0x80 | count), or more than 8191 excess bytes;
//   short_header    a 2-byte raw or 3-byte Huffman array header;
//   scaled_offsets  the 0x80 byte before the offsets array;
//   short_new_offset a command taking a new offset for a match under 4 bytes (a recent one may be 2);
//   array_type      an array neither raw (0) nor Huffman (2);
//   small_huffman   a Huffman array under 256 bytes;
//   new_table       the "new" code-length table;
//   sparse_table    the old table in its sparse form;
//   code_length     a code length outside 1-11, or a code-length table that does not read;
//   incomplete_code code lengths that do not fill the code space;
//   huffman_streams the three streams of a Huffman array do not meet;
//   truncated       an array or table that runs past the half;
//   array_size      an array larger than the decoder takes;
//   offset_code     an offset code of 0xF0 or more (the large-distance form);
//   offset_seam     the two offset bit streams do not meet;
//   escapes         more than 512 length escapes;
//   excess_seam     the two escape streams do not fill the excess bytes;
//   not_smaller     it saves under 2% of raw_len (len + raw_len / 50 >= raw_len);
//   out_of_memory   no room for the check's working space.
int mp_kenc_form_ok(const uint8_t *half, size_t len, size_t raw_len, int even, const char **why);

#endif
