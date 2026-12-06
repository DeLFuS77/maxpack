// SPDX-License-Identifier: GPL-3.0-or-later
// The layout map of a PS5 package's Kraken inner image (see mp_pkg_naps.h): kraken_image.rs
// block_record, anchor_record, layout and layout_entries (with the redundant anchors of v13.1.8),
// layout_len, describe (its walk, as far as check_descriptor and layout's read-back need it),
// check_windows and check_descriptor.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/kraken_image.rs at 0341b87.
//
// On purpose unlike upstream:
// - every fidx entry is type 0 (layout, not layout_entries' typed entries: this layout has no
//   sparse stretch); the check still steps over a 0x40 entry the way describe does;
// - what upstream would mask or let wrap is refused, each with its message: an offset of 40 bits or
//   more (the mount, a start, the data end, meta_base), more fidx entries or stored 64 KiB blocks
//   than their 24-bit counts hold (a stored position then also fits the anchor's 22-bit window
//   index), no block at all, and a sentinel whose index (records - 1) passes u2c's 3-byte base,
//   one record below upstream's limit on the count (records - 2);
// - blocks that do not tile [0, mount), whose halves do not fit their length (a raw half is its own
//   bytes, an LZ one shorter) or that are stored past image_len are refused before anything is laid
//   out, where upstream trusts its compressor and finds out in the read-back;
// - describe identifies no shuffle pattern (its SHUFFLES table and deshuffle are for decoding, which
//   nothing here does): a map's shuffle patterns are only counted, and a record's shuffle index
//   checked against that count;
// - describe calls back with each block instead of returning a list, so the read-back compares each
//   block as it comes and the check keeps only each block's start.
#include "mp_pkg_naps.h"

#include <inttypes.h>
#include <stdlib.h>
#include <string.h>

#define UBLOCK 0x40000ull               // kraken_image.rs UBLOCK
#define WINDOW 0x40000ull               // kraken_image.rs WINDOW
#define BLOCK 0x10000ull                // crate::BLOCK
#define HALF ((uint64_t)MP_KENC_HALF)   // kraken::HALF
#define GAP_TYPE 0x40                   // kraken_image.rs GAP_TYPE: a stretch with no stored data
#define COUNT_MAX 0xFFFFFFull           // a 24-bit count of the header
#define OFFSET_END (1ull << 40)         // fidx offsets are 40-bit
#define LOW26 ((1ull << 26) - 1)
#define NONE SIZE_MAX

// A record: bits 0-63 and 64-71 (a u128 upstream).
typedef struct {
    uint64_t lo;
    uint8_t hi;
} rec72;

#define HI_RUN_END 0x04      // bit 66: the next record is an anchor (layout_entries RUN_END)
#define HI_TERMINATOR 0x08   // bits 66-67 = 2 (layout_entries TERMINATOR)

static uint64_t align8(uint64_t v) { return (v + 7) & ~7ull; }

static uint64_t le_get(const uint8_t *p, unsigned n) {
    uint64_t v = 0;
    for (unsigned i = n; i-- > 0;) v = v << 8 | p[i];
    return v;
}

static void le_put(uint8_t *p, uint64_t v, unsigned n) {
    for (unsigned i = 0; i < n; i++) p[i] = (uint8_t)(v >> (8 * i));
}

static rec72 rec_read(const uint8_t *p) {
    rec72 r = {le_get(p, 8), p[8]};
    return r;
}

// v | x << bit (x of at most 26 bits; what passes bit 71 is dropped).
static void rec_or(rec72 *r, unsigned bit, uint64_t x) {
    if (bit >= 64) {
        r->hi |= (uint8_t)(x << (bit - 64));
    } else {
        r->lo |= x << bit;
        if (bit) r->hi |= (uint8_t)(x >> (64 - bit));
    }
}

// Bits bit .. bit + w - 1 (w < 64): describe's f(lo, w).
static uint64_t field(rec72 r, unsigned bit, unsigned w) {
    uint64_t v = bit >= 64 ? (uint64_t)r.hi >> (bit - 64) : r.lo >> bit | (bit ? (uint64_t)r.hi << (64 - bit) : 0);
    return v & ((1ull << w) - 1);
}

static uint64_t stored_len(const mp_pkg_block *b) {   // StoredBlock::stored_len
    return (uint64_t)b->enc.h[0].len + (b->enc.halves == 2 ? b->enc.h[1].len : 0);
}

// ---- the records ----------------------------------------------------------------------------

// kraken_image.rs block_record.
static rec72 block_record(const mp_pkg_block *b) {
    rec72 v = {0, 0};
    rec_or(&v, 0, ((b->logical % WINDOW) >> 4) & 0x3FFF);
    rec_or(&v, 14, (uint64_t)b->enc.h[0].len - 1);
    rec_or(&v, 31, 1);
    unsigned flags = 0;
    if (b->enc.h[0].lz) {
        flags |= 1u << 1;                    // even half is LZ
        if (b->enc.h[0].delta) flags |= 1;   // ... with delta literals (literal mode 0)
    }
    if (b->enc.halves == 2) {
        if (b->enc.h[1].lz) {
            flags |= 1u << 4;                          // odd half is LZ
            if (b->enc.h[1].delta) flags |= 1u << 3;   // ... with delta literals
        } else {
            // An odd half stored raw restarts the decoder (the console's odd_reset, bit 34). Sony
            // sets it on every such block; without it the console's layout check rejects the
            // record (status 0x80010017, measured upstream on a FW 5.10 console).
            flags |= 1u << 2;
        }
    }
    rec_or(&v, 32, flags);
    rec_or(&v, 48, (b->stored_at + stored_len(b)) % WINDOW);
    return v;
}

// kraken_image.rs anchor_record: the stored position three ways, in 1 MiB units (bits 0-25), in
// 256 KiB windows (bits 26-47) and within the window (bits 48-65), as Sony's anchors past 8 MiB
// have them.
static rec72 anchor_record(uint64_t position) {
    rec72 v = {0, 0};
    rec_or(&v, 0, (position >> 20) & LOW26);
    rec_or(&v, 26, (position / WINDOW) & 0x3FFFFF);
    rec_or(&v, 48, position % WINDOW);
    return v;
}

// layout_entries' recs, keys and anchor, side by side so an insert moves all three; block: which
// block a block record is.
typedef struct {
    rec72 v;
    uint64_t key;   // the record's key, whose low nibble the record before it carries (bits 68-71)
    uint8_t has_key, anchor;
    size_t block;
} slot;

typedef struct {
    slot *s;
    size_t n, cap;
} slots;

static int slots_insert(slots *r, size_t at, rec72 v, int has_key, uint64_t key, int anchor, size_t block,
                        mp_err *e) {
    if (r->n == r->cap) {
        size_t cap = r->cap ? r->cap * 2 : 64;
        slot *s = cap > SIZE_MAX / sizeof *s ? NULL : realloc(r->s, cap * sizeof *s);
        if (!s) {
            mp_err_set(e, "out of memory");
            return -1;
        }
        r->s = s;
        r->cap = cap;
    }
    memmove(r->s + at + 1, r->s + at, (r->n - at) * sizeof *r->s);
    slot x = {v, key, (uint8_t)has_key, (uint8_t)anchor, block};
    r->s[at] = x;
    r->n++;
    return 0;
}

// layout_entries' push_anchor: bit 66 of the latest block announces it.
static int push_anchor(slots *r, size_t last_block, uint64_t at, mp_err *e) {
    if (last_block != NONE) r->s[last_block].v.hi |= HI_RUN_END;
    return slots_insert(r, r->n, anchor_record(at), 1, at >> 16, 1, 0, e);
}

// layout_entries' pad_window: a redundant anchor (the stored position of the block it precedes)
// before the latest block of the current window that follows another block, moving the rest of the
// window one record on. Within a window, two records in a row that are both blocks always exist when
// this is called (the window's anchor, then at most fourteen records with no two anchors adjacent,
// at most three of them added here).
static int pad_window(slots *r, const mp_pkg_block *b, size_t *last_block, mp_err *e) {
    size_t window = r->n / 16 * 16, q = 0;
    for (size_t k = r->n; k-- > window + 2;)
        if (!r->s[k].anchor && !r->s[k - 1].anchor) {
            q = k;
            break;
        }
    if (!q) {
        mp_err_set(e, "a layout window has no room for a redundant anchor");
        return -1;
    }
    uint64_t at = b[r->s[q].block].stored_at;
    r->s[q - 1].v.hi |= HI_RUN_END;
    if (slots_insert(r, q, anchor_record(at), 1, at >> 16, 1, 0, e) != 0) return -1;
    if (*last_block != NONE) (*last_block)++;
    return 0;
}

// layout_entries' terminator_at: where the terminator lands if the last block is laid out from
// record r, its stored position jumping or not.
static size_t terminator_at(size_t r, int jump) {
    size_t block = jump ? (r % 16 == 15 ? r + 2 : r + 1) : (r % 16 == 0 ? r + 1 : r);
    return block + 1;
}

// ---- reading a map back: describe, check_windows, check_descriptor ----------------------------

typedef struct {
    uint64_t files, ublocks, shuffle, tables, records, groups;
    uint64_t fidx_at, u2c_at, rec_at;   // rec_at: after the 3-byte field
} head;

// The counts of the header and where they put the tables, all inside the map. Every count is a
// 24-bit field, so these sums cannot overflow.
static int head_of(const uint8_t *m, size_t len, head *h, mp_err *e) {
    if (len < 16) {
        mp_err_set(e, "the layout map is too short");
        return -1;
    }
    uint64_t w0 = le_get(m, 8), w1 = le_get(m + 8, 8);
    h->files = (w0 & COUNT_MAX) + 1;
    h->ublocks = (w0 >> 32) & COUNT_MAX;
    h->shuffle = (w0 >> 28) & 0xF;
    h->tables = (w1 & COUNT_MAX) + h->shuffle;   // the outer-block digests, then the shuffle patterns
    h->records = ((w1 >> 24) & COUNT_MAX) + 2;
    h->groups = h->ublocks / 8 + 1;
    h->fidx_at = 16 + h->tables * 8;
    h->u2c_at = h->fidx_at + h->files * 6;
    h->rec_at = align8(h->u2c_at + h->groups * 10) + 3;
    if ((uint64_t)len < h->rec_at + h->records * 9) {
        mp_err_set(e, "the layout map is shorter than its records");
        return -1;
    }
    return 0;
}

typedef struct {
    uint64_t logical, len, stored_at, stored_len, even_len;
} walked;   // describe's DescribedBlock, as far as it is used here

typedef int (*walk_fn)(void *ctx, const walked *w, mp_err *e);

typedef struct {
    uint64_t at, end;
} gap;

static int cmp_u64(const void *a, const void *b) {
    uint64_t x = *(const uint64_t *)a, y = *(const uint64_t *)b;
    return (x > y) - (x < y);
}

static int cmp_gap(const void *a, const void *b) { return cmp_u64(&((const gap *)a)->at, &((const gap *)b)->at); }

static int has_u64(const uint64_t *v, size_t n, uint64_t k) { return bsearch(&k, v, n, sizeof k, cmp_u64) != NULL; }

// describe's `while let Some(&end) = gaps.get(&at) { at = end; }`. Each end lies past its start.
static uint64_t step_gaps(const gap *g, size_t n, uint64_t at) {
    for (;;) {
        size_t lo = 0, hi = n;
        while (lo < hi) {
            size_t mid = lo + (hi - lo) / 2;
            if (g[mid].at < at)
                lo = mid + 1;
            else
                hi = mid;
        }
        if (lo == n || g[lo].at != at) return at;
        at = g[lo].end;
    }
}

// kraken_image.rs describe: walk the map the way the console does, records in order, anchors moving
// the stored cursor, blocks tiling the mount from each file boundary; each block to each(ctx). The
// map is untrusted: every count and offset is checked against len before it sizes or reads
// anything.
static int describe(const uint8_t *m, size_t len, walk_fn each, void *ctx, mp_err *e) {
    head h;
    if (head_of(m, len, &h, e) != 0) return -1;
    size_t files = (size_t)h.files, nbounds = 0, nord = 0, ngaps = 0;
    uint64_t *off = malloc(files * sizeof *off), *bounds = malloc(files * sizeof *bounds),
             *ordinary = malloc(files * sizeof *ordinary);
    uint8_t *type = malloc(files);
    gap *gaps = malloc(files * sizeof *gaps);
    int rc = -1;
    if (!off || !bounds || !ordinary || !type || !gaps) {
        mp_err_set(e, "out of memory");
        goto done;
    }
    for (size_t i = 0; i < files; i++) {
        off[i] = le_get(m + h.fidx_at + i * 6, 5);
        type[i] = m[h.fidx_at + i * 6 + 5];
    }
    uint64_t mount = off[files - 1];
    for (size_t i = 0; i < files; i++)
        if (off[i] > mount) {
            mp_err_set(e, "a file boundary at 0x%" PRIx64 " lies past the mount's end 0x%" PRIx64, off[i], mount);
            goto done;
        }
    memcpy(bounds, off, files * sizeof *off);
    qsort(bounds, files, sizeof *bounds, cmp_u64);
    for (size_t i = 0; i < files; i++)
        if (!nbounds || bounds[nbounds - 1] != bounds[i]) bounds[nbounds++] = bounds[i];
    // An entry of type 0x40 starts a stretch with no stored data: no record describes it and the
    // walk steps over it to the next boundary (Sony's Astro Bot has 1,988; the mount's end carries
    // the same type). Where an ordinary entry starts at the same offset, that one wins.
    for (size_t i = 0; i < files; i++)
        if (type[i] != GAP_TYPE) ordinary[nord++] = off[i];
    qsort(ordinary, nord, sizeof *ordinary, cmp_u64);
    for (size_t i = 0; i < files; i++) {
        if (type[i] != GAP_TYPE || off[i] >= mount || has_u64(ordinary, nord, off[i])) continue;
        size_t lo = 0, hi = nbounds;   // the first boundary past it
        while (lo < hi) {
            size_t mid = lo + (hi - lo) / 2;
            if (bounds[mid] <= off[i])
                lo = mid + 1;
            else
                hi = mid;
        }
        gaps[ngaps].at = off[i];
        gaps[ngaps++].end = lo < nbounds ? bounds[lo] : mount;
    }
    qsort(gaps, ngaps, sizeof *gaps, cmp_gap);
    // The three bytes before the records read 00 00 04 in every plain build measured; other
    // builders' maps carry other values there and their carried nibbles do not follow the rule
    // below, so only those two checks are left out for them.
    const uint8_t *field3 = m + h.rec_at - 3;
    int strict = field3[0] == 0 && field3[1] == 0 && field3[2] == 4;
    const uint8_t *recs = m + h.rec_at;
    uint64_t records = h.records, cursor = 0, logical = 0, carried = 0;
    int next_is_anchor = 1;   // index 0 is the start anchor
    size_t bi = 0;            // bounds[bi]: the first boundary past logical
    for (uint64_t i = 0; i + 1 < records; i++) {
        rec72 v = rec_read(recs + i * 9);
        // The previous record's bits 68-71: the low nibble of this record's key.
        uint64_t nibble = carried;
        carried = field(v, 68, 4);
        int anchor = next_is_anchor;
        next_is_anchor = field(v, 66, 1) == 1 && !anchor;
        if (anchor) {
            cursor = field(v, 26, 22) << 18 | field(v, 48, 18);
            int terminator = i + 2 == records;   // the one key nobody carries
            if (strict && i > 0 && !terminator && nibble != ((cursor >> 16) & 0xF)) {
                mp_err_set(e, "layout record 0x%" PRIx64 ": the anchor's position nibble disagrees", i);
                goto done;
            }
            continue;
        }
        logical = step_gaps(gaps, ngaps, logical);
        if (strict && i > 0 && nibble != (logical & 0xF)) {
            mp_err_set(e,
                       "layout record 0x%" PRIx64 ": the exact start's low nibble disagrees (the console would read the "
                       "block at the wrong offset)",
                       i);
            goto done;
        }
        if (logical >= mount) {
            mp_err_set(e, "layout record 0x%" PRIx64 ": a block starts at 0x%" PRIx64 ", at or past the mount's end 0x%" PRIx64,
                       i, logical, mount);
            goto done;
        }
        while (bi < nbounds && bounds[bi] <= logical) bi++;
        uint64_t next_bound = bi < nbounds ? bounds[bi] : mount;
        if (((logical % WINDOW) >> 4) != field(v, 0, 14)) {
            mp_err_set(e, "layout record 0x%" PRIx64 ": logical offset disagrees", i);
            goto done;
        }
        // A block runs to the next boundary, the mount's end or 256 KiB, whichever comes first,
        // unless the next block record starts before that (a build at a smaller block size says so
        // only by where that record starts; the nibble the record before it carries makes it exact).
        uint64_t lim = (next_bound < mount ? next_bound : mount) - logical;
        uint64_t cap = logical + (lim < UBLOCK ? lim : UBLOCK);
        // The record after an anchor is never one, and the sentinel (the last) is no block.
        uint64_t next = field(v, 66, 1) == 1 ? i + 2 : i + 1;
        uint64_t after_cap = step_gaps(gaps, ngaps, cap);
        uint64_t next_key = rec_read(recs + (next < records - 1 ? next : records - 1) * 9).lo & 0x3FFF;
        uint64_t before_next = field(rec_read(recs + (next - 1) * 9), 68, 4);
        // A next record where the full-length block would leave off says nothing: that also keeps
        // a block before a sparse stretch whole. A plain build's carried nibble settles the last 16
        // bytes.
        int leaves_off_at_cap = next_key == ((after_cap % WINDOW) >> 4) && (!strict || before_next == (after_cap & 0xF));
        uint64_t blen;
        if (next + 1 < records && !leaves_off_at_cap) {
            uint64_t at16 = (logical & ~(WINDOW - 1)) | next_key << 4;
            if (at16 <= (logical & ~0xFull)) at16 += WINDOW;
            // The low nibble: a plain build's carried one; elsewhere it isn't trusted, and a block
            // that ends before a boundary is a whole multiple of 64 KiB.
            uint64_t low = strict ? before_next : logical & 0xF;
            uint64_t exact = at16 | low;
            // A next block under 16 bytes long starts within the cap's own 16 bytes; only a plain
            // build's carried nibble is trusted to say so.
            blen = at16 + 16 <= cap || (strict && exact < cap) ? exact - logical : cap - logical;
        } else {
            blen = cap - logical;
        }
        // A block ends where its record says, within the window. The one case that cannot say so is
        // a block stored whole and raw (exactly 256 KiB, ending where it began modulo the window),
        // so a block whose halves are both raw takes the full window, whatever bit 34 (odd_reset)
        // says.
        uint64_t end = (cursor & ~(WINDOW - 1)) | field(v, 48, 18);
        if (end < cursor) end += WINDOW;
        int even_raw = field(v, 33, 1) == 0 && field(v, 14, 17) + 1 == (blen < HALF ? blen : HALF);
        int odd_raw = field(v, 36, 1) == 0;
        if (end == cursor && even_raw && odd_raw && blen > HALF) end += WINDOW;
        // Bits 44-47: 0 for none, else the table's pattern k - 1.
        uint64_t k = field(v, 44, 4);
        if (k && k - 1 >= h.shuffle) {
            mp_err_set(e, "layout record 0x%" PRIx64 ": shuffle index %u is past the table's %u pattern(s)", i,
                       (unsigned)k, (unsigned)h.shuffle);
            goto done;
        }
        walked w = {logical, blen, cursor, end - cursor, field(v, 14, 17) + 1};
        if (each && each(ctx, &w, e) != 0) goto done;
        cursor = end;
        logical += blen;
    }
    logical = step_gaps(gaps, ngaps, logical);
    if (logical != mount) {
        mp_err_set(e, "the layout map's blocks tile to 0x%" PRIx64 ", the mount is 0x%" PRIx64, logical, mount);
        goto done;
    }
    rc = 0;
done:
    free(off);
    free(bounds);
    free(ordinary);
    free(type);
    free(gaps);
    return rc;
}

// kraken_image.rs check_windows: the console's window rule (validate_bind): every record 16k is an
// anchor, the terminator and the sentinel included. A record is an anchor when the record before
// it, itself no anchor, sets bit 66 (index 0 is the start anchor); the terminator is the second-last
// record, the sentinel the last.
static int check_windows(const uint8_t *m, size_t len, mp_err *e) {
    head h;
    if (head_of(m, len, &h, e) != 0) return -1;
    uint64_t terminator = h.records - 2, sentinel = h.records - 1;
    int is_anchor = 1;
    for (uint64_t i = 0; i < h.records; i++) {
        if (i > 0) is_anchor = ((m[h.rec_at + (i - 1) * 9 + 8] >> 2) & 1) && !is_anchor;   // bit 66
        const char *what = i == terminator ? "the terminator" : i == sentinel ? "the sentinel" : "a block";
        if (i % 16 == 0 && !is_anchor) {
            mp_err_set(e,
                       "layout record 0x%" PRIx64 " opens a window but is %s, not an anchor (the console refuses "
                       "the package: validate_bind)",
                       i, what);
            return -1;
        }
        if (i == terminator && !is_anchor) {
            mp_err_set(e, "layout record 0x%" PRIx64 ", the terminator, is not an anchor", i);
            return -1;
        }
        if (i == sentinel && is_anchor) {
            mp_err_set(e, "layout record 0x%" PRIx64 ", the sentinel, is an anchor", i);
            return -1;
        }
    }
    return 0;
}

typedef struct {
    uint64_t *v;
    size_t n, cap;
} u64s;

static int keep_start(void *ctx, const walked *w, mp_err *e) {
    u64s *s = ctx;
    if (s->n == s->cap) {
        size_t cap = s->cap ? s->cap * 2 : 256;
        uint64_t *v = cap > SIZE_MAX / sizeof *v ? NULL : realloc(s->v, cap * sizeof *v);
        if (!v) {
            mp_err_set(e, "out of memory");
            return -1;
        }
        s->v = v;
        s->cap = cap;
    }
    s->v[s->n++] = w->logical;
    return 0;
}

// kraken_image.rs check_descriptor.
int mp_pkg_naps_check(const uint8_t *m, size_t len, mp_err *e) {
    if (!m) {
        mp_err_set(e, "no layout map");
        return -1;
    }
    if (check_windows(m, len, e) != 0) return -1;
    u64s blocks = {NULL, 0, 0};
    if (describe(m, len, keep_start, &blocks, e) != 0) {
        free(blocks.v);
        return -1;
    }
    head h;
    head_of(m, len, &h, e);   // describe read it
    uint64_t *block_records = NULL;
    size_t nrec = 0, files = (size_t)h.files;
    int rc = -1;
    if (len % 8 != 0) {
        mp_err_set(e, "the layout map is 0x%zx bytes, not its records' end rounded to 8", len);
        goto done;
    }
    const uint8_t *fidx = m + h.fidx_at;
    uint64_t mount = le_get(fidx + (files - 1) * 6, 5);
    if (files < 3 || fidx[(files - 1) * 6 + 5] != GAP_TYPE) {
        mp_err_set(e, "the boundary table does not end with the mount's end (type 0x40)");
        goto done;
    }
    for (size_t i = 1; i < files; i++) {
        uint64_t a = le_get(fidx + (i - 1) * 6, 5), b = le_get(fidx + i * 6, 5);
        if (b < a) {
            mp_err_set(e, "the boundary table goes back from 0x%" PRIx64 " to 0x%" PRIx64, a, b);
            goto done;
        }
    }
    for (size_t i = 0; i < files; i++) {
        uint8_t t = fidx[i * 6 + 5];
        if (t != 0 && t != GAP_TYPE) {
            mp_err_set(e, "boundary 0x%" PRIx64 " has type 0x%x", le_get(fidx + i * 6, 5), t);
            goto done;
        }
    }
    if (h.ublocks != (mount + UBLOCK - 1) / UBLOCK) {
        mp_err_set(e, "%" PRIu64 " ublocks for a mount of 0x%" PRIx64 " bytes", h.ublocks, mount);
        goto done;
    }
    const uint8_t *recs = m + h.rec_at;
    uint64_t terminator = h.records - 2, sentinel = h.records - 1;
    rec72 t = rec_read(recs + terminator * 9);
    if (field(t, 0, 26) != 0 || field(t, 66, 2) != 2) {
        mp_err_set(e, "layout record 0x%" PRIx64 " is no terminator", terminator);
        goto done;
    }
    rec72 s = rec_read(recs + sentinel * 9);
    if (s.hi != 0 || s.lo != (mount % WINDOW) >> 4) {
        mp_err_set(e, "the sentinel (0x%02x%016" PRIx64 ") does not end the mount at 0x%" PRIx64, s.hi, s.lo, mount);
        goto done;
    }
    // Which records are blocks, in order: the anchors are the window rule's.
    block_records = malloc((size_t)(sentinel ? sentinel : 1) * sizeof *block_records);
    if (!block_records) {
        mp_err_set(e, "out of memory");
        goto done;
    }
    int is_anchor = 1;
    for (uint64_t i = 0; i < sentinel; i++) {
        if (i > 0) is_anchor = field(rec_read(recs + (i - 1) * 9), 66, 1) == 1 && !is_anchor;
        rec72 v = rec_read(recs + i * 9);
        if (is_anchor) {
            uint64_t at = field(v, 26, 22) << 18 | field(v, 48, 18);
            if (i != terminator && field(v, 0, 26) != ((at >> 20) & LOW26)) {
                mp_err_set(e, "layout record 0x%" PRIx64 ": the anchor's 1 MiB position disagrees with 0x%" PRIx64, i, at);
                goto done;
            }
        } else {
            block_records[nrec++] = i;
        }
    }
    if (nrec != blocks.n) {
        mp_err_set(e, "the layout map's block records and its walk disagree");
        goto done;
    }
    size_t p = 0;   // the first block starting at or after the ublock
    for (uint64_t g = 0; g < h.groups; g++) {
        const uint8_t *at = m + h.u2c_at + g * 10;
        uint64_t base = le_get(at, 3);
        for (unsigned j = 0; j < 8; j++) {
            uint64_t got = j == 0 ? base : base + at[2 + j], u = g * 8 + j;
            while (p < blocks.n && blocks.v[p] < u * UBLOCK) p++;
            uint64_t want = p < nrec ? block_records[p] : sentinel;
            if (got != want) {
                mp_err_set(e, "ublock 0x%" PRIx64 "'s index entry names record 0x%" PRIx64 ", not 0x%" PRIx64, u, got, want);
                goto done;
            }
        }
    }
    uint64_t data_end = le_get(fidx + (files - 3) * 6, 5), meta_base = le_get(fidx + (files - 2) * 6, 5);
    if (data_end > meta_base || meta_base > mount) {
        mp_err_set(e, "data end 0x%" PRIx64 ", metadata base 0x%" PRIx64 ", mount 0x%" PRIx64 " out of order", data_end,
                   meta_base, mount);
        goto done;
    }
    rc = 0;
done:
    free(blocks.v);
    free(block_records);
    return rc;
}

// ---- writing it ---------------------------------------------------------------------------------

// layout's read-back: the walk gives exactly the blocks stored.
typedef struct {
    const mp_pkg_block *b;
    size_t nb, k, bad;
} back;

static int walk_back(void *ctx, const walked *w, mp_err *e) {
    back *c = ctx;
    (void)e;
    if (c->k < c->nb && c->bad == NONE) {
        const mp_pkg_block *x = &c->b[c->k];
        if (w->logical != x->logical || w->len != x->len || w->stored_at != x->stored_at ||
            w->stored_len != stored_len(x) || w->even_len != x->enc.h[0].len)
            c->bad = c->k;
    }
    c->k++;
    return 0;
}

// A half of `logical` bytes: raw is its bytes, LZ is shorter.
static int half_fits(const mp_kenc_half *h, uint64_t logical) {
    return h->lz ? h->len >= 1 && h->len < logical : h->len == logical;
}

// kraken_image.rs layout (layout_entries with every entry of type 0).
int mp_pkg_naps_build(const mp_pkg_block *b, size_t nb, const uint64_t *starts, size_t nstarts, uint64_t data_end,
                      uint64_t meta_base, uint64_t mount, uint64_t image_len, uint8_t **out, size_t *len, mp_err *e) {
    if (out) *out = NULL;
    if (len) *len = 0;
    if (!out || !len || (nb && !b) || (nstarts && !starts)) {
        mp_err_set(e, "layout map: bad arguments");
        return -1;
    }
    // The limits first, before anything is sized by them.
    if (mount >= OFFSET_END) {
        mp_err_set(e, "the mount (%" PRIu64 " bytes) is past the 1 TiB a package's layout map can describe", mount);
        return -1;
    }
    for (size_t i = 0; i < nstarts + 2; i++) {
        uint64_t o = i < nstarts ? starts[i] : i == nstarts ? data_end : meta_base;
        if (o >= OFFSET_END) {
            mp_err_set(e, "a boundary at 0x%" PRIx64 " is past the 40 bits of the layout map's offsets", o);
            return -1;
        }
    }
    if ((uint64_t)nstarts + 2 > COUNT_MAX) {
        mp_err_set(e, "%zu files are more than a layout map lists (16,777,213)", nstarts);
        return -1;
    }
    uint64_t ublocks = (mount + UBLOCK - 1) / UBLOCK, outer = (image_len + BLOCK - 1) / BLOCK;
    if (ublocks > COUNT_MAX || outer > COUNT_MAX) {
        mp_err_set(e, "the image is past what the layout map can describe");
        return -1;
    }
    if (!nb) {
        mp_err_set(e, "a layout map needs at least one block");
        return -1;
    }
    uint64_t end = 0;
    for (size_t k = 0; k < nb; k++) {
        const mp_pkg_block *x = &b[k];
        uint64_t even = x->len < HALF ? x->len : HALF, odd = x->len > HALF ? x->len - HALF : 0;
        if (x->logical != end) {
            mp_err_set(e, "the block at 0x%" PRIx64 " of the mount does not start where the one before it ends (0x%" PRIx64 ")",
                       x->logical, end);
            return -1;
        }
        if (!x->len || x->len > UBLOCK || x->enc.halves != (odd ? 2 : 1) || !half_fits(&x->enc.h[0], even) ||
            (odd && !half_fits(&x->enc.h[1], odd))) {
            mp_err_set(e, "the block at 0x%" PRIx64 " of the mount (%" PRIu32 " bytes) is not stored in halves that fit it",
                       x->logical, x->len);
            return -1;
        }
        if (x->stored_at > image_len || stored_len(x) > image_len - x->stored_at) {
            mp_err_set(e, "the block at 0x%" PRIx64 " of the mount is stored past the image's end (0x%" PRIx64 ")",
                       x->logical, image_len);
            return -1;
        }
        end += x->len;
    }
    if (end != mount) {
        mp_err_set(e, "the blocks end at 0x%" PRIx64 ", not at the mount's end 0x%" PRIx64, end, mount);
        return -1;
    }

    slots r = {NULL, 0, 0};
    size_t *rec_of = NULL;
    uint8_t *m = NULL;
    // index 0: the start anchor. It takes the first block's stored position, so a first block that
    // does not start the image is no jump: its anchor would follow the start anchor.
    if (slots_insert(&r, 0, anchor_record(b[0].stored_at), 1, b[0].stored_at >> 16, 1, 0, e) != 0) goto fail;
    size_t last_block = NONE;
    uint64_t cursor = b[0].stored_at;
    for (size_t n = 0; n < nb; n++) {
        // An anchor where the stored position jumps, and one opening every 16-record window. A block
        // always separates two anchors, which is what lets bit 66 announce them.
        int jump = b[n].stored_at != cursor;
        // The terminator is an anchor too, so it can't be a window's last record (the sentinel after
        // it would open the next window without being an anchor); nor does it open a window itself
        // (every map of Sony's ends with a window anchor, at least one block and the terminator).
        // Upstream measured both on a console: Uncharted's terminator on record 0x9ebbf was refused
        // by the APR metadata build (validate_bind). Redundant anchors earlier in the window carry
        // the last block into the next one.
        if (n + 1 == nb)
            while (terminator_at(r.n, jump) % 16 == 0 || terminator_at(r.n, jump) % 16 == 15)
                if (pad_window(&r, b, &last_block, e) != 0) goto fail;
        int anchored = 0;
        if (jump) {
            // A jump's anchor can't be a window's last record: the block after it would open the next
            // window, which only an anchor may. A redundant anchor before an earlier block of this
            // window moves the jump onto the window's anchor (It Takes Two's record 0x2d13f upstream).
            if (r.n % 16 == 15 && pad_window(&r, b, &last_block, e) != 0) goto fail;
            if (push_anchor(&r, last_block, b[n].stored_at, e) != 0) goto fail;
            anchored = 1;
        }
        if (r.n % 16 == 0 && !anchored && push_anchor(&r, last_block, b[n].stored_at, e) != 0) goto fail;
        last_block = r.n;
        if (slots_insert(&r, r.n, block_record(&b[n]), 1, b[n].logical, 0, n, e) != 0) goto fail;
        cursor = b[n].stored_at + stored_len(&b[n]);
    }
    if (last_block != NONE) r.s[last_block].v.hi |= HI_RUN_END;
    // The terminator's anchor carries no tweak index (bits 0-25 zero), as LibProsperoPkg writes it:
    // upstream's carried the cursor's, and the console logged the record after it as an invalid
    // element on every mount.
    rec72 term = anchor_record(cursor);
    term.lo &= ~LOW26;
    term.hi |= HI_TERMINATOR;
    if (slots_insert(&r, r.n, term, 0, 0, 1, 0, e) != 0) goto fail;
    size_t sentinel = r.n;
    rec72 sent = {((mount % WINDOW) >> 4) & 0x3FFF, 0};
    if (slots_insert(&r, r.n, sent, 0, 0, 0, 0, e) != 0) goto fail;
    // Each record carries the low nibble of the next one's key (bits 68-71): a block's exact
    // logical start, an anchor's stored position in 64 KiB units; the record before the terminator
    // carries none. Zeros here made the console read most blocks up to 15 bytes early.
    for (size_t i = 0; i + 1 < r.n; i++)
        if (r.s[i + 1].has_key) rec_or(&r.s[i].v, 68, r.s[i + 1].key & 0xF);

    uint64_t files = (uint64_t)nstarts + 3, records = r.n, groups = ublocks / 8 + 1;
    // w1 holds records - 2 in 24 bits, but the sentinel's index (records - 1) is also a u2c base of
    // 3 bytes, so one record fewer: upstream checks only the count (records - 2 <= 0xFFFFFF) and
    // finds a sentinel at 0x1000000 in its read-back, as a u2c entry that names the wrong record.
    if (records < 2 || records - 1 > COUNT_MAX) {
        mp_err_set(e, "the image needs %" PRIu64 " layout records, past the 16,777,215 a layout map can index", records);
        goto fail;
    }
    uint64_t head_len = align8(16 + 8 * outer + 6 * files + 10 * groups), total = align8(head_len + 3 + 9 * records);
    rec_of = malloc(nb * sizeof *rec_of);
    m = total > SIZE_MAX ? NULL : calloc((size_t)total, 1);
    if (!rec_of || !m) {
        mp_err_set(e, "out of memory");
        goto fail;
    }
    for (size_t i = 0; i < r.n; i++)
        if (!r.s[i].anchor && i != sentinel) rec_of[r.s[i].block] = i;
    le_put(m, ((files - 1) & COUNT_MAX) | 2ull << 24 | (ublocks & COUNT_MAX) << 32, 8);
    le_put(m + 8, (outer & COUNT_MAX) | ((records - 2) & COUNT_MAX) << 24, 8);
    size_t at = (size_t)(16 + 8 * outer);   // the outer-block digests stay zero
    for (size_t i = 0; i < nstarts + 3; i++, at += 6) {
        le_put(m + at, i < nstarts ? starts[i] : i == nstarts ? data_end : i == nstarts + 1 ? meta_base : mount, 5);
        m[at + 5] = i == nstarts + 2 ? GAP_TYPE : 0;
    }
    // u2c: per ublock, the first block record starting at or after it (the sentinel when none
    // does), as a base per group of 8 and one-byte deltas.
    size_t p = 0;
    for (uint64_t g = 0; g < groups; g++, at += 10) {
        uint64_t base = 0;
        for (unsigned j = 0; j < 8; j++) {
            uint64_t u = g * 8 + j;
            while (p < nb && b[p].logical < u * UBLOCK) p++;
            uint64_t idx = p < nb ? rec_of[p] : sentinel;
            if (j == 0) {
                base = idx;
                le_put(m + at, base, 3);
            } else if (idx - base > 255) {
                // A clamped delta would send the console to the wrong record, so a group this dense
                // is refused; the inner plan spreads small files to keep it under a byte.
                mp_err_set(e, "ublocks %" PRIu64 "-%" PRIu64 " hold too many blocks for the layout map", g * 8, g * 8 + 7);
                goto fail;
            } else {
                m[at + 2 + j] = (uint8_t)(idx - base);
            }
        }
    }
    // What every plain build measured carries here (see describe).
    at = (size_t)head_len;
    m[at + 2] = 0x04;
    at += 3;
    for (size_t i = 0; i < r.n; i++, at += 9) {
        le_put(m + at, r.s[i].v.lo, 8);
        m[at + 8] = r.s[i].v.hi;
    }
    free(r.s);
    r.s = NULL;
    free(rec_of);
    rec_of = NULL;

    // Read it back the way the console will and require exactly the blocks stored, then everything
    // else the console's APR metadata build checks (check_descriptor).
    back c = {b, nb, 0, NONE};
    if (describe(m, (size_t)total, walk_back, &c, e) != 0) goto fail;
    if (mp_pkg_naps_check(m, (size_t)total, e) != 0) goto fail;
    if (c.k != nb) {
        mp_err_set(e, "the layout map does not walk back to its blocks");
        goto fail;
    }
    if (c.bad != NONE) {
        mp_err_set(e, "the layout map misdescribes the block at 0x%" PRIx64, b[c.bad].logical);
        goto fail;
    }
    *out = m;
    *len = (size_t)total;
    return 0;
fail:
    free(r.s);
    free(rec_of);
    free(m);
    return -1;
}

// kraken_image.rs layout_len: one record per block, one anchor opening each window of 16, the
// terminator and the sentinel.
uint64_t mp_pkg_naps_len_bound(uint64_t files, uint64_t mount, uint64_t image_len, uint64_t blocks) {
    uint64_t anchors = (blocks + 14) / 15, records = blocks + (anchors ? anchors : 1);
    // A terminator that would end a window (16k+15) or open one (16k) takes the last block into the
    // next window instead: two redundant anchors or one, and that window's own.
    if (records % 16 == 15)
        records += 3;
    else if (records % 16 == 0)
        records += 2;
    records += 2;
    uint64_t groups = (mount + UBLOCK - 1) / UBLOCK / 8 + 1;
    uint64_t head_len = align8(16 + 8 * ((image_len + BLOCK - 1) / BLOCK) + 6 * (files + 3) + 10 * groups);
    return align8(head_len + 3 + 9 * records);
}
