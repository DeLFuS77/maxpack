// SPDX-License-Identifier: GPL-3.0-or-later
// The install manifest of a PS5 package (mp_pkg_pfsimage.c): the element set and its order, the
// package's own geometry, the version and firmware forms, the digest and hex forms, the marker in
// both seed places, the outer PFS's five inodes at the blocks mp_pkg_outer lays them, the inner tree
// checked against the inner image's own inode table and folder entries, a many-chunk PlayGo map, an
// add-on, the same bytes twice and for the files given in another order.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/pfsimage.rs at 0341b87.
// The sample tree, the facts and the numbers are upstream's sample() (with sce_sys/keystone,
// which upstream's plan generates and MaxPack's must be given, and this project's test content ID and
// title); pfsimage_sections is upstream's the_document_carries_the_sample_element_set,
// pfsimage_geometry its the_geometry_is_the_builds_own, pfsimage_versions its
// the_version_forms_match_the_samples, pfsimage_forms its digest_lines_are_sixteen_bytes_each and
// hex_words_are_bare_and_upper_case.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_pkg_pfsimage.h"
#include "mp_test.h"

#define BLK 0x10000ull
#define CID "UP0000-PPSA01234_00-COPPERVALE000000"
#define NTREE 8

static const mp_pkg_in_file TREE[NTREE] = {
    {"eboot.bin", 4000, 0, 1},
    {"data/one.bin", 600000, 0, 0},
    {"sce_sys/param.json", 197, 0, 0},
    {"sce_sys/icon0.png", 2048, 0, 0},
    {"sce_sys/icon0.dds", 4096, 0, 0},
    {"sce_sys/about/right.sprx", 4, 0, 1},
    {"sce_sys/keystone", 96, 0, 0},
    {"data/notes&\"<x>\".txt", 10, 0, 0},
};

static const mp_pkg_cnt_named ENTRIES[2] = {{0x38f7, 0x9a, "param.json"}, {0x3c31, 0x190, "playgo-chunk.dat"}};

static const char PARAM[] = "{\"titleName\":\"Copper Vale\",\"masterVersion\":\"01.00\","
                            "\"requiredSystemSoftwareVersion\":\"0x1160000000000000\"}";

typedef struct {
    mp_pkg_inner *inner;
    mp_pkg_outer *outer;
    mp_pkg_playgo pg;
    mp_pkg_cnt_facts facts;
    mp_pkg_pfsimage_in in;
    char *xml;
    size_t len;
} sample;

static void sample_free(sample *s) {
    mp_pkg_inner_free(s->inner);
    mp_pkg_outer_free(s->outer);
    mp_pkg_playgo_free(&s->pg);
    free(s->xml);
    memset(s, 0, sizeof *s);
}

// The tree planned (files[order[i]] in that order), its outer PFS, a PlayGo map of `chunks` chunks
// over [0, cnt_offset), upstream's made-up facts and numbers: the inputs, not yet built.
static int sample_inputs(sample *s, const int *order, uint16_t chunks, uint64_t cnt_offset) {
    memset(s, 0, sizeof *s);
    mp_pkg_in_file files[NTREE];
    for (int i = 0; i < NTREE; i++) files[i] = TREE[order ? order[i] : i];
    mp_err e = {{0}};
    if (mp_pkg_inner_plan(files, NTREE, 0, &s->inner, &e) != 0) return -1;
    if (mp_pkg_outer_new(mp_pkg_inner_mount(s->inner), 4096, 0, &s->outer, &e) != 0) return -1;
    const char *paths[NTREE];
    uint64_t at[NTREE], size[NTREE];
    for (size_t i = 0; i < NTREE; i++) {
        paths[i] = files[i].path;
        at[i] = BLK + mp_pkg_inner_file(s->inner, i)->logical;
        size[i] = files[i].size;
    }
    if (mp_pkg_playgo_build(CID, paths, at, size, NTREE, cnt_offset, chunks, NULL, 0, NULL, 0, NULL, 0, &s->pg, &e) !=
        0)
        return -1;
    mp_pkg_cnt_facts *f = &s->facts;
    f->container_size = 0x10000;
    f->mandatory_size = 0x3991;
    f->body_offset = 0x2000;
    f->body_size = 0xE000;
    memset(f->body_digest, 2, 32);
    memset(f->package_digest, 3, 32);
    memset(f->fih_digest, 4, 32);
    memset(f->content_digest, 5, 32);
    memset(f->header_digest, 6, 32);
    memset(f->system_digest, 7, 32);
    memset(f->param_digest, 8, 32);
    f->entries = ENTRIES;
    f->nentries = 2;
    mp_pkg_pfsimage_in *in = &s->in;
    in->facts = f;
    in->content_id = CID;
    in->content_type = 0x26;
    in->param_json = (const uint8_t *)PARAM;
    in->param_len = sizeof PARAM - 1;
    in->content_version = 0x01000000;
    in->cnt_offset = cnt_offset;
    in->si_offset = 0x170000;
    in->outer_size = 0x150000;
    in->inner_size = 0xE0000;
    memset(in->game_digest, 0x22, 32);
    memset(in->icv, 0x33, 32);
    in->playgo = &s->pg;
    in->outer = s->outer;
    in->naps_len = 247;
    in->inner = s->inner;
    return 0;
}

static int sample_build(sample *s) {
    uint8_t *xml = NULL;
    mp_err e = {{0}};
    if (mp_pkg_pfsimage_build(&s->in, &xml, &s->len, &e) != 0) {
        fprintf(stderr, "pfsimage: %s\n", e.msg);
        return -1;
    }
    s->xml = malloc(s->len + 1);
    if (s->xml) {
        memcpy(s->xml, xml, s->len);
        s->xml[s->len] = 0;
    }
    free(xml);
    return s->xml ? 0 : -1;
}

static int sample_make(sample *s) {
    if (sample_inputs(s, NULL, 1, 0x160000) != 0 || sample_build(s) != 0) {
        sample_free(s);
        return -1;
    }
    return 0;
}

// The tag of a line that opens an element, if it is one (upstream's tag()).
static int line_tag(const char *line, size_t n, char *tag, size_t cap) {
    size_t i = 0;
    while (i < n && line[i] == ' ') i++;
    if (i >= n || line[i] != '<' || (i + 1 < n && line[i + 1] == '/')) return 0;
    size_t s = ++i;
    while (i < n && line[i] != ' ' && line[i] != '>' && line[i] != '/') i++;
    if (i - s + 1 > cap) return 0;
    memcpy(tag, line + s, i - s);
    tag[i - s] = 0;
    return 1;
}

// The line holding needle (from its start), or NULL.
static const char *line_of(const char *xml, const char *needle) {
    const char *p = strstr(xml, needle);
    if (!p) return NULL;
    while (p > xml && p[-1] != '\n') p--;
    return p;
}

static size_t line_len(const char *line) {
    const char *e = strchr(line, '\n');
    return e ? (size_t)(e - line) : strlen(line);
}

// Attribute name="..." of the line, as a string.
static int attr_str(const char *line, const char *name, char *out, size_t cap) {
    size_t n = line_len(line);
    char key[64];
    snprintf(key, sizeof key, " %s=\"", name);
    size_t kl = strlen(key);
    for (size_t i = 0; i + kl <= n; i++)
        if (!memcmp(line + i, key, kl)) {
            const char *v = line + i + kl, *end = memchr(v, '"', n - (i + kl));
            if (!end || (size_t)(end - v) + 1 > cap) return -1;
            memcpy(out, v, (size_t)(end - v));
            out[end - v] = 0;
            return 0;
        }
    return -1;
}

static uint64_t attr_u64(const char *line, const char *name) {
    char v[64];
    if (attr_str(line, name, v, sizeof v) != 0) return ~0ull;
    return strtoull(v, NULL, v[0] == '0' && v[1] == 'x' ? 16 : 10);
}

static uint64_t le(const uint8_t *p, int n) {
    uint64_t v = 0;
    for (int i = n - 1; i >= 0; i--) v = v << 8 | p[i];
    return v;
}

MP_TEST(pfsimage_sections) {
    sample s;
    if (sample_make(&s) != 0) {
        MP_FAIL_("could not build the sample");
        return;
    }
    static const char *const SECTIONS[] = {"package-configuration", "config", "digests", "params", "container",
                                           "mount-image", "entries", "chunkinfo", "pfs-image", "nested-image"};
    static const char *const ELEMENTS[] = {
        "content-id", "primary-id", "longname", "required-system-version", "drm-type", "content-type",
        "num-of-images", "package-size", "version-date", "version-hash", "content-digest", "game-digest",
        "header-digest", "system-digest", "param-digest", "package-digest", "contentId", "contentVersion",
        "masterVersion", "requiredSystemSoftwareVersion", "titleName", "container-size", "mandatory-size",
        "body-offset", "body-size", "body-digest", "pfs-offset-align", "pfs-size-align", "pfs-image-offset",
        "pfs-image-size", "fixed-info-size", "pfs-image-seed", "sblock-digest", "fixed-info-digest",
        "mount-image-offset", "mount-image-size", "container-offset", "supplemental-offset", "entry", "contentid",
        "languages", "scenarios", "scenario", "overall", "default", "chunks", "chunk", "outers", "outer", "sblock",
        "image-size", "super-inode", "inode", "seed", "icv", "metadata", "root", "file", "dir"};
    size_t nsec = 0, bad_order = 0;
    int seen[sizeof ELEMENTS / sizeof ELEMENTS[0]] = {0};
    for (const char *p = s.xml; *p;) {
        size_t n = line_len(p);
        char tag[64];
        if (line_tag(p, n, tag, sizeof tag)) {
            for (size_t k = 0; k < sizeof SECTIONS / sizeof SECTIONS[0]; k++)
                if (!strcmp(tag, SECTIONS[k])) bad_order += nsec++ != k;
            for (size_t k = 0; k < sizeof ELEMENTS / sizeof ELEMENTS[0]; k++) seen[k] |= !strcmp(tag, ELEMENTS[k]);
        }
        p += n + (p[n] == '\n');
    }
    MP_CHECK_EQ_U64(nsec, 10);
    MP_CHECK_EQ_U64(bad_order, 0);
    for (size_t k = 0; k < sizeof ELEMENTS / sizeof ELEMENTS[0]; k++)
        if (!seen[k]) MP_FAIL_("missing <%s>", ELEMENTS[k]);
    // The document's frame: the declaration, the root element, a newline after every line.
    const char *head = "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n"
                       "<package-configuration version=\"1.0\" type=\"package-info\">\n";
    const char *tail = "</package-configuration>\n";
    MP_CHECK(!strncmp(s.xml, head, strlen(head)));
    MP_CHECK(s.len > strlen(tail) && !strcmp(s.xml + s.len - strlen(tail), tail));
    MP_CHECK_EQ_U64(strlen(s.xml), s.len);
    sample_free(&s);
}

MP_TEST(pfsimage_geometry) {
    sample s;
    if (sample_make(&s) != 0) {
        MP_FAIL_("could not build the sample");
        return;
    }
    const char *x = s.xml;
    MP_CHECK_CONTAINS(x, "<package-size>1507328</package-size>");
    MP_CHECK_CONTAINS(x, "<container-offset>0x0000000000160000</container-offset>");
    MP_CHECK_CONTAINS(x, "<mount-image-size>0x0000000000170000</mount-image-size>");
    MP_CHECK_CONTAINS(x, "<container-size>0x0000000000010000</container-size>");
    MP_CHECK_CONTAINS(x, "<pfs-image-size>0x0000000000150000</pfs-image-size>");
    MP_CHECK_CONTAINS(x, "<content-type>PS5GD</content-type>");
    MP_CHECK_CONTAINS(x, "<longname>" CID "-C00000000-M0000000000000000-GD</longname>");
    MP_CHECK_CONTAINS(x, "<required-system-version>11.600.000.00000000</required-system-version>");
    MP_CHECK_CONTAINS(x, "<titleName>Copper Vale</titleName>");
    MP_CHECK_CONTAINS(x, "name=\"uroot\">");
    MP_CHECK_CONTAINS(x, "name=\"sce_sys\">");
    MP_CHECK_CONTAINS(x, "<entries nth-of-image=\"1\" num=\"2\">");
    // One chunk spanning the container, as playgo-chunk.dat declares.
    MP_CHECK_CONTAINS(x, "init-size=\"1441792\" total=\"1441792\"");
    MP_CHECK_CONTAINS(x, "size=\"0x0000000000160000\" chunks=\"1\"/>");
    // The rest of the config, the container and the mount image, as upstream writes them.
    MP_CHECK_CONTAINS(x, "  <config version=\"01.000.000\" metadata=\"0\" primary=\"yes\">\n"
                         "    <content-id>" CID "</content-id>\n"
                         "    <primary-id>" CID "</primary-id>\n");
    MP_CHECK_CONTAINS(x, "    <drm-type version=\"1\">PS5</drm-type>\n");
    MP_CHECK_CONTAINS(x, "    <num-of-images>1</num-of-images>\n");
    MP_CHECK_CONTAINS(x, "    <version-date>0x20240508</version-date>\n    <version-hash>0x090fbfc1</version-hash>\n");
    MP_CHECK_CONTAINS(x, "    <contentId>" CID "</contentId>\n    <contentVersion>01.000.000</contentVersion>\n"
                         "    <masterVersion>01.00</masterVersion>\n"
                         "    <requiredSystemSoftwareVersion>0x1160000000000000</requiredSystemSoftwareVersion>\n");
    MP_CHECK_CONTAINS(x, "    <mandatory-size>0x0000000000003991</mandatory-size>\n"
                         "    <body-offset>0x0000000000002000</body-offset>\n"
                         "    <body-size>0x000000000000e000</body-size>\n");
    MP_CHECK_CONTAINS(x, "    <pfs-offset-align>0x0000000000010000</pfs-offset-align>\n"
                         "    <pfs-size-align>0x0000000000010000</pfs-size-align>\n"
                         "    <pfs-image-offset>0x0000000000010000</pfs-image-offset>\n");
    MP_CHECK_CONTAINS(x, "    <fixed-info-size>0x00010000</fixed-info-size>\n");
    MP_CHECK_CONTAINS(x, "    <mount-image-offset>0x0000000000000000</mount-image-offset>\n");
    MP_CHECK_CONTAINS(x, "    <supplemental-offset>0x0000000000010000</supplemental-offset>\n");
    MP_CHECK_CONTAINS(x, "    <entry offset=\"0x000038f7\" size=\"0x0000009a\" name=\"param.json\"/>\n"
                         "    <entry offset=\"0x00003c31\" size=\"0x00000190\" name=\"playgo-chunk.dat\"/>\n");
    // The chunk map: one scenario of the content's type, one chunk without a name, its one mchunk.
    MP_CHECK_CONTAINS(x, "  <chunkinfo size=\"400\" nested=\"true\" sdk=\"0x00850000\" disps=\"0x0011\">\n"
                         "    <contentid>" CID "</contentid>\n"
                         "    <languages default=\"1\">0xffffffffffffffff</languages>\n"
                         "    <scenarios num=\"1\" default=\"0\" groups=\"0\">\n"
                         "      <scenario id=\"0\" type=\"38\" name=\"\">\n"
                         "        <overall initials=\"1\" num=\"1\" init-size=\"1441792\" total=\"1441792\">0</overall>\n"
                         "        <default initials=\"1\" num=\"1\" init-size=\"1441792\" total=\"1441792\">0</default>\n");
    MP_CHECK_CONTAINS(x, "    <chunks num=\"1\" default=\"0xffffffffffffffff\">\n"
                         "      <chunk id=\"0\" flag=\"0x80\" locus=\"0x03\" language=\"0xffffffffffffffff\" "
                         "disps=\"0x0011\" num=\"1\" size=\"1441792\" name=\"\">0</chunk>\n"
                         "    </chunks>\n"
                         "    <outers num=\"1\" overlapped=\"0\" language-overlapped=\"0\">\n"
                         "      <outer id=\"0\" image=\"0\" offset=\"0x0000000000000000\" size=\"0x0000000000160000\" "
                         "chunks=\"1\"/>\n");
    // A name escaped for XML.
    MP_CHECK_CONTAINS(x, "name=\"notes&amp;&quot;&lt;x&gt;&quot;.txt\"/>");
    sample_free(&s);
}

static char *with(const char *param, uint32_t content_version, uint32_t content_type) {
    sample s;
    if (sample_inputs(&s, NULL, 1, 0x160000) != 0) {
        sample_free(&s);
        return NULL;
    }
    s.in.param_json = (const uint8_t *)param;
    s.in.param_len = param ? strlen(param) : 0;
    s.in.content_version = content_version;
    s.in.content_type = content_type;
    char *x = NULL;
    if (sample_build(&s) == 0) {
        x = s.xml;
        s.xml = NULL;
    }
    sample_free(&s);
    return x;
}

MP_TEST(pfsimage_versions) {
    // The 2-3-3 BCD content version as MM.mmm.ppp, in the config and the params.
    char *x = with(PARAM, 0x01044000, 0x26);
    MP_CHECK_CONTAINS(x, "<config version=\"01.044.000\"");
    MP_CHECK_CONTAINS(x, "<contentVersion>01.044.000</contentVersion>");
    free(x);
    x = with(PARAM, 0x0912A3B4, 0x26);
    MP_CHECK_CONTAINS(x, "<contentVersion>09.12a.3b4</contentVersion>");
    free(x);
    // The firmware word's dotted 2-3-3-8 form.
    x = with("{\"requiredSystemSoftwareVersion\":\"0x0100000000000000\"}", 0x01000000, 0x26);
    MP_CHECK_CONTAINS(x, "<required-system-version>01.000.000.00000000</required-system-version>");
    free(x);
    x = with("{\"requiredSystemSoftwareVersion\":\"0x1360000001020304\"}", 0x01000000, 0x26);
    MP_CHECK_CONTAINS(x, "<required-system-version>13.600.000.01020304</required-system-version>");
    free(x);
    // Not 16 digits: 0.0.0.0. Upper-case 0X and repeated prefixes are taken off, as trim_start_matches does.
    x = with("{\"requiredSystemSoftwareVersion\":\"0x12\"}", 0x01000000, 0x26);
    MP_CHECK_CONTAINS(x, "<required-system-version>0.0.0.0</required-system-version>");
    MP_CHECK_CONTAINS(x, "<requiredSystemSoftwareVersion>0x12</requiredSystemSoftwareVersion>");
    free(x);
    x = with("{\"requiredSystemSoftwareVersion\":\"0X0x1160000000000000\"}", 0x01000000, 0x26);
    MP_CHECK_CONTAINS(x, "<required-system-version>0.0.0.0</required-system-version>");
    free(x);
    x = with("{\"requiredSystemSoftwareVersion\":\"0x0x0X1160000000000000\"}", 0x01000000, 0x26);
    MP_CHECK_CONTAINS(x, "<required-system-version>11.600.000.00000000</required-system-version>");
    free(x);
    // Fields param.json lacks (or that are not strings, or no param.json at all): upstream's defaults.
    const char *bare[] = {"{}", "{\"titleName\":7,\"masterVersion\":null}", "not json", NULL,
                          "\xEF\xBB\xBF{\"localizedParameters\":{}}"};
    for (int i = 0; i < 5; i++) {
        x = with(bare[i], 0x01000000, 0x26);
        MP_CHECK_CONTAINS(x, "<required-system-version>01.000.000.00000000</required-system-version>");
        MP_CHECK_CONTAINS(x, "<masterVersion>01.00</masterVersion>");
        MP_CHECK_CONTAINS(x, "<requiredSystemSoftwareVersion>0x0100000000000000</requiredSystemSoftwareVersion>");
        MP_CHECK_CONTAINS(x, "<titleName></titleName>");
        free(x);
    }
    // A byte-order mark is not in the way; the title is escaped.
    x = with("\xEF\xBB\xBF{\"titleName\":\"Copper Vale <&> \\\"II\\\"\",\"masterVersion\":\"02.30\"}", 0x01000000,
             0x26);
    MP_CHECK_CONTAINS(x, "<titleName>Copper Vale &lt;&amp;&gt; &quot;II&quot;</titleName>");
    MP_CHECK_CONTAINS(x, "<masterVersion>02.30</masterVersion>");
    free(x);
    // An add-on: PS5AC, and the scenario's type is the content type.
    x = with(PARAM, 0x01000000, 0x21);
    MP_CHECK_CONTAINS(x, "<content-type>PS5AC</content-type>");
    MP_CHECK_CONTAINS(x, "<longname>" CID "-C00000000-M0000000000000000-AC</longname>");
    MP_CHECK_CONTAINS(x, "<scenario id=\"0\" type=\"33\" name=\"\">");
    free(x);
}

MP_TEST(pfsimage_forms) {
    sample s;
    if (sample_make(&s) != 0) {
        MP_FAIL_("could not build the sample");
        return;
    }
    // A digest: sixteen 0xNN bytes to a line, six spaces in, the tags at four.
    char row5[80], row2[80];
    size_t pos = 0;
    for (int i = 0; i < 16; i++) {
        if (i) {
            row5[pos] = row2[pos] = ' ';
            pos++;
        }
        memcpy(row5 + pos, "0x05", 4);
        memcpy(row2 + pos, "0x02", 4);
        pos += 4;
    }
    row5[pos] = row2[pos] = 0;
    MP_CHECK_EQ_U64(pos, 79);
    char want[512];
    snprintf(want, sizeof want, "    <content-digest>\n      %s\n      %s\n    </content-digest>\n", row5, row5);
    MP_CHECK_CONTAINS(s.xml, want);
    snprintf(want, sizeof want, "    <body-digest>\n      %s\n      %s\n    </body-digest>\n", row2, row2);
    MP_CHECK_CONTAINS(s.xml, want);
    // The digests' order, and which is which.
    const char *order[] = {"content-digest", "game-digest", "header-digest", "system-digest", "param-digest",
                           "package-digest"};
    const char *bytes[] = {"0x05", "0x22", "0x06", "0x07", "0x08", "0x03"};
    const char *prev = s.xml;
    for (int i = 0; i < 6; i++) {
        char tag[64];
        snprintf(tag, sizeof tag, "    <%s>\n      %s ", order[i], bytes[i]);
        const char *at = strstr(s.xml, tag);
        MP_CHECK(at != NULL && at > prev);
        if (at) prev = at;
    }
    MP_CHECK_CONTAINS(s.xml, "    <sblock-digest>\n      0x22 ");
    MP_CHECK_CONTAINS(s.xml, "    <fixed-info-digest>\n      0x04 ");
    // Hex words bare and upper case: the ICV, and the seed, which is the marker.
    MP_CHECK_CONTAINS(s.xml, "      <icv>0x3333333333333333333333333333333333333333333333333333333333333333</icv>\n");
    MP_CHECK_CONTAINS(s.xml, "      <seed>0x505052504C41494E2D4E4F4155544821</seed>\n");
    MP_CHECK_CONTAINS(s.xml, "    <pfs-image-seed>\n      0x50 0x50 0x52 0x50 0x4c 0x41 0x49 0x4e 0x2d 0x4e 0x4f 0x41 "
                             "0x55 0x54 0x48 0x21\n    </pfs-image-seed>\n");
    char hex[40] = "0x";
    for (int i = 0; i < 16; i++) snprintf(hex + 2 + 2 * i, 3, "%02X", (unsigned char)MP_PKG_MARKER[i]);
    MP_CHECK_CONTAINS(s.xml, hex);
    sample_free(&s);
}

// The 0xA8-byte inode `ino` of the inner image's table, in its metadata region.
static const uint8_t *inode_at(const uint8_t *region, uint64_t meta_base, uint64_t ino) {
    uint64_t table = le(region + 0xD8, 8) * BLK - meta_base;
    return region + table + ino / 390 * BLK + ino % 390 * 0xA8;
}

// The bytes of a folder's entries, summed from their own sizes, and its first entry's inode and kind.
static uint64_t entries_len(const uint8_t *p, size_t n, uint32_t *first_inode, uint32_t *first_kind) {
    uint64_t at = 0;
    *first_inode = (uint32_t)le(p, 4);
    *first_kind = (uint32_t)le(p + 4, 4);
    while (at + 16 <= n && le(p + at + 12, 4)) at += le(p + at + 12, 4);
    return at;
}

MP_TEST(pfsimage_tree) {
    sample s;
    if (sample_make(&s) != 0) {
        MP_FAIL_("could not build the sample");
        return;
    }
    uint8_t *region = NULL;
    size_t rlen = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_inner_metadata(s.inner, &region, &rlen, &e) == 0);
    if (!region) {
        sample_free(&s);
        return;
    }
    const uint64_t base = mp_pkg_inner_meta_base(s.inner);
    char want[256];

    // The outer PFS: its five inodes where mp_pkg_outer lays them (the table after the superblock,
    // the super-root's entries, the flat path table, then uroot's entries last) and the map after
    // the stored image.
    const uint64_t sb = mp_pkg_outer_sb_block(s.outer), blocks = mp_pkg_outer_blocks(s.outer);
    const uint64_t mount = mp_pkg_inner_mount(s.inner);
    snprintf(want, sizeof want, "  <pfs-image version=\"2\" readonly=\"true\" offset=\"65536\" metadata=\"%llu\">\n",
             (unsigned long long)(blocks * BLK));
    MP_CHECK_CONTAINS(s.xml, want);
    MP_CHECK_CONTAINS(s.xml, "    <sblock signed=\"true\" encrypted=\"true\" ignore-case=\"true\" index-size=\"32\" "
                             "blocks=\"1\" backups=\"0\">\n"
                             "      <image-size block-size=\"65536\" num=\"21\">0x0000000000150000</image-size>\n"
                             "      <super-inode blocks=\"1\" inodes=\"5\" root=\"0\">\n");
    snprintf(want, sizeof want,
             "        <inode size=\"65536\" links=\"1\" mode=\"0x0000\" imode=\"0x00000000\" index=\"%llu\"/>\n",
             (unsigned long long)(sb + 1));
    MP_CHECK_CONTAINS(s.xml, want);
    snprintf(want, sizeof want,
             "    <root size=\"65536\" links=\"1\" imode=\"0x0002000c\" index=\"%llu\" inode=\"0\" name=\"\">\n",
             (unsigned long long)(sb + 2));
    MP_CHECK_CONTAINS(s.xml, want);
    // Upstream gives the outer flat path table the inner one's length (pfsimage.rs flt_len).
    uint64_t inner_flt = le(inode_at(region, base, 1) + 8, 8);
    MP_CHECK_EQ_U64(inner_flt, 0x40 + 16 * (3 + NTREE));
    snprintf(want, sizeof want,
             "      <file size=\"%llu\" imode=\"0x0002000c\" index=\"%llu\" inode=\"1\" name=\"inode_flat_path_table\"/>\n",
             (unsigned long long)inner_flt, (unsigned long long)(sb + 3));
    MP_CHECK_CONTAINS(s.xml, want);
    snprintf(want, sizeof want,
             "      <dir size=\"65536\" links=\"3\" imode=\"0x0000000c\" index=\"%llu\" inode=\"2\" name=\"uroot\">\n",
             (unsigned long long)(blocks - 1));
    MP_CHECK_CONTAINS(s.xml, want);
    MP_CHECK_CONTAINS(s.xml, "        <file size=\"917504\" plain=\"917504\" comp=\"0% (14/14)\" imode=\"0x0000000d\" "
                             "index=\"0\" inode=\"3\" name=\"pfs_image.dat\"/>\n");
    snprintf(want, sizeof want,
             "        <file size=\"247\" imode=\"0x0000000d\" index=\"%llu\" inode=\"4\" name=\"naps_pkg_layout.dat\"/>\n",
             (unsigned long long)(mount / BLK));
    MP_CHECK_CONTAINS(s.xml, want);

    // The inner mount's superblock and metadata region.
    MP_CHECK_CONTAINS(s.xml, "  <nested-image version=\"2\" readonly=\"true\" offset=\"0\">\n"
                             "    <sblock ignore-case=\"true\" index-size=\"32\" blocks=\"1\" backups=\"0\">\n"
                             "      <image-size block-size=\"65536\" num=\"22\">0x0000000000160000</image-size>\n"
                             "      <super-inode blocks=\"1\" inodes=\"16\" root=\"0\">\n");
    snprintf(want, sizeof want,
             "        <inode size=\"65536\" links=\"1\" mode=\"0x0000\" imode=\"0x00020010\" index=\"%llu\"/>\n",
             (unsigned long long)(base / BLK));
    MP_CHECK_CONTAINS(s.xml, want);
    snprintf(want, sizeof want,
             "    <metadata size=\"%llu\" plain=\"%llu\" comp=\"0%% (%llu/%llu)\" offset=\"%llu\" poffset=\"%llu\" afid=\"0\"/>\n",
             (unsigned long long)rlen, (unsigned long long)rlen, (unsigned long long)(rlen / BLK),
             (unsigned long long)(rlen / BLK), (unsigned long long)base, (unsigned long long)base);
    MP_CHECK_CONTAINS(s.xml, want);

    // Every line of the tree against the inode table and the folders' own entries.
    const char *nested = strstr(s.xml, "<nested-image");
    const char *root = nested ? line_of(nested, "    <root plain=") : NULL;
    MP_CHECK(root != NULL);
    if (!root) {
        free(region);
        sample_free(&s);
        return;
    }
    const uint8_t *i0 = inode_at(region, base, 0);
    MP_CHECK_EQ_U64(attr_u64(root, "poffset"), le(i0 + 0x60, 8));
    uint32_t fi, fk;
    uint64_t at0 = attr_u64(root, "poffset") - base;
    MP_CHECK_EQ_U64(entries_len(region + at0, BLK, &fi, &fk), attr_u64(root, "plain"));
    MP_CHECK_EQ_U64(attr_u64(root, "plain"), 144);
    int dirs = 0, files = 0, table_files = 0;
    uint32_t seen = 0;
    for (const char *p = root + line_len(root) + 1; *p && strncmp(p, "    </root>", 11); p += line_len(p) + 1) {
        size_t depth = 0;
        while (p[depth] == ' ') depth++;
        if (strncmp(p + depth, "<dir ", 5) && strncmp(p + depth, "<file ", 6)) continue;
        uint64_t ino = attr_u64(p, "inode");
        const uint8_t *rec = inode_at(region, base, ino);
        char name[128] = "";
        attr_str(p, "name", name, sizeof name);
        if (ino < 32) seen |= 1u << ino;
        if (!strncmp(p + depth, "<dir ", 5)) {
            dirs++;
            MP_CHECK_EQ_U64(attr_u64(p, "links"), le(rec + 2, 2));
            MP_CHECK_EQ_U64(attr_u64(p, "poffset"), le(rec + 0x60, 8));
            uint64_t plain = attr_u64(p, "plain");
            MP_CHECK_EQ_U64((plain + BLK - 1) / BLK * BLK, le(rec + 8, 8));
            MP_CHECK_EQ_U64(entries_len(region + (attr_u64(p, "poffset") - base), BLK, &fi, &fk), plain);
            MP_CHECK_EQ_U64(fi, ino);
            MP_CHECK_EQ_U64(fk, 4);   // "."
            char mode[16];
            if (ino == 4) {
                // uroot: its own name, the data flag, no mode.
                MP_CHECK_STR(name, "uroot");
                MP_CHECK_EQ_U64(depth, 6);
                MP_CHECK_EQ_U64(attr_u64(p, "imode"), 0x10);
                MP_CHECK(attr_str(p, "mode", mode, sizeof mode) != 0);
            } else {
                // Every other folder: the table flags and the folder mode, as upstream writes them
                // (the inode table gives a folder outside sce_sys the data flag; the manifest does not).
                MP_CHECK_EQ_U64(attr_u64(p, "imode"), 0x20010);
                MP_CHECK(attr_str(p, "mode", mode, sizeof mode) == 0 && !strcmp(mode, "0x4168"));
            }
            if (!strcmp(name, "about")) MP_CHECK_EQ_U64(depth, 10);
            if (!strcmp(name, "sce_sys") || !strcmp(name, "data")) MP_CHECK_EQ_U64(depth, 8);
        } else if (ino <= 3) {
            // The super-root's three tables.
            table_files++;
            MP_CHECK_EQ_U64(depth, 6);
            MP_CHECK_EQ_U64(attr_u64(p, "plain"), le(rec + 8, 8));
            MP_CHECK_EQ_U64(attr_u64(p, "poffset"), le(rec + 0x60, 8));
            MP_CHECK_EQ_U64(attr_u64(p, "imode"), 0x20010);
        } else {
            files++;
            MP_CHECK_EQ_U64(attr_u64(p, "plain"), le(rec + 8, 8));
            MP_CHECK_EQ_U64(attr_u64(p, "poffset"), le(rec + 0x60, 8));
            MP_CHECK_EQ_U64(attr_u64(p, "imode"), le(rec + 4, 4));
            if (!strcmp(name, "right.sprx")) {
                MP_CHECK_EQ_U64(depth, 12);
                MP_CHECK_EQ_U64(attr_u64(p, "imode"), 0x20050);
            }
            if (!strcmp(name, "eboot.bin")) MP_CHECK_EQ_U64(attr_u64(p, "imode"), 0x50);
            if (!strcmp(name, "one.bin")) MP_CHECK_EQ_U64(attr_u64(p, "imode"), 0x30);
            if (!strcmp(name, "keystone")) MP_CHECK_EQ_U64(attr_u64(p, "plain"), 96);
        }
    }
    MP_CHECK_EQ_U64(dirs, 4);
    MP_CHECK_EQ_U64(files, NTREE);
    MP_CHECK_EQ_U64(table_files, 3);
    MP_CHECK_EQ_U64(seen, 0xFFFEu);   // inodes 1-15, each at least once (and the counts above: once)
    // The files of a folder after its sub-folders, each in the tree's order: uroot's sub-folders data
    // and sce_sys come before eboot.bin.
    const char *data = strstr(nested, "name=\"data\">"), *sys = strstr(nested, "name=\"sce_sys\">"),
               *eboot = strstr(nested, "name=\"eboot.bin\"/>");
    MP_CHECK(data && sys && eboot && data < sys && sys < eboot);
    free(region);
    sample_free(&s);
}

MP_TEST(pfsimage_chunks) {
    // Four chunks over the image: each named, chunk 0 owning its slice and the tail.
    sample s;
    if (sample_inputs(&s, NULL, 4, 0x700000) != 0 || sample_build(&s) != 0) {
        MP_FAIL_("could not build the sample");
        sample_free(&s);
        return;
    }
    const mp_pkg_playgo *pg = &s.pg;
    MP_CHECK_EQ_U64(pg->chunks, 4);
    MP_CHECK_EQ_U64(pg->nmchunks, 5);
    char want[512];
    uint64_t c0 = pg->mchunks[0][1] + pg->mchunks[4][1];
    snprintf(want, sizeof want,
             "        <overall initials=\"1\" num=\"4\" init-size=\"%llu\" total=\"7340032\">0 1 2 3</overall>\n",
             (unsigned long long)c0);
    MP_CHECK_CONTAINS(s.xml, want);
    snprintf(want, sizeof want,
             "      <chunk id=\"0\" flag=\"0x80\" locus=\"0x03\" language=\"0xffffffffffffffff\" disps=\"0x0011\" "
             "num=\"2\" size=\"%llu\" name=\"Chunk #0\">0 4</chunk>\n",
             (unsigned long long)c0);
    MP_CHECK_CONTAINS(s.xml, want);
    for (int k = 1; k < 4; k++) {
        snprintf(want, sizeof want, "num=\"1\" size=\"%llu\" name=\"Chunk #%d\">%d</chunk>\n",
                 (unsigned long long)pg->mchunks[k][1], k, k);
        MP_CHECK_CONTAINS(s.xml, want);
    }
    MP_CHECK_CONTAINS(s.xml, "    <chunks num=\"4\" default=\"0xffffffffffffffff\">\n");
    MP_CHECK_CONTAINS(s.xml, "    <outers num=\"5\" overlapped=\"0\" language-overlapped=\"0\">\n");
    for (size_t m = 0; m < 5; m++) {
        snprintf(want, sizeof want, "      <outer id=\"%u\" image=\"0\" offset=\"0x%016llx\" size=\"0x%016llx\" chunks=\"1\"/>\n",
                 (unsigned)m, (unsigned long long)pg->mchunks[m][0], (unsigned long long)pg->mchunks[m][1]);
        MP_CHECK_CONTAINS(s.xml, want);
    }
    snprintf(want, sizeof want, "  <chunkinfo size=\"%llu\" ", (unsigned long long)pg->chunk_dat_len);
    MP_CHECK_CONTAINS(s.xml, want);
    sample_free(&s);
}

MP_TEST(pfsimage_deterministic) {
    sample a, b;
    MP_CHECK(sample_make(&a) == 0);
    MP_CHECK(sample_make(&b) == 0);
    MP_CHECK(a.xml && b.xml && a.len == b.len && !memcmp(a.xml, b.xml, a.len));
    sample_free(&b);
    // The files given in another order: the same document.
    static const int order[NTREE] = {7, 3, 5, 0, 6, 1, 4, 2};
    if (sample_inputs(&b, order, 1, 0x160000) != 0 || sample_build(&b) != 0)
        MP_FAIL_("could not build the sample from the files in another order");
    MP_CHECK(a.xml && b.xml && a.len == b.len && !memcmp(a.xml, b.xml, a.len));
    sample_free(&b);

    // A missing input is refused, nothing returned.
    if (sample_inputs(&b, NULL, 1, 0x160000) == 0) {
        static uint8_t dummy;
        uint8_t *x = &dummy;
        size_t n = 1;
        mp_err e = {{0}};
        mp_pkg_pfsimage_in in = b.in;
        in.facts = NULL;
        MP_CHECK(mp_pkg_pfsimage_build(&in, &x, &n, &e) != 0 && x == NULL);
        in = b.in;
        in.inner = NULL;
        MP_CHECK(mp_pkg_pfsimage_build(&in, &x, &n, &e) != 0);
        in = b.in;
        in.outer = NULL;
        MP_CHECK(mp_pkg_pfsimage_build(&in, &x, &n, &e) != 0);
        in = b.in;
        in.playgo = NULL;
        MP_CHECK(mp_pkg_pfsimage_build(&in, &x, &n, &e) != 0);
        in = b.in;
        in.content_id = NULL;
        MP_CHECK(mp_pkg_pfsimage_build(&in, &x, &n, &e) != 0);
        MP_CHECK(mp_pkg_pfsimage_build(NULL, &x, &n, &e) != 0);
    }
    sample_free(&b);
    sample_free(&a);
}

int main(void) {
    MP_RUN(pfsimage_sections);
    MP_RUN(pfsimage_geometry);
    MP_RUN(pfsimage_versions);
    MP_RUN(pfsimage_forms);
    MP_RUN(pfsimage_tree);
    MP_RUN(pfsimage_chunks);
    MP_RUN(pfsimage_deterministic);
    MP_TEST_MAIN_END();
}
