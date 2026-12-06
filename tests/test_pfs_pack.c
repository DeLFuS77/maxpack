// SPDX-License-Identifier: GPL-3.0-or-later
// pack into an .ffpfs (mp_pack_run into mp_pack_out_ffpfs) and into an .ffpfsc (mp_ffpfsc_pack): the same files and
// maxpack.sums as an .exfat of the same pack, the same bytes with any number of threads, several volumes, the DLC; a
// .ffpfsc holding the dump's original files from a dump, a .p5z or a MaxPack image, and refused from one that cannot
// give them whole or does not match its maxpack.sums; what both refuse before writing; and both packed again.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_import.h"
#include "mp_p5z.h"
#include "mp_pfs_fixture.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/pfs_pack"
#define RUNTIME TMP "/libSceAmpr.sprx"
#define LIMIT MP_ZPK_VOLUME_LIMIT
// MPT_BASIC's game without its one name that is not ASCII, which a PFS image cannot hold: a .ffpfsc holds every
// file of a game, so this is the dump of the .ffpfsc cases
#define GAME FX "/pfsgame.exfat"

static mp_source *open_or_fail(const char *path) {
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return s;
}

static int packed_ok(const mpt_xpack *k, const char *what) {
    if (k->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, k->rc, k->code ? k->code : "(none)", k->e.msg);
    return k->rc == 0;
}

// What mp_ffpfsc_pack gave.
typedef struct {
    int rc;
    mp_ffpfsc_pack_result r;
    mp_err e;
} cpack;

// src into the .ffpfsc dst (removed first) with that many threads.
static cpack ffpfsc_of(const char *src, const char *dst, unsigned threads) {
    cpack k;
    memset(&k, 0, sizeof k);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_ffpfsc_pack_opts o = {threads, 0, 0};
    k.rc = mp_ffpfsc_pack(src, dst, &o, &k.r, &k.e);
    return k;
}

static int cpacked_ok(const cpack *k, const char *what) {
    if (k->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, k->rc, k->r.code ? k->r.code : "(none)", k->e.msg);
    return k->rc == 0;
}

// Every file of a is in b with its size and SHA-256 (and its date, when dated), and b has no other but maxpack.sums
// when b_sums: the number of a's files.
static size_t same_files(mp_source *a, mp_source *b, int dated, int b_sums) {
    MP_CHECK_EQ_U64(mp_source_count(a) + (b_sums ? 1 : 0), mp_source_count(b));
    for (size_t i = 0; i < mp_source_count(a); i++) {
        const mp_entry *en = mp_source_entry(a, i);
        long at = mp_source_find(b, en->path);
        uint8_t x[32], y[32];
        if (at < 0 || mp_source_entry(b, (size_t)at)->size != en->size || mpt_source_sha(a, i, 0, x) != 0 ||
            mpt_source_sha(b, (size_t)at, 0, y) != 0 || memcmp(x, y, 32) != 0 ||
            (dated && mp_source_entry(b, (size_t)at)->mtime != en->mtime))
            MP_FAIL_("%s is not in the second as it is in the first", en->path);
    }
    if (b_sums) MP_CHECK(mp_source_find(b, MP_EXFAT_SUMS) >= 0);
    return mp_source_count(a);
}

// The .ffpfsc at path holds exactly the files of GAME, byte for byte and dated as there, and its maxpack.sums.
static void holds_the_dump(const char *path) {
    mp_source *d = open_or_fail(GAME), *c = open_or_fail(path);
    if (d && c) {
        MP_CHECK_STR(mp_source_kind_name(c), "pfsc");
        MP_CHECK_STR(mp_source_inner_name(c), "pfs");
        MP_CHECK(same_files(d, c, 1, 1) > 200);
    }
    mp_source_close(d);
    mp_source_close(c);
}

// 1 when files a and b have the same bytes.
static int same_bytes(const char *a, const char *b) {
    size_t na = 0, nb = 0;
    uint8_t *x = mpt_slurp(a, &na), *y = mpt_slurp(b, &nb);
    int same = x && y && na > 0 && na == nb && memcmp(x, y, na) == 0;
    free(x);
    free(y);
    return same;
}

// 1 when the .p5z's manifest has a record of that path.
static int manifest_has(const char *p5z, const char *path) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(p5z, &p, &e) != 0) {
        MP_FAIL_("%s: %s", p5z, e.msg);
        return 0;
    }
    const mp_pack_manifest *m = mp_p5z_manifest(p);
    int has = 0;
    for (size_t i = 0; i < m->n; i++) has |= !strcmp(m->v[i].path, path);
    mp_p5z_close(p);
    return has;
}

// MPT_BASIC with a runtime into an .exfat and into an .ffpfs: the same stored files, sizes and SHA-256, and the
// same maxpack.sums byte for byte.
MP_TEST(same_files_as_exfat) {
    mpt_put_text(RUNTIME, "AMPRZPK1 test runtime");
    mpt_xpack x = mpt_pack_exfat(MPT_BASIC, TMP "/basic.exfat", RUNTIME, LIMIT, NULL, 0);
    mpt_xpack k = mpt_pack_ffpfs(MPT_BASIC, TMP "/basic.ffpfs", RUNTIME, LIMIT, NULL, 0);
    if (!packed_ok(&x, "basic .exfat") || !packed_ok(&k, "basic .ffpfs")) return;
    MP_CHECK(k.code == NULL);
    MP_CHECK_EQ_U64(k.r.volumes, x.r.volumes);
    mp_source *a = open_or_fail(TMP "/basic.exfat"), *b = open_or_fail(TMP "/basic.ffpfs");
    if (a && b) {
        MP_CHECK(mp_source_kind_of(b) == MP_SRC_PFS);
        MP_CHECK_STR(mp_source_kind_name(b), "pfs");
        // eboot.bin, sce_sys/param.json, empty.txt, the runtime, both indexes, the volume and maxpack.sums
        MP_CHECK_EQ_U64(same_files(a, b, 0, 0), 8);
        MP_CHECK(mp_source_find(b, "fakelib/libSceAmpr.sprx") >= 0);
        size_t na = 0, nb = 0;
        uint8_t *sa = mpt_source_whole(a, MP_EXFAT_SUMS, &na), *sb = mpt_source_whole(b, MP_EXFAT_SUMS, &nb);
        MP_CHECK(sa && sb && na > 0 && na == nb && memcmp(sa, sb, na) == 0);
        free(sa);
        free(sb);
    }
    mp_source_close(a);
    mp_source_close(b);
    MP_CHECK(mpt_idx3_matches_image(TMP "/basic.ffpfs"));
    mpt_clear(TMP "/basic.exfat");
    mpt_clear(TMP "/basic.ffpfs");
}

// --threads 4 and --threads 1 give the same bytes, for an .ffpfs and for an .ffpfsc.
MP_TEST(deterministic) {
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.progress = 0;
    o.threads = 4;
    mpt_xpack a = mpt_pack_ffpfs_with(MPT_BASIC, TMP "/t4.ffpfs", &o);
    o.threads = 1;
    mpt_xpack b = mpt_pack_ffpfs_with(MPT_BASIC, TMP "/t1.ffpfs", &o);
    if (packed_ok(&a, "4 threads") && packed_ok(&b, "1 thread"))
        MP_CHECK(same_bytes(TMP "/t4.ffpfs", TMP "/t1.ffpfs"));
    cpack c = ffpfsc_of(GAME, TMP "/t4.ffpfsc", 4), d = ffpfsc_of(GAME, TMP "/t1.ffpfsc", 1);
    if (cpacked_ok(&c, ".ffpfsc, 4 threads") && cpacked_ok(&d, ".ffpfsc, 1 thread"))
        MP_CHECK(same_bytes(TMP "/t4.ffpfsc", TMP "/t1.ffpfsc"));
    mpt_clear(TMP "/t4.ffpfs");
    mpt_clear(TMP "/t1.ffpfs");
    mpt_clear(TMP "/t4.ffpfsc");
    mpt_clear(TMP "/t1.ffpfsc");
}

// Volumes of 262208 bytes: at least 3, and the image verifies.
MP_TEST(multi_volume) {
    mpt_xpack k = mpt_pack_ffpfs(MPT_BASIC, TMP "/multi.ffpfs", NULL, 262208, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    MP_CHECK(k.r.volumes >= 3);
    mp_qv_report rep;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpfs_verify_quick(TMP "/multi.ffpfs", NULL, NULL, &rep, &e) == MP_QV_CHECKED);
    MP_CHECK(rep.ok);
    MP_CHECK_EQ_U64(rep.volumes, k.r.volumes);
    mp_qv_report_free(&rep);
    MP_CHECK(mpt_idx3_matches_image(TMP "/multi.ffpfs"));
    mpt_clear(TMP "/multi.ffpfs");
}

// The mini game with a DLC with data (its package) and a license (its folder): addcont0/ and dlc_emu.ini as in
// the .exfat made with the same DLC.
MP_TEST(with_dlc) {
    const char *dlc[] = {FX "/dlc_data.pkg", FX "/dlc_license"};
    mpt_xpack x = mpt_pack_exfat(FX "/mini", TMP "/dlc.exfat", NULL, LIMIT, dlc, 2);
    mpt_xpack k = mpt_pack_ffpfs(FX "/mini", TMP "/dlc.ffpfs", NULL, LIMIT, dlc, 2);
    if (!packed_ok(&x, "mini with its DLC, .exfat") || !packed_ok(&k, "mini with its DLC, .ffpfs")) return;
    MP_CHECK_EQ_U64(k.r.dlc_data, 1);
    MP_CHECK_EQ_U64(k.r.dlc_license, 1);
    mp_source *a = open_or_fail(TMP "/dlc.exfat"), *b = open_or_fail(TMP "/dlc.ffpfs");
    if (a && b) {
        size_t dlc_files = 0;
        for (size_t i = 0; i < mp_source_count(a); i++) {
            const char *p = mp_source_entry(a, i)->path;
            if (strncmp(p, "addcont0/", 9) != 0 && strcmp(p, "dlc_emu.ini") != 0) continue;
            dlc_files++;
            long at = mp_source_find(b, p);
            uint8_t s1[32], s2[32];
            if (at < 0 || mpt_source_sha(a, i, 0, s1) != 0 || mpt_source_sha(b, (size_t)at, 0, s2) != 0 ||
                memcmp(s1, s2, 32) != 0)
                MP_FAIL_("%s is not in the .ffpfs as it is in the .exfat", p);
        }
        MP_CHECK(dlc_files >= 3);
        MP_CHECK(mp_source_find(b, "dlc_emu.ini") >= 0);
        MP_CHECK(mp_source_find(b, "addcont0/sce_sys/param.json") >= 0);
    }
    mp_source_close(a);
    mp_source_close(b);
    MP_CHECK(mpt_idx3_matches_image(TMP "/dlc.ffpfs"));
    mpt_clear(TMP "/dlc.exfat");
    mpt_clear(TMP "/dlc.ffpfs");
}

// The dump (GAME) into an .ffpfsc: its files are exactly the dump's and maxpack.sums, byte for byte and dated as in
// the dump; maxpack.sums says level 0, a zero archive_id and every original loose.
MP_TEST(ffpfsc_originals) {
    cpack k = ffpfsc_of(GAME, TMP "/orig.ffpfsc", 4);
    if (!cpacked_ok(&k, "basic")) return;
    MP_CHECK(k.r.code == NULL);
    MP_CHECK_STR(k.r.title_id, "TEST00001");
    uint64_t size = 0;
    MP_CHECK(mp_stat(TMP "/orig.ffpfsc", &size, NULL) == 0 && size == k.r.output_size);
    holds_the_dump(TMP "/orig.ffpfsc");
    mp_source *d = open_or_fail(GAME), *c = open_or_fail(TMP "/orig.ffpfsc");
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    mp_err e = {{0}};
    if (d && c && mp_sums_read(c, &sums, &e) == 0) {
        static const uint8_t zero[16];
        MP_CHECK_EQ_U64(k.r.files, mp_source_count(d));
        MP_CHECK_EQ_U64(sums.man.n, mp_source_count(d));
        MP_CHECK_EQ_U64(sums.man.level, 0);
        MP_CHECK(memcmp(sums.man.archive_id, zero, 16) == 0);
        MP_CHECK_STR(sums.man.title_id, "TEST00001");
        uint64_t bytes = 0;
        for (size_t i = 0; i < sums.man.n; i++) {
            MP_CHECK_EQ_U64(sums.man.v[i].flags, 0);
            bytes += sums.man.v[i].size;
        }
        MP_CHECK_EQ_U64(k.r.bytes, bytes);
        MP_CHECK_EQ_U64(sums.nstored, mp_source_count(d));
    } else if (d && c) {
        MP_FAIL_("its maxpack.sums: %s", e.msg);
    }
    mp_sums_free(&sums);
    mp_source_close(d);
    mp_source_close(c);
    mpt_clear(TMP "/orig.ffpfsc");
}

// The dump into a .p5z, then that into an .ffpfsc: the same bytes as from the dump.
MP_TEST(ffpfsc_from_p5z) {
    if (mpt_pack(GAME, TMP "/fp.p5z", 1, NULL) != 0) return;
    cpack a = ffpfsc_of(GAME, TMP "/fd.ffpfsc", 4), b = ffpfsc_of(TMP "/fp.p5z", TMP "/fp.ffpfsc", 4);
    if (cpacked_ok(&a, "the dump") && cpacked_ok(&b, "its .p5z")) {
        holds_the_dump(TMP "/fp.ffpfsc");
        MP_CHECK(same_bytes(TMP "/fd.ffpfsc", TMP "/fp.ffpfsc"));
        MP_CHECK_STR(b.r.title_id, "TEST00001");
    }
    mpt_clear(TMP "/fp.p5z");
    mpt_clear(TMP "/fd.ffpfsc");
    mpt_clear(TMP "/fp.ffpfsc");
}

// The .ffpfs of the dump (its files in packs) into an .ffpfsc: the dump's files, as from the dump.
MP_TEST(ffpfsc_from_maxpack_image) {
    mpt_xpack k = mpt_pack_ffpfs(GAME, TMP "/mi.ffpfs", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic .ffpfs")) return;
    MP_CHECK(k.r.packed_files > 0);
    cpack a = ffpfsc_of(GAME, TMP "/md.ffpfsc", 4), b = ffpfsc_of(TMP "/mi.ffpfs", TMP "/mi.ffpfsc", 4);
    if (cpacked_ok(&a, "the dump") && cpacked_ok(&b, "its .ffpfs")) {
        holds_the_dump(TMP "/mi.ffpfsc");
        MP_CHECK(same_bytes(TMP "/md.ffpfsc", TMP "/mi.ffpfsc"));
    }
    mpt_clear(TMP "/mi.ffpfs");
    mpt_clear(TMP "/md.ffpfsc");
    mpt_clear(TMP "/mi.ffpfsc");
}

// A dump with a dump tool's list and an old runtime of its own, packed into an .exfat with a runtime: the image
// replaced both (only a .p5z keeps them), so it cannot give the dump whole.
MP_TEST(ffpfsc_not_whole) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mpt_pack(GAME, TMP "/nw.p5z", 1, NULL) != 0) return;
    mpt_clear(TMP "/srcA");
    if (mp_p5z_open(TMP "/nw.p5z", &p, &e) != 0 || mp_unpack_original(p, TMP "/srcA", 2, 0, &e) != 0) {
        MP_FAIL_("the dump of the .p5z: %s", e.msg);
        mp_p5z_close(p);
        return;
    }
    mp_p5z_close(p);
    mpt_put_text(TMP "/srcA/ampr_emu.index", "dump tool list");
    mpt_put_text(TMP "/srcA/fakelib/libSceAmpr.sprx", "old runtime");
    mpt_put_text(RUNTIME, "AMPRZPK1 test runtime");
    mpt_xpack x = mpt_pack_exfat(TMP "/srcA", TMP "/nw.exfat", RUNTIME, LIMIT, NULL, 0);
    if (packed_ok(&x, "srcA .exfat")) {
        cpack k = ffpfsc_of(TMP "/nw.exfat", TMP "/nw.ffpfsc", 4);
        MP_CHECK(k.rc == -1);
        MP_CHECK_STR(k.r.code, "not_whole");
        MP_CHECK_CONTAINS(k.e.msg, "its original dump cannot be made whole: 2 files of it are only in a .p5z");
        MP_CHECK_EQ_U64(mp_path_kind(TMP "/nw.ffpfsc"), 0);
    }
    mpt_clear(TMP "/nw.p5z");
    mpt_clear(TMP "/srcA");
    mpt_clear(TMP "/nw.exfat");
}

// A dump with a runtime of its own (and no list), packed into an .exfat without one: the image keeps that runtime as
// its own and does not give it back as an original, so it cannot give the dump whole, and says so.
MP_TEST(ffpfsc_runtime_not_kept) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mpt_pack(GAME, TMP "/rk.p5z", 1, NULL) != 0) return;
    mpt_clear(TMP "/srcB");
    if (mp_p5z_open(TMP "/rk.p5z", &p, &e) != 0 || mp_unpack_original(p, TMP "/srcB", 2, 0, &e) != 0) {
        MP_FAIL_("the dump of the .p5z: %s", e.msg);
        mp_p5z_close(p);
        return;
    }
    mp_p5z_close(p);
    mpt_put_text(TMP "/srcB/fakelib/libSceAmpr.sprx", "old runtime");
    mpt_xpack x = mpt_pack_exfat(TMP "/srcB", TMP "/rk.exfat", NULL, LIMIT, NULL, 0);
    if (packed_ok(&x, "srcB .exfat")) {
        cpack k = ffpfsc_of(TMP "/rk.exfat", TMP "/rk.ffpfsc", 4);
        MP_CHECK(k.rc == -1);
        MP_CHECK_STR(k.r.code, "bad_input");
        MP_CHECK_CONTAINS(k.e.msg,
                          "the source image does not keep fakelib/libSceAmpr.sprx, a file of its original dump, whole");
        MP_CHECK_EQ_U64(mp_path_kind(TMP "/rk.ffpfsc"), 0);
    }
    mpt_clear(TMP "/rk.p5z");
    mpt_clear(TMP "/srcB");
    mpt_clear(TMP "/rk.exfat");
}

// The .ffpfs of the dump with a byte of eboot.bin (a loose file) flipped: refused before anything is written.
MP_TEST(ffpfsc_damaged_source) {
    mpt_xpack k = mpt_pack_ffpfs(GAME, TMP "/dm.ffpfs", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic .ffpfs")) return;
    mp_source *d = open_or_fail(GAME);
    size_t ne = 0, n = 0;
    uint8_t *eboot = d ? mpt_source_whole(d, "eboot.bin", &ne) : NULL;
    uint8_t *img = mpt_slurp(TMP "/dm.ffpfs", &n);
    size_t at = n;
    for (size_t i = 0; eboot && img && ne >= 64 && i + ne <= n && at == n; i += 65536)   // files start on blocks
        if (!memcmp(img + i, eboot, ne)) at = i;
    if (at == n) {
        MP_FAIL_("eboot.bin is not in the .ffpfs");
    } else {
        img[at + 100] ^= 0x5A;
        mpt_put(TMP "/dm_bad.ffpfs", img, n);
        cpack c = ffpfsc_of(TMP "/dm_bad.ffpfs", TMP "/dm.ffpfsc", 4);
        MP_CHECK(c.rc == -1);
        MP_CHECK_STR(c.r.code, "bad_input");
        MP_CHECK_CONTAINS(c.e.msg, "the source image does not match its maxpack.sums: eboot.bin: verify it");
        MP_CHECK_EQ_U64(mp_path_kind(TMP "/dm.ffpfsc"), 0);
    }
    free(eboot);
    free(img);
    mp_source_close(d);
    mpt_clear(TMP "/dm.ffpfs");
    mpt_clear(TMP "/dm_bad.ffpfs");
}

// What both refuse before writing anything: a tree that is not a game, and the names a PFS image cannot hold, all
// of them at once (one not ASCII, the later of two that clash but for case, a DEL).
MP_TEST(refusals) {
    mpt_xpack k = mpt_pack_ffpfs(FX "/dlc_data", TMP "/no_game.ffpfs", NULL, LIMIT, NULL, 0);
    MP_CHECK(k.rc == -1);
    MP_CHECK_STR(k.code, "not_a_game");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/no_game.ffpfs"), 0);
    cpack c = ffpfsc_of(FX "/dlc_data", TMP "/no_game.ffpfsc", 4);
    MP_CHECK(c.rc == -1);
    MP_CHECK_STR(c.r.code, "not_a_game");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/no_game.ffpfsc"), 0);

    const char *const said[] = {"3 names a PFS image cannot hold: ", "Dir/a.bin", "caf\xC3\xA9.bin", "y\x7F.bin"};
    k = mpt_pack_ffpfs(FX "/pfsnames.exfat", TMP "/bad.ffpfs", NULL, LIMIT, NULL, 0);
    MP_CHECK(k.rc == -1);
    MP_CHECK_STR(k.code, "bad_names");
    MP_CHECK(strncmp(k.e.msg, said[0], strlen(said[0])) == 0);
    for (size_t i = 1; i < 4; i++) MP_CHECK_CONTAINS(k.e.msg, said[i]);
    MP_CHECK(strstr(k.e.msg, "Dir/A.bin") == NULL);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/bad.ffpfs"), 0);
    c = ffpfsc_of(FX "/pfsnames.exfat", TMP "/bad.ffpfsc", 4);
    MP_CHECK(c.rc == -1);
    MP_CHECK_STR(c.r.code, "bad_names");
    MP_CHECK(strncmp(c.e.msg, said[0], strlen(said[0])) == 0);
    for (size_t i = 1; i < 4; i++) MP_CHECK_CONTAINS(c.e.msg, said[i]);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/bad.ffpfsc"), 0);
}

// An .ffpfs (its packs kept) and an .ffpfsc packed again into a .p5z as dumps: their maxpack.sums left out.
MP_TEST(repack_image) {
    mpt_xpack k = mpt_pack_ffpfs(MPT_BASIC, TMP "/again.ffpfs", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.keep_packs = 1;
    mpt_clear(TMP "/again.p5z");
    mp_pack_out out;
    mp_pack_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_pack_out_p5z_ex(TMP "/again.p5z", o.threads, 0, &out, &e) == 0);
    int rc = mp_pack_run(TMP "/again.ffpfs", &out, &o, &r, &e);
    out.destroy(out.ctx);
    if (rc != 0) {
        MP_FAIL_("the .ffpfs into a .p5z: %s", e.msg);
    } else {
        MP_CHECK_EQ_U64(r.kept_packs, 1);
        MP_CHECK(!manifest_has(TMP "/again.p5z", MP_EXFAT_SUMS));
        MP_CHECK(manifest_has(TMP "/again.p5z", "eboot.bin"));
    }
    mpt_clear(TMP "/again.ffpfs");
    mpt_clear(TMP "/again.p5z");

    cpack c = ffpfsc_of(GAME, TMP "/again.ffpfsc", 4);
    if (!cpacked_ok(&c, "basic .ffpfsc")) return;
    MP_CHECK(mpt_pack(TMP "/again.ffpfsc", TMP "/againc.p5z", 1, NULL) == 0);
    MP_CHECK(!manifest_has(TMP "/againc.p5z", MP_EXFAT_SUMS));
    MP_CHECK(manifest_has(TMP "/againc.p5z", "eboot.bin"));
    mpt_clear(TMP "/again.ffpfsc");
    mpt_clear(TMP "/againc.p5z");
}

int main(void) {
    mpt_clear(TMP);
    MP_RUN(same_files_as_exfat);
    MP_RUN(deterministic);
    MP_RUN(multi_volume);
    MP_RUN(with_dlc);
    MP_RUN(ffpfsc_originals);
    MP_RUN(ffpfsc_from_p5z);
    MP_RUN(ffpfsc_from_maxpack_image);
    MP_RUN(ffpfsc_not_whole);
    MP_RUN(ffpfsc_runtime_not_kept);
    MP_RUN(ffpfsc_damaged_source);
    MP_RUN(refusals);
    MP_RUN(repack_image);
    MP_TEST_MAIN_END();
}
