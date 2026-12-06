// SPDX-License-Identifier: GPL-3.0-or-later
// The SI of a PS5 package and its CRC table (see mp_pkg_cnt.h): si_write.rs chunk_crc, naps_meta_300,
// zip, dos_time and civil_from_days; crypto.rs crc32c (slicing by 8, as upstream's, with the tables
// in the CRC object instead of in static memory); the members and their order as stream.rs (and
// build.rs's in-memory writer) assemble them.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/si_write.rs, crypto.rs, stream.rs and build.rs at 0341b87.
//
// On purpose unlike upstream:
// - no naps_meta_18.dat (si_write.rs naps_meta_18, naps_meta_18_blocks, tlv, kraken_blocks and
//   InnerDigests are not ported): it is encrypted with a fixed Sony XTS key, which never enters
//   MaxPack (design D8);
// - the ZIP's time is gen_mtime, the game's newest date, where upstream writes its build time (D11);
// - the CRC table can be fed unit by unit in any order, the FIH's unit last, where upstream keeps a
//   table it fills in block order; the bytes are the same;
// - a ZIP past 4 GiB, more than 65,535 members or a name past 65,535 bytes are refused (upstream would
//   truncate its 32- and 16-bit fields).
#include "mp_pkg_cnt.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_hash.h"

#define BLOCK 0x10000ull           // crate::BLOCK
#define UNITS_MAX (1ull << 26)     // 4 TiB of 64 KiB units: four times a package's 1 TiB cap
#define NMEMBERS 7

// ---- CRC-32C (crypto.rs crc32c) -----------------------------------------------------------------

struct mp_pkg_crc {
    uint32_t t[8][256];   // CRC32C_TABLE and CRC32C_SLICES
    uint32_t *crc;        // by unit
    uint64_t *set;        // a bit per unit given
    uint64_t cap;         // units crc and set hold
    uint64_t top;         // one past the highest unit given
    uint64_t short_unit;  // the unit given short, or UINT64_MAX
    int bad;              // a unit given twice, too long, empty, too far, a second short one, memory
};

// CRC32C_TABLE (Castagnoli, reflected 0x82F63B78), then CRC32C_SLICES: entry k of table s is the CRC
// of byte k followed by s zero bytes.
static void crc_tables(uint32_t t[8][256]) {
    for (uint32_t i = 0; i < 256; i++) {
        uint32_t c = i;
        for (int k = 0; k < 8; k++) c = c & 1 ? (c >> 1) ^ 0x82F63B78u : c >> 1;
        t[0][i] = c;
    }
    for (int s = 1; s < 8; s++)
        for (int k = 0; k < 256; k++) t[s][k] = (t[s - 1][k] >> 8) ^ t[0][t[s - 1][k] & 0xFF];
}

static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}

// crypto.rs crc32c: eight bytes a step, then a byte at a time.
static uint32_t crc32c(const uint32_t t[8][256], const uint8_t *p, size_t n) {
    uint32_t c = 0xFFFFFFFFu;
    for (; n >= 8; p += 8, n -= 8) {
        uint32_t lo = c ^ rd32(p), hi = rd32(p + 4);
        c = t[7][lo & 0xFF] ^ t[6][(lo >> 8) & 0xFF] ^ t[5][(lo >> 16) & 0xFF] ^ t[4][lo >> 24] ^ t[3][hi & 0xFF] ^
            t[2][(hi >> 8) & 0xFF] ^ t[1][(hi >> 16) & 0xFF] ^ t[0][hi >> 24];
    }
    for (; n; p++, n--) c = t[0][(c ^ *p) & 0xFF] ^ (c >> 8);
    return c ^ 0xFFFFFFFFu;
}

mp_pkg_crc *mp_pkg_crc_new(void) {
    mp_pkg_crc *c = calloc(1, sizeof *c);
    if (!c) return NULL;
    crc_tables(c->t);
    c->short_unit = UINT64_MAX;
    return c;
}

void mp_pkg_crc_free(mp_pkg_crc *c) {
    if (!c) return;
    free(c->crc);
    free(c->set);
    free(c);
}

// Room for unit u.
static int crc_room(mp_pkg_crc *c, uint64_t u) {
    if (u < c->cap) return 0;
    uint64_t cap = c->cap ? c->cap : 1024;
    while (cap <= u) cap *= 2;
    uint32_t *crc = realloc(c->crc, (size_t)cap * sizeof *crc);
    if (!crc) return -1;
    c->crc = crc;
    uint64_t *set = realloc(c->set, (size_t)(cap / 64) * sizeof *set);
    if (!set) return -1;
    memset(set + c->cap / 64, 0, (size_t)((cap - c->cap) / 64) * sizeof *set);
    c->set = set;
    c->cap = cap;
    return 0;
}

void mp_pkg_crc_unit(mp_pkg_crc *c, uint64_t unit, const void *p, size_t n) {
    if (!c || c->bad) return;
    if (!p || n == 0 || n > BLOCK || unit >= UNITS_MAX || (n < BLOCK && c->short_unit != UINT64_MAX) ||
        crc_room(c, unit) != 0 || ((c->set[unit / 64] >> (unit % 64)) & 1)) {
        c->bad = 1;
        return;
    }
    if (n < BLOCK) c->short_unit = unit;
    c->crc[unit] = crc32c((const uint32_t (*)[256])c->t, p, n);
    c->set[unit / 64] |= 1ull << (unit % 64);
    if (unit + 1 > c->top) c->top = unit + 1;
}

static void put_le32(uint8_t *p, uint32_t v) {
    for (int k = 0; k < 4; k++) p[k] = (uint8_t)(v >> (8 * k));
}

int mp_pkg_crc_end(mp_pkg_crc *c, uint64_t units, uint8_t **out, size_t *len) {
    *out = NULL;
    *len = 0;
    if (!c || c->bad || c->top > units || units > UNITS_MAX) return -1;
    if (c->short_unit != UINT64_MAX && c->short_unit + 1 != units) return -1;
    for (uint64_t u = 0; u < units; u++)
        if (u >= c->cap || !((c->set[u / 64] >> (u % 64)) & 1)) return -1;
    uint8_t *t = malloc(units ? (size_t)units * 4 : 1);
    if (!t) return -1;
    for (uint64_t u = 0; u < units; u++) put_le32(t + 4 * u, c->crc[u]);
    *out = t;
    *len = (size_t)units * 4;
    return 0;
}

// si_write.rs chunk_crc: four bytes per 64 KiB block, little-endian, the last block short.
int mp_pkg_chunk_crc(const void *p, size_t n, uint8_t **out, size_t *len) {
    *out = NULL;
    *len = 0;
    size_t units = n / BLOCK + (n % BLOCK != 0);
    mp_pkg_crc *c = mp_pkg_crc_new();
    uint8_t *t = malloc(units ? units * 4 : 1);
    if (!c || !t || (n && !p)) {
        mp_pkg_crc_free(c);
        free(t);
        return -1;
    }
    const uint8_t *b = p;
    for (size_t u = 0; u < units; u++) {
        size_t at = u * BLOCK, m = n - at < BLOCK ? n - at : BLOCK;
        put_le32(t + 4 * u, crc32c((const uint32_t (*)[256])c->t, b + at, m));
    }
    mp_pkg_crc_free(c);
    *out = t;
    *len = units * 4;
    return 0;
}

// ---- the members (si_write.rs) ------------------------------------------------------------------

static void put_le(uint8_t *p, uint64_t v, int n) {
    for (int k = 0; k < n; k++) p[k] = (uint8_t)(v >> (8 * k));
}

// si_write.rs naps_meta_300: one 48-byte naps_meta_300/301/302/308 record: R at 0x10 and 0x20, the
// kind id 0x3E9 at 0x18, the PFS block size at 0x28, where R = the inner image's size - 0x10000.
static void naps_meta_300(uint64_t inner_size, uint8_t d[48]) {
    uint64_t r = inner_size > BLOCK ? inner_size - BLOCK : 0;
    memset(d, 0, 48);
    put_le(d + 0x10, r, 8);
    put_le(d + 0x18, 0x3E9, 8);
    put_le(d + 0x20, r, 8);
    put_le(d + 0x28, BLOCK, 8);
}

// Floor division and its remainder, as Rust's div_euclid and rem_euclid for a positive divisor.
static int64_t div_floor(int64_t a, int64_t b) { return a / b - (a % b < 0); }
static int64_t mod_floor(int64_t a, int64_t b) {
    int64_t r = a % b;
    return r < 0 ? r + b : r;
}

// si_write.rs civil_from_days (Howard Hinnant's): days since 1970-01-01 to a civil date.
static void civil_from_days(int64_t z, int64_t *year, unsigned *month, unsigned *day) {
    z += 719468;
    int64_t era = div_floor(z, 146097), doe = mod_floor(z, 146097);
    int64_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    int64_t y = yoe + era * 400;
    int64_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    int64_t mp = (5 * doy + 2) / 153;
    *day = (unsigned)(doy - (153 * mp + 2) / 5 + 1);
    *month = (unsigned)(mp < 10 ? mp + 3 : mp - 9);
    *year = *month <= 2 ? y + 1 : y;
}

// si_write.rs dos_time: Unix seconds to DOS's 1980-based date and time (2-second steps). A year
// before 1980 or after 2107 is held to the field's ends; its month and day are kept.
static void dos_time(int64_t t, uint16_t *date, uint16_t *clock) {
    int64_t days = div_floor(t, 86400), secs = mod_floor(t, 86400), year;
    unsigned month, day;
    civil_from_days(days, &year, &month, &day);
    int64_t y = year - 1980;
    y = y < 0 ? 0 : y > 127 ? 127 : y;
    *date = (uint16_t)(((unsigned)y << 9) | (month << 5) | day);
    *clock = (uint16_t)(((secs / 3600) << 11) | (((secs % 3600) / 60) << 5) | ((secs % 60) / 2));
}

// si_write.rs zip: a STORED ZIP over the members, in order, every one dated t.
static int zip(const mp_pkg_member *m, size_t n, int64_t t, uint8_t **out, size_t *len, mp_err *e) {
    uint16_t date, clock;
    dos_time(t, &date, &clock);
    uint64_t total = 22;
    for (size_t i = 0; i < n; i++) total += 30 + 46 + 2 * (uint64_t)strlen(m[i].path) + m[i].len;
    if (total > UINT32_MAX) {
        mp_err_set(e, "the package's install metadata would pass 4 GiB");
        return -1;
    }
    uint8_t *z = malloc((size_t)total);
    if (!z) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    uint64_t at = 0, dir_len = 0;
    for (size_t i = 0; i < n; i++) dir_len += 46 + strlen(m[i].path);
    uint64_t dir_at = total - 22 - dir_len, cd = dir_at;
    for (size_t i = 0; i < n; i++) {
        size_t nl = strlen(m[i].path);
        uint32_t crc = mp_crc32(m[i].data, m[i].len, 0);
        uint8_t *h = z + at, *c = z + cd;
        put_le(h, 0x04034B50, 4);
        put_le(h + 4, 20, 2);   // version needed
        put_le(h + 6, 0, 2);    // flags
        put_le(h + 8, 0, 2);    // STORED
        put_le(h + 10, clock, 2);
        put_le(h + 12, date, 2);
        put_le(h + 14, crc, 4);
        put_le(h + 18, m[i].len, 4);
        put_le(h + 22, m[i].len, 4);
        put_le(h + 26, nl, 2);
        put_le(h + 28, 0, 2);   // no extra field
        memcpy(h + 30, m[i].path, nl);
        if (m[i].len) memcpy(h + 30 + nl, m[i].data, m[i].len);

        put_le(c, 0x02014B50, 4);
        put_le(c + 4, 0, 2);    // version made by
        put_le(c + 6, 20, 2);
        put_le(c + 8, 0, 2);
        put_le(c + 10, 0, 2);
        put_le(c + 12, clock, 2);
        put_le(c + 14, date, 2);
        put_le(c + 16, crc, 4);
        put_le(c + 20, m[i].len, 4);
        put_le(c + 24, m[i].len, 4);
        put_le(c + 28, nl, 2);
        put_le(c + 30, 0, 2);   // extra
        put_le(c + 32, 0, 2);   // comment
        put_le(c + 34, 0, 2);   // disk
        put_le(c + 36, 0, 2);   // internal attributes
        put_le(c + 38, 0, 4);   // external attributes
        put_le(c + 42, at, 4);
        memcpy(c + 46, m[i].path, nl);
        at += 30 + nl + m[i].len;
        cd += 46 + nl;
    }
    uint8_t *end = z + cd;
    put_le(end, 0x06054B50, 4);
    put_le(end + 4, 0, 2);
    put_le(end + 6, 0, 2);
    put_le(end + 8, n, 2);
    put_le(end + 10, n, 2);
    put_le(end + 12, dir_len, 4);
    put_le(end + 16, dir_at, 4);
    put_le(end + 20, 0, 2);
    *out = z;
    *len = (size_t)total;
    return 0;
}

int mp_pkg_si_build(const mp_pkg_si_in *in, uint8_t **zip_out, size_t *len, mp_err *e) {
    *zip_out = NULL;
    *len = 0;
    if (!in || !in->content_id || !*in->content_id || strlen(in->content_id) > 255) {
        mp_err_set(e, "the install metadata needs the package's content id");
        return -1;
    }
    if (!in->pfsimage || !in->pfsimage_len) {
        mp_err_set(e, "the install metadata needs pfsimage.xml");
        return -1;
    }
    if (!in->chunk_dat || !in->chunk_len) {
        mp_err_set(e, "the install metadata needs playgo-chunk.dat");
        return -1;
    }
    if (!in->crc || !in->crc_len || in->crc_len % 4) {
        mp_err_set(e, "the install metadata needs a whole CRC table (4 bytes a 64 KiB unit)");
        return -1;
    }
    uint8_t meta[48];
    naps_meta_300(in->inner_mount, meta);
    char crc_path[300];
    snprintf(crc_path, sizeof crc_path, "config/%s/playgo-chunk.crc", in->content_id);
    // stream.rs's members, without naps_meta_18.dat.
    const mp_pkg_member m[NMEMBERS] = {
        {"common/etc/naps_meta_300.dat", meta, sizeof meta},
        {"common/etc/naps_meta_301.dat", meta, sizeof meta},
        {"common/etc/naps_meta_302.dat", meta, sizeof meta},
        {"common/etc/naps_meta_308.dat", meta, sizeof meta},
        {"common/etc/pfsimage.xml", in->pfsimage, in->pfsimage_len},
        {"common/etc/playgo-chunk.dat", in->chunk_dat, in->chunk_len},
        {crc_path, in->crc, in->crc_len},
    };
    return zip(m, NMEMBERS, in->gen_mtime, zip_out, len, e);
}
