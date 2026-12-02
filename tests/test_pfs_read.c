// SPDX-License-Identifier: GPL-3.0-or-later
// A MaxPack .ffpfs and .ffpfsc read through their maxpack.sums, as an .exfat and an .ffpkg are (test_exfat_read.c,
// test_ffpkg_read.c): the full verify, the original dump rebuilt with the replaced originals listed, and what
// describe and info say. A .ffpfsc keeps every file of the dump loose, so its full verify skips none and its
// original dump is the whole game. An image of another tool cannot be verified, and is described as any PFS image.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_describe.h"
#include "mp_pfs_fixture.h"
#include "mp_read_fixture.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/pfs_read"
#define SRC_A TMP "/srcA"          // MPT_BASIC's dump, with a dump tool's list and an old runtime of its own
#define SRC_LESS TMP "/basic_orig" // the same without those two: what the image keeps of it
#define IMG TMP "/a.ffpfs"
#define BAD TMP "/bad.ffpfs"       // IMG with a byte of volume 0's chunks flipped
#define ERRS TMP "/stderr.txt"
// MPT_BASIC's game without its one name that is not ASCII, which a PFS image cannot hold: a .ffpfsc holds every
// file of a game, so this is the game of the .ffpfsc cases
#define GAME FX "/pfsgame.exfat"
#define GAME_DIR TMP "/game"       // GAME's files, dated as there
#define CIMG TMP "/a.ffpfsc"       // GAME in a .ffpfsc

static int g_ready;    // srcA was packed into IMG and BAD made from it
static int g_cready;   // GAME was packed into CIMG and its files into GAME_DIR
static mpt_sums_counts g_n;

static int ready(void) {
    if (!g_ready) MP_FAIL_("the image of srcA was not made");
    return g_ready;
}

static int cready(void) {
    if (!g_cready) MP_FAIL_("the .ffpfsc of the game was not made");
    return g_cready;
}

MP_TEST(make_images) {
    g_ready = mpt_read_image(TMP, mpt_pack_ffpfs, IMG, BAD, 65536, &g_n);
    if (mpt_pack(GAME, TMP "/game.p5z", 1, NULL) != 0 || mpt_original_of(TMP "/game.p5z", GAME_DIR) != 0) return;
    mp_ffpfsc_pack_opts o = {2, 0, 0};
    mp_ffpfsc_pack_result r;
    memset(&r, 0, sizeof r);
    mp_err e = {{0}};
    if (mp_ffpfsc_pack(GAME, CIMG, &o, &r, &e) != 0) {
        MP_FAIL_("pack --ffpfsc: %s: %s", r.code ? r.code : "(no code)", e.msg);
        return;
    }
    g_cready = 1;
}

// Each stored file and each packed original checked; the two replaced originals skipped, said of the .ffpfs.
MP_TEST(ffpfs_verify_ok) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    char said[8192];
    MP_CHECK(mpt_verify_said(mp_verify_ffpfs, IMG, ERRS, &r, &e, said, sizeof said) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
    MP_CHECK_EQ_U64(r.files_ok, g_n.stored + g_n.packed);
    MP_CHECK(r.bytes_checked > 0);
    MP_CHECK_CONTAINS(said, "skipped: ampr_emu.index: not in the .ffpfs (only a .p5z keeps it)");
    MP_CHECK_CONTAINS(said, "skipped: fakelib/libSceAmpr.sprx: not in the .ffpfs (only a .p5z keeps it)");
    // the same with one thread
    mp_verify_result one;
    MP_CHECK(mp_verify_ffpfs(IMG, 1, 0, &one, &e) == 0);
    MP_CHECK(one.files_ok == r.files_ok && one.files_bad == 0 && one.files_skipped == 2);
}

// A byte flipped in volume 0's chunks: the volume (its SHA-256) and the packed file that chunk holds.
MP_TEST(ffpfs_packed_damage) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    MP_CHECK(mp_verify_ffpfs(BAD, 4, 0, &r, &e) == 0);
    MP_CHECK(r.files_bad >= 2);
    MP_CHECK_EQ_U64(r.files_ok + r.files_bad, g_n.stored + g_n.packed);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
}

// The dump back, each file checked and dated as it was, but the two only a .p5z keeps, which are listed; from
// damaged packs it stops.
MP_TEST(ffpfs_unpack_original) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_path_list ns;
    mpt_clear(TMP "/orig");
    MP_CHECK(mp_unpack_original_ffpfs(IMG, TMP "/orig", 4, 0, &ns, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(mpt_dirs_equal(TMP "/orig", SRC_LESS, NULL));
    MP_CHECK_EQ_U64(ns.n, 2);
    if (ns.n == 2) {
        MP_CHECK_STR(ns.v[0], "ampr_emu.index");
        MP_CHECK_STR(ns.v[1], "fakelib/libSceAmpr.sprx");
    }
    mp_path_list_free(&ns);
    mp_err bad = {{0}};
    mpt_clear(TMP "/bad_orig");
    MP_CHECK(mp_unpack_original_ffpfs(BAD, TMP "/bad_orig", 2, 0, &ns, &bad) == -1);
    MP_CHECK(bad.msg[0] != 0 && ns.n == 0);
    mpt_clear(TMP "/bad_orig");
    mpt_clear(TMP "/orig");
}

// The .ffpfsc keeps every original loose: its full verify is its quick one, nothing skipped.
MP_TEST(ffpfsc_verify_ok) {
    if (!cready()) return;
    mpt_sums_counts c;
    if (mpt_sums_counts_of(CIMG, &c) != 0) return;
    MP_CHECK_EQ_U64(c.packed + c.replaced, 0);
    mp_err e = {{0}};
    mp_verify_result r;
    char said[8192];
    MP_CHECK(mpt_verify_said(mp_verify_ffpfsc, CIMG, ERRS, &r, &e, said, sizeof said) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK_EQ_U64(r.files_skipped, 0);
    MP_CHECK_EQ_U64(r.files_ok, c.stored);
    MP_CHECK(c.stored > 200);
    MP_CHECK(strstr(said, "skipped") == NULL && strstr(said, "FAILED") == NULL);
}

// The whole game back, byte for byte and dated as it was; nothing a .p5z alone keeps.
MP_TEST(ffpfsc_unpack_original) {
    if (!cready()) return;
    mp_err e = {{0}};
    mp_path_list ns;
    mpt_clear(TMP "/corig");
    MP_CHECK(mp_unpack_original_ffpfsc(CIMG, TMP "/corig", 4, 0, &ns, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(mpt_dirs_equal(TMP "/corig", GAME_DIR, NULL));
    MP_CHECK_EQ_U64(ns.n, 0);
    mp_path_list_free(&ns);
    mpt_clear(TMP "/corig");
}

// A PFS image or container of another tool: nothing to check it against, nothing made.
MP_TEST(not_maxpack) {
    static const struct {
        const char *path;
        mpt_verify_fn verify;
        int (*unpack)(const char *, const char *, unsigned, int, mp_path_list *, mp_err *);
    } other[] = {{FX "/mkpfs_plain.ffpfs", mp_verify_ffpfs, mp_unpack_original_ffpfs},
                 {FX "/mkpfs_pfs.ffpfsc", mp_verify_ffpfsc, mp_unpack_original_ffpfsc}};
    for (size_t i = 0; i < 2; i++) {
        mp_err e = {{0}};
        mp_verify_result r;
        MP_CHECK(other[i].verify(other[i].path, 2, 0, &r, &e) == MP_VERIFY_NOT_MAXPACK);
        MP_CHECK_CONTAINS(e.msg, "cannot be verified: it was not made by MaxPack (it has no maxpack.sums)");
        mp_path_list ns;
        mp_err u = {{0}};
        mpt_clear(TMP "/none");
        MP_CHECK(other[i].unpack(other[i].path, TMP "/none", 2, 0, &ns, &u) == MP_VERIFY_NOT_MAXPACK);
        MP_CHECK(ns.n == 0 && mp_path_kind(TMP "/none") == 0);
    }
}

MP_TEST(describe) {
    if (!ready() || !cready()) return;
    mp_err e = {{0}};
    mp_describe d;
    MP_CHECK(mp_describe_path(IMG, &d, &e) == 0);
    MP_CHECK_STR(d.kind, "pfs");
    MP_CHECK_STR(d.inner, "");
    MP_CHECK_EQ_U64(d.maxpack_image, 1);
    MP_CHECK_STR(d.title_id, "TEST00001");
    MP_CHECK_EQ_U64(d.files, g_n.originals);
    MP_CHECK_EQ_U64(d.packed_files, g_n.packed);
    MP_CHECK_EQ_U64(d.not_stored, 2);
    MP_CHECK(mp_describe_path(CIMG, &d, &e) == 0);
    MP_CHECK_STR(d.kind, "pfsc");
    MP_CHECK_STR(d.inner, "pfs");
    MP_CHECK_EQ_U64(d.maxpack_image, 1);
    MP_CHECK_EQ_U64(d.not_stored, 0);
    MP_CHECK(mp_describe_path(FX "/mkpfs_pfs.ffpfsc", &d, &e) == 0);
    MP_CHECK_STR(d.kind, "pfsc");
    MP_CHECK_EQ_U64(d.maxpack_image, 0);
}

// The text of info, of each MaxPack image and of another tool's: the image's label as wide as "Title:".
MP_TEST(info) {
    if (!ready() || !cready()) return;
    char buf[4096];
    int rc = -1;
    mpt_info_text(mp_ffpfs_info, IMG, buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "TEST00001");
    MP_CHECK_CONTAINS(buf, "\n.ffpfs:     ");
    MP_CHECK_CONTAINS(buf, "made by MaxPack");
    MP_CHECK(strstr(buf, "not made by MaxPack") == NULL);
    MP_CHECK_CONTAINS(buf, "ampr_emu.index");
    mpt_info_text(mp_ffpfsc_info, CIMG, buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "\n.ffpfsc:    ");
    MP_CHECK_CONTAINS(buf, "made by MaxPack");
    MP_CHECK_CONTAINS(buf, "Packs:      none");
    MP_CHECK(strstr(buf, "not stored") == NULL);
    mpt_info_text(mp_ffpfsc_info, FX "/mkpfs_pfs.ffpfsc", buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "not made by MaxPack");
    MP_CHECK_CONTAINS(buf, "it cannot be verified");
}

int main(void) {
    MP_RUN(make_images);
    MP_RUN(ffpfs_verify_ok);
    MP_RUN(ffpfs_packed_damage);
    MP_RUN(ffpfs_unpack_original);
    MP_RUN(ffpfsc_verify_ok);
    MP_RUN(ffpfsc_unpack_original);
    MP_RUN(not_maxpack);
    MP_RUN(describe);
    MP_RUN(info);
    mpt_clear(TMP);
    MP_TEST_MAIN_END();
}
