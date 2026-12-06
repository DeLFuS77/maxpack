// SPDX-License-Identifier: GPL-3.0-or-later
// The plaintext outer PFS of a PS5 package (mp_pkg_outer.c), checked by hand against the offsets of
// outer_write.rs and kstuff's plaintext check (the reader test of the whole outer PFS waits for a
// CNT): the superblock's fields, the marker and the ICV; the five inodes, their direct and indirect
// records holding the digests given; the super-root, the flat path table and uroot; the geometry of
// upstream's tests; a 183 GiB image whose indirect tree, walked as the engine's reader walks it,
// covers every block once; the same bytes twice; the refusals.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/outer_write.rs at 0341b87.
// outer_geometry takes its values from upstream's the_layout_escalates_a_level_past_570_mib,
// the_descriptor_addresses_itself_only_when_it_must, a_large_image_uses_indirect_blocks and
// writes_and_reads_back_the_template; outer_fields' flat path table is flt.rs's
// writes_the_samples_outer_table, byte for byte.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_pkg_outer.h"
#include "mp_platform.h"
#include "mp_test.h"

#define BLK 0x10000ull
#define SIG 36u
#define PER 1820ull               // records to an indirect table
#define DINODE 0x2C8u
#define DIRECT_AT 0x64u
#define INDIRECT_AT 0x214u
#define GEN 1700000000ll          // gen_mtime of the tests

static uint64_t le(const uint8_t *p, int n) {
    uint64_t v = 0;
    for (int i = n - 1; i >= 0; i--) v = v << 8 | p[i];
    return v;
}

static int zero(const uint8_t *p, size_t n) {
    for (size_t i = 0; i < n; i++)
        if (p[i]) return 0;
    return 1;
}

static void sha3(const uint8_t *p, size_t n, uint8_t out[32]) { mp_sha3_256(p, n, out); }

// A digest that stands for block i's (no data behind it): splitmix64 of the index.
static uint64_t mix(uint64_t x) {
    x += 0x9E3779B97F4A7C15ull;
    x = (x ^ (x >> 30)) * 0xBF58476D1CE4E5B9ull;
    x = (x ^ (x >> 27)) * 0x94D049BB133111EBull;
    return x ^ (x >> 31);
}
static uint8_t (*synth(uint64_t n))[32] {
    uint8_t (*d)[32] = malloc((size_t)n * 32);
    if (!d) return NULL;
    for (uint64_t i = 0; i < n; i++)
        for (int k = 0; k < 4; k++) {
            uint64_t v = mix(i * 4 + (uint64_t)k);
            for (int b = 0; b < 8; b++) d[i][8 * k + b] = (uint8_t)(v >> (8 * b));
        }
    return d;
}

static void unhex(const char *h, uint8_t *out) {
    for (size_t i = 0; h[2 * i]; i++) {
        unsigned v;
        sscanf(h + 2 * i, "%2x", &v);
        out[i] = (uint8_t)v;
    }
}

// A {digest, block} record.
static void check_rec(const uint8_t *rec, const uint8_t digest[32], uint64_t block, const char *what) {
    if (memcmp(rec, digest, 32) != 0) MP_FAIL_("%s: digest differs", what);
    if (le(rec + 32, 4) != block) MP_FAIL_("%s: block %" PRIu64 " != %" PRIu64, what, le(rec + 32, 4), block);
}

// An inode's fixed fields and times (write_dinode).
static void check_inode(const uint8_t *ino, uint16_t mode, uint16_t nlink, uint32_t flags, uint64_t size,
                        uint64_t size2, uint32_t blocks, const char *what) {
    if (le(ino, 2) != mode) MP_FAIL_("%s: mode %#x", what, (unsigned)le(ino, 2));
    if (le(ino + 2, 2) != nlink) MP_FAIL_("%s: nlink %u", what, (unsigned)le(ino + 2, 2));
    if (le(ino + 4, 4) != flags) MP_FAIL_("%s: flags %#x", what, (unsigned)le(ino + 4, 4));
    if (le(ino + 8, 8) != size) MP_FAIL_("%s: size %" PRIu64, what, le(ino + 8, 8));
    if (le(ino + 0x10, 8) != size2) MP_FAIL_("%s: second size %" PRIu64, what, le(ino + 0x10, 8));
    for (int t = 0; t < 4; t++) {
        if ((int64_t)le(ino + 0x18 + 8 * t, 8) != GEN) MP_FAIL_("%s: time %d", what, t);
        if (le(ino + 0x38 + 4 * t, 4) != 0) MP_FAIL_("%s: nanoseconds %d", what, t);
    }
    if (!zero(ino + 0x48, 0x18)) MP_FAIL_("%s: bytes 0x48-0x60 not zero", what);
    if (le(ino + 0x60, 4) != blocks) MP_FAIL_("%s: blocks %" PRIu64, what, le(ino + 0x60, 4));
}

typedef struct {
    const char *name;
    uint32_t inode, kind;
} dent;

// A folder's entries (inner.rs dirents_bytes): inode, kind, name length, entry size, the name padded
// to 8 bytes; then zeros to the block's end.
static void check_dents(const uint8_t *b, const dent *v, size_t n, const char *what) {
    size_t at = 0;
    for (size_t i = 0; i < n; i++) {
        size_t nl = strlen(v[i].name), size = (nl + 17 + 7) / 8 * 8;
        if (le(b + at, 4) != v[i].inode || le(b + at + 4, 4) != v[i].kind || le(b + at + 8, 4) != nl ||
            le(b + at + 12, 4) != size || memcmp(b + at + 16, v[i].name, nl) != 0 || !zero(b + at + 16 + nl, size - 16 - nl))
            MP_FAIL_("%s: entry %zu (%s)", what, i, v[i].name);
        at += size;
    }
    if (!zero(b + at, BLK - at)) MP_FAIL_("%s: bytes after the entries", what);
}

static mp_pkg_outer *make(uint64_t inner_blocks, uint64_t naps_len) {
    mp_pkg_outer *o = NULL;
    mp_err e = {{0}};
    if (mp_pkg_outer_new(inner_blocks * BLK, naps_len, GEN, &o, &e) != 0) {
        MP_FAIL_("%" PRIu64 " blocks, a map of %" PRIu64 " bytes: %s", inner_blocks, naps_len, e.msg);
        return NULL;
    }
    return o;
}

// The metadata of o over synthetic digests; NULL on failure.
static uint8_t *meta_of(mp_pkg_outer *o, uint8_t (**dig)[32], size_t *len) {
    mp_err e = {{0}};
    uint8_t *meta = NULL;
    *dig = synth(mp_pkg_outer_data_blocks(o));
    if (!*dig || mp_pkg_outer_metadata(o, (const uint8_t (*)[32]) * dig, &meta, len, &e) != 0) {
        MP_FAIL_("metadata: %s", e.msg);
        return NULL;
    }
    return meta;
}

MP_TEST(outer_fields) {
    const uint64_t n = 20, naps_len = 2 * BLK + 432, nd = n + 3;
    // The inner image and the map, patterned; each block's digest as it is stored (the map's last
    // block padded with zeros).
    uint8_t *data = calloc((size_t)(nd * BLK), 1);
    uint8_t (*dig)[32] = malloc((size_t)nd * 32);
    MP_CHECK(data && dig);
    if (!data || !dig) return;
    for (uint64_t i = 0; i < n * BLK; i++) data[i] = (uint8_t)(i % 251 + i / BLK);
    for (uint64_t i = 0; i < naps_len; i++) data[n * BLK + i] = (uint8_t)(9 + i % 7);
    for (uint64_t i = 0; i < nd; i++) sha3(data + i * BLK, BLK, dig[i]);

    mp_pkg_outer *o = make(n, naps_len);
    if (!o) return;
    MP_CHECK_EQ_U64(mp_pkg_outer_data_blocks(o), nd);
    MP_CHECK_EQ_U64(mp_pkg_outer_sb_block(o), nd);
    // the superblock, the inode table, the super-root, the flat path table, one indirect table, uroot
    MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), nd + 6);
    MP_CHECK(mp_pkg_outer_superblock(o) == NULL);
    uint8_t *meta = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_outer_metadata(o, (const uint8_t (*)[32])dig, &meta, &len, &e) == 0);
    MP_CHECK_EQ_U64(len, 6 * BLK);
    if (!meta || len != 6 * BLK) return;
    const uint64_t sbb = nd, ndblock = nd + 6;
    const uint8_t *sb = meta, *tab = meta + BLK, *sroot = meta + 2 * BLK, *flt = meta + 3 * BLK,
                  *ind = meta + 4 * BLK, *uroot = meta + 5 * BLK;
    uint8_t d[32];

    // The superblock, field by field (metadata_blocks), and what kstuff's plaintext check reads.
    MP_CHECK_EQ_U64(le(sb + 0x00, 8), 2);
    MP_CHECK_EQ_U64(le(sb + 0x08, 8), 20130315);
    MP_CHECK(le(sb + 0x08, 8) > 0x01332A0Aull);
    MP_CHECK_EQ_U64(sb[0x1A], 1);
    MP_CHECK_EQ_U64(le(sb + 0x1C, 2), 0x0D);
    MP_CHECK_EQ_U64(le(sb + 0x20, 8), 0x10000);
    MP_CHECK_EQ_U64(le(sb + 0x28, 8), 1);
    MP_CHECK_EQ_U64(le(sb + 0x30, 8), 5);
    MP_CHECK_EQ_U64(le(sb + 0x38, 8), ndblock);
    MP_CHECK_EQ_U64(le(sb + 0x40, 8), 1);
    MP_CHECK_EQ_U64(le(sb + 0x50, 2), 0);
    MP_CHECK_EQ_U64(le(sb + 0x52, 2), 1);
    MP_CHECK_EQ_U64(le(sb + 0x58, 8), BLK);
    MP_CHECK_EQ_U64(le(sb + 0x60, 8), BLK);
    for (int t = 0; t < 4; t++) {
        MP_CHECK((int64_t)le(sb + 0x68 + 8 * t, 8) == GEN);
        MP_CHECK_EQ_U64(le(sb + 0x88 + 4 * t, 4), 0);
    }
    MP_CHECK_EQ_U64(le(sb + 0xB0, 8), 1);
    sha3(tab, BLK, d);
    MP_CHECK(memcmp(sb + 0xB8, d, 32) == 0);
    MP_CHECK_EQ_U64(le(sb + 0xD8, 8), sbb + 1);
    MP_CHECK(zero(sb + 0xE0, 0x36C - 0xE0));
    MP_CHECK_EQ_U64(le(sb + 0x36C, 4), 1);
    MP_CHECK(memcmp(sb + 0x370, MP_PKG_MARKER, 16) == 0);
    MP_CHECK(memcmp(sb + 0x370, "PPRPLAIN-NOAUTH!", 16) == 0);
    {
        uint8_t region[0x5A0];
        memcpy(region, sb, sizeof region);
        memset(region + 0x380, 0, 32);
        sha3(region, sizeof region, d);
        MP_CHECK(memcmp(sb + 0x380, d, 32) == 0);
    }
    MP_CHECK(zero(sb + 0x3A0, BLK - 0x3A0));
    MP_CHECK(mp_pkg_outer_superblock(o) != NULL);
    MP_CHECK(mp_pkg_outer_superblock(o) && memcmp(mp_pkg_outer_superblock(o), sb, BLK) == 0);

    // The inode table: the five inodes, nothing after them.
    sha3(sroot, BLK, d);
    check_inode(tab, 0x416D, 1, 0x2000C, BLK, BLK, 1, "super-root");
    check_rec(tab + DIRECT_AT, d, sbb + 2, "super-root direct 0");
    MP_CHECK(zero(tab + DIRECT_AT + SIG, DINODE - DIRECT_AT - SIG));
    sha3(flt, BLK, d);
    check_inode(tab + DINODE, 0x816D, 1, 0x2000C, 0x60, 0x60, 1, "flat path table");
    check_rec(tab + DINODE + DIRECT_AT, d, sbb + 3, "flat path table direct 0");
    MP_CHECK(zero(tab + DINODE + DIRECT_AT + SIG, DINODE - DIRECT_AT - SIG));
    sha3(uroot, BLK, d);
    check_inode(tab + 2 * DINODE, 0x416D, 3, 0xC, BLK, BLK, 1, "uroot");
    check_rec(tab + 2 * DINODE + DIRECT_AT, d, ndblock - 1, "uroot direct 0");
    MP_CHECK(zero(tab + 2 * DINODE + DIRECT_AT + SIG, DINODE - DIRECT_AT - SIG));

    const uint8_t *img = tab + 3 * DINODE;
    check_inode(img, 0x816D, 1, 0xD, n * BLK, n * BLK, (uint32_t)n, "pfs_image.dat");
    for (unsigned i = 0; i < 12; i++) check_rec(img + DIRECT_AT + SIG * i, dig[i], i, "pfs_image.dat direct");
    sha3(ind, BLK, d);
    check_rec(img + INDIRECT_AT, d, sbb + 4, "pfs_image.dat indirect 0");
    MP_CHECK(zero(img + INDIRECT_AT + SIG, 4 * SIG));
    MP_CHECK(zero(img + INDIRECT_AT + 5 * SIG, DINODE - INDIRECT_AT - 5 * SIG));
    // its indirect table: blocks 12 to 19, then zeros
    for (unsigned k = 0; k < n - 12; k++) check_rec(ind + SIG * k, dig[12 + k], 12 + k, "indirect table record");
    MP_CHECK(zero(ind + SIG * (n - 12), BLK - SIG * (n - 12)));

    const uint8_t *nap = tab + 4 * DINODE;
    check_inode(nap, 0x816D, 1, 0xD, naps_len, naps_len, 3, "naps_pkg_layout.dat");
    for (unsigned k = 0; k < 3; k++) check_rec(nap + DIRECT_AT + SIG * k, dig[n + k], n + k, "naps direct");
    MP_CHECK(zero(nap + DIRECT_AT + 3 * SIG, DINODE - DIRECT_AT - 3 * SIG));
    MP_CHECK(zero(tab + 5 * DINODE, BLK - 5 * DINODE));

    // The super-root's entries, uroot's, and the flat path table byte for byte as both samples carry
    // it (flt.rs writes_the_samples_outer_table).
    static const dent root_v[] = {{"inode_flat_path_table", 1, 2}, {"uroot", 2, 3}};
    check_dents(sroot, root_v, 2, "super-root");
    static const dent uroot_v[] = {{".", 2, 4}, {"..", 2, 5}, {"pfs_image.dat", 3, 2}, {"naps_pkg_layout.dat", 4, 2}};
    check_dents(uroot, uroot_v, 4, "uroot");
    uint8_t want[0x60];
    unhex("0100000010000000400000000000000000000000000000000000000000000000"
          "7f464c54000000000000000002000000514fa226ab8aca924dc41ba461b7bb09"
          "014715d8bd2756a60300000000000000afecec1d7af683c60400000000010000",
          want);
    MP_CHECK(memcmp(flt, want, sizeof want) == 0);
    MP_CHECK(zero(flt + sizeof want, BLK - sizeof want));
    free(meta);
    mp_pkg_outer_free(o);

    // A Kraken image records the mount it expands to as its second size; the first stays inner_len.
    o = make(n, naps_len);
    if (o) {
        mp_pkg_outer_set_mount(o, 7 * n * BLK);
        MP_CHECK(mp_pkg_outer_metadata(o, (const uint8_t (*)[32])dig, &meta, &len, &e) == 0);
        if (meta) {
            check_inode(meta + BLK + 3 * DINODE, 0x816D, 1, 0xD, n * BLK, 7 * n * BLK, (uint32_t)n, "pfs_image.dat (Kraken)");
            free(meta);
        }
        mp_pkg_outer_free(o);
    }
    free(dig);
    free(data);
}

// Where a table is: block b of the outer image in meta (which starts at the superblock).
#define AT(meta, sbb, b) ((meta) + ((b) - (sbb)) * BLK)

MP_TEST(outer_geometry) {
    uint8_t (*dig)[32] = NULL;
    size_t len = 0;
    uint8_t *meta;
    mp_pkg_outer *o;

    // writes_and_reads_back_the_template: 3 blocks and a 432-byte map make 9, the superblock at 4.
    if ((o = make(3, 432))) {
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), 9);
        MP_CHECK_EQ_U64(mp_pkg_outer_sb_block(o), 4);
        // no indirect table: three direct records, the map's one at block 3, uroot at block 8
        if ((meta = meta_of(o, &dig, &len))) {
            const uint8_t *img = meta + BLK + 3 * DINODE, *nap = meta + BLK + 4 * DINODE;
            uint8_t d[32];
            MP_CHECK_EQ_U64(len, 5 * BLK);
            MP_CHECK_EQ_U64(le(img + 0x60, 4), 3);
            for (unsigned i = 0; i < 3; i++) check_rec(img + DIRECT_AT + SIG * i, dig[i], i, "small direct");
            MP_CHECK(zero(img + DIRECT_AT + 3 * SIG, DINODE - DIRECT_AT - 3 * SIG));
            check_rec(nap + DIRECT_AT, dig[3], 3, "small map direct");
            MP_CHECK(zero(nap + DIRECT_AT + SIG, DINODE - DIRECT_AT - SIG));
            sha3(AT(meta, 4, 8), BLK, d);
            check_rec(meta + BLK + 2 * DINODE + DIRECT_AT, d, 8, "small uroot");
            MP_CHECK_EQ_U64(le(meta + 0x38, 8), 9);
            free(meta);
        }
        free(dig);
        mp_pkg_outer_free(o);
    }
    // a_large_image_uses_indirect_blocks: 20 + 1 map block, then superblock, inode table, root, flat
    // path table: the first indirect table is block 25, of 27.
    if ((o = make(20, 432))) {
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), 27);
        if ((meta = meta_of(o, &dig, &len))) {
            MP_CHECK_EQ_U64(le(meta + BLK + 3 * DINODE + INDIRECT_AT + 32, 4), 25);
            free(meta);
        }
        free(dig);
        mp_pkg_outer_free(o);
    }
    // the_layout_escalates_a_level_past_570_mib: 12 + 1820 blocks take one table; one block more
    // takes the second slot (one data table, one child, one root), the slots 2 apart.
    if ((o = make(12 + PER, 432))) {
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), mp_pkg_outer_sb_block(o) + 4 + 1 + 1);
        mp_pkg_outer_free(o);
    }
    if ((o = make(12 + PER + 1, 432))) {
        uint64_t sbb = mp_pkg_outer_sb_block(o);
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), sbb + 4 + 3 + 1);
        if ((meta = meta_of(o, &dig, &len))) {
            const uint8_t *img = meta + BLK + 3 * DINODE;
            MP_CHECK_EQ_U64(le(img + INDIRECT_AT + 32, 4), sbb + 4);
            MP_CHECK_EQ_U64(le(img + INDIRECT_AT + SIG + 32, 4), sbb + 6);
            MP_CHECK(zero(img + INDIRECT_AT + 2 * SIG, 3 * SIG));
            // the second slot's root names its one child, which names block 12 + 1820
            const uint8_t *root = AT(meta, sbb, sbb + 6), *child = AT(meta, sbb, sbb + 5);
            uint8_t d[32];
            sha3(child, BLK, d);
            check_rec(root, d, sbb + 5, "level 2 root");
            MP_CHECK(zero(root + SIG, BLK - SIG));
            check_rec(child, dig[12 + PER], 12 + PER, "level 2 child");
            MP_CHECK(zero(child + SIG, BLK - SIG));
            free(meta);
        }
        free(dig);
        mp_pkg_outer_free(o);
    }
    // Two slots' exact capacity: 1 + 1820 + 1 tables; one block more opens the third slot (3 more).
    if ((o = make(12 + PER + PER * PER, BLK))) {
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), mp_pkg_outer_sb_block(o) + 4 + 1 + PER + 1 + 1);
        mp_pkg_outer_free(o);
    }
    if ((o = make(12 + PER + PER * PER + 1, BLK))) {
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), mp_pkg_outer_sb_block(o) + 4 + 1 + PER + 1 + 3 + 1);
        mp_pkg_outer_free(o);
    }

    // the_descriptor_addresses_itself_only_when_it_must: twelve map blocks still fit the direct
    // slots; a thirteenth gets a table of its own, after the image's, uroot closing the image.
    if ((o = make(20, 12 * BLK))) {
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), 32 + 4 + 1 + 1);
        mp_pkg_outer_free(o);
    }
    if ((o = make(20, 12 * BLK + 1))) {
        uint64_t ndblock = mp_pkg_outer_blocks(o), sbb = mp_pkg_outer_sb_block(o);
        MP_CHECK_EQ_U64(sbb, 33);
        MP_CHECK_EQ_U64(ndblock, 33 + 4 + 1 + 1 + 1);
        if ((meta = meta_of(o, &dig, &len))) {
            const uint8_t *nap = meta + BLK + 4 * DINODE, *t = AT(meta, sbb, ndblock - 2);
            uint8_t d[32];
            MP_CHECK_EQ_U64(le(nap + 0x60, 4), 13);
            MP_CHECK_EQ_U64(le(nap + 8, 8), 12 * BLK + 1);
            for (unsigned k = 0; k < 12; k++) check_rec(nap + DIRECT_AT + SIG * k, dig[20 + k], 20 + k, "naps direct");
            sha3(t, BLK, d);
            check_rec(nap + INDIRECT_AT, d, ndblock - 2, "naps indirect 0");
            MP_CHECK(zero(nap + INDIRECT_AT + SIG, 4 * SIG));
            // the map's own table names its 13th block, which lives at naps_block + 12
            check_rec(t, dig[20 + 12], 20 + 12, "naps table record");
            MP_CHECK(zero(t + SIG, BLK - SIG));
            // the image's table comes first
            MP_CHECK_EQ_U64(le(meta + BLK + 3 * DINODE + INDIRECT_AT + 32, 4), sbb + 4);
            sha3(AT(meta, sbb, ndblock - 1), BLK, d);
            check_rec(meta + BLK + 2 * DINODE + DIRECT_AT, d, ndblock - 1, "uroot last");
            free(meta);
        }
        free(dig);
        mp_pkg_outer_free(o);
    }
    // A whole level of the map fits one table; one block more needs a second level.
    if ((o = make(20, (12 + PER + 1) * BLK))) {
        uint64_t sbb = mp_pkg_outer_sb_block(o);
        MP_CHECK_EQ_U64(mp_pkg_outer_blocks(o), sbb + 4 + 1 + 3 + 1);
        if ((meta = meta_of(o, &dig, &len))) {
            const uint8_t *nap = meta + BLK + 4 * DINODE;
            MP_CHECK_EQ_U64(le(nap + INDIRECT_AT + 32, 4), sbb + 5);
            MP_CHECK_EQ_U64(le(nap + INDIRECT_AT + SIG + 32, 4), sbb + 7);
            // the second level's child names the map's last block
            check_rec(AT(meta, sbb, sbb + 6), dig[20 + 12 + PER], 20 + 12 + PER, "naps level 2 child");
            free(meta);
        }
        free(dig);
        mp_pkg_outer_free(o);
    }
}

// mp_fpkg.c's walk_tree: the data blocks under a table `depth` levels deep, each record's digest
// checked against its child (a table's SHA3, a data block's given digest).
typedef struct {
    const uint8_t *meta;
    uint64_t sbb, first_table, end_table, inner;
    const uint8_t (*dig)[32];
    uint8_t *seen;          // per data block
    uint8_t *table_seen;    // per table
    uint64_t n, want;
    int bad;
} walker;

static void walk(walker *w, uint64_t block, int depth) {
    if (block < w->first_table || block >= w->end_table) {
        w->bad = 1;
        return;
    }
    if (w->table_seen[block - w->first_table]++) w->bad = 1;
    const uint8_t *t = AT(w->meta, w->sbb, block);
    size_t i = 0;
    for (; i < PER && w->n < w->want && !w->bad; i++) {
        const uint8_t *rec = t + SIG * i;
        uint64_t child = le(rec + 32, 4);
        if (depth == 1) {
            if (child >= w->inner || memcmp(rec, w->dig[child], 32) != 0) {
                w->bad = 1;
                return;
            }
            w->seen[child]++;
            w->n++;
        } else {
            uint8_t d[32];
            if (child < w->first_table || child >= w->end_table) {
                w->bad = 1;
                return;
            }
            sha3(AT(w->meta, w->sbb, child), BLK, d);
            if (memcmp(rec, d, 32) != 0) {
                w->bad = 1;
                return;
            }
            walk(w, child, depth - 1);
        }
    }
    if (!zero(t + SIG * i, BLK - SIG * i)) w->bad = 1;   // nothing past the last record
}

MP_TEST(outer_big) {
    // About 183 GiB of stored image, digests only (96 MB), and a 2-block map.
    const uint64_t n = 3000000, naps_len = BLK + 5;
    mp_pkg_outer *o = make(n, naps_len);
    if (!o) return;
    const uint64_t sbb = mp_pkg_outer_sb_block(o), ndblock = mp_pkg_outer_blocks(o);
    // 12 direct; slot 0: one table of 1820; slot 1: 1648 tables and their root
    MP_CHECK_EQ_U64(sbb, n + 2);
    MP_CHECK_EQ_U64(ndblock, sbb + 4 + 1 + 1648 + 1 + 1);
    uint8_t (*dig)[32] = synth(n + 2);
    uint8_t *seen = calloc((size_t)n, 1), *table_seen = calloc(1650, 1);
    MP_CHECK(dig && seen && table_seen);
    if (!dig || !seen || !table_seen) {
        free(dig);
        free(seen);
        free(table_seen);
        mp_pkg_outer_free(o);
        return;
    }
    uint8_t *meta = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    uint64_t t0 = mp_now_ns();
    MP_CHECK(mp_pkg_outer_metadata(o, (const uint8_t (*)[32])dig, &meta, &len, &e) == 0);
    double secs = (double)(mp_now_ns() - t0) / 1e9;
    fprintf(stderr, "outer_big: %" PRIu64 " blocks, %zu bytes of metadata in %.2f s\n", n, len, secs);
    MP_CHECK(secs < 10.0);
    MP_CHECK_EQ_U64(len, (ndblock - sbb) * BLK);
    if (meta) {
        const uint8_t *img = meta + BLK + 3 * DINODE;
        MP_CHECK_EQ_U64(le(img + 8, 8), n * BLK);
        MP_CHECK_EQ_U64(le(img + 0x60, 4), n);
        walker w = {meta, sbb, sbb + 4, ndblock - 1, n, (const uint8_t (*)[32])dig, seen, table_seen, 0, n, 0};
        for (unsigned k = 0; k < 12; k++) {
            uint64_t b = le(img + DIRECT_AT + SIG * k + 32, 4);
            MP_CHECK(b < n && memcmp(img + DIRECT_AT + SIG * k, dig[b], 32) == 0);
            if (b < n) seen[b]++;
            w.n++;
        }
        for (int level = 0; level < 5 && w.n < w.want && !w.bad; level++) {
            const uint8_t *rec = img + INDIRECT_AT + SIG * (unsigned)level;
            uint64_t root = le(rec + 32, 4);
            uint8_t d[32];
            if (root < w.first_table || root >= w.end_table) {
                w.bad = 1;
                break;
            }
            sha3(AT(meta, sbb, root), BLK, d);
            MP_CHECK(memcmp(rec, d, 32) == 0);
            walk(&w, root, level + 1);
        }
        MP_CHECK(!w.bad);
        MP_CHECK_EQ_U64(w.n, n);
        uint64_t once = 0, tables = 0;
        for (uint64_t i = 0; i < n; i++) once += seen[i] == 1;
        for (uint64_t i = 0; i < 1650; i++) tables += table_seen[i] == 1;
        MP_CHECK_EQ_U64(once, n);
        MP_CHECK_EQ_U64(tables, 1650);
        MP_CHECK(zero(img + INDIRECT_AT + 2 * SIG, 3 * SIG));
        free(meta);
    }
    free(table_seen);
    free(seen);
    free(dig);
    mp_pkg_outer_free(o);
}

MP_TEST(outer_deterministic) {
    // Two indirect levels in the image and a map past its direct slots: the same inputs, the same
    // bytes; another gen_mtime, other bytes.
    const uint64_t n = 12 + PER + 100, naps_len = 14 * BLK - 3;
    uint8_t (*dig)[32] = NULL;
    size_t len[3] = {0, 0, 0};
    uint8_t *meta[3] = {NULL, NULL, NULL};
    mp_pkg_outer *o[3] = {NULL, NULL, NULL};
    mp_err e = {{0}};
    for (int k = 0; k < 3; k++)
        MP_CHECK(mp_pkg_outer_new(n * BLK, naps_len, k == 2 ? GEN + 1 : GEN, &o[k], &e) == 0);
    if (!o[0] || !o[1] || !o[2]) goto done;
    dig = synth(mp_pkg_outer_data_blocks(o[0]));
    if (!dig) goto done;
    for (int k = 0; k < 3; k++)
        MP_CHECK(mp_pkg_outer_metadata(o[k], (const uint8_t (*)[32])dig, &meta[k], &len[k], &e) == 0);
    if (!meta[0] || !meta[1] || !meta[2]) goto done;
    MP_CHECK_EQ_U64(len[0], len[1]);
    MP_CHECK(len[0] == len[1] && memcmp(meta[0], meta[1], len[0]) == 0);
    MP_CHECK(memcmp(mp_pkg_outer_superblock(o[0]), mp_pkg_outer_superblock(o[1]), BLK) == 0);
    MP_CHECK(len[0] == len[2] && memcmp(meta[0], meta[2], len[0]) != 0);
    // the same object again: the same bytes
    free(meta[1]);
    meta[1] = NULL;
    MP_CHECK(mp_pkg_outer_metadata(o[0], (const uint8_t (*)[32])dig, &meta[1], &len[1], &e) == 0);
    MP_CHECK(meta[1] && len[1] == len[0] && memcmp(meta[0], meta[1], len[0]) == 0);
done:
    for (int k = 0; k < 3; k++) {
        free(meta[k]);
        mp_pkg_outer_free(o[k]);
    }
    free(dig);
}

MP_TEST(outer_refusals) {
    mp_pkg_outer *o = NULL;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_outer_new(0, 432, GEN, &o, &e) != 0 && o == NULL);
    MP_CHECK_CONTAINS(e.msg, "whole number of 64 KiB blocks");
    MP_CHECK(mp_pkg_outer_new(BLK + 16, 432, GEN, &o, &e) != 0 && o == NULL);
    MP_CHECK_CONTAINS(e.msg, "whole number of 64 KiB blocks");
    MP_CHECK(mp_pkg_outer_new(BLK, 0, GEN, &o, &e) != 0 && o == NULL);
    MP_CHECK_CONTAINS(e.msg, "layout map is empty");
    // the records' block field is 32-bit
    MP_CHECK(mp_pkg_outer_new((1ull << 32) * BLK, 432, GEN, &o, &e) != 0 && o == NULL);
    MP_CHECK_CONTAINS(e.msg, "past what a dinode can describe");
    MP_CHECK(mp_pkg_outer_new(BLK, (1ull << 32) * BLK, GEN, &o, &e) != 0 && o == NULL);
    MP_CHECK_CONTAINS(e.msg, "past what a dinode addresses");
    MP_CHECK(mp_pkg_outer_new(0xFFFFFFF0ull * BLK, 432, GEN, &o, &e) != 0 && o == NULL);
    MP_CHECK_CONTAINS(e.msg, "32-bit block");
    // no digests
    MP_CHECK(mp_pkg_outer_new(BLK, 432, GEN, &o, &e) == 0);
    if (o) {
        uint8_t *meta = (uint8_t *)1;
        size_t len = 1;
        MP_CHECK(mp_pkg_outer_metadata(o, NULL, &meta, &len, &e) != 0);
        MP_CHECK(meta == NULL && len == 0);
        MP_CHECK(mp_pkg_outer_superblock(o) == NULL);
        mp_pkg_outer_free(o);
    }
    mp_pkg_outer_free(NULL);
}

int main(void) {
    MP_RUN(outer_fields);
    MP_RUN(outer_geometry);
    MP_RUN(outer_big);
    MP_RUN(outer_deterministic);
    MP_RUN(outer_refusals);
    MP_TEST_MAIN_END();
}
