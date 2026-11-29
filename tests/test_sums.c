// SPDX-License-Identifier: GPL-3.0-or-later
// maxpack.sums: the text list of an image's stored files and of the dump's files with their SHA-256.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat_fmt.h"
#include "mp_fixture.h"
#include "mp_hash.h"
#include "mp_pack.h"
#include "mp_source.h"
#include "mp_sums.h"
#include "mp_test.h"

#define SHA_ABC "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
#define SHA_11 "1111111111111111111111111111111111111111111111111111111111111111"

static const char EXACT[] =
    "maxpack.sums 1\n"
    "title_id\tPPSA01234\n"
    "content_version\t01.000.000\n"
    "title_name\tCopper Vale\n"
    "level\t19\n"
    "archive_id\t000102030405060708090a0b0c0d0e0f\n"
    "stored\t1\n"
    "file\t3\t1714979291\t" SHA_ABC "\teboot.bin\n"
    "original\t2\n"
    "packed\t300000\t1714979290\t" SHA_11 "\tdata/big.bin\n"
    "loose\t3\t1714979291\t" SHA_ABC "\teboot.bin\n"
    "end\t836cd061683c3258f7ee17c802d9e1ec1ce7280fc049762fab9c48fa3e8b2321\n";

static void sha_abc(uint8_t out[32]) {
    mp_sha256 h;
    mp_sha256_init(&h);
    mp_sha256_update(&h, "abc", 3);
    mp_sha256_final(&h, out);
}

static void set_man(mp_sums *s, const char *title, const char *name, int level) {
    memset(s->man.title_id, 0, sizeof s->man.title_id);
    memset(s->man.content_version, 0, sizeof s->man.content_version);
    memset(s->man.title_name, 0, sizeof s->man.title_name);
    snprintf(s->man.title_id, sizeof s->man.title_id, "%s", title);
    snprintf(s->man.content_version, sizeof s->man.content_version, "01.000.000");
    snprintf(s->man.title_name, sizeof s->man.title_name, "%s", name);
    s->man.level = level;
    for (int i = 0; i < 16; i++) s->man.archive_id[i] = (uint8_t)i;
}

// Fills s from arrays whose paths the test owns (only for mp_sums_write, never mp_sums_free).
static void build(mp_sums *s, mp_sums_stored *st, size_t nst, mp_manifest_entry *orig, size_t nor) {
    memset(s, 0, sizeof *s);
    s->stored = st;
    s->nstored = nst;
    s->man.v = orig;
    s->man.n = nor;
}

// The text with its last line replaced by the right `end` hash for everything before it.
static char *rehash(const char *text, size_t n, size_t *outn) {
    const char *last = text;
    for (size_t i = 0; i + 1 < n; i++)
        if (text[i] == '\n') last = text + i + 1;
    size_t body = (size_t)(last - text);
    uint8_t d[32];
    char hex[65];
    mp_sha256 h;
    mp_sha256_init(&h);
    mp_sha256_update(&h, text, body);
    mp_sha256_final(&h, d);
    mp_sha256_hex(d, hex);
    char *o = malloc(body + 4 + 64 + 2);
    memcpy(o, text, body);
    memcpy(o + body, "end\t", 4);
    memcpy(o + body + 4, hex, 64);
    o[body + 68] = '\n';
    *outn = body + 69;
    return o;
}

// EXACT with the first occurrence of from replaced by to, then re-hashed or not.
static char *mutate(const char *from, const char *to, int do_rehash, size_t *outn) {
    const char *at = strstr(EXACT, from);
    if (!at) {
        MP_FAIL_("mutate: \"%s\" is not in the text", from);
        *outn = 0;
        return calloc(1, 1);
    }
    size_t n = strlen(EXACT), fl = strlen(from), tl = strlen(to);
    char *m = malloc(n + tl + 1);
    size_t pre = (size_t)(at - EXACT);
    memcpy(m, EXACT, pre);
    memcpy(m + pre, to, tl);
    memcpy(m + pre + tl, at + fl, n - pre - fl);
    size_t mn = n - fl + tl;
    if (!do_rehash) {
        *outn = mn;
        return m;
    }
    char *r = rehash(m, mn, outn);
    free(m);
    return r;
}

MP_TEST(sums_exact_text) {
    mp_sums_stored st[1];
    memset(st, 0, sizeof st);
    st[0].path = "eboot.bin";
    st[0].size = 3;
    st[0].mtime = 1714979291;
    sha_abc(st[0].sha);
    st[0].kind = MP_SUMS_FILE;
    mp_manifest_entry o[2];
    memset(o, 0, sizeof o);
    o[0].path = "data/big.bin";
    o[0].size = 300000;
    o[0].mtime = 1714979290;
    memset(o[0].sha, 0x11, 32);
    o[0].flags = MP_MANIFEST_PACKED;
    o[1].path = "eboot.bin";
    o[1].size = 3;
    o[1].mtime = 1714979291;
    sha_abc(o[1].sha);
    o[1].flags = 0;
    mp_sums s;
    build(&s, st, 1, o, 2);
    set_man(&s, "PPSA01234", "Copper Vale", 19);
    char *text = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_sums_write(&s, &text, &len, &e) == 0);
    MP_CHECK_EQ_U64(len, 516);
    MP_CHECK_EQ_U64(len, sizeof EXACT - 1);
    if (text && len == sizeof EXACT - 1) MP_CHECK(memcmp(text, EXACT, len) == 0);
    else if (text) fprintf(stderr, "%.*s", (int)len, text);
    free(text);
}

MP_TEST(sums_roundtrip) {
    mp_sums_stored st[3];
    memset(st, 0, sizeof st);
    st[0].path = "sce_sys/param.json";
    st[0].size = 10;
    st[0].mtime = 1700000000;
    memset(st[0].sha, 0x22, 32);
    st[1].path = "ampr_zstd-000.pak";
    st[1].size = 65536;
    st[1].mtime = 1700000001;
    memset(st[1].sha, 0x33, 32);
    st[1].kind = MP_SUMS_VOLUME;
    st[2].path = "eboot.bin";
    st[2].size = 3;
    st[2].mtime = -5;
    memset(st[2].sha, 0x44, 32);
    mp_manifest_entry o[1];
    memset(o, 0, sizeof o);
    o[0].path = "ampr_emu.index";
    o[0].size = 99;
    o[0].mtime = 1700000002;
    memset(o[0].sha, 0x55, 32);
    o[0].flags = MP_MANIFEST_REPLACED;
    mp_sums s;
    build(&s, st, 3, o, 1);
    set_man(&s, "PPSA01234", "Copper Vale", 0);
    char *t1 = NULL, *t2 = NULL;
    size_t l1 = 0, l2 = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_sums_write(&s, &t1, &l1, &e) == 0);
    // the writer never reorders its input
    MP_CHECK_STR(st[0].path, "sce_sys/param.json");
    mp_sums p;
    memset(&p, 0, sizeof p);
    MP_CHECK(t1 && mp_sums_parse(t1, l1, &p, &e) == 0);
    if (t1) {
        MP_CHECK_EQ_U64(p.nstored, 3);
        MP_CHECK_EQ_U64(p.man.n, 1);
        long a = mp_sums_find(&p, "ampr_zstd-000.pak");
        MP_CHECK(a >= 0);
        if (a >= 0) {
            MP_CHECK(p.stored[a].kind == MP_SUMS_VOLUME);
            MP_CHECK_EQ_U64(p.stored[a].size, 65536);
        }
        long b = mp_sums_find(&p, "eboot.bin");
        MP_CHECK(b >= 0);
        if (b >= 0) {
            MP_CHECK(p.stored[b].kind == MP_SUMS_FILE);
            MP_CHECK(p.stored[b].mtime == -5);
            MP_CHECK(p.stored[b].sha[0] == 0x44 && p.stored[b].sha[31] == 0x44);
        }
        MP_CHECK(mp_sums_find(&p, "nope") == -1);
        if (p.man.n == 1) {
            MP_CHECK_STR(p.man.v[0].path, "ampr_emu.index");
            MP_CHECK(p.man.v[0].flags == MP_MANIFEST_REPLACED);
        }
        MP_CHECK_STR(p.man.title_id, "PPSA01234");
        MP_CHECK(p.man.level == 0);
        MP_CHECK(p.man.archive_id[15] == 15);
        MP_CHECK(mp_sums_write(&p, &t2, &l2, &e) == 0);
        MP_CHECK(l1 == l2 && t2 && memcmp(t1, t2, l1) == 0);
    }
    mp_sums_free(&p);
    free(t1);
    free(t2);
}

MP_TEST(sums_title_controls) {
    mp_sums s;
    build(&s, NULL, 0, NULL, 0);
    set_man(&s, "PPSA01234", "Copper\tVale\n", 19);
    char *text = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_sums_write(&s, &text, &len, &e) == 0);
    if (text) {
        MP_CHECK(strstr(text, "title_name\tCopper Vale \n") != NULL);
        MP_CHECK(strstr(text, "stored\t0\noriginal\t0\nend\t") != NULL);
    }
    free(text);
}

static void refused(const char *what, const char *t, size_t n, const char *needle) {
    mp_sums p;
    mp_err e = {{0}};
    memset(&p, 0, sizeof p);
    int r = mp_sums_parse(t, n, &p, &e);
    if (r != -1) {
        MP_FAIL_("%s: parse gives %d, not -1", what, r);
        mp_sums_free(&p);
        return;
    }
    if (!e.msg[0]) MP_FAIL_("%s: no message", what);
    else if (needle && !strstr(e.msg, needle)) MP_FAIL_("%s: \"%s\" lacks \"%s\"", what, e.msg, needle);
}

MP_TEST(sums_refusals) {
    size_t n;
    char *m;
    {   // the intact text parses
        mp_sums p;
        mp_err e = {{0}};
        memset(&p, 0, sizeof p);
        MP_CHECK(mp_sums_parse(EXACT, sizeof EXACT - 1, &p, &e) == 0);
        MP_CHECK_EQ_U64(p.nstored, 1);
        MP_CHECK_EQ_U64(p.man.n, 2);
        mp_sums_free(&p);
    }
    m = mutate("maxpack.sums 1", "maxpack.sums 2", 1, &n);
    refused("version 2", m, n, "newer");
    free(m);
    m = mutate("maxpack.sums 1", "maxpack.sums 0", 1, &n);
    refused("version 0", m, n, NULL);
    free(m);
    m = mutate("ba7816bf8f01cfea4141", "ba7816bf8f01cfea4142", 0, &n);
    refused("flipped digit", m, n, "damaged");
    free(m);
    {
        const char *at = strstr(EXACT, "end\t");
        refused("no end line", EXACT, (size_t)(at - EXACT), "cut short");
        refused("empty", "", 0, NULL);
        refused("first line only", EXACT, 15, NULL);
    }
    m = mutate("stored\t1", "stored\t2", 1, &n);
    refused("stored count", m, n, NULL);
    free(m);
    m = mutate("original\t2", "original\t3", 1, &n);
    refused("original count", m, n, NULL);
    free(m);
    m = mutate("ba7816bf", "Ba7816bf", 1, &n);
    refused("uppercase hex", m, n, "damaged");
    free(m);
    m = mutate("level\t19\n", "level\t19\ncolor\tred\n", 1, &n);
    refused("unknown key", m, n, NULL);
    free(m);
    m = mutate("level\t19\n", "level\t19 \n", 1, &n);
    refused("level with a space", m, n, NULL);
    free(m);
    {   // CRLF line ends
        size_t el = sizeof EXACT - 1, k = 0;
        char *c = malloc(el * 2);
        for (size_t i = 0; i < el; i++) {
            if (EXACT[i] == '\n') c[k++] = '\r';
            c[k++] = EXACT[i];
        }
        refused("CRLF", c, k, "damaged");
        free(c);
    }
    {   // keys out of order: original before stored
        const char *t =
            "maxpack.sums 1\ntitle_id\tPPSA01234\ncontent_version\t01.000.000\ntitle_name\tx\nlevel\t0\n"
            "archive_id\t00000000000000000000000000000000\noriginal\t0\nstored\t0\nend\t0\n";
        m = rehash(t, strlen(t), &n);
        refused("keys out of order", m, n, NULL);
        free(m);
    }
    {   // paths out of order
        const char *t =
            "maxpack.sums 1\ntitle_id\tPPSA01234\ncontent_version\t01.000.000\ntitle_name\tx\nlevel\t0\n"
            "archive_id\t00000000000000000000000000000000\nstored\t2\n"
            "file\t1\t1\t" SHA_11 "\tb\nfile\t1\t1\t" SHA_11 "\ta\noriginal\t0\nend\t0\n";
        m = rehash(t, strlen(t), &n);
        refused("unsorted paths", m, n, NULL);
        free(m);
    }
    {   // refused before reading when too big
        char *big = calloc(1, 16);
        refused("too big", big, (size_t)MP_SUMS_MAX + 1, NULL);
        free(big);
    }
}

// A text with one record of that path, as a stored file or as a loose original (with its right end hash). X in
// path becomes a NUL byte.
static char *one_path(int stored, const char *path, size_t *n) {
    char t[1024];
    snprintf(t, sizeof t,
             "maxpack.sums 1\ntitle_id\tPPSA01234\ncontent_version\t01.000.000\ntitle_name\tx\nlevel\t0\n"
             "archive_id\t00000000000000000000000000000000\n%s" SHA_ABC "\t%s\n%s",
             stored ? "stored\t1\nfile\t3\t1\t" : "stored\t0\noriginal\t1\nloose\t3\t1\t", path,
             stored ? "original\t0\nend\t0\n" : "end\t0\n");
    size_t tl = strlen(t);
    for (size_t i = 0; i < tl; i++)
        if (t[i] == 'X') t[i] = 0;
    return rehash(t, tl, n);
}

// A path a reader would write outside the folder it rebuilds the dump in (or could not write there) makes the
// file damaged, with the record named: as a .p5z's manifest refuses it (mp_pack_path_check), and a drive letter.
MP_TEST(sums_unsafe_paths) {
    static const char *const bad[] = {"..\\x", "../x", "a/../b", "a/..", "./x", "a//b", "/x", "a\\b",
                                      "C:/x", "C:x", "c:", "aXb"};
    for (int stored = 0; stored < 2; stored++) {
        for (size_t i = 0; i < sizeof bad / sizeof *bad; i++) {
            size_t n = 0;
            char *t = one_path(stored, bad[i], &n), what[64];
            snprintf(what, sizeof what, "%s path %s", stored ? "stored" : "original", bad[i]);
            refused(what, t, n, stored ? "damaged (stored record 1" : "damaged (original record 1");
            free(t);
        }
        // what a game has: folders, dots and colons inside a name
        static const char *const good[] = {"a/b.bin", "sce_sys/param.json", "a..b/.x", "ab:c", "1:x"};
        for (size_t i = 0; i < sizeof good / sizeof *good; i++) {
            size_t n = 0;
            char *t = one_path(stored, good[i], &n);
            mp_sums p;
            mp_err e = {{0}};
            if (mp_sums_parse(t, n, &p, &e) != 0) MP_FAIL_("%s is refused: %s", good[i], e.msg);
            else mp_sums_free(&p);
            free(t);
        }
    }
    // the writer refuses what the reader would
    mp_sums_stored st;
    memset(&st, 0, sizeof st);
    st.path = "../x";
    st.kind = MP_SUMS_FILE;
    mp_manifest_entry o;
    memset(&o, 0, sizeof o);
    o.path = "C:/x";
    mp_sums s;
    char *out = NULL;
    size_t len = 0;
    mp_err e = {{0}}, e2 = {{0}};
    build(&s, &st, 1, NULL, 0);
    set_man(&s, "PPSA01234", "Copper Vale", 0);
    MP_CHECK(mp_sums_write(&s, &out, &len, &e) == -1 && out == NULL);
    MP_CHECK_CONTAINS(e.msg, "../x");
    build(&s, NULL, 0, &o, 1);
    set_man(&s, "PPSA01234", "Copper Vale", 0);
    MP_CHECK(mp_sums_write(&s, &out, &len, &e2) == -1 && out == NULL);
    MP_CHECK_CONTAINS(e2.msg, "C:/x");
}

MP_TEST(sums_size_max_bounds) {
    enum { N = 3000 };
    mp_sums_stored *st = calloc(N, sizeof *st);
    mp_manifest_entry *o = calloc(N, sizeof *o);
    uint64_t sb = 0, ob = 0;
    uint32_t seed = 12345;
    for (int i = 0; i < N; i++) {
        for (int k = 0; k < 2; k++) {
            seed = seed * 1664525u + 1013904223u;
            size_t pl = 40 + (seed >> 8) % 161;
            char *p = malloc(pl + 1);
            for (size_t j = 0; j < pl; j++) p[j] = (char)('a' + (j * 7 + (size_t)i) % 26);
            p[pl] = 0;
            char pre[16];
            snprintf(pre, sizeof pre, "d%d_%05d/", k, i);
            memcpy(p, pre, strlen(pre));
            if (k == 0) {
                st[i].path = p;
                st[i].size = UINT64_MAX;
                st[i].mtime = INT64_MIN;
                sb += pl;
            } else {
                o[i].path = p;
                o[i].size = UINT64_MAX;
                o[i].mtime = INT64_MIN;
                o[i].flags = MP_MANIFEST_PACKED;
                ob += pl;
            }
        }
    }
    mp_sums s;
    build(&s, st, N, o, N);
    set_man(&s, "PPSA01234", "Copper Vale", 22);
    char *text = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_sums_write(&s, &text, &len, &e) == 0);
    uint64_t mx = mp_sums_size_max(N, sb, N, ob);
    MP_CHECK(len <= mx);
    MP_CHECK(mx < MP_SUMS_MAX);
    free(text);
    for (int i = 0; i < N; i++) {
        free(st[i].path);
        free(o[i].path);
    }
    free(st);
    free(o);
}

MP_TEST(sums_read_image) {
    mp_source *src = NULL;
    mp_err e = {{0}};
    if (mp_source_open(MPT_BASIC, &src, &e) != 0) {
        MP_FAIL_("opening basic.exfat: %s", e.msg);
        return;
    }
    mp_sums s;
    memset(&s, 0, sizeof s);
    MP_CHECK(mp_sums_read(src, &s, &e) == 1);
    mp_sums_free(&s);
    mp_source_close(src);
}

int main(void) {
    MP_RUN(sums_exact_text);
    MP_RUN(sums_roundtrip);
    MP_RUN(sums_title_controls);
    MP_RUN(sums_refusals);
    MP_RUN(sums_unsafe_paths);
    MP_RUN(sums_size_max_bounds);
    MP_RUN(sums_read_image);
    MP_TEST_MAIN_END();
}
