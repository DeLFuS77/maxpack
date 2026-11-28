// SPDX-License-Identifier: GPL-3.0-or-later
// exFAT format primitives: the up-case table, name hash, checksums, timestamps and the name rules.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat_fmt.h"
#include "mp_platform.h"
#include "mp_test.h"

MP_TEST(upcase_table_is_the_standard_one) {
    MP_CHECK_EQ_U64(MP_EXFAT_UPCASE_LEN, 5836);
    MP_CHECK_EQ_U64(mp_exfat_table_checksum(mp_exfat_upcase_table(), MP_EXFAT_UPCASE_LEN),
                    0xE619D30Du);
    MP_CHECK_EQ_U64(MP_EXFAT_UPCASE_SUM, 0xE619D30Du);
}

MP_TEST(upcase_maps) {
    MP_CHECK(mp_exfat_upcase('a') == 'A' && mp_exfat_upcase('z') == 'Z' &&
             mp_exfat_upcase(0x00E9) == 0x00C9);
    MP_CHECK(mp_exfat_upcase(0x00F1) == 0x00D1 && mp_exfat_upcase(0x03B1) == 0x0391 &&
             mp_exfat_upcase(0x0430) == 0x0410);
    MP_CHECK(mp_exfat_upcase(0x00D7) == 0x00D7 && mp_exfat_upcase(0x00F7) == 0x00F7 &&
             mp_exfat_upcase('0') == '0');
    MP_CHECK(mp_exfat_upcase('A') == 'A' && mp_exfat_upcase(0xFFFF) == 0xFFFF);
    MP_CHECK(mp_exfat_upcase(0) == 0);
    // Every unit against the table expanded the plain way: 0xFFFF, n maps the next n units to
    // themselves, any other value maps the next unit to it, units past the end map to themselves.
    static uint16_t ref[0x10000];
    const uint8_t *t = mp_exfat_upcase_table();
    size_t units = MP_EXFAT_UPCASE_LEN / 2, i = 0, out = 0;
    while (i < units && out < 0x10000) {
        uint16_t v = (uint16_t)(t[2 * i] | (t[2 * i + 1] << 8));
        if (v == 0xFFFF && i + 1 < units) {
            size_t run = (size_t)(t[2 * i + 2] | (t[2 * i + 3] << 8));
            for (size_t k = 0; k < run && out < 0x10000; k++, out++) ref[out] = (uint16_t)out;
            i += 2;
        } else {
            ref[out++] = v;
            i++;
        }
    }
    for (; out < 0x10000; out++) ref[out] = (uint16_t)out;
    size_t wrong = 0;
    for (uint32_t u = 0; u < 0x10000; u++)
        if (mp_exfat_upcase((uint16_t)u) != ref[u]) wrong++;
    MP_CHECK_EQ_U64(wrong, 0);
}

static void hash_is(const char *s, unsigned want, int line) {
    uint16_t u[255];
    size_t n = 0;
    if (mp_exfat_utf16(s, strlen(s), u, &n) != 0) {
        MP_FAIL_("line %d: utf16 of \"%s\" fails", line, s);
        return;
    }
    unsigned got = mp_exfat_name_hash(u, n);
    if (got != want) MP_FAIL_("line %d: hash of \"%s\" is 0x%04X, want 0x%04X", line, s, got, want);
}
#define H(s, v) hash_is(s, v, __LINE__)

MP_TEST(name_hash_values) {
    H("eboot.bin", 0x4331);
    H("sce_sys", 0x23B0);
    H("maxpack.sums", 0x3366);
    H("\xC3\xB1.bin", 0xF4B2);
    H("ampr_zstd-000.pak", 0x2535);
    // The hash is of the up-cased name: the case of the name does not matter.
    uint16_t a[16], b[16];
    size_t na = 0, nb = 0;
    MP_CHECK(mp_exfat_utf16("MaxPack.Sums", 12, a, &na) == 0);
    MP_CHECK(mp_exfat_utf16("maxpack.sums", 12, b, &nb) == 0);
    MP_CHECK(mp_exfat_name_hash(a, na) == mp_exfat_name_hash(b, nb));
}

MP_TEST(checksums) {
    uint8_t b[5632] = {0};
    b[0] = 1;
    MP_CHECK_EQ_U64(mp_exfat_boot_checksum(b, 5632), 0x10);
    b[0] = 0;
    b[106] = b[107] = 0xFF;
    b[112] = 0x55;
    MP_CHECK_EQ_U64(mp_exfat_boot_checksum(b, 5632), 0);
    b[5631] = 7;
    MP_CHECK_EQ_U64(mp_exfat_boot_checksum(b, 5632), 7);
    uint8_t s[96] = {0x85, 2};
    s[32] = 0xC0;
    s[64] = 0xC1;
    MP_CHECK_EQ_U64(mp_exfat_set_checksum(s, 96), 0x074A);
    s[2] = 0x12;
    s[3] = 0x34;
    MP_CHECK_EQ_U64(mp_exfat_set_checksum(s, 96), 0x074A);
}

static void time_is(int64_t unix_s, uint32_t want_ts, unsigned want_ms, int line) {
    uint32_t ts = 0;
    uint8_t ms = 0;
    mp_exfat_time(unix_s, &ts, &ms);
    if (ts != want_ts || ms != want_ms)
        MP_FAIL_("line %d: time %lld -> 0x%08X/%u, want 0x%08X/%u", line, (long long)unix_s,
                 (unsigned)ts, (unsigned)ms, (unsigned)want_ts, want_ms);
}
#define T(u, ts, ms) time_is((int64_t)(u), ts, ms, __LINE__)

MP_TEST(times) {
    T(1714979291, 0x58A63905u, 100);
    T(1714979290, 0x58A63905u, 0);
    T(0, 0x00210000u, 0);
    T(-5, 0x00210000u, 0);  // clamped to 1980-01-01 00:00:00
    T(4354819199LL, 0xFF9FBF7Du, 100);
    T(5000000000LL, 0xFF9FBF7Du, 100);  // clamped to 2107-12-31 23:59:59
}

MP_TEST(utf16) {
    uint16_t u[255];
    size_t n = 99;
    MP_CHECK(mp_exfat_utf16("a\xF0\x9F\x8E\xAE", 5, u, &n) == 0);  // a + U+1F3AE
    MP_CHECK_EQ_U64(n, 3);
    MP_CHECK(u[0] == 0x0061 && u[1] == 0xD83C && u[2] == 0xDFAE);
    MP_CHECK(mp_exfat_utf16("\xC3", 1, u, &n) == -1);              // truncated
    MP_CHECK(mp_exfat_utf16("\xC0\xAF", 2, u, &n) == -1);          // overlong
    MP_CHECK(mp_exfat_utf16("\xED\xA0\x80", 3, u, &n) == -1);      // surrogate
    MP_CHECK(mp_exfat_utf16("\xF4\x90\x80\x80", 4, u, &n) == -1);  // above U+10FFFF
    MP_CHECK(mp_exfat_utf16("\x80", 1, u, &n) == -1);              // stray continuation
    char big[300];
    memset(big, 'n', sizeof big);
    MP_CHECK(mp_exfat_utf16(big, 255, u, &n) == 0 && n == 255);
    MP_CHECK(mp_exfat_utf16(big, 256, u, &n) == -1);
}

// ---- the name rules ----------------------------------------------------------------------------

static char *rep(const char *s, int times, const char *tail) {
    size_t ls = strlen(s), lt = strlen(tail);
    char *r = (char *)malloc(ls * (size_t)times + lt + 1);
    for (int i = 0; i < times; i++) memcpy(r + ls * (size_t)i, s, ls);
    memcpy(r + ls * (size_t)times, tail, lt + 1);
    return r;
}

static const char *why_of(const mp_exfat_bad *bad, size_t nbad, const char *path) {
    for (size_t i = 0; i < nbad; i++)
        if (strcmp(bad[i].path, path) == 0) return bad[i].why;
    return NULL;
}

MP_TEST(names_all_at_once) {
    char *deep33 = rep("d/", 33, "f.bin");
    char *deep32 = rep("d/", 32, "f.bin");
    char *f250 = rep("f", 250, "");
    char *long1018 = (char *)malloc(1100), *long1017 = (char *)malloc(1100);
    long1018[0] = long1017[0] = 0;
    for (int i = 0; i < 4; i++) {
        strcat(long1018, f250);
        strcat(long1018, "/");
        strcat(long1017, f250);
        strcat(long1017, "/");
    }
    strcat(long1018, "0123456789abcd");  // 14 bytes
    strcat(long1017, "0123456789abc");   // 13 bytes
    char *n256 = rep("n", 256, "");
    char *cjk = rep("\xE6\x97\xA5", 100, "");
    const char *paths[] = {"eboot.bin", "sce_sys/param.json", "a:b.bin", "q?.bin",
                           "x/\xC3\x84.bin", "x/\xC3\xA4.bin", "e\xCC\x81.bin", "ctl\x01.bin",
                           deep33, deep32, long1018, long1017, "dup/A.BIN", "dup/a.bin", "f",
                           "f/g.bin", "MaxPack.Sums", n256, cjk, "ok/\xC3\xA9.bin"};
    size_t n = sizeof paths / sizeof paths[0];
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_exfat_check_names(paths, n, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 12);
    if (nbad == 12) {
        MP_CHECK_STR(why_of(bad, nbad, "a:b.bin"), "forbidden_char");
        MP_CHECK_STR(why_of(bad, nbad, "q?.bin"), "forbidden_char");
        MP_CHECK_STR(why_of(bad, nbad, "ctl\x01.bin"), "forbidden_char");
        MP_CHECK_STR(why_of(bad, nbad, "x/\xC3\xA4.bin"), "case_clash");
        MP_CHECK_STR(why_of(bad, nbad, "dup/a.bin"), "case_clash");
        MP_CHECK_STR(why_of(bad, nbad, "e\xCC\x81.bin"), "not_nfc");
        MP_CHECK_STR(why_of(bad, nbad, deep33), "too_deep");
        MP_CHECK_STR(why_of(bad, nbad, long1018), "path_too_long");
        MP_CHECK_STR(why_of(bad, nbad, "f"), "file_and_folder");
        MP_CHECK_STR(why_of(bad, nbad, "MaxPack.Sums"), "reserved");
        MP_CHECK_STR(why_of(bad, nbad, n256), "too_long");
        MP_CHECK_STR(why_of(bad, nbad, cjk), "too_long");
        for (size_t i = 1; i < nbad; i++) MP_CHECK(strcmp(bad[i - 1].path, bad[i].path) < 0);
        MP_CHECK(why_of(bad, nbad, "eboot.bin") == NULL);
        MP_CHECK(why_of(bad, nbad, deep32) == NULL);
        MP_CHECK(why_of(bad, nbad, long1017) == NULL);
        MP_CHECK(why_of(bad, nbad, "ok/\xC3\xA9.bin") == NULL);
        MP_CHECK(why_of(bad, nbad, "f/g.bin") == NULL);
    }
    mp_exfat_bad_free(bad, nbad);
    free(deep33);
    free(deep32);
    free(f250);
    free(long1018);
    free(long1017);
    free(n256);
    free(cjk);
}

MP_TEST(names_other_rules) {
    const char *paths[] = {"ok.bin",  "bad\xC3.bin",        "a//b.bin",       "dot/./x",
                           "up/../x", "rep\xEF\xBF\xBD.bin", "sub/maxpack.sums", "sce_sys/p.json",
                           "sce_sys", "Z/a",                "z/b",            "MAXPACK.SUMS"};
    size_t n = sizeof paths / sizeof paths[0];
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_exfat_check_names(paths, n, &bad, &nbad, &e) == 0);
    MP_CHECK_STR(why_of(bad, nbad, "bad\xC3.bin"), "not_utf8");
    MP_CHECK_STR(why_of(bad, nbad, "a//b.bin"), "empty");
    MP_CHECK_STR(why_of(bad, nbad, "dot/./x"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "up/../x"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "rep\xEF\xBF\xBD.bin"), "replacement_char");
    MP_CHECK_STR(why_of(bad, nbad, "sce_sys"), "file_and_folder");
    MP_CHECK_STR(why_of(bad, nbad, "MAXPACK.SUMS"), "reserved");
    // Z/ and z/ are two folders equal after up-casing: the later one in strcmp order is the clash.
    MP_CHECK_STR(why_of(bad, nbad, "z"), "case_clash");
    MP_CHECK(why_of(bad, nbad, "Z") == NULL);
    // maxpack.sums is reserved only at the root; nothing else here is listed.
    MP_CHECK(why_of(bad, nbad, "sub/maxpack.sums") == NULL);
    MP_CHECK(why_of(bad, nbad, "ok.bin") == NULL);
    MP_CHECK_EQ_U64(nbad, 8);
    mp_exfat_bad_free(bad, nbad);

    const char *good[] = {"eboot.bin", "sce_sys/param.json"};
    MP_CHECK(mp_exfat_check_names(good, 2, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 0);
    mp_exfat_bad_free(bad, nbad);
    MP_CHECK(mp_exfat_check_names(NULL, 0, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 0);
    mp_exfat_bad_free(bad, nbad);
}

MP_TEST(names_folder_too_big) {
    // A 250-unit name takes 17 name entries: 608 bytes per file with its set; 111000 pass 64 MiB.
    enum { N = 111000 };
    char **paths = (char **)malloc(sizeof(char *) * N);
    for (int i = 0; i < N; i++) {
        paths[i] = (char *)malloc(300);
        memset(paths[i], 'k', 250);
        char num[8];
        snprintf(num, sizeof num, "%06d", i);
        memcpy(paths[i], num, 6);
        paths[i][250] = 0;
    }
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_exfat_check_names((const char *const *)paths, N, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 1);
    if (nbad == 1) MP_CHECK_STR(bad[0].why, "folder_too_big");
    mp_exfat_bad_free(bad, nbad);
    bad = NULL;
    nbad = 0;
    MP_CHECK(mp_exfat_check_names((const char *const *)paths, 100000, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 0);
    mp_exfat_bad_free(bad, nbad);
    for (int i = 0; i < N; i++) free(paths[i]);
    free(paths);
}

MP_TEST(is_image) {
    char path[512];
    snprintf(path, sizeof path, "%s/exfat_fmt_probe.bin", MP_TEST_TMP);
    mp_err e;
    mp_make_dirs(MP_TEST_TMP, &e);
    uint8_t b[512] = {0};
    memcpy(b, "\xEB\x76\x90"
              "EXFAT   ",
           11);
    FILE *f = fopen(path, "wb");
    MP_CHECK(f != NULL);
    if (!f) return;
    fwrite(b, 1, sizeof b, f);
    fclose(f);
    MP_CHECK(mp_exfat_is_image(path) == 1);
    memcpy(b + 3, "NTFS    ", 8);
    f = fopen(path, "wb");
    fwrite(b, 1, sizeof b, f);
    fclose(f);
    MP_CHECK(mp_exfat_is_image(path) == 0);
    f = fopen(path, "wb");
    fwrite(b, 1, 5, f);  // too short
    fclose(f);
    MP_CHECK(mp_exfat_is_image(path) == 0);
    remove(path);
    MP_CHECK(mp_exfat_is_image(path) == 0);  // missing
}

int main(void) {
    MP_RUN(upcase_table_is_the_standard_one);
    MP_RUN(upcase_maps);
    MP_RUN(name_hash_values);
    MP_RUN(checksums);
    MP_RUN(times);
    MP_RUN(utf16);
    MP_RUN(names_all_at_once);
    MP_RUN(names_other_rules);
    MP_RUN(names_folder_too_big);
    MP_RUN(is_image);
    MP_TEST_MAIN_END();
}
