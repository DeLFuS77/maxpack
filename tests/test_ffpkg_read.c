// SPDX-License-Identifier: GPL-3.0-or-later
// A MaxPack .ffpkg read through its maxpack.sums, as an .exfat is (test_exfat_read.c): the full verify, the
// original dump rebuilt from it with the replaced originals listed, and what describe and info say of it. An
// image of another tool cannot be verified, and is described as any UFS2 image. The .exfat ones say as before.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_describe.h"
#include "mp_ffpkg_fixture.h"
#include "mp_read_fixture.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/ffpkg_read"
#define SRC_A TMP "/srcA"          // MPT_BASIC's dump, with a dump tool's list and an old runtime of its own
#define SRC_LESS TMP "/basic_orig" // the same without those two: what the image keeps of it
#define IMG TMP "/a.ffpkg"
#define BAD TMP "/bad.ffpkg"       // IMG with a byte of volume 0's chunks flipped
#define XIMG TMP "/a.exfat"        // srcA packed --exfat
#define RUNTIME TMP "/libSceAmpr.sprx"   // the runtime mpt_read_image packs with
#define ERRS TMP "/stderr.txt"

static int g_ready;   // srcA was packed into IMG and BAD made from it
static mpt_sums_counts g_n;

static int ready(void) {
    if (!g_ready) MP_FAIL_("the image of srcA was not made");
    return g_ready;
}

MP_TEST(make_image) { g_ready = mpt_read_image(TMP, mpt_pack_ffpkg, IMG, BAD, 65536, &g_n); }

// Each stored file and each packed original checked; the two replaced originals skipped, said of the .ffpkg.
MP_TEST(verify_ok) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    char said[8192];
    MP_CHECK(mpt_verify_said(mp_verify_ffpkg, IMG, ERRS, &r, &e, said, sizeof said) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
    MP_CHECK_EQ_U64(r.files_ok, g_n.stored + g_n.packed);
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
    MP_CHECK_EQ_U64(r.files_ok + r.files_bad, g_n.stored + g_n.packed);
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
    MP_CHECK_EQ_U64(d.files, g_n.originals);
    MP_CHECK_EQ_U64(d.packed_files, g_n.packed);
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
MP_TEST(info) {
    if (!ready()) return;
    char buf[4096];
    int rc = -1;
    mpt_info_text(mp_ffpkg_info, IMG, buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "TEST00001");
    MP_CHECK_CONTAINS(buf, ".ffpkg:     ");
    MP_CHECK_CONTAINS(buf, "made by MaxPack");
    MP_CHECK(strstr(buf, "not made by MaxPack") == NULL);
    MP_CHECK(strstr(buf, ".exfat") == NULL);
    MP_CHECK_CONTAINS(buf, "ampr_emu.index");
    mpt_info_text(mp_ffpkg_info, FX "/basic.ffpkg", buf, sizeof buf, &rc);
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
    MP_CHECK(mpt_verify_said(mp_verify_exfat, XIMG, ERRS, &r, &e, said, sizeof said) == 0);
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
