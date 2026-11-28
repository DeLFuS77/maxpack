// SPDX-License-Identifier: GPL-3.0-or-later
// pack into an .exfat image (mp_pack_run into mp_pack_out_exfat): the files of the folder pack, the same bytes
// with any number of threads, the .p5z's manifest in maxpack.sums, several volumes within their bound, the DLC,
// what it refuses before writing, and an image packed again.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat_fixture.h"
#include "mp_idx3.h"
#include "mp_import.h"
#include "mp_p5z.h"
#include "mp_rules.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/exfat_pack"
#define RUNTIME TMP "/libSceAmpr.sprx"
#define LIMIT MP_ZPK_VOLUME_LIMIT

static mp_source *open_or_fail(const char *path) {
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return s;
}

static void sha_of_file(const char *path, uint8_t out[32]) {
    size_t n = 0;
    uint8_t *b = mpt_slurp(path, &n);
    mpt_xf_sha(b, n, out);
    free(b);
}

static int packed_ok(const mpt_xpack *k, const char *what) {
    if (k->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, k->rc, k->code ? k->code : "(none)", k->e.msg);
    return k->rc == 0;
}

// Every file of the folder is in the image with its size and SHA-256 (only those under prefix, or named
// also, when prefix is not NULL); the number of them.
static size_t same_as_folder(const char *dir, mp_source *img, const char *prefix, const char *also) {
    mpt_list l = mpt_list_dir(dir);
    size_t seen = 0;
    for (size_t i = 0; i < l.n; i++) {
        if (prefix && strncmp(l.v[i], prefix, strlen(prefix)) != 0 && strcmp(l.v[i], also)) continue;
        seen++;
        char path[2048];
        snprintf(path, sizeof path, "%s/%s", dir, l.v[i]);
        long at = mp_source_find(img, l.v[i]);
        uint8_t want[32], got[32];
        sha_of_file(path, want);
        if (at < 0 || mp_source_entry(img, (size_t)at)->size != l.size[i] ||
            mpt_source_sha(img, (size_t)at, 0, got) != 0 || memcmp(want, got, 32) != 0)
            MP_FAIL_("%s is not in the image as it is in the folder", l.v[i]);
    }
    mpt_list_free(&l);
    return seen;
}

// MPT_BASIC with a runtime: the image holds every file of the folder pack, each with its size and SHA-256, and
// maxpack.sums.
MP_TEST(same_files_as_folder) {
    mpt_put_text(RUNTIME, "AMPRZPK1 test runtime");
    MP_CHECK(mpt_pack(MPT_BASIC, TMP "/folder", 0, RUNTIME) == 0);
    mpt_xpack k = mpt_pack_exfat(MPT_BASIC, TMP "/folder.exfat", RUNTIME, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    MP_CHECK(k.code == NULL);
    mp_source *img = open_or_fail(TMP "/folder.exfat");
    if (!img) return;
    // eboot.bin, sce_sys/param.json, empty.txt, the runtime, both indexes and the volume
    size_t files = same_as_folder(TMP "/folder", img, NULL, NULL);
    MP_CHECK_EQ_U64(files, 7);
    MP_CHECK_EQ_U64(mp_source_count(img), files + 1);
    MP_CHECK(mp_source_find(img, MP_EXFAT_SUMS) >= 0);
    MP_CHECK(mp_source_find(img, "fakelib/libSceAmpr.sprx") >= 0);
    MP_CHECK(mp_source_find(img, "ampr_zstd-000.pak") >= 0);
    mp_source_close(img);
    MP_CHECK(mpt_idx3_matches_image(TMP "/folder.exfat"));
    mpt_clear(TMP "/folder");
    mpt_clear(TMP "/folder.exfat");
}

// --threads 4 and --threads 1 give the same bytes.
MP_TEST(deterministic) {
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.progress = 0;
    o.threads = 4;
    mpt_xpack a = mpt_pack_exfat_with(MPT_BASIC, TMP "/t4.exfat", &o);
    o.threads = 1;
    mpt_xpack b = mpt_pack_exfat_with(MPT_BASIC, TMP "/t1.exfat", &o);
    if (!packed_ok(&a, "4 threads") || !packed_ok(&b, "1 thread")) return;
    size_t na = 0, nb = 0;
    uint8_t *x = mpt_slurp(TMP "/t4.exfat", &na), *y = mpt_slurp(TMP "/t1.exfat", &nb);
    MP_CHECK(x && y && na > 0 && na == nb && memcmp(x, y, na) == 0);
    free(x);
    free(y);
    mpt_clear(TMP "/t4.exfat");
    mpt_clear(TMP "/t1.exfat");
}

// The image's original list is the .p5z's manifest of the same pack; its stored list, the image's files.
MP_TEST(sums_match_p5z) {
    MP_CHECK(mpt_pack(MPT_BASIC, TMP "/sums.p5z", 1, NULL) == 0);
    mpt_xpack k = mpt_pack_exfat(MPT_BASIC, TMP "/sums.exfat", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    mp_source *img = open_or_fail(TMP "/sums.exfat");
    mp_sums s;
    memset(&s, 0, sizeof s);
    if (!img || mp_p5z_open(TMP "/sums.p5z", &p, &e) != 0 || mp_sums_read(img, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        mp_p5z_close(p);
        mp_source_close(img);
        return;
    }
    const mp_pack_manifest *m = mp_p5z_manifest(p);
    MP_CHECK_EQ_U64(s.man.n, m->n);
    for (size_t i = 0; i < s.man.n && i < m->n; i++) {
        const mp_manifest_entry *a = &s.man.v[i], *b = &m->v[i];
        if (strcmp(a->path, b->path) || a->size != b->size || a->mtime != b->mtime || memcmp(a->sha, b->sha, 32) ||
            a->flags != b->flags)
            MP_FAIL_("original %zu: %s in maxpack.sums, %s in the .p5z", i, a->path, b->path);
    }
    MP_CHECK_STR(s.man.title_id, m->title_id);
    MP_CHECK_EQ_U64(s.man.level, m->level);
    MP_CHECK_EQ_U64(s.man.level, 19);   // the level of its packs
    MP_CHECK(memcmp(s.man.archive_id, m->archive_id, 16) == 0);
    MP_CHECK_EQ_U64(s.nstored + 1, mp_source_count(img));
    for (size_t i = 0; i < s.nstored; i++) {
        const mp_sums_stored *r = &s.stored[i];
        long at = mp_source_find(img, r->path);
        int volume = mp_glob_match("ampr_zstd-*.pak", r->path);
        uint8_t got[32];
        if (at < 0 || mp_source_entry(img, (size_t)at)->size != r->size || (r->kind == MP_SUMS_VOLUME) != volume ||
            mpt_source_sha(img, (size_t)at, volume ? MP_ZPK_VOL_HEADER : 0, got) != 0 || memcmp(got, r->sha, 32))
            MP_FAIL_("stored %s is not the image's file", r->path);
    }
    mp_sums_free(&s);
    mp_p5z_close(p);
    mp_source_close(img);
    mpt_clear(TMP "/sums.exfat");
}

// Volumes of 262208 bytes: at least 3, within the bound of the files it packs, and the image verifies.
MP_TEST(multi_volume) {
    mpt_xpack k = mpt_pack_exfat(MPT_BASIC, TMP "/multi.exfat", NULL, 262208, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    MP_CHECK(k.r.volumes >= 3);
    // the bound of the files packed (MPT_BASIC has no AMPR files: all but the loose ones)
    mp_source *src = open_or_fail(MPT_BASIC), *img = open_or_fail(TMP "/multi.exfat");
    mp_rules *ru = mp_rules_new();
    uint32_t *files = src ? malloc(mp_source_count(src) * sizeof *files) : NULL;
    if (!src || !img || !ru || !files) {
        MP_FAIL_("cannot open the source or the image");
        free(files);
        mp_rules_free(ru);
        mp_source_close(src);
        mp_source_close(img);
        return;
    }
    size_t np = 0;
    for (size_t i = 0; i < mp_source_count(src); i++) {
        const mp_entry *en = mp_source_entry(src, i);
        if (mp_rules_classify(ru, en->path, en->size) != MP_LOOSE) files[np++] = (uint32_t)i;
    }
    MP_CHECK_EQ_U64(np, k.r.packed_files);
    mp_zpk_opts zo;
    memset(&zo, 0, sizeof zo);
    zo.level = 19;
    zo.threads = 4;
    zo.volume_limit = 262208;
    mp_zpk_bound b;
    mp_err e = {{0}};
    MP_CHECK(mp_zpk_bound_of(src, files, np, &zo, &b, &e) == 0);
    MP_CHECK(k.r.volumes <= b.volumes_max);
    MP_CHECK(k.r.stored_bytes + 64 * k.r.volumes <= b.volume_bytes_max);
    long zi = mp_source_find(img, "ampr_zstd.index");
    MP_CHECK(zi >= 0 && mp_source_entry(img, (size_t)zi)->size <= b.index_max);
    // what the bound says: no more volumes than chunks, the chunks at their raw size
    MP_CHECK(b.volumes_max <= MP_ZPK_MAX_VOLUMES);
    MP_CHECK_EQ_U64(b.volume_bytes_max, k.r.packed_bytes + 64ull * b.volumes_max);
    free(files);
    mp_rules_free(ru);
    mp_source_close(src);
    mp_source_close(img);
    mp_qv_report rep;
    MP_CHECK(mp_exfat_verify_quick(TMP "/multi.exfat", NULL, NULL, &rep, &e) == MP_QV_CHECKED);
    MP_CHECK(rep.ok);
    MP_CHECK_EQ_U64(rep.volumes, k.r.volumes);
    mp_qv_report_free(&rep);
    MP_CHECK(mpt_idx3_matches_image(TMP "/multi.exfat"));
    mpt_clear(TMP "/multi.exfat");
}

// The bound of nothing and of kept chunks: kept ones count at their stored size, and one volume when they fit.
MP_TEST(bound_values) {
    mp_zpk_opts zo;
    memset(&zo, 0, sizeof zo);
    zo.level = 3;
    zo.threads = 1;
    zo.volume_limit = LIMIT;
    mp_zpk_bound b;
    mp_err e = {{0}};
    MP_CHECK(mp_zpk_bound_of(NULL, NULL, 0, &zo, &b, &e) == 0);
    MP_CHECK_EQ_U64(b.volumes_max, 0);
    MP_CHECK_EQ_U64(b.volume_bytes_max, 0);
    MP_CHECK_EQ_U64(b.index_max, 128);
    // a folder pack of MPT_BASIC, as the source of its own packs: every file of them kept
    MP_CHECK(mpt_pack(MPT_BASIC, TMP "/kept", 0, NULL) == 0);
    mp_source *src = NULL;
    mp_import_info info;
    if (mp_import_open(TMP "/kept", MP_OPEN_GAME, &src, &info, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    mp_zpk *z = mp_import_zpk(src);
    size_t n = mp_source_count(src), np = 0;
    uint32_t *files = malloc(n * sizeof *files);
    long *keep = malloc(n * sizeof *keep);
    uint64_t stored = 0, chunks = 0, paths = 0;
    for (size_t i = 0; z && files && keep && i < n; i++) {
        long zi = mp_zpk_find(z, mp_source_entry(src, i)->path);
        if (zi < 0) continue;
        files[np] = (uint32_t)i;
        keep[np++] = zi;
        uint64_t cnt = 0;
        const uint64_t *rec = mp_zpk_file_chunks(z, (size_t)zi, &cnt);
        for (uint64_t c = 0; c < cnt; c++) stored += ((rec[c] >> 44) & 0x3FFFF) + 1;
        chunks += cnt;
        paths += strlen(mp_source_entry(src, i)->path);
    }
    MP_CHECK(z != NULL && np > 0);
    zo.keep_from = z;
    zo.keep = keep;
    MP_CHECK(mp_zpk_bound_of(src, files, np, &zo, &b, &e) == 0);
    MP_CHECK_EQ_U64(stored, mp_zpk_stored_bytes(z));
    MP_CHECK_EQ_U64(b.volumes_max, 1);
    MP_CHECK_EQ_U64(b.volume_bytes_max, stored + 64);
    MP_CHECK_EQ_U64(b.index_max, 128 + 32 * np + 8 * chunks + 8 + paths);
    // and into an image with --keep-packs: the writer takes no more than that
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.keep_packs = 1;
    mpt_xpack k = mpt_pack_exfat_with(TMP "/kept", TMP "/kept.exfat", &o);
    if (packed_ok(&k, "kept packs")) {
        MP_CHECK(k.r.kept_packs);
        MP_CHECK(k.r.stored_bytes + 64 * k.r.volumes <= b.volume_bytes_max);
        MP_CHECK(mpt_idx3_matches_image(TMP "/kept.exfat"));
    }
    free(files);
    free(keep);
    mp_source_close(src);
    mpt_clear(TMP "/kept");
    mpt_clear(TMP "/kept.exfat");
}

// mp_idx3_size is the length mp_idx3_build gives, for MPT_BASIC's rows and for a few rows (2, 4 and 8 slots).
MP_TEST(idx3_size) {
    mp_source *src = open_or_fail(MPT_BASIC);
    if (!src) return;
    size_t n = mp_source_count(src);
    mp_idx3_row *rows = calloc(n, sizeof *rows);
    for (size_t i = 0; rows && i < n; i++) {
        const mp_entry *en = mp_source_entry(src, i);
        rows[i] = (mp_idx3_row){en->path, en->size, en->mtime};
    }
    uint8_t *d = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    MP_CHECK(rows && mp_idx3_build(rows, n, &d, &len, &e) == 0);
    MP_CHECK_EQ_U64(mp_idx3_size(rows, n), len);
    free(d);
    for (size_t k = 1; rows && k <= 3; k++) {
        MP_CHECK(mp_idx3_build(rows, k, &d, &len, &e) == 0);
        MP_CHECK_EQ_U64(mp_idx3_size(rows, k), len);
        free(d);
    }
    free(rows);
    mp_source_close(src);
}

// The mini game with a DLC with data (its package) and a license (its folder): the image holds addcont0/ and
// dlc_emu.ini as the folder made with the same DLC does.
MP_TEST(with_dlc) {
    const char *dlc[] = {FX "/dlc_data.pkg", FX "/dlc_license"};
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.dlc = dlc;
    o.ndlc = 2;
    mpt_clear(TMP "/dlc");
    mpt_parent_dirs(TMP "/dlc");
    mp_pack_out out;
    mp_pack_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_pack_out_dir(TMP "/dlc", &out, &e) == 0);
    int rc = mp_pack_run(FX "/mini", &out, &o, &r, &e);
    out.destroy(out.ctx);
    if (rc != 0) {
        MP_FAIL_("the folder: %s", e.msg);
        return;
    }
    mpt_xpack k = mpt_pack_exfat(FX "/mini", TMP "/dlc.exfat", NULL, LIMIT, dlc, 2);
    if (!packed_ok(&k, "mini with its DLC")) return;
    MP_CHECK_EQ_U64(k.r.dlc_data, 1);
    MP_CHECK_EQ_U64(k.r.dlc_license, 1);
    mp_source *img = open_or_fail(TMP "/dlc.exfat");
    if (!img) return;
    MP_CHECK(same_as_folder(TMP "/dlc", img, "addcont0/", "dlc_emu.ini") >= 3);
    MP_CHECK(mp_source_find(img, "dlc_emu.ini") >= 0);
    MP_CHECK(mp_source_find(img, "addcont0/sce_sys/param.json") >= 0);
    mp_source_close(img);
    MP_CHECK(mpt_idx3_matches_image(TMP "/dlc.exfat"));
    mpt_clear(TMP "/dlc");
    mpt_clear(TMP "/dlc.exfat");
}

// What it refuses before writing anything: a tree that is not a game, and the names an image cannot hold, all of
// them at once; the same source still packs into a .p5z.
MP_TEST(refusals) {
    mpt_xpack k = mpt_pack_exfat(FX "/dlc_data", TMP "/no_game.exfat", NULL, LIMIT, NULL, 0);
    MP_CHECK(k.rc == -1);
    MP_CHECK_STR(k.code, "not_a_game");
    MP_CHECK_CONTAINS(k.e.msg, "not a game");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/no_game.exfat"), 0);
    k = mpt_pack_exfat(FX "/badnames.exfat", TMP "/bad.exfat", NULL, LIMIT, NULL, 0);
    MP_CHECK(k.rc == -1);
    MP_CHECK_STR(k.code, "bad_names");
    MP_CHECK_CONTAINS(k.e.msg, "3 names an exFAT image cannot hold: ");
    MP_CHECK_CONTAINS(k.e.msg, "a:b.bin");
    MP_CHECK_CONTAINS(k.e.msg, "q?.bin");
    MP_CHECK_CONTAINS(k.e.msg, "x/\xC3\xA4.bin");
    MP_CHECK(strstr(k.e.msg, "x/\xC3\x84.bin") == NULL);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/bad.exfat"), 0);
    MP_CHECK(mpt_pack(FX "/badnames.exfat", TMP "/bad.p5z", 1, NULL) == 0);
    mpt_clear(TMP "/bad.p5z");
}

// An image packed again into a .p5z: the files of the dump, without maxpack.sums.
MP_TEST(repack_image) {
    MP_CHECK(mp_import_left_out("maxpack.sums") && mp_import_left_out("MaxPack.SUMS"));
    MP_CHECK(!mp_import_left_out("data/maxpack.sums") && !mp_import_left_out("maxpack.sums.bak"));
    mpt_xpack k = mpt_pack_exfat(MPT_BASIC, TMP "/again.exfat", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    MP_CHECK(mpt_pack(MPT_BASIC, TMP "/direct.p5z", 1, NULL) == 0);
    MP_CHECK(mpt_pack(TMP "/again.exfat", TMP "/again.p5z", 1, NULL) == 0);
    mp_err e = {{0}};
    mp_p5z *a = NULL, *d = NULL;
    if (mp_p5z_open(TMP "/again.p5z", &a, &e) != 0 || mp_p5z_open(TMP "/direct.p5z", &d, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        mp_p5z_close(a);
        return;
    }
    const mp_pack_manifest *ma = mp_p5z_manifest(a), *md = mp_p5z_manifest(d);
    for (size_t i = 0; i < ma->n; i++)
        if (!strcmp(ma->v[i].path, MP_EXFAT_SUMS)) MP_FAIL_("maxpack.sums is in the manifest");
    MP_CHECK_EQ_U64(ma->n, md->n);
    for (size_t i = 0; i < ma->n && i < md->n; i++)
        if (strcmp(ma->v[i].path, md->v[i].path) || ma->v[i].size != md->v[i].size ||
            memcmp(ma->v[i].sha, md->v[i].sha, 32))
            MP_FAIL_("record %zu: %s, not %s", i, ma->v[i].path, md->v[i].path);
    mp_p5z_close(a);
    mp_p5z_close(d);
    mpt_clear(TMP "/again.exfat");
    mpt_clear(TMP "/again.p5z");
    mpt_clear(TMP "/direct.p5z");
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

// An image without packs packed again leaves its maxpack.sums out too: it packs into another image, and a .p5z
// of it does not have it. A folder with a file of that name is no MaxPack image: there it is the game's.
MP_TEST(repack_image_without_packs) {
    mpt_clear(TMP "/loose");
    mpt_put_text(TMP "/loose/eboot.bin", "the eboot of a game with no packs");
    mpt_put_text(TMP "/loose/sce_sys/param.json", MPT_XF_PARAM);
    mpt_put_text(TMP "/loose/sce_module/libc.prx", "a module");
    mpt_xpack k = mpt_pack_exfat(TMP "/loose", TMP "/loose.exfat", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "no packs")) return;
    MP_CHECK_EQ_U64(k.r.packed_files, 0);
    mp_source *img = open_or_fail(TMP "/loose.exfat");
    MP_CHECK(img && mp_source_find(img, MP_EXFAT_SUMS) >= 0 && mp_source_find(img, "ampr_zstd.index") < 0);
    // without packs, maxpack.sums says level 0 and an archive_id of zeros
    mp_sums ls;
    memset(&ls, 0, sizeof ls);
    mp_err le = {{0}};
    static const uint8_t no_id[16] = {0};
    if (img && mp_sums_read(img, &ls, &le) == 0) {
        MP_CHECK_EQ_U64(ls.man.level, 0);
        MP_CHECK(memcmp(ls.man.archive_id, no_id, 16) == 0);
        mp_sums_free(&ls);
    } else {
        MP_FAIL_("its maxpack.sums: %s", le.msg);
    }
    mp_source_close(img);
    k = mpt_pack_exfat(TMP "/loose.exfat", TMP "/loose_again.exfat", NULL, LIMIT, NULL, 0);
    if (packed_ok(&k, "the image packed again")) {
        mp_sums s;
        memset(&s, 0, sizeof s);
        mp_err e = {{0}};
        img = open_or_fail(TMP "/loose_again.exfat");
        MP_CHECK(img && mp_sums_read(img, &s, &e) == 0);
        for (size_t i = 0; i < s.man.n; i++)
            if (!strcmp(s.man.v[i].path, MP_EXFAT_SUMS)) MP_FAIL_("maxpack.sums is one of its originals");
        MP_CHECK(mp_sums_find(&s, "eboot.bin") >= 0);
        MP_CHECK_EQ_U64(s.man.level, 0);
        mp_sums_free(&s);
        mp_source_close(img);
        MP_CHECK(mpt_idx3_matches_image(TMP "/loose_again.exfat"));
    }
    MP_CHECK(mpt_pack(TMP "/loose.exfat", TMP "/loose.p5z", 1, NULL) == 0);
    MP_CHECK(!manifest_has(TMP "/loose.p5z", MP_EXFAT_SUMS));
    MP_CHECK(manifest_has(TMP "/loose.p5z", "sce_module/libc.prx"));
    mpt_put_text(TMP "/loose/" MP_EXFAT_SUMS, "not MaxPack's");
    MP_CHECK(mpt_pack(TMP "/loose", TMP "/folder_sums.p5z", 1, NULL) == 0);
    MP_CHECK(manifest_has(TMP "/folder_sums.p5z", MP_EXFAT_SUMS));
    mpt_clear(TMP "/loose");
    mpt_clear(TMP "/loose.exfat");
    mpt_clear(TMP "/loose_again.exfat");
    mpt_clear(TMP "/loose.p5z");
    mpt_clear(TMP "/folder_sums.p5z");
}

int main(void) {
    MP_RUN(same_files_as_folder);
    MP_RUN(deterministic);
    MP_RUN(sums_match_p5z);
    MP_RUN(multi_volume);
    MP_RUN(bound_values);
    MP_RUN(idx3_size);
    MP_RUN(with_dlc);
    MP_RUN(refusals);
    MP_RUN(repack_image);
    MP_RUN(repack_image_without_packs);
    MP_TEST_MAIN_END();
}
