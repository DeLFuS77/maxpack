// SPDX-License-Identifier: GPL-3.0-or-later
// Conversions into and out of an .ffpfs with nothing compressed again: a .p5z into an .ffpfs (mp_unpack_to into
// mp_pack_out_ffpfs), and a MaxPack .exfat, .ffpkg or .ffpfs into another of these kinds (mp_maximg_copy), each
// stored file checked against maxpack.sums on the way; a damaged .ffpfs refused with nothing left, and a MaxPack
// .ffpfsc packed from the original files it holds, never copied.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_convert_fixture.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/ffpfs_convert"
// basic.exfat's game without its name that is not ASCII: a PFS image MaxPack writes holds ASCII names only
#define GAME FX "/pfsgame.exfat"
#define LIMIT MP_ZPK_VOLUME_LIMIT
#define SMALL 262208
#define V1 TMP "/v1.p5z"       // GAME packed with volumes of SMALL bytes
#define X1 TMP "/x1.exfat"     // GAME packed into an .exfat with volumes of SMALL bytes

static int need_v1(void) {
    if (mp_path_kind(V1) == 1) return 0;
    return mpt_pack_vol(GAME, V1, 1, NULL, SMALL);
}

// X1, made once: a MaxPack .exfat of GAME with several volumes.
static int need_x1(void) {
    if (mp_path_kind(X1) == 1) return 0;
    mpt_xpack k = mpt_pack_exfat(GAME, X1, NULL, SMALL, NULL, 0);
    if (k.rc != 0) MP_FAIL_("the .exfat: %s", k.e.msg);
    return k.rc == 0 ? 0 : -1;
}

// A .p5z as packed: each volume of the .ffpfs is the .p5z's, its files are those of unpack --folder.
MP_TEST(p5z_packs_identical) {
    if (need_v1() != 0) return;
    mpt_cv_p5z_packs_identical(V1, TMP "/v1.ffpfs", TMP "/v1_folder");
}

// With a runtime: that file at fakelib/libSceAmpr.sprx and its row in ampr_emu.index, the dump's own runtime
// marked replaced, and a .p5z's runtime replaced by another.
MP_TEST(p5z_with_runtime) {
    if (need_v1() != 0) return;
    mpt_cv_p5z_with_runtime(GAME, V1, TMP, ".ffpfs");
}

// A MaxPack .exfat with several volumes through every other kind and back: .exfat, .ffpfs, .ffpkg, .ffpfs, .exfat.
// All five have the same maxpack.sums, byte for byte, and the same bytes in every file it lists; every copy
// verifies.
MP_TEST(round_trip) {
    if (need_x1() != 0) return;
    static const char *const chain[] = {X1, TMP "/a.ffpfs", TMP "/b.ffpkg", TMP "/c.ffpfs", TMP "/d.exfat"};
    static const int kinds[] = {MP_MAXIMG_EXFAT, MP_MAXIMG_FFPFS, MP_MAXIMG_FFPKG, MP_MAXIMG_FFPFS, MP_MAXIMG_EXFAT};
    size_t n = sizeof chain / sizeof *chain;
    mp_sums s;
    if (!mpt_cv_read_sums(X1, &s)) return;
    uint64_t stored = 0;
    size_t vols = 0;
    for (size_t i = 0; i < s.nstored; i++) {
        vols += s.stored[i].kind == MP_SUMS_VOLUME;
        stored += s.stored[i].size;
    }
    MP_CHECK(vols >= 2);
    for (size_t k = 1; k < n; k++) {
        mpt_cv_copied c = mpt_cv_copy(chain[k - 1], chain[k]);
        char what[64];
        snprintf(what, sizeof what, "copy %zu of the round trip", k);
        if (!mpt_cv_copy_ok(&c, what)) break;
        MP_CHECK_EQ_U64(c.r.bytes, stored);
        MP_CHECK_EQ_U64(mp_maximg_has_sums(chain[k]), kinds[k]);
        MP_CHECK(mpt_cv_same_sums(X1, chain[k]));
        MP_CHECK(mpt_cv_same_stored(X1, chain[k], &s));
        MP_CHECK(mpt_cv_quick_ok(chain[k]));
        MP_CHECK(mpt_idx3_matches_image(chain[k]));
    }
    mp_sums_free(&s);
    for (size_t k = 1; k < n; k++) mpt_clear(chain[k]);
}

// Two copies of the same image into an .ffpfs give the same bytes.
MP_TEST(copy_deterministic) {
    if (need_x1() != 0) return;
    mpt_cv_copy_deterministic(X1, TMP "/a.ffpfs", TMP "/b.ffpfs");
}

// A MaxPack .ffpfs with a byte of data/three.bin flipped: the copy stops with that file's name and leaves nothing.
MP_TEST(copy_damaged_source) {
    const char *bad = TMP "/damaged.ffpfs";
    mpt_clear(bad);
    mpt_parent_dirs(bad);
    if (mpt_ffpfs_tiny(bad, NULL, 0) != 0) {
        MP_FAIL_("the tiny .ffpfs could not be written");
        return;
    }
    uint64_t off = mpt_ffpfs_file_at(bad, "data/three.bin", 5);
    if (!off) return;
    mpt_cv_flip(bad, off);
    mpt_cv_copy_damaged(bad, TMP "/damaged.exfat");
    mpt_clear(bad);
}

// A MaxPack .ffpfsc is never copied (D13): packed into an .ffpfs by mp_pack_run, the .ffpfs's maxpack.sums lists
// the dump's files, not the .ffpfsc's own maxpack.sums.
MP_TEST(ffpfsc_is_compressed) {
    const char *c = TMP "/g.ffpfsc", *f = TMP "/g.ffpfs";
    mpt_clear(c);
    mpt_parent_dirs(c);
    mp_ffpfsc_pack_opts fo = {4, 0, 0};
    mp_ffpfsc_pack_result fr;
    mp_err e = {{0}};
    if (mp_ffpfsc_pack(GAME, c, &fo, &fr, &e) != 0) {
        MP_FAIL_("the .ffpfsc: %s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(mp_maximg_has_sums(c), MP_MAXIMG_FFPFSC);
    mpt_xpack k = mpt_pack_ffpfs(c, f, NULL, LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("the .ffpfsc into an .ffpfs: %s", k.e.msg);
        mpt_clear(c);
        return;
    }
    MP_CHECK(k.r.packed_files > 0);
    mp_source *dump = mpt_cv_open_src(GAME);
    mp_sums s;
    if (dump && mpt_cv_read_sums(f, &s)) {
        MP_CHECK_EQ_U64(s.man.n, mp_source_count(dump));
        for (size_t i = 0; i < s.man.n; i++)
            if (mp_source_find(dump, s.man.v[i].path) < 0) MP_FAIL_("%s is not the dump's", s.man.v[i].path);
        mp_sums_free(&s);
    }
    mp_source_close(dump);
    MP_CHECK(mpt_cv_quick_ok(f));
    mpt_clear(c);
    mpt_clear(f);
}

int main(void) {
    mpt_clear(TMP);
    MP_RUN(p5z_packs_identical);
    MP_RUN(p5z_with_runtime);
    MP_RUN(round_trip);
    MP_RUN(copy_deterministic);
    MP_RUN(copy_damaged_source);
    MP_RUN(ffpfsc_is_compressed);
    mpt_clear(TMP);
    MP_TEST_MAIN_END();
}
