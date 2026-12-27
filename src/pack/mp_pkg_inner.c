// SPDX-License-Identifier: GPL-3.0-or-later
// The inner image of a PS5 package (see mp_pkg_inner.h): the plan (plan.rs build_tree with the
// spread rules, the Kraken layout) and the metadata region (inner.rs metadata_region, write_inode,
// dirents_bytes, dir_size, inode_offset, inode_table_len; flt.rs write, pack_inode_entry,
// pack_apr_entry). The flat path table hash is mp_flt_hash_n (mp_playgo.c), which gives flt.rs
// hash_path's value for every path planned here (no leading '/').
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/plan.rs,
// inner.rs and flt.rs at 0341b87.
//
// On purpose unlike upstream:
// - sce_sys/keystone is the game's own (D10): a tree without one is refused, none is generated;
// - each file's inode carries the file's own date; every other time in the images is a parameter (D11),
//   which the package writer gives as 0 (as ps5upload's stream.rs image_time does for a plaintext package),
//   where upstream writes its build time; the nanoseconds are 0;
// - only the spread layout; of the flat one (FILE_ALIGN, on_disk_offset) only the running flat
//   extent is kept, because build_with's ublock jump waits for it;
// - no empty folders (build_tree's empty_dirs);
// - what upstream would truncate or let overflow is refused: a mount of 1 TiB or more (the layout
//   map's offsets are 40-bit, apr sizes too), 2^24 inodes or more (24 bits in the flat path table),
//   a folder's entries past 2 GiB (db3 is 32-bit) or 65,533 sub-folders (nlink is 16-bit), a path
//   with an empty, "." or ".." name, a name over 255 bytes, a path given twice or both a file and
//   a folder.
#include "mp_pkg_inner.h"

#include <inttypes.h>
#include <stdlib.h>
#include <string.h>

#include "mp_pkg_playgo.h"
#include "mp_playgo.h"

#define BLOCK 0x10000ull             // crate::BLOCK
#define UBLOCK 0x40000ull            // plan.rs UBLOCK
#define FILE_ALIGN 0x10000ull        // plan.rs FILE_ALIGN (the flat extent only)
#define META_ALIGN 0x40000ull        // plan.rs META_ALIGN
#define META_GAP 0x400000ull         // plan.rs COMPRESSED_META_GAP
#define MAX_STARTS 16u               // plan.rs MAX_STARTS_PER_UBLOCK
#define INODE_LEN 0xA8u              // inner.rs INODE_LEN
#define INODES_PER_BLOCK 390u        // inner.rs INODES_PER_BLOCK
#define FIRST_DIR_INODE 4u           // plan.rs FIRST_DIR_INODE (0-3: the super-root, the tables)
#define MOUNT_MAX (1ull << 40)
#define INODES_MAX 0xFFFFFFull       // inode and afid are 24-bit; afid 0xFFFFFF marks a folder
#define NAME_LEN_MAX 255u
#define SUBDIRS_MAX 65532u           // 2 + sub-folders + 1 fits nlink's 16 bits
#define NO_PARENT UINT32_MAX

#define KEYSTONE "sce_sys/keystone"  // plan.rs KEYSTONE
#define PFS_VERSION_DAT "pfs-version.dat"

// plan.rs: dirent kinds, inode modes and flags.
#define DIRENT_FILE 2
#define DIRENT_DIR 3
#define DIRENT_DOT 4
#define DIRENT_DOTDOT 5
#define MODE_FILE 0x816du
#define MODE_FILE_SCE_SYS 0x8168u
#define MODE_DIR_UROOT 0x416du
#define MODE_DIR 0x4168u
#define FLAGS_DATA 0x10u
#define FLAGS_MODULE 0x40u
#define FLAGS_BLOB 0x20u
#define FLAGS_SCE_SYS 0x20000u
#define FLAGS_TABLE 0x20010u

// flt.rs: the table's header and entries.
#define FLT_HEADER 0x40u
#define FLT_ENTRY 16u
#define FLT_EMPTY 0x20000000ull
static const uint8_t FLT_SEED[16] = {0x51, 0x4f, 0xa2, 0x26, 0xab, 0x8a, 0xca, 0x92,
                                     0x4d, 0xc4, 0x1b, 0xa4, 0x61, 0xb7, 0xbb, 0x09};

typedef struct {
    const char *path;        // the plan's copy
    size_t len;
    const char *name;        // the last name of path
    size_t namelen;
    uint64_t size;
    int64_t mtime;
    uint8_t module, sce_sys;
    uint32_t dir;            // its folder, an index into d
    int32_t dirent;          // its entry's offset in the folder's entries
    mp_pkg_placed pl;
} pfile;

typedef struct {
    const char *path;        // "" for uroot, else a prefix of a file's path
    size_t len;
    const char *name;
    size_t namelen;
    uint32_t parent;         // NO_PARENT for uroot
    uint32_t inode;
    int32_t dirent;          // its entry's offset in its parent's entries; -1 for uroot
    uint16_t nlink;
    uint8_t sce_sys;
    size_t sub, nsub;        // its sub-folders by name: p->sub[sub .. sub + nsub)
    size_t files, nfiles;    // its files by name: p->dfile[files .. files + nfiles)
    uint64_t at, bytes;      // its entries: where in the mount, how many bytes
} pdir;

struct mp_pkg_inner {
    size_t n, nd, maxent;
    pfile *f;                // by index in files[]
    char *names;
    pdir *d;                 // by path, uroot first
    uint32_t *pre;           // d in pre-order
    uint32_t *sub;
    size_t *dfile;
    size_t *by_afid;         // afid -> index in files[]
    size_t *by_inode;        // file inodes in order -> index in files[]
    uint64_t data_end, meta_base, ndblock, blocks;
    uint64_t table_at, table_len, sroot_at, sroot_len, flt_at, flt_len, apr_at, apr_len, afid_at, afid_len;
    uint32_t content_inodes, app_files, napr;
    int64_t gen_mtime;
};

typedef struct {
    const char *name;
    size_t len;
    uint32_t inode;
    int32_t kind;
} dent;

// plan.rs super_root_dirents.
static const dent SUPER_ROOT[4] = {
    {"inode_flat_path_table", 21, 1, DIRENT_FILE},
    {"apr_flat_path_table", 19, 2, DIRENT_FILE},
    {"afid_to_ino_table", 17, 3, DIRENT_FILE},
    {"uroot", 5, FIRST_DIR_INODE, DIRENT_DIR},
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

static uint64_t round_up(uint64_t v, uint64_t m) { return (v + m - 1) / m * m; }

// The bytes of a and b in order, the shorter first on a tie (Rust's str order).
static int bytes_cmp(const char *a, size_t al, const char *b, size_t bl) {
    int c = memcmp(a, b, al < bl ? al : bl);
    return c ? c : (al > bl) - (al < bl);
}

static int upper(unsigned char c) { return c >= 'a' && c <= 'z' ? c - 32 : c; }

static int case_cmp(const char *a, size_t al, const char *b, size_t bl) {
    for (size_t i = 0; i < al && i < bl; i++) {
        int x = upper((unsigned char)a[i]), y = upper((unsigned char)b[i]);
        if (x != y) return x - y;
    }
    return (al > bl) - (al < bl);
}

// A path or a folder's path, for sorting.
typedef struct {
    const char *p;
    size_t len, idx;
    int dir;
} key;

static int key_cmp(const void *x, const void *y) {
    const key *a = x, *b = y;
    int c = bytes_cmp(a->p, a->len, b->p, b->len);
    if (c) return c;
    if (a->dir != b->dir) return a->dir - b->dir;
    return (a->idx > b->idx) - (a->idx < b->idx);
}

static int key_case_cmp(const void *x, const void *y) {
    const key *a = x, *b = y;
    int c = case_cmp(a->p, a->len, b->p, b->len);
    return c ? c : key_cmp(x, y);
}

static const char *last_name(const char *path, size_t len, size_t *namelen) {
    size_t k = len;
    while (k && path[k - 1] != '/') k--;
    *namelen = len - k;
    return path + k;
}

// A path the image can hold: names separated by single '/', none empty, "." or "..", none over
// 255 bytes.
static int check_path(const char *path, mp_err *e) {
    size_t start = 0, len = strlen(path);
    for (size_t i = 0; i <= len; i++) {
        if (i < len && path[i] != '/') continue;
        size_t n = i - start;
        if (n == 0 || (n == 1 && path[start] == '.') || (n == 2 && path[start] == '.' && path[start + 1] == '.')) {
            mp_err_set(e, "\"%s\" is not a valid path for a package (an empty, \".\" or \"..\" name)", path);
            return -1;
        }
        if (n > NAME_LEN_MAX) {
            mp_err_set(e, "\"%s\" has a name over 255 bytes", path);
            return -1;
        }
        start = i + 1;
    }
    return 0;
}

// The folder whose path is path[0..len), by binary search over d (sorted by path), or -1.
static long find_dir(const mp_pkg_inner *p, const char *path, size_t len) {
    if (!len) return 0;
    size_t lo = 1, hi = p->nd;
    while (lo < hi) {
        size_t mid = lo + (hi - lo) / 2;
        int c = bytes_cmp(p->d[mid].path, p->d[mid].len, path, len);
        if (!c) return (long)mid;
        if (c < 0) lo = mid + 1;
        else hi = mid;
    }
    return -1;
}

static int oom(mp_err *e) {
    mp_err_set(e, "out of memory");
    return -1;
}

// plan.rs dirent_size: the 16-byte header and the name, to 8 bytes.
static uint64_t dirent_size(size_t namelen) { return ((uint64_t)namelen + 17 + 7) / 8 * 8; }

// plan.rs dirent_extents and inner.rs dirents_bytes: the entries v[0..k) one after another, an
// entry that would cross a 64 KiB block starting the next one and the entry before it stretched to
// the block's end. Each entry's offset goes to off (if given) and its bytes to out (if given,
// zeroed); returns the stream's length.
static uint64_t lay_entries(const dent *v, size_t k, uint64_t *off, uint8_t *out) {
    uint64_t at = 0, prev = 0, prev_size = 0;
    for (size_t i = 0; i < k; i++) {
        uint64_t size = dirent_size(v[i].len), room = BLOCK - at % BLOCK;
        if (at % BLOCK && size > room) {
            prev_size += room;
            if (out) wr32(out + prev + 12, (uint32_t)prev_size);
            at += room;
        }
        if (off) off[i] = at;
        if (out) {
            wr32(out + at, v[i].inode);
            wr32(out + at + 4, (uint32_t)v[i].kind);
            wr32(out + at + 8, (uint32_t)v[i].len);
            wr32(out + at + 12, (uint32_t)size);
            memcpy(out + at + 16, v[i].name, v[i].len);
        }
        prev = at;
        prev_size = size;
        at += size;
    }
    return at;
}

// Folder x's entries in on-disk order: ".", "..", the sub-folders, the files (plan.rs build_tree).
static size_t dir_entries(const mp_pkg_inner *p, size_t x, dent *v) {
    const pdir *d = &p->d[x];
    size_t k = 0;
    v[k++] = (dent){".", 1, d->inode, DIRENT_DOT};
    v[k++] = (dent){"..", 2, d->parent == NO_PARENT ? d->inode : p->d[d->parent].inode, DIRENT_DOTDOT};
    for (size_t j = 0; j < d->nsub; j++) {
        const pdir *s = &p->d[p->sub[d->sub + j]];
        v[k++] = (dent){s->name, s->namelen, s->inode, DIRENT_DIR};
    }
    for (size_t j = 0; j < d->nfiles; j++) {
        const pfile *f = &p->f[p->dfile[d->files + j]];
        v[k++] = (dent){f->name, f->namelen, f->pl.inode, DIRENT_FILE};
    }
    return k;
}

void mp_pkg_inner_free(mp_pkg_inner *p) {
    if (!p) return;
    free(p->f);
    free(p->names);
    free(p->d);
    free(p->pre);
    free(p->sub);
    free(p->dfile);
    free(p->by_afid);
    free(p->by_inode);
    free(p);
}

// Copies the paths, refusing what the image cannot hold.
static int take_files(mp_pkg_inner *p, const mp_pkg_in_file *files, mp_err *e) {
    size_t total = 0;
    for (size_t i = 0; i < p->n; i++) {
        if (!files[i].path) {
            mp_err_set(e, "a file without a path");
            return -1;
        }
        if (check_path(files[i].path, e) != 0) return -1;
        total += strlen(files[i].path) + 1;
    }
    p->f = calloc(p->n ? p->n : 1, sizeof *p->f);
    p->names = malloc(total ? total : 1);
    if (!p->f || !p->names) return oom(e);
    char *at = p->names;
    for (size_t i = 0; i < p->n; i++) {
        pfile *f = &p->f[i];
        f->len = strlen(files[i].path);
        memcpy(at, files[i].path, f->len + 1);
        f->path = at;
        at += f->len + 1;
        f->name = last_name(f->path, f->len, &f->namelen);
        f->size = files[i].size;
        f->mtime = files[i].mtime;
        // plan.rs mark_modules: the header takes 4 bytes.
        f->module = (uint8_t)(files[i].module && files[i].size >= 4);
        f->sce_sys = (uint8_t)!strncmp(f->path, "sce_sys/", 8);
        f->dirent = -1;
    }
    return 0;
}

// The folders (every path's prefixes, uroot first, sorted by path) and the refusals that need them
// all: no keystone, a path given twice, a path that is a file and a folder, two paths differing
// only by letter case (plan.rs build_tree).
static int make_dirs(mp_pkg_inner *p, mp_err *e) {
    size_t nk = 0, slashes = 0;
    for (size_t i = 0; i < p->n; i++)
        for (size_t j = 0; j < p->f[i].len; j++) slashes += p->f[i].path[j] == '/';
    key *dk = malloc((slashes ? slashes : 1) * sizeof *dk);
    key *all = malloc((p->n + slashes + 1) * sizeof *all);
    if (!dk || !all) {
        free(dk);
        free(all);
        return oom(e);
    }
    for (size_t i = 0; i < p->n; i++)
        for (size_t j = 0; j < p->f[i].len; j++)
            if (p->f[i].path[j] == '/') dk[nk++] = (key){p->f[i].path, j, i, 1};
    qsort(dk, nk, sizeof *dk, key_cmp);
    size_t nu = 0;
    for (size_t k = 0; k < nk; k++)
        if (!nu || bytes_cmp(dk[nu - 1].p, dk[nu - 1].len, dk[k].p, dk[k].len)) dk[nu++] = dk[k];

    int rc = 0, keystone = 0;
    for (size_t i = 0; i < p->n; i++) {
        all[i] = (key){p->f[i].path, p->f[i].len, i, 0};
        keystone |= !strcmp(p->f[i].path, KEYSTONE);
    }
    if (!keystone) {
        mp_err_set(e, "the game has no sce_sys/keystone");
        rc = -1;
    }
    memcpy(all + p->n, dk, nu * sizeof *dk);
    qsort(all, p->n + nu, sizeof *all, key_case_cmp);
    for (size_t k = 1; rc == 0 && k < p->n + nu; k++) {
        const key *a = &all[k - 1], *b = &all[k];
        if (case_cmp(a->p, a->len, b->p, b->len)) continue;
        if (!bytes_cmp(a->p, a->len, b->p, b->len))
            mp_err_set(e, "%.*s is %s", (int)a->len, a->p,
                       a->dir || b->dir ? "both a file and a folder" : "given twice");
        else
            mp_err_set(e, "\"%.*s\" and \"%.*s\" differ only by letter case, which the image cannot tell apart",
                       (int)a->len, a->p, (int)b->len, b->p);
        rc = -1;
    }
    free(all);
    if (rc == 0 && (uint64_t)FIRST_DIR_INODE + 1 + nu + p->n > INODES_MAX) {
        mp_err_set(e, "the game has %" PRIu64 " files and folders; a package holds at most 16,777,211",
                   (uint64_t)p->n + nu + 1);
        rc = -1;
    }
    if (rc == 0) {
        p->nd = 1 + nu;
        p->d = calloc(p->nd, sizeof *p->d);
        if (!p->d) rc = oom(e);
    }
    if (rc == 0) {
        p->d[0].path = p->d[0].name = "";
        p->d[0].parent = NO_PARENT;
        for (size_t k = 0; k < nu; k++) {
            pdir *d = &p->d[1 + k];
            d->path = dk[k].p;
            d->len = dk[k].len;
            d->name = last_name(d->path, d->len, &d->namelen);
        }
        for (size_t k = 0; k < p->nd; k++) {
            pdir *d = &p->d[k];
            d->dirent = -1;
            d->sce_sys = (uint8_t)(d->len >= 7 && !memcmp(d->path, "sce_sys", 7) && (d->len == 7 || d->path[7] == '/'));
            if (k) d->parent = (uint32_t)find_dir(p, d->path, d->len > d->namelen ? d->len - d->namelen - 1 : 0);
        }
        for (size_t i = 0; i < p->n; i++) {
            pfile *f = &p->f[i];
            f->dir = (uint32_t)find_dir(p, f->path, f->len > f->namelen ? f->len - f->namelen - 1 : 0);
        }
    }
    free(dk);
    return rc;
}

// The sub-folders and files of each folder, by name: by path (sorted) is by name among siblings.
static int link_dirs(mp_pkg_inner *p, mp_err *e) {
    size_t *ord = malloc((p->n ? p->n : 1) * sizeof *ord);
    key *fk = malloc((p->n ? p->n : 1) * sizeof *fk);
    p->sub = malloc(p->nd * sizeof *p->sub);
    p->dfile = malloc((p->n ? p->n : 1) * sizeof *p->dfile);
    if (!ord || !fk || !p->sub || !p->dfile) {
        free(ord);
        free(fk);
        return oom(e);
    }
    for (size_t i = 0; i < p->n; i++) fk[i] = (key){p->f[i].path, p->f[i].len, i, 0};
    qsort(fk, p->n, sizeof *fk, key_cmp);
    for (size_t i = 0; i < p->n; i++) ord[i] = fk[i].idx;
    free(fk);
    for (size_t k = 1; k < p->nd; k++) p->d[p->d[k].parent].nsub++;
    for (size_t i = 0; i < p->n; i++) p->d[p->f[i].dir].nfiles++;
    size_t s = 0, fl = 0;
    p->maxent = 0;
    for (size_t k = 0; k < p->nd; k++) {
        pdir *d = &p->d[k];
        if (d->nsub > SUBDIRS_MAX) {
            mp_err_set(e, "the folder %.*s has more than 65,532 folders in it", k ? (int)d->len : 5,
                       k ? d->path : "uroot");
            free(ord);
            return -1;
        }
        d->sub = s;
        d->files = fl;
        s += d->nsub;
        fl += d->nfiles;
        if (2 + d->nsub + d->nfiles > p->maxent) p->maxent = 2 + d->nsub + d->nfiles;
        d->nsub = d->nfiles = 0;
    }
    for (size_t k = 1; k < p->nd; k++) {
        pdir *up = &p->d[p->d[k].parent];
        p->sub[up->sub + up->nsub++] = (uint32_t)k;
    }
    for (size_t i = 0; i < p->n; i++) {
        pdir *d = &p->d[p->f[ord[i]].dir];
        p->dfile[d->files + d->nfiles++] = ord[i];
    }
    free(ord);
    return 0;
}

// plan.rs build_tree: the folders' inodes in pre-order from 4, the files' after them by folder in
// post-order, the afid order (the sce_sys tree's files in pre-order, then every other folder's,
// sce_sys/keystone moved to the front).
static int number(mp_pkg_inner *p, mp_err *e) {
    uint32_t *stack = malloc(p->nd * sizeof *stack), *rev = malloc(p->nd * sizeof *rev);
    p->pre = malloc(p->nd * sizeof *p->pre);
    p->by_afid = malloc((p->n ? p->n : 1) * sizeof *p->by_afid);
    p->by_inode = malloc((p->n ? p->n : 1) * sizeof *p->by_inode);
    if (!stack || !rev || !p->pre || !p->by_afid || !p->by_inode) {
        free(stack);
        free(rev);
        return oom(e);
    }
    // pre_order: each folder, then its sub-folders in order (pushed last first).
    size_t top = 0, k = 0;
    stack[top++] = 0;
    while (top) {
        uint32_t x = stack[--top];
        p->pre[k] = x;
        p->d[x].inode = FIRST_DIR_INODE + (uint32_t)k;
        k++;
        for (size_t j = p->d[x].nsub; j-- > 0;) stack[top++] = p->sub[p->d[x].sub + j];
    }
    // post_order: the reverse of each folder before its sub-folders taken last first.
    top = k = 0;
    stack[top++] = 0;
    while (top) {
        uint32_t x = stack[--top];
        rev[k++] = x;
        for (size_t j = 0; j < p->d[x].nsub; j++) stack[top++] = p->sub[p->d[x].sub + j];
    }
    uint32_t next = FIRST_DIR_INODE + (uint32_t)p->nd;
    size_t at = 0;
    for (size_t j = p->nd; j-- > 0;) {
        const pdir *d = &p->d[rev[j]];
        for (size_t m = 0; m < d->nfiles; m++) {
            size_t i = p->dfile[d->files + m];
            p->f[i].pl.inode = next++;
            p->by_inode[at++] = i;
        }
    }
    free(stack);
    free(rev);
    // The afid order.
    at = 0;
    for (int pass = 0; pass < 2; pass++)
        for (size_t j = 0; j < p->nd; j++) {
            const pdir *d = &p->d[p->pre[j]];
            if (d->sce_sys != !pass) continue;
            for (size_t m = 0; m < d->nfiles; m++) p->by_afid[at++] = p->dfile[d->files + m];
        }
    for (size_t a = 0; a < p->n; a++)
        if (!strcmp(p->f[p->by_afid[a]].path, KEYSTONE)) {
            size_t ks = p->by_afid[a];
            memmove(p->by_afid + 1, p->by_afid, a * sizeof *p->by_afid);
            p->by_afid[0] = ks;
            break;
        }
    // PlayGo's holders (a kept layout, mp_pkg_playgo.h) go after the game's own files, in chunk order (their names'
    // order already), so chunk 0 is one stretch of the image and every other chunk its holder alone.
    size_t game = 0, held = 0, rev_holders[1000];   // a holder name has three digits
    for (size_t a = 0; a < p->n; a++) {
        const size_t i = p->by_afid[a];
        if (mp_pkg_playgo_holder_index(p->f[i].path) >= 0) rev_holders[held++] = i;
        else p->by_afid[game++] = i;
    }
    for (size_t h = 0; h < held; h++) p->by_afid[game + h] = rev_holders[h];
    for (size_t a = 0; a < p->n; a++) p->f[p->by_afid[a]].pl.afid = (uint32_t)a;
    return 0;
}

// plan.rs build_with, spread: the files packed in afid order from 0; a start moved up out of the
// previous start's 16-byte unit; after the 16th start of a file with bytes in a ublock, the next
// file at the next ublock, once the flat image (each file on a 64 KiB boundary of its own) has
// reached it. Each span reaches the next start, an empty file's too (kraken_image.rs plan_blocks
// gives it a block of the zeros up to there); the last file's is its size.
static int place(mp_pkg_inner *p, mp_err *e) {
    uint64_t cursor = 0, flat = 0, ub = 0, last = 0, end = 0;
    unsigned starts = 0;
    for (size_t a = 0; a < p->n; a++) {
        pfile *f = &p->f[p->by_afid[a]];
        if (a && cursor / 16 == last / 16) cursor = (last / 16 + 1) * 16;
        last = cursor;
        if (ub != cursor / UBLOCK) {
            ub = cursor / UBLOCK;
            starts = 0;
        }
        if (f->size) starts++;
        if (cursor > MOUNT_MAX || f->size > MOUNT_MAX - cursor) {
            mp_err_set(e, "the game's files come to more than a package's inner image holds (1 TiB)");
            return -1;
        }
        f->pl.logical = cursor;
        cursor += f->size;
        flat = round_up(flat + f->size, FILE_ALIGN);
        if (cursor > end) end = cursor;
        if (f->size && starts >= MAX_STARTS && cursor / UBLOCK == ub) {
            uint64_t next = round_up(cursor, UBLOCK);
            if (next <= flat) cursor = next;
        }
    }
    for (size_t a = 0; a < p->n; a++) {
        pfile *f = &p->f[p->by_afid[a]];
        f->pl.span = a + 1 < p->n ? p->f[p->by_afid[a + 1]].pl.logical - f->pl.logical : f->size;
    }
    p->data_end = end;
    p->meta_base = (end + META_GAP) / META_ALIGN * META_ALIGN;
    return 0;
}

// The folders' entries (and so each child's entry offset and each folder's nlink), then where every
// metadata structure lands: a superblock block, the inode table, the super-root's entries, the two
// flat path tables, the afid table, each folder's entries, a guard block; each from a block start.
static int lay_out(mp_pkg_inner *p, mp_err *e) {
    dent *v = malloc(p->maxent * sizeof *v);
    uint64_t *off = malloc(p->maxent * sizeof *off);
    if (!v || !off) {
        free(v);
        free(off);
        return oom(e);
    }
    for (size_t j = 0; j < p->nd; j++) {
        pdir *d = &p->d[p->pre[j]];
        size_t k = dir_entries(p, p->pre[j], v);
        d->bytes = lay_entries(v, k, off, NULL);
        if (d->bytes > INT32_MAX) {
            mp_err_set(e, "the folder %.*s has too many entries for one folder", j ? (int)d->len : 5,
                       j ? d->path : "uroot");
            free(v);
            free(off);
            return -1;
        }
        for (size_t m = 0; m < d->nsub; m++) p->d[p->sub[d->sub + m]].dirent = (int32_t)off[2 + m];
        for (size_t m = 0; m < d->nfiles; m++) p->f[p->dfile[d->files + m]].dirent = (int32_t)off[2 + d->nsub + m];
        d->nlink = (uint16_t)(2 + d->nsub + (d->parent == NO_PARENT));
    }
    free(v);
    free(off);

    p->napr = p->app_files = 0;
    for (size_t i = 0; i < p->n; i++) {
        const pfile *f = &p->f[i];
        p->napr += !f->sce_sys;
        p->app_files += !f->sce_sys && !(f->namelen == 15 && !memcmp(f->name, PFS_VERSION_DAT, 15));
    }
    p->content_inodes = (uint32_t)(p->n + p->nd - 1);

    // inner.rs inode_table_len.
    uint64_t inodes = FIRST_DIR_INODE + p->nd + p->n;
    p->table_len = (inodes + INODES_PER_BLOCK - 1) / INODES_PER_BLOCK * BLOCK;
    p->sroot_len = lay_entries(SUPER_ROOT, 4, NULL, NULL);
    p->flt_len = FLT_HEADER + FLT_ENTRY * (uint64_t)(p->nd - 1 + p->n);
    p->apr_len = FLT_HEADER + FLT_ENTRY * (uint64_t)p->napr;
    p->afid_len = 4 * ((uint64_t)p->n + 3);
    uint64_t at = p->meta_base + BLOCK;
    p->table_at = at;
    at += round_up(p->table_len, BLOCK);
    p->sroot_at = at;
    at += round_up(p->sroot_len, BLOCK);
    p->flt_at = at;
    at += round_up(p->flt_len, BLOCK);
    p->apr_at = at;
    at += round_up(p->apr_len, BLOCK);
    p->afid_at = at;
    at += round_up(p->afid_len, BLOCK);
    for (size_t j = 0; j < p->nd; j++) {
        pdir *d = &p->d[p->pre[j]];
        d->at = at;
        at += round_up(d->bytes, BLOCK);
    }
    p->blocks = (at - p->meta_base) / BLOCK + 1;
    p->ndblock = p->meta_base / BLOCK + p->blocks;
    if (p->ndblock >= MOUNT_MAX / BLOCK || p->blocks > SIZE_MAX / BLOCK) {
        mp_err_set(e, "the game's files come to more than a package's inner image holds (1 TiB)");
        return -1;
    }
    return 0;
}

int mp_pkg_inner_plan(const mp_pkg_in_file *files, size_t n, int64_t gen_mtime, mp_pkg_inner **out, mp_err *e) {
    if (!out) {
        mp_err_set(e, "no place for the plan");
        return -1;
    }
    *out = NULL;
    if (!files) n = 0;
    if (n > INODES_MAX) {
        mp_err_set(e, "the game has %" PRIu64 " files; a package holds at most 16,777,211", (uint64_t)n);
        return -1;
    }
    mp_pkg_inner *p = calloc(1, sizeof *p);
    if (!p) return oom(e);
    p->n = n;
    p->gen_mtime = gen_mtime;
    int rc = take_files(p, files, e);
    if (rc == 0) rc = make_dirs(p, e);
    if (rc == 0) rc = link_dirs(p, e);
    if (rc == 0) rc = number(p, e);
    if (rc == 0) rc = place(p, e);
    if (rc == 0) rc = lay_out(p, e);
    if (rc != 0) {
        mp_pkg_inner_free(p);
        return -1;
    }
    *out = p;
    return 0;
}

const mp_pkg_placed *mp_pkg_inner_file(const mp_pkg_inner *p, size_t i) { return i < p->n ? &p->f[i].pl : NULL; }
size_t mp_pkg_inner_by_afid(const mp_pkg_inner *p, size_t afid) { return afid < p->n ? p->by_afid[afid] : (size_t)-1; }
uint64_t mp_pkg_inner_data_end(const mp_pkg_inner *p) { return p->data_end; }
uint64_t mp_pkg_inner_meta_base(const mp_pkg_inner *p) { return p->meta_base; }
uint64_t mp_pkg_inner_mount(const mp_pkg_inner *p) { return p->ndblock * BLOCK; }
uint32_t mp_pkg_inner_content_inodes(const mp_pkg_inner *p) { return p->content_inodes; }
uint32_t mp_pkg_inner_app_files(const mp_pkg_inner *p) { return p->app_files; }
// stream.rs: u32::from(!plan.flt_apr.is_empty()) + 1.
uint32_t mp_pkg_inner_flt_count(const mp_pkg_inner *p) { return (p->napr > 0) + 1u; }

// plan.rs PlannedFile inode_flags: data, then module or blob, and the sce_sys flag.
static uint32_t file_flags(const pfile *f) {
    return FLAGS_DATA | (f->module ? FLAGS_MODULE : FLAGS_BLOB) | (f->sce_sys ? FLAGS_SCE_SYS : 0);
}

void mp_pkg_inner_layout_of(const mp_pkg_inner *p, mp_pkg_inner_layout *out) {
    out->super_root[0] = p->sroot_at;
    out->super_root[1] = p->sroot_len;
    out->flt[0] = p->flt_at;
    out->flt[1] = p->flt_len;
    out->flt_apr[0] = p->apr_at;
    out->flt_apr[1] = p->apr_len;
    out->afid[0] = p->afid_at;
    out->afid[1] = p->afid_len;
    out->blocks = p->blocks;
    out->dirs = p->nd;
    out->files = p->n;
}

int mp_pkg_inner_dir_of(const mp_pkg_inner *p, size_t j, mp_pkg_inner_dir *out) {
    if (j >= p->nd) return -1;
    const pdir *d = &p->d[p->pre[j]];
    out->name = d->name;
    out->namelen = d->namelen;
    out->inode = d->inode;
    out->nlink = d->nlink;
    out->at = d->at;
    out->bytes = d->bytes;
    out->entries = 2 + d->nsub + d->nfiles;
    return 0;
}

int mp_pkg_inner_dirent_of(const mp_pkg_inner *p, size_t j, size_t m, mp_pkg_inner_dirent *out) {
    if (j >= p->nd) return -1;
    const pdir *d = &p->d[p->pre[j]];
    if (m >= 2 + d->nsub + d->nfiles) return -1;
    // dir_entries' m-th entry, without building them all.
    dent v;
    if (m == 0) v = (dent){".", 1, d->inode, DIRENT_DOT};
    else if (m == 1) v = (dent){"..", 2, d->parent == NO_PARENT ? d->inode : p->d[d->parent].inode, DIRENT_DOTDOT};
    else if (m < 2 + d->nsub) {
        const pdir *s = &p->d[p->sub[d->sub + m - 2]];
        v = (dent){s->name, s->namelen, s->inode, DIRENT_DIR};
    } else {
        const pfile *f = &p->f[p->dfile[d->files + m - 2 - d->nsub]];
        v = (dent){f->name, f->namelen, f->pl.inode, DIRENT_FILE};
    }
    out->name = v.name;
    out->namelen = v.len;
    out->inode = v.inode;
    out->kind = (int)v.kind;
    return 0;
}

size_t mp_pkg_inner_by_inode(const mp_pkg_inner *p, uint32_t inode) {
    uint64_t first = FIRST_DIR_INODE + (uint64_t)p->nd;
    return inode >= first && inode - first < p->n ? p->by_inode[inode - first] : (size_t)-1;
}

uint64_t mp_pkg_inner_file_size(const mp_pkg_inner *p, size_t i) { return i < p->n ? p->f[i].size : 0; }
uint32_t mp_pkg_inner_file_flags(const mp_pkg_inner *p, size_t i) { return i < p->n ? file_flags(&p->f[i]) : 0; }

// inner.rs InodeRecord.
typedef struct {
    uint16_t mode, nlink;
    uint32_t flags;
    uint64_t size, logical;
    int32_t db1, db2, db3;   // afid (-1 but for files), parent (-1 for uroot and the super-root's own), entry offset
} inode_rec;

// inner.rs inode_offset and write_inode: 390 inodes to a 64 KiB block of the table; the size twice,
// the time in the four time slots (nanoseconds 0), the logical offset at 0x60, then db1-db3.
static void write_inode(uint8_t *table, uint64_t index, const inode_rec *r, int64_t time) {
    uint8_t *ino = table + index / INODES_PER_BLOCK * BLOCK + index % INODES_PER_BLOCK * INODE_LEN;
    wr16(ino, r->mode);
    wr16(ino + 2, r->nlink);
    wr32(ino + 4, r->flags);
    wr64(ino + 8, r->size);
    wr64(ino + 0x10, r->size);
    for (int t = 0; t < 4; t++) wr64(ino + 0x18 + 8 * t, (uint64_t)time);
    wr64(ino + 0x60, r->logical);
    wr32(ino + 0x68, (uint32_t)r->db1);
    wr32(ino + 0x6C, (uint32_t)r->db2);
    wr32(ino + 0x70, (uint32_t)r->db3);
}

// inner.rs dir_size: a folder's entries to whole blocks, at least one.
static uint64_t dir_size(uint64_t bytes) {
    uint64_t s = round_up(bytes, BLOCK);
    return s ? s : BLOCK;
}

typedef struct {
    uint64_t hash, packed;
    size_t ord;
} fent;

// flt.rs write sorts with a stable sort: by hash, then in the order given.
static int fent_cmp(const void *x, const void *y) {
    const fent *a = x, *b = y;
    if (a->hash != b->hash) return a->hash < b->hash ? -1 : 1;
    return (a->ord > b->ord) - (a->ord < b->ord);
}

// flt.rs write: the 0x40-byte header (1, the entry length, the header length, "\x7FFLT", the count,
// the hash's seeds), then {hash, packed} entries by hash.
static void flt_write(uint8_t *out, fent *v, size_t k) {
    qsort(v, k, sizeof *v, fent_cmp);
    wr32(out, 1);
    out[4] = FLT_ENTRY;
    wr32(out + 8, FLT_HEADER);
    memcpy(out + 0x20, "\x7f" "FLT", 4);
    wr32(out + 0x2C, (uint32_t)k);
    memcpy(out + 0x30, FLT_SEED, sizeof FLT_SEED);
    for (size_t i = 0; i < k; i++) {
        wr64(out + FLT_HEADER + FLT_ENTRY * i, v[i].hash);
        wr64(out + FLT_HEADER + FLT_ENTRY * i + 8, v[i].packed);
    }
}

int mp_pkg_flt_write(const uint64_t (*entries)[2], size_t n, uint8_t **out, size_t *len, mp_err *e) {
    *out = NULL;
    *len = 0;
    if (n > UINT32_MAX || (n && !entries)) {
        mp_err_set(e, "a flat path table holds at most 4,294,967,295 entries");
        return -1;
    }
    size_t bytes = FLT_HEADER + FLT_ENTRY * n;
    fent *v = malloc((n ? n : 1) * sizeof *v);
    uint8_t *t = calloc(bytes, 1);
    if (!v || !t) {
        free(v);
        free(t);
        return oom(e);
    }
    for (size_t i = 0; i < n; i++) v[i] = (fent){entries[i][0], entries[i][1], i};
    flt_write(t, v, n);
    free(v);
    *out = t;
    *len = bytes;
    return 0;
}

// flt.rs pack_inode_entry: the inode in the low 24 bits, bit 30 a folder, bit 31 the sce_sys side,
// the afid from bit 40 (0xFFFFFF for a folder).
static uint64_t pack_inode_entry(uint32_t inode, int is_dir, int sce_sys, uint32_t afid) {
    uint64_t v = inode & 0xFFFFFFu;
    if (is_dir) v |= 0x40000000ull;
    if (sce_sys) v |= 0x80000000ull;
    return v | (uint64_t)(is_dir ? 0xFFFFFFu : afid) << 40;
}

// flt.rs pack_apr_entry: the size in the low 40 bits, the afid above.
static uint64_t pack_apr_entry(uint64_t size, uint32_t afid) { return (size & 0xFFFFFFFFFFull) | (uint64_t)afid << 40; }

int mp_pkg_inner_metadata(const mp_pkg_inner *p, uint8_t **region, size_t *len, mp_err *e) {
    *region = NULL;
    *len = 0;
    size_t total = (size_t)(p->blocks * BLOCK), nflt = p->nd - 1 + p->n;
    uint8_t *r = calloc(total, 1);
    fent *fv = malloc((nflt ? nflt : 1) * sizeof *fv);
    dent *v = malloc(p->maxent * sizeof *v);
    if (!r || !fv || !v) {
        free(r);
        free(fv);
        free(v);
        return oom(e);
    }
    const uint64_t base = p->meta_base, table_blocks = p->table_len / BLOCK;
    const int64_t gen = p->gen_mtime;

    // inner.rs metadata_region, block 0: the superblock (unseeded: 1 at 0x368).
    wr64(r + 0x00, 2);
    wr64(r + 0x08, 20130315);
    r[0x1A] = 1;
    wr16(r + 0x1C, 0x18);
    wr32(r + 0x20, (uint32_t)BLOCK);
    wr64(r + 0x28, 1);
    wr64(r + 0x30, FIRST_DIR_INODE + p->nd + p->n);
    wr64(r + 0x38, p->ndblock);
    wr64(r + 0x40, table_blocks);
    wr16(r + 0x50, 0);
    wr16(r + 0x52, 1);
    wr32(r + 0x54, 0x10);
    wr64(r + 0x58, table_blocks * BLOCK);
    wr64(r + 0x60, table_blocks * BLOCK);
    for (int t = 0; t < 4; t++) wr64(r + 0x68 + 8 * t, (uint64_t)gen);
    wr64(r + 0xB0, table_blocks);
    wr64(r + 0xD8, p->table_at / BLOCK);
    r[0x368] = 1;

    // The inode table: the super-root, the three tables, the folders in pre-order, the files.
    uint8_t *table = r + (p->table_at - base);
    write_inode(table, 0, &(inode_rec){MODE_DIR_UROOT, 1, FLAGS_TABLE, dir_size(p->sroot_len), p->sroot_at, -1, -1, -1},
                gen);
    write_inode(table, 1, &(inode_rec){MODE_FILE, 1, FLAGS_TABLE, p->flt_len, p->flt_at, -1, -1, -1}, gen);
    write_inode(table, 2, &(inode_rec){MODE_FILE, 1, FLAGS_TABLE, p->apr_len, p->apr_at, -1, -1, -1}, gen);
    write_inode(table, 3, &(inode_rec){MODE_FILE, 1, FLAGS_TABLE, p->afid_len, p->afid_at, -1, -1, -1}, gen);
    for (size_t j = 0; j < p->nd; j++) {
        const pdir *d = &p->d[p->pre[j]];
        // Only sce_sys and what is under it are system folders; uroot and the rest are like uroot.
        int sys = d->parent != NO_PARENT && d->sce_sys;
        inode_rec rec = {(uint16_t)(sys ? MODE_DIR : MODE_DIR_UROOT), d->nlink, sys ? FLAGS_TABLE : FLAGS_DATA,
                         dir_size(d->bytes), d->at, -1, d->parent == NO_PARENT ? -1 : (int32_t)p->d[d->parent].inode,
                         d->dirent};
        write_inode(table, FIRST_DIR_INODE + j, &rec, gen);
    }
    for (size_t k = 0; k < p->n; k++) {
        const pfile *f = &p->f[p->by_inode[k]];
        // plan.rs PlannedFile mode and inode_flags.
        inode_rec rec = {(uint16_t)(f->sce_sys ? MODE_FILE_SCE_SYS : MODE_FILE),
                         1,
                         file_flags(f),
                         f->size,
                         f->pl.logical,
                         (int32_t)f->pl.afid,
                         (int32_t)p->d[f->dir].inode,
                         f->dirent};
        write_inode(table, FIRST_DIR_INODE + p->nd + k, &rec, f->mtime);
    }

    // The super-root's entries.
    lay_entries(SUPER_ROOT, 4, NULL, r + (p->sroot_at - base));

    // The inode flat path table: the folders below uroot (pre-order), then the files (inode order),
    // an empty file with the empty bit (plan.rs build_tree).
    size_t k = 0;
    for (size_t j = 1; j < p->nd; j++, k++) {
        const pdir *d = &p->d[p->pre[j]];
        fv[k] = (fent){mp_flt_hash_n(d->path, d->len), pack_inode_entry(d->inode, 1, d->sce_sys, 0), k};
    }
    for (size_t m = 0; m < p->n; m++, k++) {
        const pfile *f = &p->f[p->by_inode[m]];
        fv[k] = (fent){mp_flt_hash_n(f->path, f->len),
                       pack_inode_entry(f->pl.inode, 0, f->sce_sys, f->pl.afid) | (f->size ? 0 : FLT_EMPTY), k};
    }
    flt_write(r + (p->flt_at - base), fv, k);
    // The apr flat path table: the files outside sce_sys, inode order.
    k = 0;
    for (size_t m = 0; m < p->n; m++) {
        const pfile *f = &p->f[p->by_inode[m]];
        if (f->sce_sys) continue;
        fv[k] = (fent){mp_flt_hash_n(f->path, f->len), pack_apr_entry(f->size, f->pl.afid), k};
        k++;
    }
    flt_write(r + (p->apr_at - base), fv, k);

    // The afid table: the count of what follows, each afid's inode, then -1 twice.
    uint8_t *afid = r + (p->afid_at - base);
    wr32(afid, (uint32_t)(p->n + 2));
    for (size_t a = 0; a < p->n; a++) wr32(afid + 4 + 4 * a, p->f[p->by_afid[a]].pl.inode);
    wr32(afid + 4 + 4 * p->n, UINT32_MAX);
    wr32(afid + 8 + 4 * p->n, UINT32_MAX);

    // Each folder's entries.
    for (size_t j = 0; j < p->nd; j++) {
        const pdir *d = &p->d[p->pre[j]];
        size_t ne = dir_entries(p, p->pre[j], v);
        lay_entries(v, ne, NULL, r + (d->at - base));
    }
    free(fv);
    free(v);
    *region = r;
    *len = total;
    return 0;
}
