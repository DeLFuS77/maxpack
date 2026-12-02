// SPDX-License-Identifier: GPL-3.0-or-later
// The PFSC encoder: streams read back through the engine's PFSC reader, the same bytes for any
// number of workers, the header and table, raw blocks, a block reserved and patched at the end, a
// table past the first 64 KiB, and the block count it holds the caller to.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_image.h"
#include "mp_pfsc_enc.h"
#include "mp_platform.h"
#include "mp_test.h"

#define DIR MP_TEST_TMP "/pfsc_enc"
#define BS 65536u
#define AT (6u * BS)   // where the stream starts in its file, as in a .ffpfsc

static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }

static uint32_t rnd(uint32_t *s) {
    *s ^= *s << 13;
    *s ^= *s >> 17;
    *s ^= *s << 5;
    return *s;
}

// nblocks blocks of mixed data: text, zeros, noise and a byte pattern, in stretches that do not
// follow block boundaries (malloc'd).
static uint8_t *mixed(uint64_t nblocks) {
    static const char words[] = "copper vale opens the gate of the old mill; ";
    size_t n = (size_t)nblocks * BS;
    uint8_t *b = malloc(n);
    uint32_t s = 12345;
    for (size_t i = 0; b && i < n;) {
        size_t run = 1000 + rnd(&s) % 200000, kind = rnd(&s) % 4;
        if (run > n - i) run = n - i;
        for (size_t k = 0; k < run; k++, i++) {
            if (kind == 0) b[i] = (uint8_t)words[i % (sizeof words - 1)];
            else if (kind == 1) b[i] = 0;
            else if (kind == 2) b[i] = (uint8_t)rnd(&s);
            else b[i] = (uint8_t)((i * 7 + 3) & 0xFF);
        }
    }
    return b;
}

// The whole file at path (malloc'd), its length in *n.
static uint8_t *slurp(const char *path, uint64_t *n) {
    mp_file *f = NULL;
    *n = 0;
    if (mp_file_open_read(path, &f, NULL) != 0 || mp_file_size(f, n, NULL) != 0) {
        mp_file_close(f);
        MP_FAIL_("cannot read %s", path);
        return NULL;
    }
    uint8_t *b = malloc(*n ? (size_t)*n : 1);
    size_t got = 0;
    if (b) mp_file_pread(f, b, (size_t)*n, 0, &got, NULL);
    mp_file_close(f);
    return b;
}

// A new file at path (a left-over one of an earlier run removed first).
static int create(const char *path, mp_wfile **f, mp_err *e) {
    remove(path);
    return mp_wfile_create(path, f, e);
}

// Writes data (nblocks blocks) as a stream at AT of path, in pieces of 1, 4095 and 1 MiB bytes.
// 0 and *stored, or -1 (e set).
static int write_stream(const char *path, const uint8_t *data, uint64_t nblocks, unsigned threads,
                        uint64_t *stored, mp_err *e) {
    static const size_t piece[] = {1, 4095, 1u << 20};
    mp_wfile *f = NULL;
    mp_pfsc_enc *z = NULL;
    if (create(path, &f, e) != 0) return -1;
    int rc = mp_pfsc_enc_new(f, AT, nblocks, threads, &z, e);
    size_t n = (size_t)nblocks * BS;
    for (size_t i = 0, k = 0; rc == 0 && i < n; k++) {
        size_t m = piece[k % 3];
        if (m > n - i) m = n - i;
        rc = mp_pfsc_enc_put(z, data + i, m, e);
        i += m;
    }
    if (rc == 0) rc = mp_pfsc_enc_finish(z, stored, e);
    mp_pfsc_enc_free(z);
    mp_err e2;
    if (mp_wfile_close(f, &e2) != 0 && rc == 0) {
        *e = e2;
        rc = -1;
    }
    return rc;
}

// The stream at AT of path reads back as want (nblocks blocks).
static void check_reads(const char *path, uint64_t stored, const uint8_t *want, uint64_t nblocks) {
    mp_image *img = NULL;
    mp_pfsc *p = NULL;
    mp_err e = {{0}};
    if (mp_image_open_file(path, &img, &e) != 0 ||
        mp_pfsc_open(img, AT, stored, nblocks * BS, "stream", 0, &p, &e) != 0) {
        MP_FAIL_("%s does not open: %s", path, e.msg);
        mp_image_close(img);
        return;
    }
    uint8_t *got = malloc(1u << 20);
    for (uint64_t off = 0; got && off < nblocks * BS; off += 1u << 20) {
        size_t n = (size_t)(nblocks * BS - off < (1u << 20) ? nblocks * BS - off : (1u << 20));
        if (mp_pfsc_read(p, got, n, off, &e) != 0) {
            MP_FAIL_("read at %llu: %s", (unsigned long long)off, e.msg);
            break;
        }
        int same = 1;
        if (want) same = memcmp(got, want + off, n) == 0;
        for (size_t i = 0; !want && i < n; i++) same &= got[i] == 0;
        if (!same) {
            MP_FAIL_("bytes differ in the MiB at %llu", (unsigned long long)off);
            break;
        }
    }
    free(got);
    mp_pfsc_free(p);
    mp_image_close(img);
}

// ---- tests -------------------------------------------------------------------------------------

#define NMIX 300u

MP_TEST(round_trip) {
    uint8_t *d = mixed(NMIX);
    uint64_t stored = 0;
    mp_err e = {{0}};
    MP_CHECK(d != NULL);
    if (write_stream(DIR "/mixed4.bin", d, NMIX, 4, &stored, &e) != 0) {
        MP_FAIL_("write: %s", e.msg);
    } else {
        check_reads(DIR "/mixed4.bin", stored, d, NMIX);
        MP_CHECK(stored < (uint64_t)NMIX * BS);   // the text, zeros and pattern compress
    }
    free(d);
}

MP_TEST(threads_same_bytes) {
    uint8_t *d = mixed(NMIX);
    static const unsigned th[] = {1, 2, 16};
    static const char *const path[] = {DIR "/t1.bin", DIR "/t2.bin", DIR "/t16.bin"};
    uint8_t *f[3] = {0};
    uint64_t n[3] = {0}, stored[3] = {0};
    mp_err e = {{0}};
    for (int i = 0; i < 3; i++) {
        if (write_stream(path[i], d, NMIX, th[i], &stored[i], &e) != 0) MP_FAIL_("threads %u: %s", th[i], e.msg);
        f[i] = slurp(path[i], &n[i]);
    }
    MP_CHECK(stored[0] == stored[1] && stored[0] == stored[2]);
    MP_CHECK(n[0] == AT + stored[0] && n[0] == n[1] && n[0] == n[2]);
    MP_CHECK(f[0] && f[1] && f[2] && memcmp(f[0], f[1], (size_t)n[0]) == 0 &&
             memcmp(f[0], f[2], (size_t)n[0]) == 0);
    for (int i = 0; i < 3; i++) {
        free(f[i]);
        remove(path[i]);
    }
    free(d);
}

MP_TEST(header_and_table) {
    uint64_t n = 0;
    uint8_t *f = slurp(DIR "/mixed4.bin", &n);   // round_trip's
    if (!f || n < AT + 0x10000) {
        MP_FAIL_("no stream");
        free(f);
        return;
    }
    const uint8_t *h = f + AT;
    MP_CHECK(memcmp(h, "PFSC", 4) == 0);
    MP_CHECK_EQ_U64(rd32(h + 0x04), 0);
    MP_CHECK_EQ_U64(rd32(h + 0x08), 6);
    MP_CHECK_EQ_U64(rd32(h + 0x0C), 65536);
    MP_CHECK_EQ_U64(rd64(h + 0x10), 65536);
    MP_CHECK_EQ_U64(rd64(h + 0x18), 0x400);
    MP_CHECK_EQ_U64(rd64(h + 0x20), 0x10000);
    MP_CHECK_EQ_U64(rd64(h + 0x28), (uint64_t)NMIX * 65536);
    for (size_t i = 0x30; i < 0x400; i++)
        if (h[i]) {
            MP_FAIL_("byte 0x%zx of the header is not zero", i);
            break;
        }
    MP_CHECK_EQ_U64(rd64(h + 0x400), 0x10000);
    for (uint32_t i = 0; i < NMIX; i++) {
        uint64_t a = rd64(h + 0x400 + 8 * i), b = rd64(h + 0x400 + 8 * (i + 1));
        if (b <= a || b - a > 65536) {
            MP_FAIL_("block %u: [%llu, %llu)", i, (unsigned long long)a, (unsigned long long)b);
            break;
        }
    }
    MP_CHECK_EQ_U64(rd64(h + 0x400 + 8 * NMIX), n - AT);
    for (size_t i = 0x400 + 8 * (NMIX + 1); i < 0x10000; i++)
        if (h[i]) {
            MP_FAIL_("byte 0x%zx before the data is not zero", i);
            break;
        }
    free(f);
}

MP_TEST(raw_when_not_smaller) {
    uint8_t *d = calloc(2, BS);
    uint32_t s = 777;
    for (size_t i = 0; d && i < BS; i++) d[i] = (uint8_t)rnd(&s);   // block 0 random, block 1 zeros
    uint64_t stored = 0, n = 0;
    mp_err e = {{0}};
    if (write_stream(DIR "/raw.bin", d, 2, 2, &stored, &e) != 0) MP_FAIL_("write: %s", e.msg);
    uint8_t *f = slurp(DIR "/raw.bin", &n);
    if (f && n == AT + stored) {
        const uint8_t *h = f + AT;
        uint64_t t0 = rd64(h + 0x400), t1 = rd64(h + 0x408), t2 = rd64(h + 0x410);
        MP_CHECK_EQ_U64(t1 - t0, 65536);
        MP_CHECK(memcmp(h + t0, d, BS) == 0);
        MP_CHECK(t2 - t1 < 200);
        MP_CHECK(h[t1] == 0x78 && h[t1 + 1] == 0xDA);
        MP_CHECK_EQ_U64(t2, stored);
        check_reads(DIR "/raw.bin", stored, d, 2);
    } else {
        MP_FAIL_("no stream");
    }
    free(f);
    free(d);
}

MP_TEST(raw_block_patch) {
    const uint64_t N = 6;
    uint8_t *d = mixed(N);
    uint8_t *patch = malloc(BS);
    for (size_t i = 0; patch && i < BS; i++) patch[i] = (uint8_t)(i * 13 + 1);
    mp_wfile *f = NULL;
    mp_pfsc_enc *z = NULL;
    mp_err e = {{0}};
    uint64_t off = 0, stored = 0;
    int rc = create(DIR "/patch.bin", &f, &e);
    if (rc == 0) rc = mp_pfsc_enc_new(f, AT, N, 3, &z, &e);
    if (rc == 0) rc = mp_pfsc_enc_put(z, d, 3 * BS - 5, &e);
    if (rc == 0) MP_CHECK(mp_pfsc_enc_raw_block(z, &off, &e) == -1);   // not at a block boundary
    if (rc == 0) rc = mp_pfsc_enc_pad(z, &e);
    if (rc == 0) rc = mp_pfsc_enc_raw_block(z, &off, &e);
    if (rc == 0) rc = mp_pfsc_enc_put(z, d + 4 * BS, 2 * BS, &e);
    if (rc == 0) rc = mp_pfsc_enc_finish(z, &stored, &e);
    if (rc == 0) rc = mp_wfile_pwrite(f, patch, BS, off, &e);
    mp_pfsc_enc_free(z);
    if (f && mp_wfile_close(f, rc == 0 ? &e : NULL) != 0) rc = -1;
    if (rc != 0) {
        MP_FAIL_("write: %s", e.msg);
    } else {
        memset(d + 3 * BS - 5, 0, 5);   // the pad
        memcpy(d + 3 * BS, patch, BS);
        check_reads(DIR "/patch.bin", stored, d, N);
    }
    free(patch);
    free(d);
}

MP_TEST(table_past_first_block) {
    MP_CHECK_EQ_U64(mp_pfsc_data_start(1), 0x10000);
    MP_CHECK_EQ_U64(mp_pfsc_data_start(8063), 0x10000);
    MP_CHECK_EQ_U64(mp_pfsc_data_start(8064), 0x20000);
    MP_CHECK_EQ_U64(mp_pfsc_data_start(16255), 0x20000);
    MP_CHECK_EQ_U64(mp_pfsc_data_start(16256), 0x30000);
    const uint64_t N = 9000;
    uint8_t *zero = calloc(1, BS);
    mp_wfile *f = NULL;
    mp_pfsc_enc *z = NULL;
    mp_err e = {{0}};
    uint64_t stored = 0;
    int rc = create(DIR "/zeros.bin", &f, &e);
    if (rc == 0) rc = mp_pfsc_enc_new(f, AT, N, 8, &z, &e);
    for (uint64_t i = 0; rc == 0 && i < N; i++) rc = mp_pfsc_enc_put(z, zero, BS, &e);
    if (rc == 0) rc = mp_pfsc_enc_finish(z, &stored, &e);
    mp_pfsc_enc_free(z);
    if (f && mp_wfile_close(f, rc == 0 ? &e : NULL) != 0) rc = -1;
    if (rc != 0) {
        MP_FAIL_("write: %s", e.msg);
    } else {
        uint64_t n = 0;
        uint8_t *b = slurp(DIR "/zeros.bin", &n);
        if (b && n > AT + 0x20000) {
            MP_CHECK_EQ_U64(rd64(b + AT + 0x20), 0x20000);
            MP_CHECK_EQ_U64(rd64(b + AT + 0x400), 0x20000);
            MP_CHECK_EQ_U64(rd64(b + AT + 0x400 + 8 * N), stored);
        }
        free(b);
        check_reads(DIR "/zeros.bin", stored, NULL, N);
    }
    remove(DIR "/zeros.bin");
    free(zero);
}

MP_TEST(wrong_count) {
    uint8_t *zero = calloc(1, 2 * BS + 1);
    mp_wfile *f = NULL;
    mp_pfsc_enc *z = NULL;
    mp_err e = {{0}};
    uint64_t stored = 0;
    // one block short
    MP_CHECK(create(DIR "/short.bin", &f, &e) == 0);
    MP_CHECK(mp_pfsc_enc_new(f, 0, 3, 2, &z, &e) == 0);
    MP_CHECK(mp_pfsc_enc_put(z, zero, 2 * BS, &e) == 0);
    e.msg[0] = 0;
    MP_CHECK(mp_pfsc_enc_finish(z, &stored, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, "fewer blocks than planned");
    mp_pfsc_enc_free(z);
    mp_wfile_close(f, NULL);
    // a put past nblocks
    z = NULL;
    f = NULL;
    MP_CHECK(create(DIR "/long.bin", &f, &e) == 0);
    MP_CHECK(mp_pfsc_enc_new(f, 0, 2, 2, &z, &e) == 0);
    e.msg[0] = 0;
    MP_CHECK(mp_pfsc_enc_put(z, zero, 2 * BS + 1, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, "more blocks than planned");
    mp_pfsc_enc_free(z);
    mp_wfile_close(f, NULL);
    remove(DIR "/short.bin");
    remove(DIR "/long.bin");
    free(zero);
}

int main(void) {
    if (mp_make_dirs(DIR, NULL) != 0) {
        fprintf(stderr, "cannot create %s\n", DIR);
        return 1;
    }
    MP_RUN(round_trip);
    MP_RUN(threads_same_bytes);
    MP_RUN(header_and_table);
    MP_RUN(raw_when_not_smaller);
    MP_RUN(raw_block_patch);
    MP_RUN(table_past_first_block);
    MP_RUN(wrong_count);
    MP_TEST_MAIN_END();
}
