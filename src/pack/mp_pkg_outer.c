// SPDX-License-Identifier: GPL-3.0-or-later
// The outer PFS of a PS5 package, stored in the clear (see mp_pkg_outer.h): outer_write.rs's layout,
// indirect_layout, naps_indirect_layout, cover, build_table, max_inner_blocks, metadata_blocks,
// superblock_icv and write_dinode, for ImageMode::PlaintextNoAuth only (no AES-XTS, no key). The flat
// path table is mp_pkg_flt_write (flt.rs write), its hash mp_flt_hash (flt.rs hash_path).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/outer_write.rs at 0341b87.
//
// On purpose unlike upstream:
// - every date is a parameter (gen_mtime, nanoseconds 0), where upstream writes 0 in its plaintext
//   build (stream.rs image_time) and the build time in its native one; the package writer gives 0
//   (D11), so its dates are upstream's plaintext ones;
// - the seed slot holds MP_PKG_MARKER, always: nothing is derived from it (upstream derives the XTS
//   keys from a random seed only in the native mode);
// - the caller gives the map's block digests (digests[inner_blocks + k]) with the image's, where
//   metadata_blocks takes the map's bytes and digests them itself; the bytes returned start at the
//   superblock, the map being data;
// - an empty map is refused (upstream lays one block out for it and then fails its own block count);
//   an outer image past 2^32 - 1 blocks is refused (upstream would truncate the 32-bit block fields);
// - the tables are written straight into their blocks: a table's block is known before its children
//   are built (its subtree's other tables take the blocks just before it, tables_of), so no map of
//   digests by block is kept.
#include "mp_pkg_outer.h"

#include <inttypes.h>
#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_pkg_inner.h"
#include "mp_playgo.h"

#define BLOCK 0x10000ull                              // crate::BLOCK
#define DINODES 5u                                    // outer_write.rs DINODES
#define DINODE_LEN 0x2C8u                             // DINODE_LEN: one signed 32-bit dinode
#define DIRECT_AT 0x64u                               // DIRECT_AT: the first direct record
#define DIRECT_SLOTS 12u                              // DIRECT_SLOTS
#define INDIRECT_SLOTS 5u                             // INDIRECT_SLOTS
#define SIG 36u                                       // a {SHA3-256, u32 block} record
#define INDIRECT_AT (DIRECT_AT + DIRECT_SLOTS * SIG)  // INDIRECT_AT (0x214)
#define PER_INDIRECT (BLOCK / SIG)                    // PER_INDIRECT: 1820 records to a table

// plan.rs: dirent kinds.
#define DIRENT_FILE 2
#define DIRENT_DIR 3
#define DIRENT_DOT 4
#define DIRENT_DOTDOT 5

// The outer template's modes (0o40555, 0o100555) and flags.
#define MODE_DIR 0x416Du
#define MODE_FILE 0x816Du
#define FLAGS_TABLE 0x2000Cu
#define FLAGS_UROOT 0xCu
#define FLAGS_FILE 0xDu

// IndirectLayout: the tables of one file, numbered on from first; slots[k] the root of level k.
typedef struct {
    uint64_t first, ntables;
    uint64_t slots[INDIRECT_SLOTS];
    unsigned nslots;
} ilayout;

struct mp_pkg_outer {
    uint64_t inner_blocks, naps_len, naps_blocks, mount;
    int64_t gen_mtime;
    // Layout: naps_block, superblock_block, table_block, root_block, flt_block, uroot_block, ndblock.
    uint64_t naps_block, sb_block, table_block, root_block, flt_block, uroot_block, ndblock;
    ilayout indirect, naps_indirect;
    int have_sb;
    uint8_t sb[BLOCK];
};

static void wr16(uint8_t *p, uint16_t v) {
    p[0] = (uint8_t)v;
    p[1] = (uint8_t)(v >> 8);
}
static void wr32(uint8_t *p, uint32_t v) {
    for (int k = 0; k < 4; k++) p[k] = (uint8_t)(v >> (8 * k));
}
static void wr64(uint8_t *p, uint64_t v) {
    for (int k = 0; k < 8; k++) p[k] = (uint8_t)(v >> (8 * k));
}

// PER_INDIRECT^k, k <= 5 (1820^5 < 2^55: no overflow).
static uint64_t per_pow(unsigned k) {
    uint64_t v = 1;
    while (k--) v *= PER_INDIRECT;
    return v;
}

// max_inner_blocks: the twelve direct slots and every indirect level's span, capped at the 32-bit
// block field.
static uint64_t max_inner_blocks(void) {
    uint64_t cover = DIRECT_SLOTS;
    for (unsigned level = 0; level < INDIRECT_SLOTS; level++) cover += per_pow(level + 1);
    return cover < UINT32_MAX ? cover : UINT32_MAX;
}

// The tables build_table makes for `data` blocks at `level`: the table and its children's.
static uint64_t tables_of(unsigned level, uint64_t data) {
    if (level == 0) return 1;
    uint64_t per = per_pow(level), full = data / per, rest = data % per;
    return 1 + full * tables_of(level - 1, per) + (rest ? tables_of(level - 1, rest) : 0);
}

// Writes the tables, when meta is given; else only counts them.
typedef struct {
    uint8_t *meta;                  // blocks from sb_block on
    uint64_t sb_block;
    const uint8_t (*digests)[32];   // the data blocks'
    uint64_t next;                  // the next table's block
    int naps;                       // the map's tables, not the image's
    uint64_t naps_block, inner_blocks;
} builder;

// build_table: the table covering `data` blocks from first_data at `level` (0: data records), its
// children first; its block, and its digest in digest when writing. An image's records name its
// blocks by their index; the map's name naps_block + k for its block k.
static uint64_t build_table(builder *m, unsigned level, uint64_t first_data, uint64_t data, uint8_t digest[32]) {
    uint64_t block = m->next + tables_of(level, data) - 1;   // children before parents
    uint8_t *t = m->meta ? m->meta + (block - m->sb_block) * BLOCK : NULL;
    if (level == 0) {
        // data <= PER_INDIRECT: only the last table of a file is partial
        for (uint64_t k = 0; t && k < data; k++) {
            uint64_t index = first_data + k;
            memcpy(t + SIG * k, m->digests[m->naps ? m->inner_blocks + index : index], 32);
            wr32(t + SIG * k + 32, (uint32_t)(m->naps ? m->naps_block + index : index));
        }
    } else {
        uint64_t per_child = per_pow(level), at = first_data, slot = 0;
        uint8_t d[32];
        while (at < first_data + data) {
            uint64_t take = first_data + data - at < per_child ? first_data + data - at : per_child;
            uint64_t child = build_table(m, level - 1, at, take, d);
            if (t) {
                memcpy(t + SIG * slot, d, 32);
                wr32(t + SIG * slot + 32, (uint32_t)child);
            }
            slot++;
            at += take;
        }
    }
    m->next = block + 1;
    if (t) mp_sha3_256(t, BLOCK, digest);
    return block;
}

// cover: the indirect levels over `blocks` blocks of one kind, from il->first (slot k a tree k + 1
// tables deep, spanning 1820^(k+1) blocks); with m->meta, also writes them and each slot's digest.
static int cover(builder *m, uint64_t blocks, ilayout *il, uint8_t (*slot_digest)[32]) {
    uint64_t remaining = blocks > DIRECT_SLOTS ? blocks - DIRECT_SLOTS : 0, first_data = DIRECT_SLOTS;
    uint8_t scratch[32];
    m->next = il->first;
    il->nslots = 0;
    for (unsigned level = 0; remaining; level++) {
        if (level >= INDIRECT_SLOTS) return -1;
        uint64_t span = per_pow(level + 1), take = span < remaining ? span : remaining;
        il->slots[il->nslots++] = build_table(m, level, first_data, take, slot_digest ? slot_digest[level] : scratch);
        first_data += take;
        remaining -= take;
    }
    il->ntables = m->next - il->first;
    return 0;
}

int mp_pkg_outer_new(uint64_t inner_len, uint64_t naps_len, int64_t gen_mtime, mp_pkg_outer **out, mp_err *e) {
    *out = NULL;
    if (inner_len == 0 || inner_len % BLOCK) {
        mp_err_set(e, "the inner image must be a non-empty whole number of 64 KiB blocks (%" PRIu64 " bytes)",
                   inner_len);
        return -1;
    }
    uint64_t inner_blocks = inner_len / BLOCK;
    if (inner_blocks > max_inner_blocks()) {
        mp_err_set(e, "an inner image of %" PRIu64 " blocks is past what a dinode can describe", inner_blocks);
        return -1;
    }
    if (naps_len == 0) {
        mp_err_set(e, "the layout map is empty");
        return -1;
    }
    // layout: the map runs on into as many blocks as its bytes need.
    uint64_t naps_blocks = naps_len / BLOCK + (naps_len % BLOCK != 0);
    if (naps_blocks > max_inner_blocks()) {
        mp_err_set(e,
                   "the outer layout descriptor needs %" PRIu64 " blocks (%" PRIu64
                   " bytes), past what a dinode addresses",
                   naps_blocks, naps_len);
        return -1;
    }
    mp_pkg_outer *o = calloc(1, sizeof *o);
    if (!o) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    o->inner_blocks = inner_blocks;
    o->naps_len = naps_len;
    o->naps_blocks = naps_blocks;
    o->mount = inner_len;
    o->gen_mtime = gen_mtime;
    uint64_t after_naps = inner_blocks + naps_blocks;
    builder m = {0};
    // indirect_layout from after the flat path table; naps_indirect_layout after it, nothing while
    // the map's twelve direct slots are enough. Within max_inner_blocks the five levels always do.
    o->indirect.first = after_naps + 4;
    int rc = cover(&m, inner_blocks, &o->indirect, NULL);
    o->naps_indirect.first = o->indirect.first + o->indirect.ntables;
    if (rc == 0 && naps_blocks > DIRECT_SLOTS) rc = cover(&m, naps_blocks, &o->naps_indirect, NULL);
    if (rc != 0) {
        mp_err_set(e, "an image of %" PRIu64 " blocks needs more indirect levels than a dinode has", inner_blocks);
        free(o);
        return -1;
    }
    o->naps_block = inner_blocks;
    o->sb_block = after_naps;
    o->table_block = after_naps + 1;
    o->root_block = after_naps + 2;
    o->flt_block = after_naps + 3;
    o->uroot_block = o->naps_indirect.first + o->naps_indirect.ntables;
    o->ndblock = o->uroot_block + 1;
    if (o->ndblock > UINT32_MAX) {
        mp_err_set(e, "an outer image of %" PRIu64 " blocks is past its 32-bit block numbers", o->ndblock);
        free(o);
        return -1;
    }
    *out = o;
    return 0;
}

void mp_pkg_outer_set_mount(mp_pkg_outer *o, uint64_t mount) { o->mount = mount; }

uint64_t mp_pkg_outer_data_blocks(const mp_pkg_outer *o) { return o->inner_blocks + o->naps_blocks; }
uint64_t mp_pkg_outer_sb_block(const mp_pkg_outer *o) { return o->sb_block; }
uint64_t mp_pkg_outer_blocks(const mp_pkg_outer *o) { return o->ndblock; }
const uint8_t *mp_pkg_outer_superblock(const mp_pkg_outer *o) { return o->have_sb ? o->sb : NULL; }

void mp_pkg_outer_layout_of(const mp_pkg_outer *o, mp_pkg_outer_layout *out) {
    out->naps = o->naps_block;
    out->table = o->table_block;
    out->root = o->root_block;
    out->flt = o->flt_block;
    out->uroot = o->uroot_block;
}

void mp_pkg_outer_free(mp_pkg_outer *o) { free(o); }

// DinodeRecord: direct record i is {dd[i], dblock + i}; indirect record k {id[k], islots[k]}.
typedef struct {
    uint16_t mode, nlink;
    uint32_t flags;
    uint64_t size, size_stored;
    uint32_t blocks;
    uint64_t dblock;
    const uint8_t (*dd)[32];
    unsigned nd;
    const uint64_t *islots;
    const uint8_t (*id)[32];
    unsigned ni;
} dinode_rec;

// write_dinode: the fixed fields, the time in the four seconds slots (nanoseconds 0), the block
// count at 0x60, the direct records from 0x64, the indirect ones from 0x214.
static void write_dinode(uint8_t *table, unsigned index, const dinode_rec *r, int64_t time) {
    uint8_t *ino = table + index * DINODE_LEN;
    wr16(ino, r->mode);
    wr16(ino + 2, r->nlink);
    wr32(ino + 4, r->flags);
    wr64(ino + 8, r->size);
    wr64(ino + 0x10, r->size_stored);
    for (int t = 0; t < 4; t++) wr64(ino + 0x18 + 8 * t, (uint64_t)time);
    for (int t = 0; t < 4; t++) wr32(ino + 0x38 + 4 * t, 0);
    wr32(ino + 0x60, r->blocks);
    for (unsigned i = 0; i < r->nd; i++) {
        memcpy(ino + DIRECT_AT + SIG * i, r->dd[i], 32);
        wr32(ino + DIRECT_AT + SIG * i + 32, (uint32_t)(r->dblock + i));
    }
    for (unsigned i = 0; i < r->ni; i++) {
        memcpy(ino + INDIRECT_AT + SIG * i, r->id[i], 32);
        wr32(ino + INDIRECT_AT + SIG * i + 32, (uint32_t)r->islots[i]);
    }
}

typedef struct {
    const char *name;
    uint32_t inode;
    int32_t kind;
} dent;

// inner.rs dirents_bytes for a list that fits one block (plan.rs dirent_extents never stretches an
// entry then): inode, kind, name length, entry size (16 bytes and the name, to 8), the name.
static void dirents_bytes(uint8_t *out, const dent *v, size_t n) {
    size_t at = 0;
    for (size_t i = 0; i < n; i++) {
        size_t len = strlen(v[i].name), size = (len + 17 + 7) / 8 * 8;
        wr32(out + at, v[i].inode);
        wr32(out + at + 4, (uint32_t)v[i].kind);
        wr32(out + at + 8, (uint32_t)len);
        wr32(out + at + 12, (uint32_t)size);
        memcpy(out + at + 16, v[i].name, len);
        at += size;
    }
}

// superblock_icv: SHA3-256 of the superblock's first 0x5A0 bytes with its own ICV field zeroed.
static void superblock_icv(const uint8_t *sb, uint8_t icv[32]) {
    uint8_t zeroed[0x5A0];
    memcpy(zeroed, sb, sizeof zeroed);
    memset(zeroed + 0x380, 0, 32);
    mp_sha3_256(zeroed, sizeof zeroed, icv);
}

// flt.rs pack_inode_entry for a file of uroot: the inode in the low 24 bits, the afid from bit 40.
static uint64_t pack_file_entry(uint32_t inode, uint32_t afid) { return (inode & 0xFFFFFFu) | (uint64_t)afid << 40; }

int mp_pkg_outer_metadata(mp_pkg_outer *o, const uint8_t (*digests)[32], uint8_t **meta, size_t *len, mp_err *e) {
    *meta = NULL;
    *len = 0;
    if (!digests) {
        mp_err_set(e, "the outer PFS needs the digests of its data blocks");
        return -1;
    }
    uint64_t nblocks = o->ndblock - o->sb_block;
    if (nblocks > SIZE_MAX / BLOCK) {
        mp_err_set(e, "the outer PFS's metadata (%" PRIu64 " blocks) does not fit in memory", nblocks);
        return -1;
    }
    // The flat path table: pfs_image.dat (inode 3, afid 0) and naps_pkg_layout.dat (inode 4, afid 1).
    const uint64_t entries[2][2] = {{mp_flt_hash("pfs_image.dat"), pack_file_entry(3, 0)},
                                    {mp_flt_hash("naps_pkg_layout.dat"), pack_file_entry(4, 1)}};
    uint8_t *flt = NULL;
    size_t flt_len = 0;
    if (mp_pkg_flt_write(entries, 2, &flt, &flt_len, e) != 0) return -1;
    uint8_t *m = calloc((size_t)(nblocks * BLOCK), 1);
    if (!m) {
        free(flt);
        mp_err_set(e, "out of memory");
        return -1;
    }
#define AT(b) (m + ((b) - o->sb_block) * BLOCK)
    const int64_t time = o->gen_mtime;

    // The superblock: the template the samples share, minus the values that vary; its inode-table
    // record and ICV come last.
    uint8_t *sb = AT(o->sb_block);
    wr64(sb + 0x00, 2);
    wr64(sb + 0x08, 20130315);
    sb[0x1A] = 1;                                        // read-only
    wr16(sb + 0x1C, 0xD);                                // signed | encrypted | 0x8
    wr32(sb + 0x20, (uint32_t)BLOCK);
    wr64(sb + 0x28, 1);
    wr64(sb + 0x30, DINODES);
    wr64(sb + 0x38, o->ndblock);
    wr64(sb + 0x40, 1);
    wr16(sb + 0x52, 1);                                  // the inode-signature record's nlink
    wr64(sb + 0x58, BLOCK);
    wr64(sb + 0x60, BLOCK);
    for (int t = 0; t < 4; t++) wr64(sb + 0x68 + 8 * t, (uint64_t)time);
    for (int t = 0; t < 4; t++) wr32(sb + 0x88 + 4 * t, 0);
    wr64(sb + 0xB0, 1);
    wr32(sb + 0x36C, 1);                                 // a 32-bit 1 at 0x36C, 0x368 left zero
    memcpy(sb + 0x370, MP_PKG_MARKER, 16);               // the seed slot

    // The indirect tables after the flat path table, the image's then the map's, children before
    // parents; each slot's digest for its inode.
    uint8_t slot_digest[INDIRECT_SLOTS][32], naps_slot_digest[INDIRECT_SLOTS][32];
    builder b = {m, o->sb_block, digests, 0, 0, o->naps_block, o->inner_blocks};
    ilayout il = o->indirect, nl = o->naps_indirect;
    int rc = cover(&b, o->inner_blocks, &il, slot_digest);
    b.naps = 1;
    if (rc == 0 && o->naps_blocks > DIRECT_SLOTS) rc = cover(&b, o->naps_blocks, &nl, naps_slot_digest);
    // as metadata_blocks checks: the blocks written are exactly the layout's
    if (rc != 0 || b.next != o->uroot_block) {
        free(flt);
        free(m);
        mp_err_set(e, "outer layout block count is inconsistent");
        return -1;
    }

    // The flat path table, the super-root's entries and uroot's.
    memcpy(AT(o->flt_block), flt, flt_len);
    static const dent root_dirents[] = {{"inode_flat_path_table", 1, DIRENT_FILE}, {"uroot", 2, DIRENT_DIR}};
    dirents_bytes(AT(o->root_block), root_dirents, 2);
    static const dent uroot_dirents[] = {{".", 2, DIRENT_DOT},
                                         {"..", 2, DIRENT_DOTDOT},
                                         {"pfs_image.dat", 3, DIRENT_FILE},
                                         {"naps_pkg_layout.dat", 4, DIRENT_FILE}};
    dirents_bytes(AT(o->uroot_block), uroot_dirents, 4);

    // The inode table.
    uint8_t root_d[1][32], flt_d[1][32], uroot_d[1][32];
    mp_sha3_256(AT(o->root_block), BLOCK, root_d[0]);
    mp_sha3_256(AT(o->flt_block), BLOCK, flt_d[0]);
    mp_sha3_256(AT(o->uroot_block), BLOCK, uroot_d[0]);
    uint8_t *table = AT(o->table_block);
    const dinode_rec recs[DINODES] = {
        {MODE_DIR, 1, FLAGS_TABLE, BLOCK, BLOCK, 1, o->root_block, (const uint8_t (*)[32])root_d, 1, NULL, NULL, 0},
        {MODE_FILE, 1, FLAGS_TABLE, flt_len, flt_len, 1, o->flt_block, (const uint8_t (*)[32])flt_d, 1, NULL, NULL, 0},
        {MODE_DIR, 3, FLAGS_UROOT, BLOCK, BLOCK, 1, o->uroot_block, (const uint8_t (*)[32])uroot_d, 1, NULL, NULL, 0},
        // A Kraken image records the mount it expands to as its second size; a stored image its own.
        {MODE_FILE, 1, FLAGS_FILE, o->inner_blocks * BLOCK, o->mount, (uint32_t)o->inner_blocks, 0, digests,
         (unsigned)(o->inner_blocks < DIRECT_SLOTS ? o->inner_blocks : DIRECT_SLOTS), il.slots,
         (const uint8_t (*)[32])slot_digest, il.nslots},
        {MODE_FILE, 1, FLAGS_FILE, o->naps_len, o->naps_len, (uint32_t)o->naps_blocks, o->naps_block,
         digests + o->inner_blocks, (unsigned)(o->naps_blocks < DIRECT_SLOTS ? o->naps_blocks : DIRECT_SLOTS),
         nl.slots, (const uint8_t (*)[32])naps_slot_digest, nl.nslots},
    };
    for (unsigned i = 0; i < DINODES; i++) write_dinode(table, i, &recs[i], time);

    // The inode-signature record inside the superblock, then its ICV.
    mp_sha3_256(table, BLOCK, sb + 0xB8);
    wr64(sb + 0xD8, o->table_block);
    superblock_icv(sb, sb + 0x380);
#undef AT
    memcpy(o->sb, sb, BLOCK);
    o->have_sb = 1;
    free(flt);
    *meta = m;
    *len = (size_t)(nblocks * BLOCK);
    return 0;
}
