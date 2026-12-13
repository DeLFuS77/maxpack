// SPDX-License-Identifier: GPL-3.0-or-later
// Comparing two .p5z of a game (mp_compare.h): from their indexes, by path, size and SHA-256.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_compare.h"
#include "mp_fixture.h"
#include "mp_grow.h"
#include "mp_platform.h"

#define TMP MP_TEST_TMP "/compare"
#define GAME MP_FIXTURES_DIR "/game"
#define V1 TMP "/v1"
#define V2 TMP "/v2"
#define P1 TMP "/v1.p5z"
#define P2 TMP "/v2.p5z"

typedef struct {
    const char *from, *to;
} tree_copy;

static int copy_cb(void *ctx, const char *rel, int is_dir, uint64_t size, int64_t mtime) {
    const tree_copy *t = ctx;
    (void)size;
    if (is_dir) return 0;
    char a[2048], b[2048];
    snprintf(a, sizeof a, "%s/%s", t->from, rel);
    snprintf(b, sizeof b, "%s/%s", t->to, rel);
    mpt_copy_file(a, b);
    mp_set_mtime(b, mtime, NULL);
    return 0;
}

static void copy_tree(const char *from, const char *to) {
    tree_copy t = {from, to};
    mpt_clear(to);
    mp_err e = {{0}};
    mp_make_dirs(to, &e);
    mp_dir_walk(from, copy_cb, &t, &e);
}

static void put_dated(const char *path, const void *data, size_t n, int64_t mtime) {
    mpt_clear(path);
    mpt_put(path, data, n);
    mp_set_mtime(path, mtime, NULL);
}

static const char *param_v2 =
    "{\"contentId\": \"UP0000-PPSA00000_00-MAXPACKTEST00000\", \"titleId\": \"PPSA00000\", "
    "\"contentVersion\": \"01.001.000\", \"localizedParameters\": {\"defaultLanguage\": \"en-US\", "
    "\"en-US\": {\"titleName\": \"MaxPack Test Game\"}}}";

// v2: param.json and data/big.bin changed (big.bin keeps its size), data/noise.bin gone, data/new1.bin
// and sce_sys/new.txt new, small/s00.txt only dated again.
static void make_versions(void) {
    copy_tree(GAME, V1);
    copy_tree(GAME, V2);
    put_dated(V2 "/sce_sys/param.json", param_v2, strlen(param_v2), 1700100000);
    size_t n = 0;
    uint8_t *b = mpt_slurp(V1 "/data/big.bin", &n);
    if (b && n > 1000) {
        for (size_t i = 0; i < n; i += 4096) b[i] ^= 0x5A;
        put_dated(V2 "/data/big.bin", b, n, 1700100001);
    }
    free(b);
    mpt_clear(V2 "/data/noise.bin");
    put_dated(V2 "/data/new1.bin", "new data for the second version", 31, 1700100002);
    put_dated(V2 "/sce_sys/new.txt", "a loose file new in version 2\n", 30, 1700100003);
    int64_t m = 0;
    mp_stat(V2 "/small/s00.txt", NULL, &m);
    mp_set_mtime(V2 "/small/s00.txt", m + 100, NULL);
}

static int status_of(const mp_compare_result *r, const char *path) {
    for (size_t i = 0; i < r->nfiles; i++)
        if (!strcmp(r->files[i].path, path)) return r->files[i].status;
    return 0;
}

MP_TEST(compare_two_versions) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, P1, 1, NULL) != 0 || mpt_pack(V2, P2, 1, NULL) != 0) return;
    size_t l1 = 0, l2 = 0;
    uint8_t *b1 = mpt_slurp(P1, &l1), *b2 = mpt_slurp(P2, &l2);
    mp_compare_result r;
    mp_err e = {{0}};
    if (mp_compare_p5z(P1, P2, &r, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        mp_compare_free(&r);
        free(b1);
        free(b2);
        return;
    }
    MP_CHECK_STR(r.title_id, "PPSA00000");
    MP_CHECK_STR(r.new_version, "01.001.000");
    MP_CHECK(strcmp(r.old_version, r.new_version) != 0);
    MP_CHECK_EQ_U64(r.new_files, 2);
    MP_CHECK_EQ_U64(r.changed_files, 2);   // param.json and big.bin
    MP_CHECK_EQ_U64(r.removed_files, 1);
    MP_CHECK_EQ_U64(r.nfiles, 5);
    MP_CHECK(r.same_files > 0);
    MP_CHECK(status_of(&r, "data/new1.bin") == MP_CMP_NEW);
    MP_CHECK(status_of(&r, "sce_sys/new.txt") == MP_CMP_NEW);
    MP_CHECK(status_of(&r, "data/big.bin") == MP_CMP_CHANGED);
    MP_CHECK(status_of(&r, "data/noise.bin") == MP_CMP_REMOVED);
    MP_CHECK(status_of(&r, "small/s00.txt") == 0);   // only its date: the same file
    MP_CHECK_EQ_U64(r.new_bytes, 31 + 30);
    MP_CHECK_EQ_U64(r.update_bytes, r.new_bytes + r.changed_bytes);
    for (size_t i = 1; i < r.nfiles; i++) MP_CHECK(strcmp(r.files[i - 1].path, r.files[i].path) < 0);
    mp_compare_free(&r);
    // the other way round: what was new is removed
    MP_CHECK(mp_compare_p5z(P2, P1, &r, &e) == 0);
    MP_CHECK_EQ_U64(r.new_files, 1);
    MP_CHECK_EQ_U64(r.removed_files, 2);
    mp_compare_free(&r);
    // nothing was written to either
    size_t n1 = 0, n2 = 0;
    uint8_t *c1 = mpt_slurp(P1, &n1), *c2 = mpt_slurp(P2, &n2);
    MP_CHECK(n1 == l1 && n2 == l2 && !memcmp(b1, c1, l1) && !memcmp(b2, c2, l2));
    free(b1);
    free(b2);
    free(c1);
    free(c2);
}

MP_TEST(compare_same) {
    mpt_clear(TMP);
    copy_tree(GAME, V1);
    if (mpt_pack(V1, P1, 1, NULL) != 0 || mpt_pack(GAME, P2, 1, NULL) != 0) return;
    mp_compare_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_compare_p5z(P1, P2, &r, &e) == 0);
    MP_CHECK_EQ_U64(r.nfiles, 0);
    MP_CHECK_EQ_U64(r.new_files + r.changed_files + r.removed_files, 0);
    MP_CHECK(r.same_files > 0);
    MP_CHECK(!r.mostly_changed);
    mp_compare_free(&r);
}

// A .p5z that grew by update says the same as the fresh .p5z of the new version.
MP_TEST(compare_grown) {
    mpt_clear(TMP);
    make_versions();
    if (mpt_pack(V1, P1, 1, NULL) != 0 || mpt_pack(V1, TMP "/g.p5z", 1, NULL) != 0) return;
    mp_grow_opts o;
    mp_grow_opts_default(&o);
    o.threads = 2;
    o.progress = 0;
    o.force = 1;
    mp_grow_result gr;
    mp_err e = {{0}};
    if (mp_grow_update(TMP "/g.p5z", V2, &o, &gr, &e) != 0) {
        MP_FAIL_("update: %s", e.msg);
        return;
    }
    mp_compare_result r;
    MP_CHECK(mp_compare_p5z(P1, TMP "/g.p5z", &r, &e) == 0);
    MP_CHECK_EQ_U64(r.new_files, gr.new_files);
    MP_CHECK_EQ_U64(r.changed_files, gr.changed_files);
    MP_CHECK_EQ_U64(r.removed_files, gr.removed_files);
    MP_CHECK_EQ_U64(r.same_files, gr.same_files);
    mp_compare_free(&r);
}

MP_TEST(compare_refusals) {
    mpt_clear(TMP);
    copy_tree(GAME, V1);
    copy_tree(GAME, V2);
    const char *other = "{\"titleId\": \"PPSA99999\", \"contentVersion\": \"01.000.000\"}";
    put_dated(V2 "/sce_sys/param.json", other, strlen(other), 1700100000);
    if (mpt_pack(V1, P1, 1, NULL) != 0 || mpt_pack(V2, P2, 1, NULL) != 0) return;
    mp_compare_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_compare_p5z(P1, P2, &r, &e) != 0);
    MP_CHECK(r.code && !strcmp(r.code, "other_game"));
    mp_compare_free(&r);
    // a folder, or a file that is no .p5z
    MP_CHECK(mp_compare_p5z(P1, V1, &r, &e) != 0);
    MP_CHECK(r.code && !strcmp(r.code, "not_p5z") && r.which == 2);
    mp_compare_free(&r);
    mpt_put_text(TMP "/x.p5z", "not a .p5z at all");
    MP_CHECK(mp_compare_p5z(TMP "/x.p5z", P1, &r, &e) != 0);
    MP_CHECK(r.code && !strcmp(r.code, "not_p5z") && r.which == 1);
    mp_compare_free(&r);
    // a damaged one: its footer gone
    size_t n = 0;
    uint8_t *b = mpt_slurp(P1, &n);
    if (b && n > 64) {
        memset(b + n - 32, 0, 32);
        mpt_clear(TMP "/cut.p5z");
        mpt_put(TMP "/cut.p5z", b, n);
        MP_CHECK(mp_compare_p5z(P1, TMP "/cut.p5z", &r, &e) != 0);
        MP_CHECK(r.code && !strcmp(r.code, "unreadable") && r.which == 2);
        mp_compare_free(&r);
    }
    free(b);
    // an append that stopped: refused, and neither file touched
    mpt_put_text(P1 ".maxpack-append", "a journal");
    size_t before = 0;
    uint8_t *x = mpt_slurp(P1, &before);
    MP_CHECK(mp_compare_p5z(P1, P1, &r, &e) != 0);
    MP_CHECK(r.code && !strcmp(r.code, "interrupted_append") && r.which == 1);
    mp_compare_free(&r);
    size_t after = 0;
    uint8_t *y = mpt_slurp(P1, &after);
    MP_CHECK(before == after && !memcmp(x, y, before));
    MP_CHECK(mp_path_kind(P1 ".maxpack-append") == 1);
    free(x);
    free(y);
}

MP_TEST(compare_dlc) {
    mpt_clear(TMP);
    copy_tree(GAME, V1);
    copy_tree(GAME, V2);
    mpt_put_text(V2 "/addcont0/data.bin", "the files of a DLC");
    mpt_put_text(V2 "/addcont0/sce_sys/param.json", "{\"contentId\": \"UP0000-PPSA00000_00-MAXPACKDLC000000\"}");
    if (mpt_pack(V1, P1, 1, NULL) != 0 || mpt_pack(V2, P2, 1, NULL) != 0) return;
    mp_compare_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_compare_p5z(P1, P2, &r, &e) == 0);
    MP_CHECK_EQ_U64(r.ndlc_added, 1);
    MP_CHECK(r.ndlc_added == 1 && !strcmp(r.dlc_added[0], "addcont0"));
    MP_CHECK_EQ_U64(r.ndlc_removed, 0);
    mp_compare_free(&r);
    MP_CHECK(mp_compare_p5z(P2, P1, &r, &e) == 0);
    MP_CHECK_EQ_U64(r.ndlc_removed, 1);
    mp_compare_free(&r);
}

int main(void) {
    MP_RUN(compare_two_versions);
    MP_RUN(compare_same);
    MP_RUN(compare_grown);
    MP_RUN(compare_refusals);
    MP_RUN(compare_dlc);
    MP_TEST_MAIN_END();
}
