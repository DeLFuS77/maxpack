// SPDX-License-Identifier: GPL-3.0-or-later
// UFS2 format primitives: newfs's cylinder-group sizing, where FFS places indirect blocks, the name
// rules of a .ffpkg image and recognizing one.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_platform.h"
#include "mp_test.h"
#include "mp_ufs2_fmt.h"

#define FX MP_FIXTURES_DIR

// ---- geometry ----------------------------------------------------------------------------------

MP_TEST(geometry_small) {  // read from mkfs.c's loops; CI's newfs compare (Task 8) is the arbiter
    mp_ufs2_geom g;
    mp_ufs2_geometry(600, &g);
    MP_CHECK(g.fpg == 512 && g.ipg == 256 && g.ncg == 2 && g.dblkno == 5 && g.size == 600);
    mp_ufs2_geometry(2048, &g);
    MP_CHECK(g.fpg == 513 && g.ipg == 512 && g.ncg == 4 && g.dblkno == 6);
}

static uint32_t ipg_of(uint32_t fpg) { return ((fpg + 1) / 2 + 255) / 256 * 256; }

MP_TEST(geometry_invariants) {
    static const uint64_t sizes[] = {600, 2048, 8300, 100000, 1000000, 50000000};
    for (size_t i = 0; i < sizeof sizes / sizeof sizes[0]; i++) {
        uint64_t frags = sizes[i];
        mp_ufs2_geom g;
        mp_ufs2_geometry(frags, &g);
        MP_CHECK_EQ_U64(g.sblkno, 2);
        MP_CHECK_EQ_U64(g.cblkno, 3);
        MP_CHECK_EQ_U64(g.iblkno, 4);
        MP_CHECK_EQ_U64(g.dblkno, 4 + g.ipg / 256);
        MP_CHECK_EQ_U64(g.ipg, ipg_of(g.fpg));
        // mkfs.c keeps CGSIZE below bsize - CGSIZEFUDGE (8); fs_cgsize is it rounded up to a frag.
        MP_CHECK(mp_ufs2_cgsize(g.fpg, g.ipg, 16) <= 65536u - 8u);
        MP_CHECK_EQ_U64(g.cgsize, 65536);
        MP_CHECK_EQ_U64(g.maxcontig, 16);
        MP_CHECK_EQ_U64(g.contigsumsize, 16);
        MP_CHECK_EQ_U64(g.maxbpg, 8192);
        MP_CHECK_EQ_U64(g.avgfilesize, 16384);
        MP_CHECK_EQ_U64(g.avgfpdir, 64);
        MP_CHECK_EQ_U64(g.size, frags);  // 14.3's mkfs.c shrinks fpg, never the size
        MP_CHECK(g.size <= frags);
        MP_CHECK_EQ_U64(g.ncg, (g.size + g.fpg - 1) / g.fpg);
        // The last group holds its own metadata, or the size is whole groups.
        uint64_t last = g.size % g.fpg;
        MP_CHECK(last == 0 || last >= g.dblkno);
        // One more frag per group would leave fewer than 4 groups, overflow the group header or
        // leave a last group too small for its metadata.
        uint32_t f1 = g.fpg + 1, i1 = ipg_of(f1);
        uint64_t last1 = g.size % f1;
        MP_CHECK(g.size / f1 < 4 || mp_ufs2_cgsize(f1, i1, 16) > 65536u - 8u ||
                 (last1 != 0 && last1 < 4u + i1 / 256));
        if (frags >= 8300) MP_CHECK(g.ncg >= 4);
    }
    // CGSIZE() of fs.h: sizeof(struct cg) 168, the inode and block maps, the cluster summary and map.
    MP_CHECK_EQ_U64(mp_ufs2_cgsize(512, 256, 16), 168 + 32 + 64 + 4 + 64 + 64);
    MP_CHECK_EQ_U64(mp_ufs2_cgsize(513, 512, 16), 168 + 64 + 65 + 4 + 64 + 65);
    MP_CHECK_EQ_U64(mp_ufs2_cgsize(512, 256, 0), 168 + 32 + 64 + 4);
}

// ---- indirect blocks ---------------------------------------------------------------------------

MP_TEST(indirect_positions) {
    MP_CHECK(mp_ufs2_indirect_before(0) == 0 && mp_ufs2_indirect_before(11) == 0);
    MP_CHECK(mp_ufs2_indirect_before(11) == 0 && mp_ufs2_indirect_before(12) == 1);
    MP_CHECK(mp_ufs2_indirect_before(13) == 0 && mp_ufs2_indirect_before(12 + 8191) == 0);
    MP_CHECK(mp_ufs2_indirect_before(12 + 8192) == 2 && mp_ufs2_indirect_before(12 + 2 * 8192) == 1);
    MP_CHECK(mp_ufs2_indirect_before(12 + 2 * 8192 + 1) == 0);
    MP_CHECK(mp_ufs2_indirect_before(12 + 8192 + 8192ull * 8192 - 8192) == 1);
    MP_CHECK(mp_ufs2_indirect_before(12 + 8192 + 8192ull * 8192) == 3);
    MP_CHECK(mp_ufs2_indirect_before(12 + 8192 + 8192ull * 8192 + 8192) == 1);
    MP_CHECK(mp_ufs2_indirect_before(12 + 8192 + 2 * 8192ull * 8192) == 2);
    MP_CHECK(mp_ufs2_indirect_total(0) == 0 && mp_ufs2_indirect_total(12) == 0);
    MP_CHECK(mp_ufs2_indirect_total(12) == 0 && mp_ufs2_indirect_total(13) == 1 &&
             mp_ufs2_indirect_total(8205) == 3);
    MP_CHECK_EQ_U64(mp_ufs2_indirect_total(12 + 8192), 1);
    MP_CHECK_EQ_U64(mp_ufs2_indirect_total(12 + 3 * 8192), 4);
    MP_CHECK_EQ_U64(mp_ufs2_indirect_total(12 + 3 * 8192 + 1), 5);
    // The total is the sum of what comes before each block, up past the triple-indirect block.
    static const uint64_t ends[] = {1, 12, 13, 8204, 8205, 8206, 12 + 2 * 8192, 12 + 2 * 8192 + 1,
                                    100000, 12 + 8192 + 8192ull * 8192,
                                    12 + 8192 + 8192ull * 8192 + 1,
                                    12 + 8192 + 8192ull * 8192 + 8193};
    for (size_t i = 0; i < sizeof ends / sizeof ends[0]; i++) {
        uint64_t sum = 0;
        for (uint64_t b = 0; b < ends[i]; b++) sum += mp_ufs2_indirect_before(b);
        MP_CHECK_EQ_U64(mp_ufs2_indirect_total(ends[i]), sum);
    }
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
    char *n256 = rep("n", 256, "");
    char *cjk = rep("\xE6\x97\xA5", 86, ".bin");  // 262 bytes
    char *e256 = rep("\xC3\xA9", 126, ".bin");    // 256 bytes
    char *e254 = rep("\xC3\xA9", 125, ".bin");    // 254 bytes, fine
    char *deep65 = rep("d/", 65, "f.bin");
    char *deep64 = rep("d/", 64, "f.bin");
    const char *paths[] = {"eboot.bin", "sce_sys/param.json", "a\\b.bin", "x/\t.bin",
                           "bad\xC3.bin", n256, cjk, e256, e254, ".snap/x.bin", "MaxPack.Sums",
                           deep65, deep64, "f", "f/g.bin", ".", "ok/q?:*.bin", "lf\n.bin"};
    size_t n = sizeof paths / sizeof paths[0];
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_ufs2_check_names(paths, n, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 12);
    MP_CHECK_STR(why_of(bad, nbad, "a\\b.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "x/\t.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "lf\n.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "bad\xC3.bin"), "not_utf8");
    MP_CHECK_STR(why_of(bad, nbad, n256), "too_long");
    MP_CHECK_STR(why_of(bad, nbad, cjk), "too_long");
    MP_CHECK_STR(why_of(bad, nbad, e256), "too_long");
    MP_CHECK_STR(why_of(bad, nbad, ".snap"), "reserved");
    MP_CHECK_STR(why_of(bad, nbad, "MaxPack.Sums"), "reserved");
    MP_CHECK_STR(why_of(bad, nbad, deep65), "too_deep");
    MP_CHECK_STR(why_of(bad, nbad, "f"), "file_and_folder");
    MP_CHECK_STR(why_of(bad, nbad, "."), "forbidden_char");
    for (size_t i = 1; i < nbad; i++) MP_CHECK(strcmp(bad[i - 1].path, bad[i].path) < 0);
    MP_CHECK(why_of(bad, nbad, "eboot.bin") == NULL);
    MP_CHECK(why_of(bad, nbad, "sce_sys/param.json") == NULL);
    MP_CHECK(why_of(bad, nbad, e254) == NULL);
    MP_CHECK(why_of(bad, nbad, ".snap/x.bin") == NULL);  // listed by its folder only
    MP_CHECK(why_of(bad, nbad, deep64) == NULL);
    MP_CHECK(why_of(bad, nbad, "f/g.bin") == NULL);
    MP_CHECK(why_of(bad, nbad, "ok/q?:*.bin") == NULL);
    mp_exfat_bad_free(bad, nbad);
    free(n256);
    free(cjk);
    free(e256);
    free(e254);
    free(deep65);
    free(deep64);
}

MP_TEST(names_other_rules) {
    char *f250 = rep("f", 250, "");
    char *long1018 = (char *)malloc(1100), *long1017 = (char *)malloc(1100);
    long1018[0] = long1017[0] = 0;
    for (int i = 0; i < 4; i++) {
        strcat(long1018, f250);
        strcat(long1018, "/");
        strcat(long1017, f250);
        strcat(long1017, "/");
    }
    strcat(long1018, "0123456789abcd");  // 1018 bytes: 6 + 1018 = 1024
    strcat(long1017, "0123456789abc");   // 1017 bytes
    const char *paths[] = {"", "a//b.bin", "c/", long1018, long1017, "maxpack.sums/x.bin",
                           "sub/maxpack.sums", "sub/.snap", ".SNAP", "..", "u/../v.bin",
                           "ctl\x7F.bin", "ovl\xC0\xAF.bin", "sur\xED\xA0\x80.bin", "\xF4\x90\x80\x80"};
    size_t n = sizeof paths / sizeof paths[0];
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_ufs2_check_names(paths, n, &bad, &nbad, &e) == 0);
    MP_CHECK_STR(why_of(bad, nbad, ""), "empty");
    MP_CHECK_STR(why_of(bad, nbad, "a//b.bin"), "empty");
    MP_CHECK_STR(why_of(bad, nbad, "c/"), "empty");
    MP_CHECK_STR(why_of(bad, nbad, long1018), "path_too_long");
    MP_CHECK_STR(why_of(bad, nbad, "maxpack.sums"), "reserved");  // a folder of that name too
    MP_CHECK_STR(why_of(bad, nbad, ".."), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "u/../v.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "ovl\xC0\xAF.bin"), "not_utf8");
    MP_CHECK_STR(why_of(bad, nbad, "sur\xED\xA0\x80.bin"), "not_utf8");
    MP_CHECK_STR(why_of(bad, nbad, "\xF4\x90\x80\x80"), "not_utf8");
    MP_CHECK(why_of(bad, nbad, long1017) == NULL);
    MP_CHECK(why_of(bad, nbad, "sub/maxpack.sums") == NULL);  // reserved only at the root
    MP_CHECK(why_of(bad, nbad, "sub/.snap") == NULL);
    MP_CHECK(why_of(bad, nbad, ".SNAP") == NULL);  // UFS2 names are case-sensitive
    MP_CHECK(why_of(bad, nbad, "ctl\x7F.bin") == NULL);  // DEL is not a control character here
    MP_CHECK_EQ_U64(nbad, 10);
    mp_exfat_bad_free(bad, nbad);

    const char *good[] = {"eboot.bin", "sce_sys/param.json"};
    MP_CHECK(mp_ufs2_check_names(good, 2, &bad, &nbad, &e) == 0);
    MP_CHECK(nbad == 0 && bad == NULL);
    MP_CHECK(mp_ufs2_check_names(NULL, 0, &bad, &nbad, &e) == 0);
    MP_CHECK(nbad == 0 && bad == NULL);
    free(f250);
    free(long1018);
    free(long1017);

    // A folder's link count (2 + its subfolders, + .snap at the root) must fit the int16 di_nlink of
    // the PS5's FreeBSD-11-based kernel (LINK_MAX 32767): "big" has 32766 subfolders and is refused,
    // "ok" has 32765 and is not. At the root, .snap counts, so 32765 subfolders are one too many.
    enum { NBIG = 32766, NOK = 32765 };
    char **sub = (char **)malloc((NBIG + NOK) * sizeof *sub);
    for (int i = 0; i < NBIG + NOK; i++) {
        sub[i] = (char *)malloc(24);
        snprintf(sub[i], 24, "%s/d%05d/f", i < NBIG ? "big" : "ok", i < NBIG ? i : i - NBIG);
    }
    MP_CHECK(mp_ufs2_check_names((const char *const *)sub, NBIG + NOK, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 1);
    MP_CHECK_STR(why_of(bad, nbad, "big"), "folder_too_big");
    mp_exfat_bad_free(bad, nbad);
    for (int i = 0; i < NOK; i++) snprintf(sub[i], 24, "d%05d/f", i);
    MP_CHECK(mp_ufs2_check_names((const char *const *)sub, NOK, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 1);
    MP_CHECK_STR(why_of(bad, nbad, "/"), "folder_too_big");
    mp_exfat_bad_free(bad, nbad);
    MP_CHECK(mp_ufs2_check_names((const char *const *)sub, NOK - 1, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 0);
    for (int i = 0; i < NBIG + NOK; i++) free(sub[i]);
    free(sub);
}

// ---- recognizing an image ----------------------------------------------------------------------

MP_TEST(is_image) {
    MP_CHECK_EQ_U64(mp_ufs2_is_image(FX "/basic.ffpkg"), 1);
    MP_CHECK_EQ_U64(mp_ufs2_is_image(FX "/profile.ffpkg"), 1);
    MP_CHECK_EQ_U64(mp_ufs2_is_image(FX "/basic.exfat"), 0);
    MP_CHECK_EQ_U64(mp_ufs2_is_image(FX "/no_such_image.ffpkg"), 0);
    // The magic alone is not enough: fs_sblockloc must say 65536 too.
    char path[512];
    snprintf(path, sizeof path, "%s/ufs2_fmt_probe.bin", MP_TEST_TMP);
    mp_err e;
    mp_make_dirs(MP_TEST_TMP, &e);
    static uint8_t b[65536 + 2048];
    memset(b, 0, sizeof b);
    b[65536 + 1372] = 0x19;
    b[65536 + 1373] = 0x01;
    b[65536 + 1374] = 0x54;
    b[65536 + 1375] = 0x19;
    FILE *f = fopen(path, "wb");
    MP_CHECK(f != NULL);
    if (!f) return;
    fwrite(b, 1, sizeof b, f);
    fclose(f);
    MP_CHECK_EQ_U64(mp_ufs2_is_image(path), 0);
    b[65536 + 1000 + 2] = 0x01;  // 65536, little-endian
    f = fopen(path, "wb");
    fwrite(b, 1, sizeof b, f);
    fclose(f);
    MP_CHECK_EQ_U64(mp_ufs2_is_image(path), 1);
    f = fopen(path, "wb");
    fwrite(b, 1, 65536 + 1374, f);  // cut inside the magic
    fclose(f);
    MP_CHECK_EQ_U64(mp_ufs2_is_image(path), 0);
    remove(path);
}

int main(void) {
    MP_RUN(geometry_small);
    MP_RUN(geometry_invariants);
    MP_RUN(indirect_positions);
    MP_RUN(names_all_at_once);
    MP_RUN(names_other_rules);
    MP_RUN(is_image);
    MP_TEST_MAIN_END();
}
