// SPDX-License-Identifier: GPL-3.0-or-later
// The exFAT image writer (mp_pack_out_exfat): its layout byte by byte, what it reads back, its geometry and
// what it refuses. The images stay in MP_TEST_TMP/exfat_write for the fsck test.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat.h"
#include "mp_exfat_fixture.h"
#include "mp_exfat_fmt.h"
#include "mp_hash.h"
#include "mp_source_impl.h"
#include "mp_sums.h"
#include "mp_test.h"

#define XD MP_TEST_TMP "/exfat_write"
#define TINY XD "/tiny.exfat"
// Where cluster c of an image whose heap starts at sector 256 begins.
#define CL(c) (131072ull + ((uint64_t)(c)-2) * 65536)

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }
static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }

// n bytes of the file at off, malloc'd (zeros past its end).
static uint8_t *read_at(const char *path, uint64_t off, size_t n) {
    uint8_t *b = calloc(1, n ? n : 1);
    mp_file *f = NULL;
    size_t got = 0;
    if (!b || mp_file_open_read(path, &f, NULL) != 0) {
        MP_FAIL_("cannot read %s", path);
        return b;
    }
    mp_file_pread(f, b, n, off, &got, NULL);
    mp_file_close(f);
    return b;
}

static uint64_t file_size(const char *path) {
    uint64_t size = 0;
    int64_t mt = 0;
    return mp_stat(path, &size, &mt) == 0 ? size : 0;
}

// The File entry (0x85) of the set named name (ASCII) in the folder d[0..len), or NULL.
static const uint8_t *find_set(const uint8_t *d, size_t len, const char *name) {
    for (size_t i = 0; i + 32 <= len;) {
        if (d[i] == 0) break;
        if (d[i] != 0x85) {
            i += 32;
            continue;
        }
        unsigned sec = d[i + 1], nl = d[i + 32 + 3];
        char nm[256];
        for (unsigned k = 0; k < nl && i + 64 + 32 * (k / 15) + 32 <= len; k++)
            nm[k] = (char)d[i + 64 + 32 * (k / 15) + 2 + 2 * (k % 15)];
        nm[nl] = 0;
        if (!strcmp(nm, name)) return d + i;
        i += 32ull * (sec + 1);
    }
    return NULL;
}
static uint32_t set_first(const uint8_t *s) { return rd32(s + 32 + 20); }
static uint64_t set_length(const uint8_t *s) { return rd64(s + 32 + 24); }

static int tiny_state = 0;   // 1 written, -1 failed
static int ensure_tiny(void) {
    if (tiny_state == 0) tiny_state = mpt_exfat_tiny(TINY, NULL, 0) == 0 ? 1 : -1;
    if (tiny_state < 0) MP_FAIL_("the tiny image could not be written");
    return tiny_state == 1;
}

// Every file of the tiny tree reads back from the image with its bytes and date, plus maxpack.sums.
static void check_tiny_files(const char *path) {
    mpt_tiny t;
    if (mpt_tiny_build(&t, 0) != 0) {
        MP_FAIL_("out of memory");
        return;
    }
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mp_exfat_open(path, &s, &e) != 0) {
        MP_FAIL_("opening %s: %s", path, e.msg);
        mpt_tiny_free(&t);
        return;
    }
    MP_CHECK_EQ_U64(mp_source_count(s), 12);
    static const char *const names[] = {"ampr_emu.index", "ampr_zstd-000.pak", "ampr_zstd-001.pak",
                                        "ampr_zstd.index", "data/exact.bin", "data/one.bin", "data/three.bin",
                                        "deep/a/b/c/d.bin", "eboot.bin", "empty.txt", "sce_sys/param.json"};
    for (size_t k = 0; k < sizeof names / sizeof *names; k++) {
        size_t n = 0;
        uint8_t *want = mpt_tiny_bytes(&t, names[k], &n);
        long i = mp_source_find(s, names[k]);
        if (!want || i < 0) {
            MP_FAIL_("%s is not in the image", names[k]);
            free(want);
            continue;
        }
        const mp_entry *en = mp_source_entry(s, (size_t)i);
        MP_CHECK_EQ_U64(en->size, n);
        MP_CHECK_EQ_U64((uint64_t)en->mtime, !strcmp(names[k], "data/one.bin") ? MPT_XF_MTIME_ONE : MPT_XF_MTIME);
        uint8_t *got = malloc(n ? n : 1);
        if (en->size == n && mp_source_read(s, (size_t)i, 0, got, n, &e) != 0) MP_FAIL_("%s: %s", names[k], e.msg);
        if (en->size == n && memcmp(got, want, n) != 0) MP_FAIL_("%s does not read back as written", names[k]);
        free(got);
        free(want);
    }
    MP_CHECK(mp_source_find(s, MP_EXFAT_SUMS) >= 0);
    mp_source_close(s);
    mpt_tiny_free(&t);
}

MP_TEST(tiny_layout) {
    if (!ensure_tiny()) return;
    mp_exfat_layout l;
    mp_err e = {{0}};
    if (mp_exfat_check_layout(TINY, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(l.size, 68812800);
    MP_CHECK_EQ_U64(file_size(TINY), 68812800);
    MP_CHECK_EQ_U64(l.cluster_count, 1048);
    MP_CHECK_EQ_U64(l.fat_sectors, 128);
    MP_CHECK_EQ_U64(l.heap_sector, 256);
    MP_CHECK_EQ_U64(l.bitmap_cluster, 2);
    MP_CHECK_EQ_U64(l.bitmap_len, 131);
    MP_CHECK_EQ_U64(l.upcase_cluster, 3);
    MP_CHECK_EQ_U64(l.root_cluster, 4);
    MP_CHECK_STR(l.label, "PPSA01234");
}

MP_TEST(tiny_raw_bytes) {
    if (!ensure_tiny()) return;
    uint8_t *b = read_at(TINY, 0, 2u << 20);
    // boot sector
    MP_CHECK(b[0] == 0xEB && b[1] == 0x76 && b[2] == 0x90);
    MP_CHECK(!memcmp(b + 3, "EXFAT   ", 8));
    MP_CHECK_EQ_U64(b[108], 9);
    MP_CHECK_EQ_U64(b[109], 7);
    MP_CHECK_EQ_U64(b[110], 1);
    MP_CHECK_EQ_U64(b[111], 0x80);
    MP_CHECK_EQ_U64(b[112], 2);
    MP_CHECK_EQ_U64(rd64(b + 64), 0);
    MP_CHECK_EQ_U64(rd64(b + 72) * 512, 68812800);
    MP_CHECK_EQ_U64(rd16(b + 104), 0x0100);
    MP_CHECK_EQ_U64(rd16(b + 106), 0);
    MP_CHECK(b[510] == 0x55 && b[511] == 0xAA);
    // the boot region and its backup
    MP_CHECK(!memcmp(b + 6144, b, 6144));
    for (int s = 1; s <= 8; s++) MP_CHECK(!memcmp(b + s * 512 + 508, "\x00\x00\x55\xAA", 4));
    for (int i = 9 * 512; i < 11 * 512; i++)
        if (b[i]) {
            MP_FAIL_("sectors 9-10 are not zero (byte %d)", i);
            break;
        }
    uint32_t sum = mp_exfat_boot_checksum(b, 11 * 512);
    for (int i = 0; i < 128; i++)
        if (rd32(b + 11 * 512 + 4 * i) != sum) {
            MP_FAIL_("sector 11 is not the boot checksum repeated (at %d)", i);
            break;
        }
    // the FAT
    const uint8_t *fat = b + 65536;
    MP_CHECK_EQ_U64(rd32(fat), 0xFFFFFFF8u);
    for (int c = 1; c <= 10; c++) MP_CHECK_EQ_U64(rd32(fat + 4 * c), 0xFFFFFFFFu);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 13), 14);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 14), 15);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 15), 16);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 16), 0xFFFFFFFFu);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 21), 22);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 22), 0xFFFFFFFFu);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 25), 0xFFFFFFFFu);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 26), 0);
    // the bitmap
    const uint8_t *bm = b + 131072;
    MP_CHECK(bm[0] == 0xFF && bm[1] == 0xFF && bm[2] == 0xFF && bm[3] == 0x00);
    // the root
    const uint8_t *root = b + 262144;
    MP_CHECK_EQ_U64(root[0], 0x83);
    MP_CHECK_EQ_U64(root[1], 9);
    MP_CHECK_EQ_U64(root[32], 0x81);
    MP_CHECK_EQ_U64(rd32(root + 32 + 20), 2);
    MP_CHECK_EQ_U64(rd64(root + 32 + 24), 131);
    MP_CHECK_EQ_U64(root[64], 0x82);
    MP_CHECK_EQ_U64(rd32(root + 64 + 4), 0xE619D30Du);
    MP_CHECK_EQ_U64(rd32(root + 64 + 20), 3);
    MP_CHECK_EQ_U64(rd64(root + 64 + 24), 5836);
    int n85 = 0;
    for (size_t i = 96; i < 65536 && root[i]; i += 32) {
        if (root[i] == 0xC0 && root[i + 1] != 0x01) MP_FAIL_("a stream entry of the root has flags %02x", root[i + 1]);
        if (root[i] == 0x85) {
            n85++;
            if (root[i + 22] != 0x80 || root[i + 23] != 0x80 || root[i + 24] != 0x80)
                MP_FAIL_("a file entry of the root is not in UTC");
            uint16_t c = mp_exfat_set_checksum(root + i, 32ull * (root[i + 1] + 1));
            if (rd16(root + i + 2) != c) MP_FAIL_("a set of the root has a wrong SetChecksum");
        }
    }
    MP_CHECK_EQ_U64(n85, 10);
    const uint8_t *s;
    MP_CHECK((s = find_set(root, 65536, "eboot.bin")) && set_first(s) == 18);
    MP_CHECK((s = find_set(root, 65536, "ampr_zstd-000.pak")) && set_first(s) == 20);
    MP_CHECK((s = find_set(root, 65536, "empty.txt")) && set_first(s) == 0 && set_length(s) == 0);
    const uint8_t *sums = find_set(root, 65536, MP_EXFAT_SUMS);
    MP_CHECK(sums && set_first(sums) == 25 && rd16(sums + 4) == 0x22);
    MP_CHECK((s = find_set(root, 65536, "data")) && set_first(s) == 5 && rd16(s + 4) == 0x10 && set_length(s) == 65536);
    MP_CHECK((s = find_set(b + CL(5), 65536, "exact.bin")) && set_first(s) == 11 && rd16(s + 4) == 0x20);
    // the serial is the CRC-32 of maxpack.sums
    if (sums && set_length(sums) < 65536) {
        uint32_t crc = mp_crc32(b + CL(25), (size_t)set_length(sums), 0);
        MP_CHECK_EQ_U64(rd32(b + 100), crc);
    }
    free(b);
}

MP_TEST(tiny_reads_back) {
    if (!ensure_tiny()) return;
    check_tiny_files(TINY);
    // maxpack.sums: what the writer was given, hashed by the writer
    mpt_tiny t;
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mpt_tiny_build(&t, 0) != 0 || mp_exfat_open(TINY, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        mpt_tiny_free(&t);
        return;
    }
    mp_sums got;
    MP_CHECK(mp_sums_read(s, &got, &e) == 0);
    MP_CHECK_STR(got.man.title_id, "PPSA01234");
    MP_CHECK_STR(got.man.content_version, "01.000.000");
    MP_CHECK_STR(got.man.title_name, "Copper Vale");
    MP_CHECK_EQ_U64(got.man.level, 19);
    MP_CHECK(!memcmp(got.man.archive_id, t.man.archive_id, 16));
    MP_CHECK_EQ_U64(got.nstored, 11);
    for (size_t i = 0; i < got.nstored; i++) {
        mp_sums_stored *r = &got.stored[i];
        size_t n = 0;
        uint8_t *want = mpt_tiny_bytes(&t, r->path, &n), sha[32];
        if (!want) {
            MP_FAIL_("maxpack.sums lists %s", r->path);
            continue;
        }
        int vol = !strncmp(r->path, "ampr_zstd-", 10);
        mpt_xf_sha(want + (vol ? 64 : 0), n - (vol ? 64 : 0), sha);
        MP_CHECK_EQ_U64(r->kind, vol ? MP_SUMS_VOLUME : MP_SUMS_FILE);
        MP_CHECK_EQ_U64(r->size, n);
        MP_CHECK_EQ_U64((uint64_t)r->mtime, !strcmp(r->path, "data/one.bin") ? MPT_XF_MTIME_ONE : MPT_XF_MTIME);
        if (memcmp(r->sha, sha, 32) != 0) MP_FAIL_("the SHA-256 of %s in maxpack.sums", r->path);
        free(want);
    }
    MP_CHECK_EQ_U64(got.man.n, MPT_TINY_ORIGINALS);
    for (size_t i = 0; i < got.man.n && i < t.man.n; i++) {
        MP_CHECK_STR(got.man.v[i].path, t.man.v[i].path);
        MP_CHECK_EQ_U64(got.man.v[i].size, t.man.v[i].size);
        MP_CHECK_EQ_U64(got.man.v[i].flags, t.man.v[i].flags);
        MP_CHECK_EQ_U64((uint64_t)got.man.v[i].mtime, (uint64_t)t.man.v[i].mtime);
        MP_CHECK(!memcmp(got.man.v[i].sha, t.man.v[i].sha, 32));
    }
    // and its bytes are mp_sums_write's of them
    char *text = NULL, *img = NULL;
    size_t len = 0;
    MP_CHECK(mp_sums_write(&got, &text, &len, &e) == 0);
    long k = mp_source_find(s, MP_EXFAT_SUMS);
    if (k >= 0 && text && mp_source_entry(s, (size_t)k)->size == len) {
        img = malloc(len);
        MP_CHECK(mp_source_read(s, (size_t)k, 0, img, len, &e) == 0 && !memcmp(img, text, len));
    } else {
        MP_FAIL_("maxpack.sums is not the text mp_sums_write gives");
    }
    free(img);
    free(text);
    mp_sums_free(&got);
    mp_source_close(s);
    mpt_tiny_free(&t);
}

MP_TEST(deterministic) {
    if (!ensure_tiny()) return;
    const char *again = XD "/tiny_again.exfat";
    if (mpt_exfat_tiny(again, NULL, 0) != 0) {
        MP_FAIL_("the second tiny image could not be written");
        return;
    }
    uint64_t n = file_size(TINY);
    MP_CHECK_EQ_U64(file_size(again), n);
    const size_t piece = 4u << 20;
    for (uint64_t off = 0; off < n; off += piece) {
        size_t k = n - off < piece ? (size_t)(n - off) : piece;
        uint8_t *a = read_at(TINY, off, k), *b = read_at(again, off, k);
        int same = !memcmp(a, b, k);
        free(a);
        free(b);
        if (!same) {
            MP_FAIL_("the images differ in [%llu, +%zu)", (unsigned long long)off, k);
            break;
        }
    }
    mpt_clear(again);
}

MP_TEST(reserve_larger_than_data) {
    const char *path = XD "/reserve.exfat";
    if (mpt_exfat_tiny(path, NULL, 40ull << 30) != 0) {
        MP_FAIL_("the image could not be written");
        return;
    }
    mp_exfat_layout l;
    mp_err e = {{0}};
    if (mp_exfat_check_layout(path, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK(l.fat_sectors > 128 && l.fat_sectors % 128 == 0);
    MP_CHECK_EQ_U64(l.heap_sector, 128 + l.fat_sectors);
    MP_CHECK_EQ_U64(l.bitmap_cluster, 2);
    MP_CHECK_EQ_U64(l.upcase_cluster, 4);
    MP_CHECK_EQ_U64(l.root_cluster, 5);
    uint8_t *fat = read_at(path, 65536, 32);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 2), 0xFFFFFFFFu);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 3), 0);
    MP_CHECK_EQ_U64(rd32(fat + 4 * 4), 0xFFFFFFFFu);
    free(fat);
    uint8_t *bm = read_at(path, (uint64_t)l.heap_sector * 512, 1);
    MP_CHECK_EQ_U64(bm[0] & 0x03, 0x01);   // cluster 2 used, cluster 3 free
    free(bm);
    check_tiny_files(path);
}

MP_TEST(big_folders) {
    enum { NR = 700, NM = 2100, NV = 300 };
    const size_t n = 2 + NR + NM + NV;
    mpt_xf_item *it = calloc(n, sizeof *it);
    mp_plan_file *pf = calloc(n, sizeof *pf);
    mp_manifest_entry *mv = calloc(n, sizeof *mv);
    char (*names)[24] = calloc(NR + NM, sizeof *names);
    uint8_t *eboot = mpt_xf_pattern(10000, 17, 9), one = 0x5A;
    if (!it || !pf || !mv || !names || !eboot) {
        MP_FAIL_("out of memory");
        return;
    }
    // the loose files in strcmp order, then the volumes
    size_t k = 0;
    it[k++] = (mpt_xf_item){"eboot.bin", MP_ROLE_LOOSE, eboot, 10000, MPT_XF_MTIME, 0};
    for (unsigned i = 0; i < NM; i++) {
        snprintf(names[NR + i], sizeof names[0], "many/f%04u.bin", i);
        it[k++] = (mpt_xf_item){names[NR + i], MP_ROLE_LOOSE, &one, 0, MPT_XF_MTIME_ONE, 0};
    }
    for (unsigned i = 0; i < NR; i++) {   // dated 0: they take gen_mtime
        snprintf(names[i], sizeof names[0], "r%04u.bin", i);
        it[k++] = (mpt_xf_item){names[i], MP_ROLE_LOOSE, &one, 0, 0, 0};
    }
    it[k++] = (mpt_xf_item){"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, 0};
    size_t nloose = k;
    for (unsigned i = 0; i < NV; i++) it[k++] = (mpt_xf_item){NULL, MP_ROLE_VOLUME, &one, 1, 0, 0};
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    for (size_t i = 0; i < nloose; i++) {
        mv[i].path = (char *)it[i].path;
        mv[i].size = it[i].size;
        mv[i].mtime = it[i].mtime;
        mpt_xf_sha(it[i].data, it[i].size, mv[i].sha);
    }
    man.v = mv;
    man.n = nloose;
    snprintf(man.title_id, sizeof man.title_id, "PPSA01234");
    man.level = 19;
    mp_pack_plan p;
    mpt_xf_plan(it, n, &man, MPT_XF_MTIME, pf, &p);
    const char *path = XD "/big.exfat";
    mp_err e = {{0}};
    if (mpt_xf_image(path, NULL, it, n, &p, &man, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    mp_exfat_layout l;
    MP_CHECK(mp_exfat_check_layout(path, &l, &e) == 0);
    mp_source *s = NULL;
    if (mp_exfat_open(path, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    MP_CHECK_EQ_U64(mp_source_count(s), n + 1);
    for (size_t i = 0; i < n; i++) {
        char vn[32];
        const char *name = it[i].path;
        if (!name) {
            snprintf(vn, sizeof vn, "ampr_zstd-%03u.pak", (unsigned)(i - nloose));
            name = vn;
        }
        long j = mp_source_find(s, name);
        if (j < 0) {
            MP_FAIL_("%s is not in the image", name);
            continue;
        }
        const mp_entry *en = mp_source_entry(s, (size_t)j);
        size_t want = it[i].path ? it[i].size : 64 + it[i].size;
        int64_t mt = it[i].path && it[i].mtime ? it[i].mtime : MPT_XF_MTIME;
        if (en->size != want || en->mtime != mt) {
            MP_FAIL_("%s: %llu bytes dated %lld", name, (unsigned long long)en->size, (long long)en->mtime);
            continue;
        }
        uint8_t buf[10000];
        if (mp_source_read(s, (size_t)j, 0, buf, want, &e) != 0) {
            MP_FAIL_("%s: %s", name, e.msg);
        } else if (it[i].path ? memcmp(buf, it[i].data, want) != 0 : buf[64] != one) {
            MP_FAIL_("%s does not read back as written", name);
        }
    }
    mp_source_close(s);
    // the root spans clusters chained in the FAT; many is 4 clusters
    uint8_t *fat = read_at(path, 65536 + 4ull * l.root_cluster, 4);
    MP_CHECK_EQ_U64(rd32(fat), l.root_cluster + 1);
    free(fat);
    uint8_t *root = read_at(path, (uint64_t)l.heap_sector * 512 + ((uint64_t)l.root_cluster - 2) * 65536, 2 * 65536);
    const uint8_t *m = find_set(root, 2 * 65536, "many");
    MP_CHECK(m && set_length(m) == 262144);
    free(root);
done:
    free(it);
    free(pf);
    free(mv);
    free(names);
    free(eboot);
}

MP_TEST(dates) {
    static const int64_t when[4] = {0, -5, 5000000000LL, 1714979291};
    static const int64_t back[4] = {315532800, 315532800, 4354819199LL, 1714979291};
    static const char *const name[4] = {"d0.bin", "d1.bin", "d2.bin", "d3.bin"};
    uint8_t one = 'd';
    mpt_xf_item it[6];
    size_t k = 0;
    for (int i = 0; i < 4; i++) it[k++] = (mpt_xf_item){name[i], MP_ROLE_LOOSE, &one, 1, when[i], 0};
    it[k++] = (mpt_xf_item){"eboot.bin", MP_ROLE_LOOSE, &one, 1, MPT_XF_MTIME, 0};
    it[k++] = (mpt_xf_item){"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, 0};
    mp_manifest_entry mv[6];
    memset(mv, 0, sizeof mv);
    for (size_t i = 0; i < k; i++) {
        mv[i].path = (char *)it[i].path;
        mv[i].size = it[i].size;
        mv[i].mtime = it[i].mtime;
        mpt_xf_sha(it[i].data, it[i].size, mv[i].sha);
    }
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    man.v = mv;
    man.n = k;
    mp_plan_file pf[6];
    mp_pack_plan p;
    // gen_mtime 0: the file dated 0 keeps its 0 and is clamped like the one before 1980 (big_folders checks
    // that a 0 takes gen_mtime when there is one)
    mpt_xf_plan(it, k, &man, 0, pf, &p);
    const char *path = XD "/dates.exfat";
    mp_err e = {{0}};
    if (mpt_xf_image(path, NULL, it, k, &p, &man, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    mp_source *s = NULL;
    if (mp_exfat_open(path, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    for (int i = 0; i < 4; i++) {
        long j = mp_source_find(s, name[i]);
        MP_CHECK(j >= 0 && mp_source_entry(s, (size_t)j)->mtime == back[i]);
    }
    // maxpack.sums keeps them as they were given
    mp_sums sums;
    if (mp_sums_read(s, &sums, &e) == 0) {
        for (int i = 0; i < 4; i++) {
            long j = mp_sums_find(&sums, name[i]);
            MP_CHECK(j >= 0 && sums.stored[j].mtime == when[i]);
        }
        mp_sums_free(&sums);
    } else {
        MP_FAIL_("%s", e.msg);
    }
    mp_source_close(s);
}

// A plan of these loose files of 10 bytes, volumes_max volumes of at most vbm bytes in all.
static void small_plan(const char *const *paths, size_t n, uint32_t volumes_max, uint64_t vbm, mp_plan_file *pf,
                       mp_pack_plan *p) {
    memset(p, 0, sizeof *p);
    for (size_t i = 0; i < n; i++) {
        pf[i].path = paths[i];
        pf[i].role = MP_ROLE_LOOSE;
        pf[i].size_max = 10;
    }
    p->files = pf;
    p->nfiles = n;
    p->volumes_max = volumes_max;
    p->volume_bytes_max = vbm;
    p->gen_mtime = MPT_XF_MTIME;
}

// The output's plan with those files: its result, with the code and e.
static int try_plan(const char *path, const char *const *paths, size_t n, const char **code, mp_err *e) {
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    mp_plan_file pf[8];
    mp_pack_plan p;
    small_plan(paths, n, 0, 0, pf, &p);
    if (mp_pack_out_exfat(path, NULL, &out, e) != 0) return -2;
    int rc = out.plan(out.ctx, &p, e);
    *code = mp_pack_out_exfat_code(&out);
    out.destroy(out.ctx);
    return rc;
}

MP_TEST(refusals) {
    const char *path = XD "/refused.exfat";
    const char *code = NULL;
    mp_err e = {{0}};
    {   // names an image cannot hold, all at once
        const char *const v[] = {"a:b.bin", "eboot.bin", "sce_sys/param.json", "x/\xC3\x84.bin", "x/\xC3\xA4.bin"};
        MP_CHECK(try_plan(path, v, 5, &code, &e) == -1);
        MP_CHECK_STR(code, "bad_names");
        MP_CHECK_CONTAINS(e.msg, "a:b.bin");
        MP_CHECK_CONTAINS(e.msg, "x/\xC3\xA4.bin");
        MP_CHECK_CONTAINS(e.msg, "2 names an exFAT image cannot hold");
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // a lone name too long for the message is shown cut, not left out
        static char lng[1300];
        size_t at = 0;
        for (int d = 0; d < 5; d++) {
            memset(lng + at, 'a', 250);
            lng[at + 250] = '/';
            at += 251;
        }
        memcpy(lng + at, "x.bin", 6);
        const char *const v[] = {lng, "eboot.bin", "sce_sys/param.json"};
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, v, 3, &code, &e) == -1);
        MP_CHECK_STR(code, "bad_names");
        MP_CHECK_CONTAINS(e.msg, "1 name an exFAT image cannot hold: aaaaaaaaaa");
        MP_CHECK_CONTAINS(e.msg, "...");
        MP_CHECK(strstr(e.msg, "and 1 more") == NULL);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
        const char *const w[] = {lng, "a:b.bin", "eboot.bin", "sce_sys/param.json"};   // one that fits, then it
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, w, 4, &code, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "2 names an exFAT image cannot hold: a:b.bin and 1 more");
    }
    {   // a folder at the root named maxpack.sums
        const char *const v[] = {"MaxPack.Sums/x.bin", "eboot.bin", "sce_sys/param.json"};
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, v, 3, &code, &e) == -1);
        MP_CHECK_STR(code, "bad_names");
        MP_CHECK_CONTAINS(e.msg, "MaxPack.Sums");
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // not a game
        const char *const v1[] = {"sce_sys/param.json"}, *const v2[] = {"EBOOT.BIN"};
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, v1, 1, &code, &e) == -1);
        MP_CHECK_STR(code, "not_a_game");
        MP_CHECK_CONTAINS(e.msg, "eboot.bin");
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, v2, 1, &code, &e) == -1);
        MP_CHECK_STR(code, "not_a_game");
        MP_CHECK_CONTAINS(e.msg, "sce_sys/param.json");
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    const char *const game[] = {"eboot.bin", "sce_sys/param.json"};
    mp_plan_file pf[2];
    mp_pack_plan p;
    mp_pack_out out;
    {   // a file larger than planned
        small_plan(game, 2, 0, 0, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_exfat(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 1);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 11, MPT_XF_MTIME, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "larger than planned");
        MP_CHECK(mp_pack_out_exfat_code(&out) == NULL);
        e.msg[0] = 0;
        MP_CHECK(out.file_begin(out.ctx, "other.bin", MP_ROLE_LOOSE, 1, MPT_XF_MTIME, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "other.bin");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // more volumes than planned
        small_plan(game, 2, 2, 1000, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_exfat(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        for (uint32_t v = 0; v < 2; v++) {
            MP_CHECK(out.zpk.vol_begin(out.zpk.ctx, v, &e) == 0);
            MP_CHECK(out.zpk.vol_write(out.zpk.ctx, "abc", 3, &e) == 0);
            MP_CHECK(out.zpk.vol_end(out.zpk.ctx, v, &e) == 0);
        }
        MP_CHECK(out.zpk.vol_begin(out.zpk.ctx, 2, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "more volumes");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // destroyed before finish
        small_plan(game, 2, 0, 0, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_exfat(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK(mp_pack_put_buffer(&out, "eboot.bin", MP_ROLE_LOOSE, (const uint8_t *)"0123456789", 10,
                                    MPT_XF_MTIME, &e) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 1);
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // the output must not exist
        mpt_put_text(path, "x");
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_exfat(path, NULL, &out, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, path);
        mpt_clear(path);
    }
}

MP_TEST(geometry_values) {
    static const struct {
        uint64_t c;
        uint32_t bitmap, fat, heap;   // 0: not checked
    } t[] = {
        {10, 1, 128, 256}, {524287, 1, 0, 0}, {524288, 2, 0, 0}, {16381, 0, 128, 0}, {16382, 0, 256, 0},
        {1600000, 4, 12544, 12672},
    };
    for (size_t i = 0; i < sizeof t / sizeof *t; i++) {
        mp_exfat_geom g;
        mp_exfat_geometry(t[i].c, &g);
        if (t[i].bitmap) MP_CHECK_EQ_U64(g.bitmap_clusters, t[i].bitmap);
        if (t[i].fat) MP_CHECK_EQ_U64(g.fat_sectors, t[i].fat);
        if (t[i].heap) MP_CHECK_EQ_U64(g.heap_sector, t[i].heap);
        MP_CHECK_EQ_U64(g.count_max, t[i].c + g.bitmap_clusters);
        MP_CHECK_EQ_U64(g.heap_sector, 128 + g.fat_sectors);
    }
}

MP_TEST(image_name_rule) {
    char g[65], ok63[1024], bad64[128];
    memset(g, 'g', 64);
    g[64] = 0;
    snprintf(bad64, sizeof bad64, "%s.exfat", g);
    g[63] = 0;
    snprintf(ok63, sizeof ok63, "%s/%s.exfat", XD, g);
    MP_CHECK(mp_exfat_image_name_ok(ok63) == 1);
    MP_CHECK(mp_exfat_image_name_ok("a.EXFAT") == 1);
    MP_CHECK(mp_exfat_image_name_ok("a.exfat.maxpack-tmp") == 1);
    MP_CHECK(mp_exfat_image_name_ok(bad64) == 0);
    MP_CHECK(mp_exfat_image_name_ok(".exfat") == 0);
    MP_CHECK(mp_exfat_image_name_ok("a.img") == 0);
    MP_CHECK(mp_exfat_image_name_ok("dir/") == 0);
}

int main(void) {
    MP_RUN(tiny_layout);
    MP_RUN(tiny_raw_bytes);
    MP_RUN(tiny_reads_back);
    MP_RUN(deterministic);
    MP_RUN(reserve_larger_than_data);
    MP_RUN(big_folders);
    MP_RUN(dates);
    MP_RUN(refusals);
    MP_RUN(geometry_values);
    MP_RUN(image_name_rule);
    MP_TEST_MAIN_END();
}
