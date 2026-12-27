// SPDX-License-Identifier: GPL-3.0-or-later
// The install manifest of a PS5 package (see mp_pkg_pfsimage.h): pfsimage.rs build, digest,
// hex_upper, dotted_version, dotted_firmware, escape, param_field, inner_file_index and inner_dir.
// The inner tree comes from mp_pkg_inner's read-only views (plan.rs Plan, PlannedDir, PlannedFile,
// MetadataLayout), the outer blocks from mp_pkg_outer_layout_of (outer_write.rs Layout).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/pfsimage.rs at 0341b87.
//
// On purpose unlike upstream:
// - the seed is always MP_PKG_MARKER (the plaintext build's seed, build.rs), not a parameter;
// - inner_dir walks the tree with an explicit stack instead of recursing (the same lines);
// - param.json is read with mp_json: a key given twice is read where it first appears (serde_json
//   keeps the last), bytes that are not UTF-8 are copied as they are (from_utf8_lossy makes them
//   U+FFFD), and nesting past 32 levels reads as no JSON (upstream's defaults then).
// What upstream writes and is kept as it is, though it does not match the image: every folder but
// uroot gets the table flags (0x00020010) where the inode table gives a folder outside sce_sys the
// data flag; the outer flat path table's size is the inner one's; the nested image's size is the
// container's offset.
#include "mp_pkg_pfsimage.h"

#include <inttypes.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_json.h"

#define BLOCK ((uint64_t)0x10000)   // crate::BLOCK

// plan.rs: the super-root's tables, dirent kinds, the folder mode, inode flags.
#define INODE_FLT_INODE 1u
#define APR_FLT_INODE 2u
#define AFID_TABLE_INODE 3u
#define FIRST_DIR_INODE 4u
#define DIRENT_FILE 2
#define DIRENT_DIR 3
#define MODE_DIR 0x4168u
#define FLAGS_DATA 0x10u
#define FLAGS_TABLE 0x20010u

// A growing text.
typedef struct {
    char *p;
    size_t n, cap;
    int oom;
} text;

static void put(text *t, const char *s, size_t n) {
    if (t->oom) return;
    if (t->n + n + 1 > t->cap) {
        size_t cap = t->cap ? t->cap : 4096;
        while (t->n + n + 1 > cap) cap *= 2;
        char *p = realloc(t->p, cap);
        if (!p) {
            t->oom = 1;
            return;
        }
        t->p = p;
        t->cap = cap;
    }
    memcpy(t->p + t->n, s, n);
    t->n += n;
    t->p[t->n] = 0;
}

static void puts_(text *t, const char *s) { put(t, s, strlen(s)); }

#if defined(__GNUC__) || defined(__clang__)
__attribute__((format(printf, 2, 3)))
#endif
static void say(text *t, const char *fmt, ...) {
    char buf[512];
    va_list ap;
    va_start(ap, fmt);
    int n = vsnprintf(buf, sizeof buf, fmt, ap);
    va_end(ap);
    if (n < 0) {
        t->oom = 1;
        return;
    }
    if ((size_t)n < sizeof buf) {
        put(t, buf, (size_t)n);
        return;
    }
    char *big = malloc((size_t)n + 1);
    if (!big) {
        t->oom = 1;
        return;
    }
    va_start(ap, fmt);
    vsnprintf(big, (size_t)n + 1, fmt, ap);
    va_end(ap);
    put(t, big, (size_t)n);
    free(big);
}

// pfsimage.rs escape: XML text escaping for the values that come from param.json and the tree.
static void escape(text *t, const char *s, size_t n) {
    for (size_t i = 0; i < n; i++) switch (s[i]) {
        case '&': puts_(t, "&amp;"); break;
        case '<': puts_(t, "&lt;"); break;
        case '>': puts_(t, "&gt;"); break;
        case '"': puts_(t, "&quot;"); break;
        default: put(t, s + i, 1);
        }
}

static void escape_str(text *t, const char *s) { escape(t, s, strlen(s)); }

// pfsimage.rs digest: a 32-byte digest as the samples render it, 0xNN bytes sixteen to a line,
// indented six spaces, the tags at `indent`.
static void digest(text *t, int indent, const char *tag, const uint8_t v[32]) {
    say(t, "%*s<%s>\n", indent, "", tag);
    for (int row = 0; row < 2; row++) {
        puts_(t, "      ");
        for (int i = 0; i < 16; i++) say(t, i ? " 0x%02x" : "0x%02x", v[16 * row + i]);
        puts_(t, "\n");
    }
    say(t, "%*s</%s>\n", indent, "", tag);
}

// pfsimage.rs hex_upper: bytes as a bare upper-case hex word.
static void hex_upper(text *t, const uint8_t *v, size_t n) {
    for (size_t i = 0; i < n; i++) say(t, "%02X", v[i]);
}

// pfsimage.rs param_field: a top-level string field of param.json (byte-order marks in front
// skipped), malloc'd; NULL when there is none (*oom set when memory ran out).
static char *param_field(const uint8_t *p, size_t n, const char *key, int *oom) {
    if (!p) return NULL;
    while (n >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF) {
        p += 3;
        n -= 3;
    }
    mp_err e;
    mp_json *j = mp_json_parse((const char *)p, n, &e);
    const char *s = mp_json_str(mp_json_get(j, key));
    char *out = NULL;
    if (s) {
        size_t len = strlen(s);
        out = malloc(len + 1);
        if (out) memcpy(out, s, len + 1);
        else *oom = 1;
    }
    mp_json_free(j);
    return out;
}

// pfsimage.rs dotted_firmware: a firmware word's 2-3-3-8 dotted form: "0x" prefixes then "0X"
// prefixes taken off (as trim_start_matches does, repeatedly), the hex digits kept, and those 16
// split 2/3/3/8; "0.0.0.0" unless there are exactly 16.
static void dotted_firmware(const char *word, char out[24]) {
    while (!strncmp(word, "0x", 2)) word += 2;
    while (!strncmp(word, "0X", 2)) word += 2;
    char d[17];
    size_t k = 0;
    for (const char *s = word; *s; s++) {
        char c = *s;
        if ((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
            if (k == 16) {
                k = 17;
                break;
            }
            d[k++] = c;
        }
    }
    if (k != 16) {
        snprintf(out, 24, "0.0.0.0");
        return;
    }
    snprintf(out, 24, "%.2s.%.3s.%.3s.%.8s", d, d + 2, d + 5, d + 8);
}

static uint64_t blocks_of(uint64_t bytes) {
    uint64_t b = bytes / BLOCK + (bytes % BLOCK != 0);
    return b ? b : 1;
}

static size_t le32(const uint8_t *p) {
    return (size_t)p[0] | (size_t)p[1] << 8 | (size_t)p[2] << 16 | (size_t)p[3] << 24;
}

// PlayGo chunk k's bytes (playgo.rs chunk_size): mchunk k, and for chunk 0 the tail one.
static uint64_t chunk_size(const mp_pkg_playgo *pg, size_t k) {
    uint64_t s = pg->mchunks[k][1];
    if (k == 0 && pg->nmchunks > pg->chunks) s += pg->mchunks[pg->chunks][1];
    return s;
}

// The opening line of folder j (pre-order) of the inner tree, `depth` levels in: uroot keeps its
// name and the data flag; every other folder gets the table flags and the folder mode.
static void open_dir(text *t, const mp_pkg_inner *p, size_t j, int depth) {
    mp_pkg_inner_dir d;
    if (mp_pkg_inner_dir_of(p, j, &d) != 0) return;
    say(t, "%*s<dir plain=\"%" PRIu64 "\" poffset=\"%" PRIu64 "\" links=\"%u\"", depth * 2, "", d.bytes, d.at,
        (unsigned)d.nlink);
    if (j) say(t, " mode=\"0x%04x\"", MODE_DIR);
    say(t, " imode=\"0x%08x\" inode=\"%u\" name=\"", j ? FLAGS_TABLE : FLAGS_DATA, (unsigned)d.inode);
    if (j) escape(t, d.name, d.namelen);
    else puts_(t, "uroot");
    puts_(t, "\">\n");
}

// pfsimage.rs inner_dir, from uroot at `depth`: each folder, then its children in dirent order ("."
// and ".." left out), a sub-folder's own children before the next child. Upstream recurses; here an
// explicit stack, one frame a folder level (at most every folder), so no tree is too deep for it.
typedef struct {
    size_t j, m;   // the folder (pre-order) and its next entry
} frame;

static void inner_tree(text *t, const mp_pkg_inner *p, size_t dirs, int depth) {
    frame *st = malloc((dirs ? dirs : 1) * sizeof *st);
    if (!st) {
        t->oom = 1;
        return;
    }
    size_t top = 0;
    open_dir(t, p, 0, depth);
    st[top++] = (frame){0, 0};
    while (top) {
        frame *f = &st[top - 1];
        int pad = (depth + (int)(top - 1)) * 2;
        mp_pkg_inner_dirent de;
        if (mp_pkg_inner_dirent_of(p, f->j, f->m, &de) != 0) {
            say(t, "%*s</dir>\n", pad, "");
            top--;
            continue;
        }
        f->m++;
        if (de.kind == DIRENT_DIR) {
            size_t c = de.inode - FIRST_DIR_INODE;
            if (top >= dirs || c >= dirs) continue;   // never in a plan's tree
            open_dir(t, p, c, depth + (int)top);
            st[top++] = (frame){c, 0};
        } else if (de.kind == DIRENT_FILE) {
            size_t i = mp_pkg_inner_by_inode(p, de.inode);
            if (i == (size_t)-1) continue;
            say(t, "%*s  <file plain=\"%" PRIu64 "\" poffset=\"%" PRIu64 "\" imode=\"0x%08x\" inode=\"%u\" name=\"", pad,
                "", mp_pkg_inner_file_size(p, i), mp_pkg_inner_file(p, i)->logical,
                (unsigned)mp_pkg_inner_file_flags(p, i), (unsigned)de.inode);
            escape(t, de.name, de.namelen);
            puts_(t, "\"/>\n");
        }
    }
    free(st);
}

int mp_pkg_pfsimage_build(const mp_pkg_pfsimage_in *in, uint8_t **xml, size_t *len, mp_err *e) {
    *xml = NULL;
    *len = 0;
    if (!in || !in->facts || !in->content_id || !in->playgo || !in->outer || !in->inner ||
        (in->facts->nentries && !in->facts->entries) || !in->playgo->mchunks || !in->playgo->chunks ||
        (in->playgo->nmchunks != in->playgo->chunks && in->playgo->nmchunks != (size_t)in->playgo->chunks + 1u)) {
        mp_err_set(e, "pfsimage.xml: an input is missing");
        return -1;
    }
    const mp_pkg_cnt_facts *facts = in->facts;
    const mp_pkg_playgo *pg = in->playgo;
    const int add_on = in->content_type == 0x21;
    const char *suffix = add_on ? "AC" : "GD";
    char version[16];
    snprintf(version, sizeof version, "%02x.%03x.%03x", (unsigned)(in->content_version >> 24 & 0xFF),
             (unsigned)(in->content_version >> 12 & 0xFFF), (unsigned)(in->content_version & 0xFFF));
    text t = {0};
    char *title = param_field(in->param_json, in->param_len, "titleName", &t.oom);
    char *master = param_field(in->param_json, in->param_len, "masterVersion", &t.oom);
    char *firmware = param_field(in->param_json, in->param_len, "requiredSystemSoftwareVersion", &t.oom);
    char fw_dotted[24];
    dotted_firmware(firmware ? firmware : "0x0100000000000000", fw_dotted);
    mp_pkg_inner_layout il;
    mp_pkg_inner_layout_of(in->inner, &il);
    mp_pkg_outer_layout ol;
    mp_pkg_outer_layout_of(in->outer, &ol);
    const uint64_t meta_region = il.blocks * BLOCK, meta_base = mp_pkg_inner_meta_base(in->inner);
    const uint8_t *seed = (const uint8_t *)MP_PKG_MARKER;

    puts_(&t, "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n");
    puts_(&t, "<package-configuration version=\"1.0\" type=\"package-info\">\n");
    say(&t, "  <config version=\"%s\" metadata=\"0\" primary=\"yes\">\n", version);
    puts_(&t, "    <content-id>");
    escape_str(&t, in->content_id);
    puts_(&t, "</content-id>\n    <primary-id>");
    escape_str(&t, in->content_id);
    puts_(&t, "</primary-id>\n    <longname>");
    escape_str(&t, in->content_id);
    say(&t, "-C00000000-M0000000000000000-%s</longname>\n", suffix);
    say(&t, "    <required-system-version>%s</required-system-version>\n", fw_dotted);
    puts_(&t, "    <drm-type version=\"1\">PS5</drm-type>\n");
    say(&t, "    <content-type>PS5%s</content-type>\n", suffix);
    puts_(&t, "    <num-of-images>1</num-of-images>\n");
    say(&t, "    <package-size>%" PRIu64 "</package-size>\n", in->si_offset);
    puts_(&t, "    <version-date>0x20240508</version-date>\n");
    puts_(&t, "    <version-hash>0x090fbfc1</version-hash>\n");
    puts_(&t, "  </config>\n");

    puts_(&t, "  <digests version=\"1.2\" major-param-version=\"0\">\n");
    digest(&t, 4, "content-digest", facts->content_digest);
    digest(&t, 4, "game-digest", in->game_digest);
    digest(&t, 4, "header-digest", facts->header_digest);
    digest(&t, 4, "system-digest", facts->system_digest);
    digest(&t, 4, "param-digest", facts->param_digest);
    digest(&t, 4, "package-digest", facts->package_digest);
    puts_(&t, "  </digests>\n");

    puts_(&t, "  <params>\n    <contentId>");
    escape_str(&t, in->content_id);
    say(&t, "</contentId>\n    <contentVersion>%s</contentVersion>\n    <masterVersion>", version);
    escape_str(&t, master ? master : "01.00");
    puts_(&t, "</masterVersion>\n    <requiredSystemSoftwareVersion>");
    escape_str(&t, firmware ? firmware : "0x0100000000000000");
    puts_(&t, "</requiredSystemSoftwareVersion>\n    <titleName>");
    escape_str(&t, title ? title : "");
    puts_(&t, "</titleName>\n  </params>\n");

    puts_(&t, "  <container nth-of-image=\"1\">\n");
    say(&t, "    <container-size>0x%016" PRIx64 "</container-size>\n", facts->container_size);
    say(&t, "    <mandatory-size>0x%016" PRIx64 "</mandatory-size>\n", facts->mandatory_size);
    say(&t, "    <body-offset>0x%016" PRIx64 "</body-offset>\n", facts->body_offset);
    say(&t, "    <body-size>0x%016" PRIx64 "</body-size>\n", facts->body_size);
    digest(&t, 4, "body-digest", facts->body_digest);
    puts_(&t, "  </container>\n");

    puts_(&t, "  <mount-image nth-of-image=\"1\" nested-image=\"yes\">\n");
    say(&t, "    <pfs-offset-align>0x%016" PRIx64 "</pfs-offset-align>\n", BLOCK);
    say(&t, "    <pfs-size-align>0x%016" PRIx64 "</pfs-size-align>\n", BLOCK);
    say(&t, "    <pfs-image-offset>0x%016" PRIx64 "</pfs-image-offset>\n", BLOCK);
    say(&t, "    <pfs-image-size>0x%016" PRIx64 "</pfs-image-size>\n", in->outer_size);
    say(&t, "    <fixed-info-size>0x%08" PRIx64 "</fixed-info-size>\n", BLOCK);
    // The seed slot holds the marker (lib.rs PLAINTEXT_MARKER), as the plaintext build's does.
    puts_(&t, "    <pfs-image-seed>\n      ");
    for (int i = 0; i < 16; i++) say(&t, i ? " 0x%02x" : "0x%02x", seed[i]);
    puts_(&t, "\n    </pfs-image-seed>\n");
    digest(&t, 4, "sblock-digest", in->game_digest);
    digest(&t, 4, "fixed-info-digest", facts->fih_digest);
    puts_(&t, "    <mount-image-offset>0x0000000000000000</mount-image-offset>\n");
    say(&t, "    <mount-image-size>0x%016" PRIx64 "</mount-image-size>\n", in->si_offset);
    say(&t, "    <container-offset>0x%016" PRIx64 "</container-offset>\n", in->cnt_offset);
    say(&t, "    <supplemental-offset>0x%016" PRIx64 "</supplemental-offset>\n", facts->container_size);
    puts_(&t, "  </mount-image>\n");

    say(&t, "  <entries nth-of-image=\"1\" num=\"%u\">\n", (unsigned)facts->nentries);
    for (size_t i = 0; i < facts->nentries; i++) {
        say(&t, "    <entry offset=\"0x%08x\" size=\"0x%08x\" name=\"", (unsigned)facts->entries[i].offset,
            (unsigned)facts->entries[i].size);
        escape_str(&t, facts->entries[i].name ? facts->entries[i].name : "");
        puts_(&t, "\"/>\n");
    }
    puts_(&t, "  </entries>\n");

    // The chunk map the container's own playgo-chunk.dat declares: one scenario holding every chunk,
    // the first of them initial, and each mchunk as an outer span.
    const size_t n = pg->chunks;
    uint64_t total = 0;
    for (size_t m = 0; m < pg->nmchunks; m++) total += pg->mchunks[m][1];
    say(&t, "  <chunkinfo size=\"%u\" nested=\"true\" sdk=\"0x00850000\" disps=\"0x0011\">\n",
        (unsigned)pg->chunk_dat_len);
    puts_(&t, "    <contentid>");
    escape_str(&t, in->content_id);
    puts_(&t, "</contentid>\n");
    puts_(&t, "    <languages default=\"1\">0xffffffffffffffff</languages>\n");
    // A kept layout (mp_pkg_playgo_build_own) declares several: each with its own chunks, from the table.
    static const char *const scen_tags[2] = {"overall", "default"};
    const uint8_t *cd = pg->chunk_dat;
    const unsigned modes = pg->chunk_dat_len >= 0x100 ? (unsigned)cd[0x0E] | (unsigned)cd[0x0F] << 8 : 1;
    say(&t, "    <scenarios num=\"%u\" default=\"%u\" groups=\"0\">\n", modes,
        modes > 1 ? (unsigned)cd[0x14] | (unsigned)cd[0x15] << 8 : 0);
    for (unsigned s = 0; modes > 1 && s < modes; s++) {
        const uint8_t *r = cd + le32(cd + 0xC0 + 4 * 8) + s * 0x20;
        const unsigned initial = (unsigned)r[0x14] | (unsigned)r[0x15] << 8, count = (unsigned)r[0x16] | (unsigned)r[0x17] << 8;
        const uint8_t *ids = cd + le32(cd + 0xC0 + 5 * 8) + le32(r + 0x18);
        uint64_t init_size = 0, all_size = 0;
        for (unsigned i = 0; i < count; i++) {
            const uint64_t z = chunk_size(pg, (size_t)ids[2 * i] | (size_t)ids[2 * i + 1] << 8);
            all_size += z;
            if (i < initial) init_size += z;
        }
        say(&t, "      <scenario id=\"%u\" type=\"%u\" name=\"\">\n", s, (unsigned)in->content_type);
        for (int k = 0; k < 2; k++) {
            say(&t, "        <%s initials=\"%u\" num=\"%u\" init-size=\"%" PRIu64 "\" total=\"%" PRIu64 "\">",
                scen_tags[k], initial, count, init_size, all_size);
            for (unsigned i = 0; i < count; i++)
                say(&t, i ? " %u" : "%u", (unsigned)ids[2 * i] | (unsigned)ids[2 * i + 1] << 8);
            say(&t, "</%s>\n", scen_tags[k]);
        }
        puts_(&t, "      </scenario>\n");
    }
    if (modes <= 1) say(&t, "      <scenario id=\"0\" type=\"%u\" name=\"\">\n", (unsigned)in->content_type);
    for (int k = 0; modes <= 1 && k < 2; k++) {
        say(&t, "        <%s initials=\"1\" num=\"%u\" init-size=\"%" PRIu64 "\" total=\"%" PRIu64 "\">", scen_tags[k],
            (unsigned)n, chunk_size(pg, 0), total);
        for (size_t c = 0; c < n; c++) say(&t, c ? " %u" : "%u", (unsigned)c);
        say(&t, "</%s>\n", scen_tags[k]);
    }
    if (modes <= 1) puts_(&t, "      </scenario>\n");
    puts_(&t, "    </scenarios>\n");
    say(&t, "    <chunks num=\"%u\" default=\"0xffffffffffffffff\">\n", (unsigned)n);
    for (size_t k = 0; k < n; k++) {
        const int tail = k == 0 && pg->nmchunks > n;
        say(&t,
            "      <chunk id=\"%u\" flag=\"0x80\" locus=\"0x03\" language=\"0xffffffffffffffff\" disps=\"0x0011\" "
            "num=\"%u\" size=\"%" PRIu64 "\" name=\"",
            (unsigned)k, tail ? 2u : 1u, chunk_size(pg, k));
        if (n != 1) say(&t, "Chunk #%u", (unsigned)k);
        say(&t, "\">%u", (unsigned)k);
        if (tail) say(&t, " %u", (unsigned)n);
        puts_(&t, "</chunk>\n");
    }
    puts_(&t, "    </chunks>\n");
    say(&t, "    <outers num=\"%u\" overlapped=\"0\" language-overlapped=\"0\">\n", (unsigned)pg->nmchunks);
    for (size_t m = 0; m < pg->nmchunks; m++)
        say(&t, "      <outer id=\"%u\" image=\"0\" offset=\"0x%016" PRIx64 "\" size=\"0x%016" PRIx64 "\" chunks=\"1\"/>\n",
            (unsigned)m, pg->mchunks[m][0], pg->mchunks[m][1]);
    puts_(&t, "    </outers>\n");
    puts_(&t, "  </chunkinfo>\n");

    // The outer PFS: the five-inode template this writer lays out, block for block.
    say(&t, "  <pfs-image version=\"2\" readonly=\"true\" offset=\"%" PRIu64 "\" metadata=\"%" PRIu64 "\">\n", BLOCK,
        (ol.uroot + 1) * BLOCK);
    puts_(&t, "    <sblock signed=\"true\" encrypted=\"true\" ignore-case=\"true\" index-size=\"32\" blocks=\"1\" "
              "backups=\"0\">\n");
    say(&t, "      <image-size block-size=\"%" PRIu64 "\" num=\"%" PRIu64 "\">0x%016" PRIx64 "</image-size>\n", BLOCK,
        in->outer_size / BLOCK, in->outer_size);
    puts_(&t, "      <super-inode blocks=\"1\" inodes=\"5\" root=\"0\">\n");
    say(&t, "        <inode size=\"%" PRIu64 "\" links=\"1\" mode=\"0x0000\" imode=\"0x00000000\" index=\"%" PRIu64 "\"/>\n",
        BLOCK, ol.table);
    puts_(&t, "      </super-inode>\n");
    puts_(&t, "      <seed>0x");
    hex_upper(&t, seed, 16);
    puts_(&t, "</seed>\n      <icv>0x");
    hex_upper(&t, in->icv, 32);
    puts_(&t, "</icv>\n");
    puts_(&t, "    </sblock>\n");
    say(&t, "    <root size=\"%" PRIu64 "\" links=\"1\" imode=\"0x0002000c\" index=\"%" PRIu64 "\" inode=\"0\" name=\"\">\n",
        BLOCK, ol.root);
    say(&t,
        "      <file size=\"%" PRIu64 "\" imode=\"0x0002000c\" index=\"%" PRIu64
        "\" inode=\"1\" name=\"inode_flat_path_table\"/>\n",
        il.flt[1], ol.flt);
    say(&t, "      <dir size=\"%" PRIu64 "\" links=\"3\" imode=\"0x0000000c\" index=\"%" PRIu64 "\" inode=\"2\" name=\"uroot\">\n",
        BLOCK, ol.uroot);
    const uint64_t inner_blocks = blocks_of(in->inner_size);
    say(&t,
        "        <file size=\"%" PRIu64 "\" plain=\"%" PRIu64 "\" comp=\"0%% (%" PRIu64 "/%" PRIu64
        ")\" imode=\"0x0000000d\" index=\"0\" inode=\"3\" name=\"pfs_image.dat\"/>\n",
        in->inner_size, in->inner_size, inner_blocks, inner_blocks);
    say(&t,
        "        <file size=\"%" PRIu64 "\" imode=\"0x0000000d\" index=\"%" PRIu64 "\" inode=\"4\" name=\"naps_pkg_layout.dat\"/>\n",
        in->naps_len, ol.naps);
    puts_(&t, "      </dir>\n");
    puts_(&t, "    </root>\n");
    puts_(&t, "  </pfs-image>\n");

    // The inner mount: its superblock block, the metadata region's extent, then the tree.
    const uint64_t meta_blocks = blocks_of(meta_region);
    puts_(&t, "  <nested-image version=\"2\" readonly=\"true\" offset=\"0\">\n");
    puts_(&t, "    <sblock ignore-case=\"true\" index-size=\"32\" blocks=\"1\" backups=\"0\">\n");
    say(&t, "      <image-size block-size=\"%" PRIu64 "\" num=\"%" PRIu64 "\">0x%016" PRIx64 "</image-size>\n", BLOCK,
        blocks_of(in->cnt_offset), in->cnt_offset);
    say(&t, "      <super-inode blocks=\"1\" inodes=\"%" PRIu64 "\" root=\"0\">\n",
        (uint64_t)FIRST_DIR_INODE + il.dirs + il.files);
    say(&t, "        <inode size=\"%" PRIu64 "\" links=\"1\" mode=\"0x0000\" imode=\"0x%08x\" index=\"%" PRIu64 "\"/>\n",
        BLOCK, FLAGS_TABLE, meta_base / BLOCK);
    puts_(&t, "      </super-inode>\n");
    puts_(&t, "    </sblock>\n");
    say(&t,
        "    <metadata size=\"%" PRIu64 "\" plain=\"%" PRIu64 "\" comp=\"0%% (%" PRIu64 "/%" PRIu64 ")\" offset=\"%" PRIu64
        "\" poffset=\"%" PRIu64 "\" afid=\"0\"/>\n",
        meta_region, meta_region, meta_blocks, meta_blocks, meta_base, meta_base);
    say(&t, "    <root plain=\"%" PRIu64 "\" poffset=\"%" PRIu64 "\" links=\"1\" imode=\"0x%08x\" inode=\"0\" name=\"\">\n",
        il.super_root[1], il.super_root[0], FLAGS_TABLE);
    // plan.rs super_root_dirents: the three tables (uroot follows as the tree).
    static const struct {
        const char *name;
        unsigned inode;
    } tables[3] = {{"inode_flat_path_table", INODE_FLT_INODE},
                   {"apr_flat_path_table", APR_FLT_INODE},
                   {"afid_to_ino_table", AFID_TABLE_INODE}};
    const uint64_t *const extent[3] = {il.flt, il.flt_apr, il.afid};
    for (int i = 0; i < 3; i++)
        say(&t, "      <file plain=\"%" PRIu64 "\" poffset=\"%" PRIu64 "\" imode=\"0x%08x\" inode=\"%u\" name=\"%s\"/>\n",
            extent[i][1], extent[i][0], FLAGS_TABLE, tables[i].inode, tables[i].name);
    // uroot and everything below it, in pre-order, exactly as the mount lays them out.
    inner_tree(&t, in->inner, il.dirs, 3);
    puts_(&t, "    </root>\n");
    puts_(&t, "  </nested-image>\n");
    puts_(&t, "</package-configuration>\n");

    free(title);
    free(master);
    free(firmware);
    if (t.oom || !t.p) {
        free(t.p);
        mp_err_set(e, "out of memory");
        return -1;
    }
    *xml = (uint8_t *)t.p;
    *len = t.n;
    return 0;
}
