// SPDX-License-Identifier: GPL-3.0-or-later
// The quick verify of a MaxPack .exfat (mp_exfat_verify_quick), the read-back finish runs, and a walk of every
// directory entry set of an image against its own up-case table (NameHash and SetChecksum).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat.h"
#include "mp_exfat_fixture.h"
#include "mp_exfat_fmt.h"
#include "mp_test.h"

#define XV MP_TEST_TMP "/exfat_verify"
// Where cluster c of an image whose heap starts at sector 256 begins.
#define CL(c) (131072ull + ((uint64_t)(c)-2) * 65536)

static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }
static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }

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

// Overwrites the byte at off.
static void put_byte(const char *path, uint64_t off, uint8_t v) {
    mp_wfile *f = NULL;
    if (mp_wfile_reopen(path, &f, NULL) != 0) {
        MP_FAIL_("cannot reopen %s", path);
        return;
    }
    if (mp_wfile_pwrite(f, &v, 1, off, NULL) != 0) MP_FAIL_("cannot write %s", path);
    mp_wfile_close(f, NULL);
}

// Overwrites n bytes at off.
static void put_bytes(const char *path, uint64_t off, const uint8_t *p, size_t n) {
    mp_wfile *f = NULL;
    if (mp_wfile_reopen(path, &f, NULL) != 0) {
        MP_FAIL_("cannot reopen %s", path);
        return;
    }
    if (mp_wfile_pwrite(f, p, n, off, NULL) != 0) MP_FAIL_("cannot write %s", path);
    mp_wfile_close(f, NULL);
}

// Flips the byte at off (xor 0x01).
static void flip(const char *path, uint64_t off) {
    uint8_t *b = read_at(path, off, 1);
    put_byte(path, off, (uint8_t)(b[0] ^ 1));
    free(b);
}

// The tiny image at XV/<name>.exfat.
static const char *tiny_at(const char *name, char *buf, size_t n) {
    snprintf(buf, n, XV "/%s.exfat", name);
    if (mpt_exfat_tiny(buf, NULL, 0) != 0) MP_FAIL_("the tiny image could not be written");
    return buf;
}

static int cancel_now(void *ctx) {
    (void)ctx;
    return 1;
}

// ---- the walk: NameHash and SetChecksum of every entry set --------------------------------------------

typedef struct {
    const char *path;
    uint8_t *fat;          // the FAT, from sector 128
    uint16_t *up;          // the image's up-case table expanded to 65536 units
    uint64_t heap;         // byte offset of the heap
    size_t sets, bad;      // entry sets seen, and those with a wrong NameHash or SetChecksum
} walk;

// The bytes of the chain starting at cluster c (all its clusters), malloc'd; *n their length.
static uint8_t *chain(const walk *w, uint32_t c, size_t *n) {
    size_t k = 0;
    for (uint32_t x = c; x >= 2 && x < 0xFFFFFFF7u && k < 100000; x = rd32(w->fat + 4ull * x)) k++;
    uint8_t *b = malloc(k * 65536 + 1);
    size_t at = 0;
    for (uint32_t x = c; at < k * 65536 && b; x = rd32(w->fat + 4ull * x), at += 65536) {
        uint8_t *p = read_at(w->path, w->heap + (x - 2ull) * 65536, 65536);
        memcpy(b + at, p, 65536);
        free(p);
    }
    *n = k * 65536;
    return b;
}

static void walk_dir(walk *w, uint32_t cluster, int depth) {
    size_t len = 0;
    uint8_t *d = chain(w, cluster, &len);
    if (!d || depth > 40) {
        free(d);
        return;
    }
    for (size_t i = 0; i + 32 <= len && d[i] != 0;) {
        if (d[i] != 0x85) {
            i += 32;
            continue;
        }
        unsigned sec = d[i + 1];
        const uint8_t *s = d + i, *st = s + 32;
        w->sets++;
        // a set cut short by the folder's end, or with fewer name entries than its name needs, is bad: nothing
        // of it is read past the folder
        if (sec < 2 || i + 32ull * (sec + 1) > len || st[3] > 15u * (sec - 1)) {
            w->bad++;
            break;
        }
        unsigned nl = st[3];
        uint16_t u[255], h = 0;
        for (unsigned k = 0; k < nl; k++) u[k] = rd16(s + 64 + 32 * (k / 15) + 2 + 2 * (k % 15));
        for (unsigned k = 0; k < nl; k++) {
            uint16_t c = w->up[u[k]];
            h = (uint16_t)(((h << 15) | (h >> 1)) + (c & 0xFF));
            h = (uint16_t)(((h << 15) | (h >> 1)) + (c >> 8));
        }
        if (h != rd16(st + 4) || h != mp_exfat_name_hash(u, nl) ||
            rd16(s + 2) != mp_exfat_set_checksum(s, 32u * (sec + 1)) || st[0] != 0xC0 || s[64] != 0xC1)
            w->bad++;
        if (s[4] & 0x10) walk_dir(w, rd32(st + 20), depth + 1);
        i += 32ull * (sec + 1);
    }
    free(d);
}

// Walks the image's folders from the root. 0, or -1 when it could not be read.
static int walk_image(const char *path, walk *w) {
    memset(w, 0, sizeof *w);
    mp_exfat_layout l;
    mp_err e = {{0}};
    if (mp_exfat_check_layout(path, &l, &e) != 0) {
        MP_FAIL_("layout: %s", e.msg);
        return -1;
    }
    w->path = path;
    w->heap = (uint64_t)l.heap_sector * 512;
    w->fat = read_at(path, 128ull * 512, (size_t)(l.cluster_count + 2) * 4);
    // the up-case table: the root's 0x82 entry says where it is
    size_t rl = 0;
    uint8_t *root = chain(w, l.root_cluster, &rl);
    uint32_t uc = 0;
    uint64_t ul = 0;
    for (size_t i = 0; root && i + 32 <= rl && root[i] != 0; i += 32)
        if (root[i] == 0x82) {
            uc = rd32(root + i + 20);
            ul = rd64(root + i + 24);
        }
    free(root);
    uint8_t *t = uc ? read_at(path, w->heap + (uc - 2ull) * 65536, (size_t)ul) : NULL;
    w->up = malloc(65536 * sizeof *w->up);
    if (!t || !w->up) {
        free(t);
        free(w->up);
        free(w->fat);
        MP_FAIL_("no up-case table");
        return -1;
    }
    for (uint32_t c = 0; c < 65536; c++) w->up[c] = (uint16_t)c;
    uint32_t at = 0;
    for (size_t i = 0; i + 2 <= ul && at < 65536; i += 2) {
        uint16_t v = rd16(t + i);
        if (v == 0xFFFF && i + 4 <= ul) {   // identity for the next unit's count of characters
            at += rd16(t + i + 2);
            i += 2;
        } else {
            w->up[at++] = v;
        }
    }
    free(t);
    walk_dir(w, l.root_cluster, 0);
    free(w->up);
    free(w->fat);
    return 0;
}

MP_TEST(name_hashes) {
    char p[512];
    tiny_at("hashes", p, sizeof p);
    walk w;
    if (walk_image(p, &w) != 0) return;
    // 9 files, 2 volumes and maxpack.sums, and 6 folders (data, deep, deep/a, deep/a/b, deep/a/b/c, sce_sys)
    MP_CHECK_EQ_U64(w.sets, 18);
    MP_CHECK_EQ_U64(w.bad, 0);
}

// A set cut short by the end of its folder is counted bad, and the walk reads nothing of it past the folder.
MP_TEST(name_hashes_cut_set) {
    char p[512];
    tiny_at("hashes_cut", p, sizeof p);
    uint8_t *root = read_at(p, 262144, 65536);
    if (!root) return;
    size_t end = 0;
    while (end + 32 <= 65536 && root[end] != 0) end += 32;
    // the unused slots as deleted entries, but the last two: a File entry of 17 secondary ones there
    for (size_t at = end; at < 65536 - 64; at += 32) root[at] = 0x05;
    root[65536 - 64] = 0x85;
    root[65536 - 63] = 17;
    put_bytes(p, 262144, root, 65536);
    free(root);
    walk w;
    if (walk_image(p, &w) != 0) return;
    MP_CHECK_EQ_U64(w.sets, 19);
    MP_CHECK_EQ_U64(w.bad, 1);
}

// ---- the quick verify ---------------------------------------------------------------------------------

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

MP_TEST(quick_ok) {
    char p[512];
    tiny_at("ok", p, sizeof p);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_exfat_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 1);
    MP_CHECK_EQ_U64(r.nbad, 0);
    MP_CHECK_EQ_U64(r.volumes, 2);
    MP_CHECK_EQ_U64(r.files, 9);
    MP_CHECK_EQ_U64(r.version, 1);
    MP_CHECK_EQ_U64(r.bytes, r.total);
    // the stored records' sizes: 9 files, 2 volumes with their headers
    MP_CHECK_EQ_U64(r.total, 65536 + 1 + 196613 + 4096 + 10000 + (sizeof MPT_XF_PARAM - 1) + 200 + 300 + 164 + 70064);
    mp_qv_report_free(&r);
}

// The report after flipping the byte of the tiny image at off.
static void bad_one(const char *name, uint64_t off, mp_qv_report *r, mp_err *e) {
    char p[512];
    tiny_at(name, p, sizeof p);
    flip(p, off);
    MP_CHECK_EQ_U64(mp_exfat_verify_quick(p, NULL, NULL, r, e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r->ok, 0);
}

MP_TEST(quick_file_byte) {
    mp_qv_report r;
    mp_err e = {{0}};
    bad_one("file_byte", 917504, &r, &e);   // cluster 14: data/three.bin
    MP_CHECK_EQ_U64(r.nbad, 1);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_FILE);
        MP_CHECK_STR(r.bad[0].path, "data/three.bin");
        MP_CHECK_STR(r.bad[0].why, "sha256");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 1);
        MP_CHECK(memcmp(r.bad[0].found, r.bad[0].expected, 32) != 0);
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_volume_header) {
    mp_qv_report r;
    mp_err e = {{0}};
    bad_one("vol_header", 1310720 + 20, &r, &e);   // the volume count in volume 0's header
    MP_CHECK_EQ_U64(r.nbad, 1);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_VOLUME);
        MP_CHECK_EQ_U64(r.bad[0].volume, 0);
        MP_CHECK_STR(r.bad[0].path, "ampr_zstd-000.pak");
        MP_CHECK_STR(r.bad[0].why, "header");
        MP_CHECK_EQ_U64(r.bad[0].has_found, 1);
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_volume_body) {
    mp_qv_report r;
    mp_err e = {{0}};
    bad_one("vol_body", 1376256 + 74, &r, &e);
    MP_CHECK_EQ_U64(r.nbad, 1);
    if (r.nlisted == 1) {
        MP_CHECK_EQ_U64(r.bad[0].kind, MP_QV_VOLUME);
        MP_CHECK_EQ_U64(r.bad[0].volume, 1);
        MP_CHECK_STR(r.bad[0].why, "sha256");
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_renamed) {
    char p[512];
    tiny_at("renamed", p, sizeof p);
    // the root's entry set of empty.txt: the reader checks neither NameHash nor SetChecksum
    uint8_t *root = read_at(p, 262144, 65536);
    static const uint8_t pat[] = {'e', 0, 'm', 0, 'p', 0, 't', 0, 'y', 0, '.', 0, 't', 0, 'x', 0, 't', 0};
    size_t at = 65536;
    for (size_t i = 0; root && i + sizeof pat <= 65536; i++)
        if (memcmp(root + i, pat, sizeof pat) == 0) {
            at = i;
            break;
        }
    free(root);
    MP_CHECK(at < 65536);
    if (at >= 65536) return;
    put_byte(p, 262144 + at + 6, 'x');   // the 4th unit
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_exfat_verify_quick(p, NULL, NULL, &r, &e), MP_QV_CHECKED);
    MP_CHECK_EQ_U64(r.ok, 0);
    MP_CHECK_EQ_U64(r.nbad, 2);
    if (r.nlisted == 2) {
        MP_CHECK_STR(r.bad[0].path, "empty.txt");
        MP_CHECK_STR(r.bad[0].why, "missing");
        MP_CHECK_STR(r.bad[1].path, "empxy.txt");
        MP_CHECK_STR(r.bad[1].why, "extra");
        MP_CHECK_EQ_U64(r.bad[1].has_found, 0);
    }
    mp_qv_report_free(&r);
}

MP_TEST(quick_not_maxpack) {
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_exfat_verify_quick(MPT_BASIC, NULL, NULL, &r, &e) == MP_QV_NOT_MAXPACK);
    MP_CHECK_CONTAINS(e.msg, "not made by MaxPack");
    MP_CHECK_EQ_U64(r.ok, 0);
    mp_qv_report_free(&r);
}

MP_TEST(quick_layout) {
    char p[512];
    mp_qv_report r;
    mp_err e = {{0}};
    tiny_at("layout_backup", p, sizeof p);
    flip(p, 12 * 512 + 5);
    MP_CHECK(mp_exfat_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "backup boot region");
    mp_qv_report_free(&r);
    tiny_at("layout_sum", p, sizeof p);
    flip(p, 300);
    e.msg[0] = 0;
    MP_CHECK(mp_exfat_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "boot checksum");
    mp_qv_report_free(&r);
}

MP_TEST(quick_damaged_sums) {
    char p[512];
    tiny_at("sums", p, sizeof p);
    flip(p, 1638400 + 40);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_exfat_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(e.msg, "maxpack.sums");
    mp_qv_report_free(&r);
}

MP_TEST(quick_cancel) {
    char p[512];
    tiny_at("cancel", p, sizeof p);
    mp_qv_cancel c = {cancel_now, NULL};
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_exfat_verify_quick(p, NULL, &c, &r, &e) == MP_QV_CANCELLED);
    MP_CHECK_EQ_U64(r.ok, 0);
    mp_qv_report_free(&r);
}

MP_TEST(read_back_in_finish) {
    char p[512];
    prog_log g;
    memset(&g, 0, sizeof g);
    mp_exfat_opts o;
    memset(&o, 0, sizeof o);
    o.verify_progress.fn = log_progress;
    o.verify_progress.ctx = &g;
    snprintf(p, sizeof p, XV "/finish.exfat");
    MP_CHECK(mpt_exfat_tiny(p, &o, 0) == 0);
    MP_CHECK(g.calls >= 1);
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK(mp_exfat_verify_quick(p, NULL, NULL, &r, &e) == MP_QV_CHECKED);
    MP_CHECK_EQ_U64(g.done, g.total);
    MP_CHECK_EQ_U64(g.total, r.total);
    mp_qv_report_free(&r);
    // a read-back that is cancelled stops the image, and the file goes
    mp_exfat_opts oc;
    memset(&oc, 0, sizeof oc);
    oc.verify_cancel.fn = cancel_now;
    snprintf(p, sizeof p, XV "/finish_fail.exfat");
    MP_CHECK(mpt_exfat_tiny(p, &oc, 0) == -1);
    MP_CHECK_EQ_U64(mp_path_kind(p), 0);
}

// The sink's own vol_header, which damage_header calls with volume 0's CRC flipped.
static int (*real_header)(void *ctx, uint32_t vol, const uint8_t hdr[64], mp_err *e);

static int damage_header(void *ctx, uint32_t vol, const uint8_t hdr[64], mp_err *e) {
    uint8_t h[64];
    memcpy(h, hdr, 64);
    if (vol == 0) h[60] ^= 1;
    return real_header(ctx, vol, h, e);
}

// The tiny tree into the image at path with o, volume 0's header damaged on its way when damage: finish's return,
// and the output's code and error.
static int tiny_codes(const char *path, const mp_exfat_opts *o, int damage, const char **code, mp_err *e) {
    mpt_tiny t;
    *code = NULL;
    if (mpt_tiny_build(&t, 0) != 0) {
        mpt_tiny_free(&t);
        return -2;
    }
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    int rc = -2;
    if (mp_pack_out_exfat(path, o, &out, e) == 0) {
        real_header = out.zpk.vol_header;
        if (damage) out.zpk.vol_header = damage_header;
        rc = out.plan(out.ctx, &p, e) == 0 && mpt_xf_write(&out, t.it, t.n, &t.man, e) == 0 ? 0 : -1;
        *code = mp_pack_out_exfat_code(&out);
        out.destroy(out.ctx);
    }
    mpt_tiny_free(&t);
    return rc;
}

// A read-back that finds the image is not what was written is verify_failed; a cancelled one is a cancel, as any
// pack's: "cancelled" and no code. Both remove the file.
MP_TEST(read_back_codes) {
    char p[512];
    const char *code = NULL;
    mp_err e = {{0}};
    snprintf(p, sizeof p, XV "/codes_bad.exfat");
    MP_CHECK(tiny_codes(p, NULL, 1, &code, &e) == -1);
    MP_CHECK_STR(code, "verify_failed");
    MP_CHECK_CONTAINS(e.msg, "the image does not read back as it was written: ");
    MP_CHECK_CONTAINS(e.msg, "ampr_zstd-000.pak: header");
    MP_CHECK_EQ_U64(mp_path_kind(p), 0);
    // the same stream unharmed reads back
    snprintf(p, sizeof p, XV "/codes_good.exfat");
    MP_CHECK(tiny_codes(p, NULL, 0, &code, &e) == 0);
    MP_CHECK(code == NULL);
    MP_CHECK_EQ_U64(mp_path_kind(p), 1);
    mp_exfat_opts oc;
    memset(&oc, 0, sizeof oc);
    oc.verify_cancel.fn = cancel_now;
    snprintf(p, sizeof p, XV "/codes_cancel.exfat");
    e.msg[0] = 0;
    MP_CHECK(tiny_codes(p, &oc, 0, &code, &e) == -1);
    MP_CHECK(code == NULL);
    MP_CHECK_STR(e.msg, "cancelled");
    MP_CHECK_EQ_U64(mp_path_kind(p), 0);
}

int main(void) {
    MP_RUN(name_hashes);
    MP_RUN(name_hashes_cut_set);
    MP_RUN(quick_ok);
    MP_RUN(quick_file_byte);
    MP_RUN(quick_volume_header);
    MP_RUN(quick_volume_body);
    MP_RUN(quick_renamed);
    MP_RUN(quick_not_maxpack);
    MP_RUN(quick_layout);
    MP_RUN(quick_damaged_sums);
    MP_RUN(quick_cancel);
    MP_RUN(read_back_in_finish);
    MP_RUN(read_back_codes);
    MP_TEST_MAIN_END();
}
