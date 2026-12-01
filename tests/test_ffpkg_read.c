// SPDX-License-Identifier: GPL-3.0-or-later
// A MaxPack .ffpkg read through its maxpack.sums, as an .exfat is (test_exfat_read.c): the full verify, the
// original dump rebuilt from it with the replaced originals listed, and what describe and info say of it. An
// image of another tool cannot be verified, and is described as any UFS2 image. The .exfat ones say as before.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <io.h>
#define mpt_dup _dup
#define mpt_dup2 _dup2
#define mpt_close _close
#define mpt_fileno _fileno
#else
#include <unistd.h>
#define mpt_dup dup
#define mpt_dup2 dup2
#define mpt_close close
#define mpt_fileno fileno
#endif

#include "mp_describe.h"
#include "mp_ffpkg_fixture.h"
#include "mp_p5z.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/ffpkg_read"
#define SRC_A TMP "/srcA"          // MPT_BASIC's dump, with a dump tool's list and an old runtime of its own
#define SRC_LESS TMP "/basic_orig" // the same without those two: what the image keeps of it
#define IMG TMP "/a.ffpkg"
#define BAD TMP "/bad.ffpkg"       // IMG with a byte of volume 0's chunks flipped
#define XIMG TMP "/a.exfat"        // srcA packed --exfat
#define RUNTIME TMP "/libSceAmpr.sprx"
#define ERRS TMP "/stderr.txt"

static int g_ready;   // srcA was packed into IMG and BAD made from it
// what the image's maxpack.sums lists: its stored files, and the dump's files, packed or replaced
static size_t g_stored, g_originals, g_packed, g_replaced;

static int ready(void) {
    if (!g_ready) MP_FAIL_("the image of srcA was not made");
    return g_ready;
}

// The original dump of the .p5z rebuilt in dir.
static int original_of(const char *p5z, const char *dir) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(p5z, &p, &e) != 0 || mp_unpack_original(p, dir, 2, 0, &e) != 0) {
        MP_FAIL_("%s: %s", p5z, e.msg);
        mp_p5z_close(p);
        return -1;
    }
    mp_p5z_close(p);
    return 0;
}

// A copy of IMG with the byte 200 bytes into volume 0's chunks flipped (the volume starts with its header, on a
// 64 KiB block).
static int damaged_copy(const char *dst) {
    size_t n = 0;
    uint8_t *b = mpt_slurp(IMG, &n);
    size_t at = n;
    for (size_t i = 0; b && i + MP_ZPK_VOL_HEADER + 201 <= n && at == n; i += 65536)
        if (!memcmp(b + i, "AMPRZDT1", 8) && mpt_ff_rd32(b + i + 16) == 0) at = i;
    if (at == n) {
        MP_FAIL_("volume 0 is not in %s", IMG);
        free(b);
        return -1;
    }
    b[at + MP_ZPK_VOL_HEADER + 200] ^= 0x5A;
    mpt_clear(dst);
    mpt_put(dst, b, n);
    free(b);
    return 0;
}

// The full verify of path with what it says on stderr in out (n bytes at most).
typedef int (*verify_fn)(const char *path, unsigned threads, int progress, mp_verify_result *r, mp_err *e);
static int verify_said(verify_fn fn, const char *path, mp_verify_result *r, mp_err *e, char *out, size_t n) {
    out[0] = 0;
    fflush(stderr);
    int saved = mpt_dup(mpt_fileno(stderr));
    FILE *f = fopen(ERRS, "wb");
    if (saved < 0 || !f) {
        MP_FAIL_("cannot redirect stderr");
        if (f) fclose(f);
        if (saved >= 0) mpt_close(saved);
        return -1;
    }
    mpt_dup2(mpt_fileno(f), mpt_fileno(stderr));
    int rc = fn(path, 2, 0, r, e);
    fflush(stderr);
    mpt_dup2(saved, mpt_fileno(stderr));
    mpt_close(saved);
    fclose(f);
    size_t k = 0;
    uint8_t *b = mpt_slurp(ERRS, &k);
    if (b) {
        if (k >= n) k = n - 1;
        memcpy(out, b, k);
        out[k] = 0;
        free(b);
    }
    return rc;
}

MP_TEST(make_image) {
    mpt_clear(TMP);
    if (mpt_pack(MPT_BASIC, TMP "/basic.p5z", 1, NULL) != 0) return;
    if (original_of(TMP "/basic.p5z", SRC_A) != 0 || original_of(TMP "/basic.p5z", SRC_LESS) != 0) return;
    mpt_put_text(SRC_A "/ampr_emu.index", "dump tool list");
    mpt_put_text(SRC_A "/fakelib/libSceAmpr.sprx", "old runtime");
    mpt_put_text(RUNTIME, "AMPRZPK1 test runtime");
    mpt_xpack k = mpt_pack_ffpkg(SRC_A, IMG, RUNTIME, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("pack --ffpkg: rc %d: %s", k.rc, k.e.msg);
        return;
    }
    mp_err e = {{0}};
    mp_source *s = NULL;
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    if (mp_source_open(IMG, &s, &e) != 0 || mp_sums_read(s, &sums, &e) != 0) {
        MP_FAIL_("%s: %s", IMG, e.msg);
        mp_source_close(s);
        return;
    }
    g_stored = sums.nstored;
    g_originals = sums.man.n;
    for (size_t i = 0; i < sums.man.n; i++) {
        g_packed += (sums.man.v[i].flags & MP_MANIFEST_PACKED) != 0;
        g_replaced += (sums.man.v[i].flags & MP_MANIFEST_REPLACED) != 0;
    }
    mp_sums_free(&sums);
    mp_source_close(s);
    MP_CHECK_EQ_U64(g_replaced, 2);   // the dump tool's list and the old runtime
    MP_CHECK(g_packed > 100);
    g_ready = damaged_copy(BAD) == 0;
}

// Each stored file and each packed original checked; the two replaced originals skipped, said of the .ffpkg.
MP_TEST(verify_ok) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    char said[8192];
    MP_CHECK(verify_said(mp_verify_ffpkg, IMG, &r, &e, said, sizeof said) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
    MP_CHECK_EQ_U64(r.files_ok, g_stored + g_packed);
    MP_CHECK(r.bytes_checked > 0);
    MP_CHECK_CONTAINS(said, "skipped: ampr_emu.index: not in the .ffpkg (only a .p5z keeps it)");
    MP_CHECK_CONTAINS(said, "skipped: fakelib/libSceAmpr.sprx: not in the .ffpkg (only a .p5z keeps it)");
    MP_CHECK(strstr(said, ".exfat") == NULL);
    // the same with one thread
    mp_verify_result one;
    MP_CHECK(mp_verify_ffpkg(IMG, 1, 0, &one, &e) == 0);
    MP_CHECK(one.files_ok == r.files_ok && one.files_bad == 0 && one.files_skipped == 2);
}

// A byte flipped in volume 0's chunks: the volume (its SHA-256) and the packed file that chunk holds.
MP_TEST(verify_packed_damage) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    MP_CHECK(mp_verify_ffpkg(BAD, 4, 0, &r, &e) == 0);
    MP_CHECK(r.files_bad >= 2);
    MP_CHECK_EQ_U64(r.files_ok + r.files_bad, g_stored + g_packed);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
}

// A UFS2 image of another tool: nothing to check it against.
MP_TEST(verify_not_maxpack) {
    static const char *const other[] = {FX "/basic.ffpkg", FX "/profile.ffpkg"};
    for (size_t i = 0; i < 2; i++) {
        mp_err e = {{0}};
        mp_verify_result r;
        MP_CHECK(mp_verify_ffpkg(other[i], 2, 0, &r, &e) == MP_VERIFY_NOT_MAXPACK);
        MP_CHECK_CONTAINS(e.msg, "cannot be verified: it was not made by MaxPack (it has no maxpack.sums)");
        mp_path_list ns;
        mp_err u = {{0}};
        mpt_clear(TMP "/none");
        MP_CHECK(mp_unpack_original_ffpkg(other[i], TMP "/none", 2, 0, &ns, &u) == MP_VERIFY_NOT_MAXPACK);
        MP_CHECK(ns.n == 0 && mp_path_kind(TMP "/none") == 0);
    }
}

// The dump back, each file checked and dated as it was, but the two only a .p5z keeps, which are listed.
MP_TEST(unpack_original) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_path_list ns;
    mpt_clear(TMP "/orig");
    MP_CHECK(mp_unpack_original_ffpkg(IMG, TMP "/orig", 4, 0, &ns, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(mpt_dirs_equal(TMP "/orig", SRC_LESS, NULL));
    MP_CHECK_EQ_U64(ns.n, 2);
    if (ns.n == 2) {
        MP_CHECK_STR(ns.v[0], "ampr_emu.index");
        MP_CHECK_STR(ns.v[1], "fakelib/libSceAmpr.sprx");
    }
    mp_path_list_free(&ns);
    // damaged packs: it stops, nothing listed
    mp_err bad = {{0}};
    mpt_clear(TMP "/bad_orig");
    MP_CHECK(mp_unpack_original_ffpkg(BAD, TMP "/bad_orig", 2, 0, &ns, &bad) == -1);
    MP_CHECK(bad.msg[0] != 0 && ns.n == 0);
    mpt_clear(TMP "/bad_orig");
    mpt_clear(TMP "/orig");
}

MP_TEST(describe_maxpack) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_describe d;
    MP_CHECK(mp_describe_path(IMG, &d, &e) == 0);
    MP_CHECK_STR(d.kind, "ufs2");
    MP_CHECK_EQ_U64(d.maxpack_image, 1);
    MP_CHECK_STR(d.title_id, "TEST00001");
    MP_CHECK_EQ_U64(d.files, g_originals);
    MP_CHECK_EQ_U64(d.packed_files, g_packed);
    MP_CHECK_EQ_U64(d.not_stored, 2);
    MP_CHECK_EQ_U64(d.original_size, mpt_dir_size(SRC_A));
}

MP_TEST(describe_other) {
    static const char *const other[] = {FX "/profile.ffpkg", FX "/basic.ffpkg"};
    for (size_t i = 0; i < 2; i++) {
        mp_err e = {{0}};
        mp_describe d;
        MP_CHECK(mp_describe_path(other[i], &d, &e) == 0);
        MP_CHECK_STR(d.kind, "ufs2");
        MP_CHECK_EQ_U64(d.maxpack_image, 0);
        MP_CHECK_EQ_U64(d.not_stored, 0);
    }
}

// The text of info, of a MaxPack image and of another.
static void info_text(const char *path, char *buf, size_t n, int *rc) {
    mp_err e = {{0}};
    FILE *f = tmpfile();
    buf[0] = 0;
    *rc = f ? mp_ffpkg_info(path, f, &e) : -1;
    if (*rc != 0) MP_FAIL_("info %s: %s", path, e.msg);
    if (!f) return;
    rewind(f);
    size_t k = fread(buf, 1, n - 1, f);
    buf[k] = 0;
    fclose(f);
}

MP_TEST(info) {
    if (!ready()) return;
    char buf[4096];
    int rc = -1;
    info_text(IMG, buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "TEST00001");
    MP_CHECK_CONTAINS(buf, ".ffpkg:     ");
    MP_CHECK_CONTAINS(buf, "made by MaxPack");
    MP_CHECK(strstr(buf, "not made by MaxPack") == NULL);
    MP_CHECK(strstr(buf, ".exfat") == NULL);
    MP_CHECK_CONTAINS(buf, "ampr_emu.index");
    info_text(FX "/basic.ffpkg", buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "not made by MaxPack");
    MP_CHECK_CONTAINS(buf, "it cannot be verified");
}

// The .exfat reads as before: the same game packed --exfat, its skipped files said of the .exfat.
MP_TEST(exfat_unchanged) {
    if (!ready()) return;
    mpt_xpack k = mpt_pack_exfat(SRC_A, XIMG, RUNTIME, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("pack --exfat: rc %d: %s", k.rc, k.e.msg);
        return;
    }
    mp_err e = {{0}};
    mp_verify_result r;
    char said[8192];
    MP_CHECK(verify_said(mp_verify_exfat, XIMG, &r, &e, said, sizeof said) == 0);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
    MP_CHECK_CONTAINS(said, "skipped: ampr_emu.index: not in the .exfat (only a .p5z keeps it)");
    MP_CHECK(strstr(said, ".ffpkg") == NULL);
    mpt_clear(XIMG);
}

int main(void) {
    MP_RUN(make_image);
    MP_RUN(verify_ok);
    MP_RUN(verify_packed_damage);
    MP_RUN(verify_not_maxpack);
    MP_RUN(unpack_original);
    MP_RUN(describe_maxpack);
    MP_RUN(describe_other);
    MP_RUN(info);
    MP_RUN(exfat_unchanged);
    mpt_clear(TMP);
    MP_TEST_MAIN_END();
}
