// SPDX-License-Identifier: GPL-3.0-or-later
// The quick verify of a MaxPack .ffpfs and .ffpfsc (mp_ffpfs_verify_quick, mp_ffpfsc_verify_quick), the read-back
// both outputs' finish runs, and the dispatch of mp_maximg_verify_quick to them. Each case writes its own image and
// flips one byte, at the place the layout gives.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpfs.h"
#include "mp_maximg.h"
#include "mp_pfs_fixture.h"
#include "mp_test.h"

#define FV MP_TEST_TMP "/pfs_verify"
#define FX MP_FIXTURES_DIR
#define BS 65536ull
#define STREAM (6 * BS)   // where the PFSC stream of a .ffpfsc starts in the outer image
#define TABLE 0x400u      // where its table starts in the stream
#define UROOT 2           // uroot's inode in an image without a collision resolver

static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }
#define DI_SIZE(d) rd64((d) + 0x08)
#define DI_DB(d, k) rd32((d) + 0x64 + 4 * (k))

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

static void put_byte(const char *path, uint64_t off, uint8_t v) {
    mp_wfile *f = NULL;
    if (mp_wfile_reopen(path, &f, NULL) != 0) {
        MP_FAIL_("cannot reopen %s", path);
        return;
    }
    if (mp_wfile_pwrite(f, &v, 1, off, NULL) != 0) MP_FAIL_("cannot write %s", path);
    mp_wfile_close(f, NULL);
}

// Flips the byte at off (xor 0x01).
static void flip(const char *path, uint64_t off) {
    uint8_t *b = read_at(path, off, 1);
    put_byte(path, off, (uint8_t)(b[0] ^ 1));
    free(b);
}

// The inode of name in the folder whose inode is dir of the .ffpfs img, and where its entry's name starts (or 0).
static uint32_t lookup(const char *img, uint32_t dir, const char *name, uint64_t *name_at) {
    uint8_t di[0xA8];
    if (mpt_pfs_inode(img, dir, di) != 0) {
        MP_FAIL_("cannot read inode %u of %s", dir, img);
        return 0;
    }
    uint64_t base = (uint64_t)DI_DB(di, 0) * BS, n = DI_SIZE(di);
    uint8_t *d = read_at(img, base, (size_t)n);
    uint32_t ino = 0;
    for (uint64_t at = 0; d && at + 16 <= n;) {
        uint32_t namelen = rd32(d + at + 8), size = rd32(d + at + 12);
        if (size < 16 || at + size > n) break;
        if (namelen == strlen(name) && !memcmp(d + at + 16, name, namelen)) {
            ino = rd32(d + at);
            if (name_at) *name_at = base + at + 16;
            break;
        }
        at += size;
    }
    free(d);
    if (!ino) MP_FAIL_("no %s in inode %u of %s", name, dir, img);
    return ino;
}

// The offset in the .ffpfs img of byte at of the file path (a root file, or one in a folder at the root), or 0.
static uint64_t file_at(const char *img, const char *path, uint64_t at) {
    const char *slash = strchr(path, '/');
    uint32_t ino = UROOT;
    if (slash) {
        char dir[64];
        snprintf(dir, sizeof dir, "%.*s", (int)(slash - path), path);
        ino = lookup(img, ino, dir, NULL);
    }
    if (ino) ino = lookup(img, ino, slash ? slash + 1 : path, NULL);
    uint8_t di[0xA8];
    if (!ino || mpt_pfs_inode(img, ino, di) != 0) return 0;
    return (uint64_t)DI_DB(di, 0) * BS + at;
}

// The tiny .ffpfs at FV/<name>.ffpfs, or the tiny .ffpfsc at FV/<name>.ffpfsc.
static const char *tiny_ffpfs(const char *name, char *buf, size_t n) {
    snprintf(buf, n, FV "/%s.ffpfs", name);
    if (mpt_ffpfs_tiny(buf, NULL, 0) != 0) MP_FAIL_("the tiny .ffpfs could not be written");
    return buf;
}

static const char *tiny_ffpfsc(const char *name, char *buf, size_t n) {
    snprintf(buf, n, FV "/%s.ffpfsc", name);
    if (mpt_ffpfsc_tiny(buf, NULL) != 0) MP_FAIL_("the tiny .ffpfsc could not be written");
    return buf;
}

static int cancel_now(void *ctx) {
    (void)ctx;
    return 1;
}

typedef struct {
    size_t calls;
    uint64_t done, total;
} prog_log;

static void log_progress(void *ctx, uint64_t done, uint64_t total) {
    prog_log *g = ctx;
    g->calls++;
    g->done = done;
    g->total = total;
}

// ---- .ffpfs ---------------------------------------------------------------------------------------------------

MP_TEST(ffpfs_quick_ok) {
    char p[512];
    tiny_ffpfs("ok", p, sizeof p);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_ffpfs_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 1);
    MP_CHECK_EQ_U64(r.nbad, 0);
    MP_CHECK_EQ_U64(r.volumes, 2);
    MP_CHECK_EQ_U64(r.files, 9);
    MP_CHECK_EQ_U64(r.version, 1);
    MP_CHECK_EQ_U64(r.bytes, r.total);
    mp_qv_report_free(&r);
}

// The report after flipping byte at of file path in the tiny .ffpfs called name: checked, not ok, one bad record.
static void ffpfs_bad_one(const char *name, const char *path, uint64_t at, mp_qv_report *r) {
    char p[512];
    mp_err e = {{0}};
    tiny_ffpfs(name, p, sizeof p);
    uint64_t off = file_at(p, path, at);
    if (!off) return;
    flip(p, off);
    MP_CHECK_EQ_U64(mp_ffpfs_verify_quick(p, NULL, NULL, r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r->ok, 0);
    MP_CHECK_EQ_U64(r->nbad, 1);
    MP_CHECK_EQ_U64(r->nlisted, 1);
}

MP_TEST(ffpfs_file_byte) {
    mp_qv_report r;
    memset(&r, 0, sizeof r);
    ffpfs_bad_one("file_byte", "data/three.bin", 5, &r);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_FILE);
        MP_CHECK_STR(r.bad[0].path, "data/three.bin");
        MP_CHECK_STR(r.bad[0].why, "sha256");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 1);
        MP_CHECK(memcmp(r.bad[0].found, r.bad[0].expected, 32) != 0);
    }
    mp_qv_report_free(&r);
}

MP_TEST(ffpfs_volume_header) {
    mp_qv_report r;
    memset(&r, 0, sizeof r);
    ffpfs_bad_one("vol_header", "ampr_zstd-000.pak", 20, &r);   // the volume count
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_VOLUME);
        MP_CHECK_EQ_U64(r.bad[0].volume, 0);
        MP_CHECK_STR(r.bad[0].path, "ampr_zstd-000.pak");
        MP_CHECK_STR(r.bad[0].why, "header");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 1);
    }
    mp_qv_report_free(&r);
}

// A name changed in uroot's entries: the layout check finds the path table no longer the tree's, before any file
// is read.
MP_TEST(ffpfs_renamed) {
    char p[512];
    tiny_ffpfs("renamed", p, sizeof p);
    uint64_t at = 0;
    if (!lookup(p, UROOT, "empty.txt", &at)) return;
    put_byte(p, at + 3, 'x');   // the 4th letter: empxy.txt
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpfs_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "flat_path_table");
    MP_CHECK_EQ_U64(r.ok, 0);
    MP_CHECK_EQ_U64(r.bytes, 0);
    mp_qv_report_free(&r);
}

MP_TEST(ffpfs_not_maxpack) {
    static const char *const other[] = {FX "/mkpfs_plain.ffpfs", FX "/mkpfs_raw.ffpfs"};
    for (size_t i = 0; i < 2; i++) {
        mp_qv_report r;
        mp_err e = {{0}};
        int rc = mp_ffpfs_verify_quick(other[i], NULL, NULL, &r, &e);
        if (rc != MP_QV_NOT_MAXPACK) MP_FAIL_("%s: %d %s", other[i], rc, e.msg);
        MP_CHECK_CONTAINS(e.msg, "not made by MaxPack (it has no maxpack.sums)");
        MP_CHECK_EQ_U64(r.ok, 0);
        mp_qv_report_free(&r);
    }
}

MP_TEST(damaged_sums) {
    char p[512];
    tiny_ffpfs("sums", p, sizeof p);
    uint64_t off = file_at(p, "maxpack.sums", 40);
    if (!off) return;
    flip(p, off);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpfs_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "maxpack.sums");
    mp_qv_report_free(&r);
}

// ---- .ffpfsc --------------------------------------------------------------------------------------------------

static const char *const tiny_paths[] = {"data/exact.bin", "data/one.bin", "data/three.bin", "deep/a/b/c/d.bin",
                                         "eboot.bin", "empty.txt", "sce_sys/param.json"};
#define TINY_FILES (sizeof tiny_paths / sizeof *tiny_paths)

MP_TEST(ffpfsc_quick_ok) {
    char p[512];
    tiny_ffpfsc("ok", p, sizeof p);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_ffpfsc_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 1);
    MP_CHECK_EQ_U64(r.nbad, 0);
    MP_CHECK_EQ_U64(r.volumes, 0);
    MP_CHECK_EQ_U64(r.files, TINY_FILES);
    MP_CHECK_EQ_U64(r.bytes, r.total);
    mp_qv_report_free(&r);
}

// A byte in the middle of a deflated block of data/three.bin (its inner blocks found through its inode, their
// places through the PFSC table): the layout check reads no file's blocks, the reader meets it.
MP_TEST(ffpfsc_data_byte) {
    char p[512];
    tiny_ffpfsc("data_byte", p, sizeof p);
    mp_ffpfsc_layout l;
    mp_err e = {{0}};
    uint8_t di[0xA8];
    if (mp_ffpfsc_check_layout(p, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    uint32_t ino = mpt_pfs_tree_ino(tiny_paths, TINY_FILES, 2, NULL, &e);   // data/three.bin
    if (!ino || mpt_ffpfsc_inner_inode(p, &l, ino, di, &e) != 0) {
        MP_FAIL_("no inode for data/three.bin: %s", e.msg);
        return;
    }
    uint64_t found = UINT64_MAX, first = DI_DB(di, 0), end = first + (DI_SIZE(di) + BS - 1) / BS;
    for (uint64_t b = first; b < end && found == UINT64_MAX; b++) {
        uint8_t *t = read_at(p, STREAM + TABLE + 8 * b, 16);
        uint64_t from = rd64(t), to = rd64(t + 8);
        free(t);
        if (to - from < BS) found = from + (to - from) / 2;   // deflated
    }
    if (found == UINT64_MAX) {
        MP_FAIL_("data/three.bin has no deflated block");
        return;
    }
    flip(p, STREAM + found);
    mp_qv_report r;
    e.msg[0] = 0;
    // the block does not inflate: the file cannot be read whole, and the verify goes on to the others
    MP_CHECK_EQ_U64(mp_ffpfsc_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 0);
    MP_CHECK_EQ_U64(r.nbad, 1);
    MP_CHECK_EQ_U64(r.bytes, r.total);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_FILE);
        MP_CHECK_STR(r.bad[0].path, "data/three.bin");
        MP_CHECK_STR(r.bad[0].why, "read");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 0);
    }
    mp_qv_report_free(&r);
}

MP_TEST(ffpfsc_not_maxpack) {
    static const char *const other[] = {FX "/mkpfs_pfs.ffpfsc", FX "/mkpfs_exfat.ffpfsc", FX "/mkpfs_ufs2.ffpfsc"};
    for (size_t i = 0; i < 3; i++) {
        mp_qv_report r;
        mp_err e = {{0}};
        int rc = mp_ffpfsc_verify_quick(other[i], NULL, NULL, &r, &e);
        if (rc != MP_QV_NOT_MAXPACK) MP_FAIL_("%s: %d %s", other[i], rc, e.msg);
        MP_CHECK_CONTAINS(e.msg, "not made by MaxPack (it has no maxpack.sums)");
        MP_CHECK_EQ_U64(r.ok, 0);
        mp_qv_report_free(&r);
    }
}

// ---- both ------------------------------------------------------------------------------------------------------

MP_TEST(cancel) {
    char p[512], q[512];
    tiny_ffpfs("cancel", p, sizeof p);
    tiny_ffpfsc("cancel", q, sizeof q);
    mp_qv_cancel c = {cancel_now, NULL};
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpfs_verify_quick(p, NULL, &c, &r, &e) == MP_QV_CANCELLED);
    MP_CHECK_EQ_U64(r.ok, 0);
    mp_qv_report_free(&r);
    MP_CHECK(mp_ffpfsc_verify_quick(q, NULL, &c, &r, &e) == MP_QV_CANCELLED);
    MP_CHECK_EQ_U64(r.ok, 0);
    mp_qv_report_free(&r);
}

typedef int (*quick_fn)(const char *path, const mp_qv_progress *progress, const mp_qv_cancel *cancel,
                        mp_qv_report *report, mp_err *e);

// finish reads the image back with the output's progress (its last call done == total, the verify's total) and
// cancel (a cancelled read-back stops the image, and the file goes), for both outputs.
MP_TEST(read_back_in_finish) {
    for (int c = 0; c < 2; c++) {
        char p[512];
        prog_log g;
        memset(&g, 0, sizeof g);
        mp_qv_progress prog = {log_progress, &g};
        mp_qv_cancel stop = {cancel_now, NULL};
        quick_fn quick = c ? mp_ffpfsc_verify_quick : mp_ffpfs_verify_quick;
        mp_ffpfs_opts o;
        mp_ffpfsc_opts oc;
        memset(&o, 0, sizeof o);
        memset(&oc, 0, sizeof oc);
        o.verify_progress = oc.verify_progress = prog;
        snprintf(p, sizeof p, FV "/finish%s", c ? ".ffpfsc" : ".ffpfs");
        MP_CHECK((c ? mpt_ffpfsc_tiny(p, &oc) : mpt_ffpfs_tiny(p, &o, 0)) == 0);
        MP_CHECK(g.calls >= 1);
        mp_qv_report r;
        mp_err e = {{0}};
        MP_CHECK(quick(p, NULL, NULL, &r, &e) == MP_QV_CHECKED);
        MP_CHECK_EQ_U64(g.done, g.total);
        MP_CHECK_EQ_U64(g.total, r.total);
        mp_qv_report_free(&r);
        memset(&o, 0, sizeof o);
        memset(&oc, 0, sizeof oc);
        o.verify_cancel = oc.verify_cancel = stop;
        snprintf(p, sizeof p, FV "/finish_fail%s", c ? ".ffpfsc" : ".ffpfs");
        MP_CHECK((c ? mpt_ffpfsc_tiny(p, &oc) : mpt_ffpfs_tiny(p, &o, 0)) == -1);
        MP_CHECK_EQ_U64(mp_path_kind(p), 0);
    }
}

MP_TEST(dispatch) {
    for (int c = 0; c < 2; c++) {
        char p[512];
        quick_fn quick = c ? mp_ffpfsc_verify_quick : mp_ffpfs_verify_quick;
        if (c) tiny_ffpfsc("dispatch", p, sizeof p);
        else tiny_ffpfs("dispatch", p, sizeof p);
        mp_qv_report a, b;
        mp_err e = {{0}};
        MP_CHECK_EQ_U64(mp_maximg_verify_quick(p, NULL, NULL, &a, &e), MP_QV_CHECKED);
        MP_CHECK_EQ_U64(quick(p, NULL, NULL, &b, &e), MP_QV_CHECKED);
        MP_CHECK_EQ_U64(a.ok, 1);
        MP_CHECK_EQ_U64(a.ok, b.ok);
        MP_CHECK_EQ_U64(a.total, b.total);
        MP_CHECK_EQ_U64(a.files, b.files);
        MP_CHECK_EQ_U64(a.volumes, b.volumes);
        mp_qv_report_free(&a);
        mp_qv_report_free(&b);
    }
    // other tools' images go through the same door
    mp_qv_report a;
    mp_err e = {{0}};
    MP_CHECK(mp_maximg_verify_quick(FX "/mkpfs_raw.ffpfs", NULL, NULL, &a, &e) == MP_QV_NOT_MAXPACK);
    mp_qv_report_free(&a);
    MP_CHECK(mp_maximg_verify_quick(FX "/mkpfs_pfs.ffpfsc", NULL, NULL, &a, &e) == MP_QV_NOT_MAXPACK);
    mp_qv_report_free(&a);
    // and a file of no kind is refused
    MP_CHECK(mp_maximg_verify_quick(FX "/no_such_file", NULL, NULL, &a, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "is not an .exfat, .ffpkg, .ffpfs or .ffpfsc image");
    mp_qv_report_free(&a);
}

// mp_maximg_open reads both through the PFS reader (a .ffpfsc through to its inner image), and mp_maximg_has_sums
// tells MaxPack's from other tools'.
MP_TEST(open_and_has_sums) {
    for (int c = 0; c < 2; c++) {
        char p[512];
        int kind = c ? MP_MAXIMG_FFPFSC : MP_MAXIMG_FFPFS;
        if (c) tiny_ffpfsc("open", p, sizeof p);
        else tiny_ffpfs("open", p, sizeof p);
        mp_source *s = NULL;
        mp_err e = {{0}};
        MP_CHECK(mp_maximg_open(p, kind, &s, &e) == 0);
        if (s) {
            MP_CHECK(mp_source_find(s, "maxpack.sums") >= 0);
            MP_CHECK(mp_source_find(s, "data/three.bin") >= 0);
            mp_source_close(s);
        }
        MP_CHECK_EQ_U64(mp_maximg_has_sums(p), kind);
    }
    MP_CHECK_EQ_U64(mp_maximg_has_sums(FX "/mkpfs_raw.ffpfs"), 0);
    MP_CHECK_EQ_U64(mp_maximg_has_sums(FX "/mkpfs_pfs.ffpfsc"), 0);
}

int main(void) {
    MP_RUN(open_and_has_sums);
    MP_RUN(ffpfs_quick_ok);
    MP_RUN(ffpfs_file_byte);
    MP_RUN(ffpfs_volume_header);
    MP_RUN(ffpfs_renamed);
    MP_RUN(ffpfs_not_maxpack);
    MP_RUN(damaged_sums);
    MP_RUN(ffpfsc_quick_ok);
    MP_RUN(ffpfsc_data_byte);
    MP_RUN(ffpfsc_not_maxpack);
    MP_RUN(cancel);
    MP_RUN(read_back_in_finish);
    MP_RUN(dispatch);
    MP_TEST_MAIN_END();
}
