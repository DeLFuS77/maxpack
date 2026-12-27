// SPDX-License-Identifier: GPL-3.0-or-later
// The package writer (see mp_pkg_out.h): stream.rs write_package for a plaintext package with a
// Kraken image, the blocks cut as kraken_image.rs plan_blocks cuts them and encoded as its compress
// does (every block decoded and form-checked by mp_kenc_block before it is kept).
//
// The stream: the caller's thread copies each block's bytes into a free slot of a ring of 2 x threads
// slots and hands it over; the worker threads, each with its own encoder, take the slots in order;
// the caller's thread writes the encoded blocks out in order, so the bytes do not depend on which
// thread encoded what (pipeline_local's role in compress). What is written out is gathered in write
// buffers of 16 64 KiB units; a full one is written, its units digested by a worker (SHA3-256, the
// outer PFS's block digests) and, once taken back in order, CRC'd (playgo-chunk.crc).
//
// On purpose unlike stream.rs:
// - the stored image goes straight to its place in the package (KrakenSpool::InPlace) and is digested
//   and CRC'd as it is written, never read back from a spool; the layout map and the outer metadata
//   are digested the same way, so every outer block is digested once, as it is written;
// - only the plaintext mode (D2): no XTS, the seed slot is the marker, every image date 0 (image_time);
// - no naps_meta_18.dat, so no per-file SHA3 digests (D8); the SHA-256 of each file is kept for the
//   read-back instead;
// - sce_sys/keystone and the licence are the game's own (D10), and the CNT's members are the files
//   mp_pkg_cnt_role routes to it;
// - no size_check: the layout map is built at open over the blocks stored raw (the records do not
//   depend on the stored lengths when the blocks are stored back to back), so a game the map would
//   refuse is refused before a byte is written;
// - the package is read back by the engine's reader before it counts (D13).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/stream.rs and
// kraken_image.rs at 0341b87.
//
// No global state; OS calls through mp_platform.h.
#include "mp_pkg_out.h"

#include <inttypes.h>
#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_fpkg.h"
#include "mp_hash.h"
#include "mp_pkg_cnt.h"
#include "mp_pkg_inner.h"
#include "mp_pkg_naps.h"
#include "mp_pkg_outer.h"
#include "mp_pkg_pfsimage.h"
#include "mp_pkg_playgo.h"
#include "mp_platform.h"
#include "mp_source.h"

#define BLK 0x10000ull           // crate::BLOCK: the package's and the outer PFS's 64 KiB block
#define UBLOCK 0x40000ull        // kraken_image.rs UBLOCK: the most one block holds
#define MAX_THREADS 64u
#define WBUF_UNITS 16u           // 64 KiB units gathered before a write
#define NWBUF 16u                // write buffers: one filling, the others written and being digested
#define PIECE (1u << 20)         // the read-back's reads
#define NONE ((size_t)-1)
#define NOT_A_FILE UINT32_MAX    // a block of the gap or of the metadata
#define VERIFY "verify_failed"

// Sets e (in scope) and stops w; -1.
#define FAIL(w, code, ...) (mp_err_set(e, __VA_ARGS__), broke((w), (code)))

enum { S_FREE, S_QUEUED, S_BUSY, S_DONE, S_FAILED };

// A block in flight: its bytes in, its halves out.
typedef struct {
    uint8_t *in, *out;
    size_t len, out_len;
    uint32_t afid;
    mp_kenc_info info;
    int state;
    mp_err err;
} slot;

// Consecutive 64 KiB units of the outer image from `unit` on: written once full, then digested by a
// worker (state S_QUEUED, S_BUSY, S_DONE; S_FREE while it fills).
typedef struct {
    uint8_t *p;
    uint64_t unit;
    size_t fill;
    int state;
    uint8_t dig[WBUF_UNITS][32];
} wbuf;

typedef struct {
    struct mp_pkg_out *w;
    unsigned i;
} worker_arg;

struct mp_pkg_out {
    char *dst;
    mp_pkg_opts o;
    const mp_pkg_file *files;
    size_t n, param;              // param: the index of sce_sys/param.json
    const char *code;
    int created, finished, broken;
    mp_wfile *f;
    uint64_t size;
    // the plan
    mp_pkg_inner *p;
    size_t nimg;
    size_t *img;                  // the plan's file k -> index into files
    uint8_t (*sha)[32];           // by index into files: SHA-256 of what went in
    uint64_t *starts;             // by afid: its start in the mount
    uint64_t data_end, meta_base, mount;
    // the stream
    size_t afid, cur;             // the file being taken (nimg and NONE once all are)
    uint64_t foff, boff;          // bytes of it given; where the block being filled starts in it
    slot *fill;                   // the block being filled
    size_t ffill;                 // bytes in it
    mp_sha256 hash;
    // the blocks (planned at open, completed as they are written out), the files' stored extents
    mp_pkg_block *b;
    size_t nb, nbw;
    uint64_t (*ext)[2];           // by afid: {its first stored byte, the end of its last block}
    uint64_t cursor, done;        // stored bytes and mount bytes written out
    int in_holder;                // the last block written was a PlayGo holder's (mp_pkg_opts.own_layout)
    // the outer image's 64 KiB units from block 0, written and digested in wb[wcur] and the others;
    // dig: the digests taken in, of units [0, ndig), each CRC'd as it is taken in
    wbuf wb[NWBUF];
    unsigned wcur;
    unsigned dq[NWBUF], dq_head, dq_n;   // the write buffers waiting for a worker, in order
    uint8_t (*dig)[32];
    uint64_t ndig, capdig;
    mp_pkg_crc *crc;
    // the encoders
    mp_mutex *mu;
    mp_cond *work, *ready;
    mp_thread *th[MAX_THREADS];
    worker_arg wa[MAX_THREADS];
    mp_kenc *k[MAX_THREADS];
    unsigned nth, nk;
    slot *slots;
    unsigned nslots;
    uint64_t queued, taken, out;  // blocks handed over, taken by an encoder, written out
    int quit;
};

static const uint8_t EMPTY[1] = {0};

static int broke(struct mp_pkg_out *w, const char *code) {
    if (w) {
        w->broken = 1;
        if (code) w->code = code;
    }
    return -1;
}

static const uint8_t *bytes_of(const mp_pkg_file *f) { return f->bytes ? f->bytes : EMPTY; }

// Given whole: from its bytes, or a CNT file (which must be, empty or not).
static int whole(const mp_pkg_file *f) { return f->bytes || mp_pkg_cnt_role(f->path) != MP_PKG_IMAGE; }

static const mp_pkg_placed *placed(const mp_pkg_out *w, size_t afid) {
    return mp_pkg_inner_file(w->p, mp_pkg_inner_by_afid(w->p, afid));
}

static void sha256_of(const void *p, size_t n, uint8_t out[32]) {
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, p, n);
    mp_sha256_final(&s, out);
}

// ---- the encoders ----------------------------------------------------------------------------

static void encode(mp_pkg_out *w, mp_kenc *k, slot *s) {
    mp_err e = {{0}};
    int rc = mp_kenc_block(k, w->o.level, s->in, s->len, s->out, &s->out_len, &s->info, &e);
    mp_mutex_lock(w->mu);
    s->state = rc == 0 ? S_DONE : S_FAILED;
    if (rc != 0) s->err = e;
    mp_cond_signal(w->ready);
    mp_mutex_unlock(w->mu);
}

static void digest(wbuf *b) {
    for (size_t u = 0; u < b->fill / BLK; u++) mp_sha3_256(b->p + u * BLK, BLK, b->dig[u]);
}

// Digests the write buffers handed over, first, then encodes the blocks.
static void worker(void *arg) {
    worker_arg *a = arg;
    mp_pkg_out *w = a->w;
    mp_mutex_lock(w->mu);
    for (;;) {
        while (!w->quit && !w->dq_n && w->taken == w->queued) mp_cond_wait(w->work, w->mu);
        if (w->quit) break;
        if (w->dq_n) {
            wbuf *b = &w->wb[w->dq[w->dq_head]];
            w->dq_head = (w->dq_head + 1) % NWBUF;
            w->dq_n--;
            b->state = S_BUSY;
            mp_mutex_unlock(w->mu);
            digest(b);
            mp_mutex_lock(w->mu);
            b->state = S_DONE;
            mp_cond_signal(w->ready);
            continue;
        }
        slot *s = &w->slots[w->taken++ % w->nslots];
        s->state = S_BUSY;
        mp_mutex_unlock(w->mu);
        encode(w, w->k[a->i], s);
        mp_mutex_lock(w->mu);
    }
    mp_mutex_unlock(w->mu);
}

// Stops the workers (each ends the block it has) and frees the encoders and the slots.
static void stop_workers(mp_pkg_out *w) {
    if (w->nth) {
        mp_mutex_lock(w->mu);
        w->quit = 1;
        mp_cond_broadcast(w->work);
        mp_mutex_unlock(w->mu);
        for (unsigned i = 0; i < w->nth; i++) mp_thread_join(w->th[i]);
        w->nth = 0;
    }
    for (unsigned i = 0; i < w->nk; i++) mp_kenc_free(w->k[i]);
    w->nk = 0;
    if (w->slots)
        for (unsigned i = 0; i < w->nslots; i++) {
            free(w->slots[i].in);
            free(w->slots[i].out);
        }
    free(w->slots);
    w->slots = NULL;
}

// ---- the outer image's units -----------------------------------------------------------------

static int put(mp_pkg_out *w, const void *p, size_t n, uint64_t at, mp_err *e) {
    return mp_wfile_pwrite(w->f, p, n, at, e) != 0 ? broke(w, NULL) : 0;
}

// Takes in the digests of write buffer i once a worker has made them, in the order the buffers were
// sent, and CRCs its units (unit 0 is the FIH's); then it is free.
static int reclaim(mp_pkg_out *w, unsigned i, mp_err *e) {
    wbuf *b = &w->wb[i];
    mp_mutex_lock(w->mu);
    while (b->state == S_QUEUED || b->state == S_BUSY) mp_cond_wait(w->ready, w->mu);
    int done = b->state == S_DONE;
    mp_mutex_unlock(w->mu);
    if (!done) return 0;
    size_t units = b->fill / BLK;
    if (b->unit != w->ndig) return FAIL(w, NULL, "package writer: the outer image's digests are out of order");
    if (w->ndig + units > w->capdig) {
        uint64_t cap = w->capdig ? 2 * w->capdig : 1024;
        while (cap < w->ndig + units) cap *= 2;
        uint8_t (*d)[32] = realloc(w->dig, (size_t)cap * 32);
        if (!d) return FAIL(w, NULL, "out of memory");
        w->dig = d;
        w->capdig = cap;
    }
    for (size_t u = 0; u < units; u++) {
        memcpy(w->dig[w->ndig + u], b->dig[u], 32);
        mp_pkg_crc_unit(w->crc, 1 + w->ndig + u, b->p + u * BLK, BLK);
    }
    w->ndig += units;
    b->state = S_FREE;
    b->fill = 0;
    return 0;
}

// The current write buffer, whole units: written, handed to the workers to digest; the next one is
// made free for the units after it.
static int send(mp_pkg_out *w, mp_err *e) {
    wbuf *b = &w->wb[w->wcur];
    if (!b->fill) return 0;
    if (put(w, b->p, b->fill, BLK + b->unit * BLK, e) != 0) return -1;
    uint64_t next = b->unit + b->fill / BLK;
    mp_mutex_lock(w->mu);
    if (w->nth) {
        b->state = S_QUEUED;
        w->dq[(w->dq_head + w->dq_n++) % NWBUF] = w->wcur;
        mp_cond_signal(w->work);
    }
    mp_mutex_unlock(w->mu);
    if (!w->nth) {
        digest(b);
        b->state = S_DONE;
    }
    w->wcur = (w->wcur + 1) % NWBUF;
    if (reclaim(w, w->wcur, e) != 0) return -1;
    w->wb[w->wcur].unit = next;
    return 0;
}

// Every unit written so far written out and its digest taken in.
static int sync_units(mp_pkg_out *w, mp_err *e) {
    if (send(w, e) != 0) return -1;
    for (unsigned k = 1; k < NWBUF; k++)   // in the order they were sent
        if (reclaim(w, (w->wcur + k) % NWBUF, e) != 0) return -1;
    return 0;
}

// The units the outer image has so far (the last may be partial).
static uint64_t units_of(const mp_pkg_out *w) {
    const wbuf *b = &w->wb[w->wcur];
    return b->unit + (b->fill + BLK - 1) / BLK;
}

// The outer image's next bytes.
static int emit(mp_pkg_out *w, const uint8_t *p, size_t n, mp_err *e) {
    while (n) {
        wbuf *b = &w->wb[w->wcur];
        size_t k = WBUF_UNITS * BLK - b->fill;
        if (k > n) k = n;
        memcpy(b->p + b->fill, p, k);
        b->fill += k;
        p += k;
        n -= k;
        if (b->fill == WBUF_UNITS * BLK && send(w, e) != 0) return -1;
    }
    return 0;
}

// Zeros to the end of the unit (one unit at least).
static int pad_unit(mp_pkg_out *w, mp_err *e) {
    wbuf *b = &w->wb[w->wcur];
    if (b->fill % BLK == 0 && units_of(w)) return 0;
    size_t k = BLK - b->fill % BLK;
    memset(b->p + b->fill, 0, k);
    b->fill += k;
    return b->fill == WBUF_UNITS * BLK ? send(w, e) : 0;
}

// ---- the stream ------------------------------------------------------------------------------

// Writes the block out: its record, its file's extent, its stored bytes.
static int write_out(mp_pkg_out *w, slot *s, mp_err *e) {
    mp_pkg_block *b = &w->b[w->nbw++];
    // The holders of a kept PlayGo layout (kraken_image.rs): stored raw, each from a 64 KiB unit of its own, and
    // what follows the last one from the next, so every chunk past 0 owns whole units no other chunk shares.
    const int holder = w->o.own_layout && s->afid != NOT_A_FILE &&
                       mp_pkg_playgo_holder_index(w->files[w->img[mp_pkg_inner_by_afid(w->p, s->afid)]].path) >= 0;
    if (w->o.own_layout && ((holder && b->logical == w->starts[s->afid]) || (w->in_holder && !holder))) {
        static const uint8_t zeros[BLK] = {0};
        const size_t pad = (size_t)((BLK - w->cursor % BLK) % BLK);
        if (pad && emit(w, zeros, pad, e) != 0) return -1;
        w->cursor += pad;
    }
    w->in_holder = holder;
    if (holder) {
        memcpy(s->out, s->in, s->len);
        s->out_len = s->len;
        memset(&s->info, 0, sizeof s->info);
        s->info.halves = s->len > MP_KENC_HALF ? 2 : 1;
        s->info.h[0].len = (uint32_t)(s->len < MP_KENC_HALF ? s->len : MP_KENC_HALF);
        s->info.h[1].len = (uint32_t)(s->len > MP_KENC_HALF ? s->len - MP_KENC_HALF : 0);
    }
    b->stored_at = w->cursor;
    b->enc = s->info;
    if (s->afid != NOT_A_FILE) {
        uint64_t *x = w->ext[s->afid];
        if (x[0] == UINT64_MAX) x[0] = w->cursor;
        x[1] = w->cursor + s->out_len;
    }
    if (emit(w, s->out, s->out_len, e) != 0) return -1;
    w->cursor += s->out_len;
    w->done += s->len;
    if (w->o.step) w->o.step(w->o.step_ctx, w->done, w->mount);
    return 0;
}

// Writes out, in order, the blocks that are done, and waits for them until `until` are.
static int drain(mp_pkg_out *w, uint64_t until, mp_err *e) {
    for (;;) {
        slot *s = NULL;
        mp_mutex_lock(w->mu);
        while (w->out < w->queued) {
            slot *x = &w->slots[w->out % w->nslots];
            if (x->state == S_DONE || x->state == S_FAILED) {
                s = x;
                break;
            }
            if (w->out >= until) break;
            if (!w->nth && w->taken < w->queued) {   // no worker started: the caller's thread encodes
                slot *y = &w->slots[w->taken++ % w->nslots];
                y->state = S_BUSY;
                mp_mutex_unlock(w->mu);
                encode(w, w->k[0], y);
                mp_mutex_lock(w->mu);
                continue;
            }
            mp_cond_wait(w->ready, w->mu);
        }
        mp_mutex_unlock(w->mu);
        if (!s) return 0;
        if (s->state == S_FAILED) return FAIL(w, NULL, "%s", s->err.msg);
        if (write_out(w, s, e) != 0) return -1;
        mp_mutex_lock(w->mu);
        s->state = S_FREE;
        w->out++;
        mp_mutex_unlock(w->mu);
    }
}

// A free slot for the next planned block (b[queued]): its length and file set, nothing in it yet.
static slot *acquire(mp_pkg_out *w, uint32_t afid, mp_err *e) {
    if (w->o.cancelled && w->o.cancelled(w->o.cancel_ctx)) {
        FAIL(w, "cancelled", "cancelled");
        return NULL;
    }
    if (w->queued >= w->nb) {
        FAIL(w, NULL, "package writer: more blocks than planned");
        return NULL;
    }
    if (drain(w, w->queued + 1 > w->nslots ? w->queued + 1 - w->nslots : 0, e) != 0) return NULL;
    slot *s = &w->slots[w->queued % w->nslots];
    s->len = w->b[w->queued].len;
    s->afid = afid;
    w->ffill = 0;
    return s;
}

// Hands the slot over, its bytes past ffill zeros.
static int queue(mp_pkg_out *w, slot *s, mp_err *e) {
    memset(s->in + w->ffill, 0, s->len - w->ffill);
    mp_mutex_lock(w->mu);
    s->state = S_QUEUED;
    w->queued++;
    mp_cond_signal(w->work);
    mp_mutex_unlock(w->mu);
    w->fill = NULL;
    return drain(w, 0, e);
}

// The current file's block at boff, checked against the plan's.
static int block_begin(mp_pkg_out *w, mp_err *e) {
    const mp_pkg_placed *pl = placed(w, w->afid);
    uint64_t len = pl->span - w->boff;
    if (len > UBLOCK) len = UBLOCK;
    if (w->queued < w->nb && (w->b[w->queued].logical != pl->logical + w->boff || w->b[w->queued].len != len))
        return FAIL(w, NULL, "package writer: %s is not cut as planned", w->files[w->cur].path);
    return (w->fill = acquire(w, (uint32_t)w->afid, e)) ? 0 : -1;
}

static int feed(mp_pkg_out *w, const uint8_t *p, size_t n, mp_err *e) {
    const mp_pkg_file *f = &w->files[w->cur];
    if (n > f->size - w->foff) return FAIL(w, NULL, "%s is longer than planned", f->path);
    mp_sha256_update(&w->hash, p, n);
    while (n) {
        if (!w->fill && block_begin(w, e) != 0) return -1;
        size_t real = w->fill->len;   // the file's own bytes in this block; zeros after them
        if (real > f->size - w->boff) real = (size_t)(f->size - w->boff);
        size_t k = real - w->ffill;
        if (k > n) k = n;
        memcpy(w->fill->in + w->ffill, p, k);
        w->ffill += k;
        w->foff += k;
        p += k;
        n -= k;
        if (w->ffill == real) {
            w->boff += w->fill->len;
            if (queue(w, w->fill, e) != 0) return -1;
        }
    }
    return 0;
}

// The current file is complete: the zeros up to the next file's start, its digest.
static int file_close(mp_pkg_out *w, mp_err *e) {
    const mp_pkg_file *f = &w->files[w->cur];
    if (w->foff < f->size) return FAIL(w, NULL, "%s is shorter than planned", f->path);
    const uint64_t span = placed(w, w->afid)->span;
    while (w->boff < span) {
        if (block_begin(w, e) != 0) return -1;
        w->boff += w->fill->len;
        if (queue(w, w->fill, e) != 0) return -1;
    }
    mp_sha256_final(&w->hash, w->sha[w->cur]);
    w->afid++;
    w->cur = NONE;
    return 0;
}

// Takes the files given whole from afid on, up to the next streamed one.
static int take_whole(mp_pkg_out *w, mp_err *e) {
    while (w->afid < w->nimg) {
        w->cur = w->img[mp_pkg_inner_by_afid(w->p, w->afid)];
        w->foff = w->boff = 0;
        w->fill = NULL;
        mp_sha256_init(&w->hash);
        const mp_pkg_file *f = &w->files[w->cur];
        if (!whole(f)) return 0;
        if ((f->size && feed(w, bytes_of(f), (size_t)f->size, e) != 0) || file_close(w, e) != 0) return -1;
    }
    w->cur = NONE;
    return 0;
}

// ---- open --------------------------------------------------------------------------------------

static int cmp_path(const void *a, const void *b) {
    return strcmp(*(const char *const *)a, *(const char *const *)b);
}

// The blocks (kraken_image.rs plan_blocks): each file's span from its start, the gap from the data's
// end, the metadata from its base, each cut in blocks of at most 256 KiB. Stored raw and back to back
// here, for the layout map's dry run.
static int plan_blocks(mp_pkg_out *w, mp_err *e) {
    uint64_t nb = (w->meta_base - w->data_end + UBLOCK - 1) / UBLOCK + (w->mount - w->meta_base + UBLOCK - 1) / UBLOCK;
    for (size_t a = 0; a < w->nimg; a++) nb += (placed(w, a)->span + UBLOCK - 1) / UBLOCK;
    if (!(w->b = calloc((size_t)nb, sizeof *w->b))) return FAIL(w, NULL, "out of memory");
    size_t k = 0;
    for (size_t a = 0; a < w->nimg + 2; a++) {
        uint64_t at = a < w->nimg ? placed(w, a)->logical : a == w->nimg ? w->data_end : w->meta_base;
        uint64_t end = a < w->nimg ? at + placed(w, a)->span : a == w->nimg ? w->meta_base : w->mount;
        if (a < w->nimg) w->starts[a] = at;
        for (; at < end && k < nb; k++) {
            uint64_t len = end - at < UBLOCK ? end - at : UBLOCK;
            mp_pkg_block *b = &w->b[k];
            b->logical = b->stored_at = at;
            b->len = (uint32_t)len;
            b->enc.halves = len > MP_KENC_HALF ? 2 : 1;
            b->enc.h[0].len = (uint32_t)(len < MP_KENC_HALF ? len : MP_KENC_HALF);
            b->enc.h[1].len = (uint32_t)(len > MP_KENC_HALF ? len - MP_KENC_HALF : 0);
            at += len;
        }
    }
    w->nb = k;
    uint8_t *map = NULL;
    size_t len = 0;
    mp_err me = {{0}};
    if (mp_pkg_naps_build(w->b, w->nb, w->starts, w->nimg, w->data_end, w->meta_base, w->mount, w->mount, &map, &len,
                          &me) != 0) {
        if (!strcmp(me.msg, "out of memory")) return FAIL(w, NULL, "out of memory");
        return FAIL(w, "too_big", "the package's layout map would refuse this game: %s", me.msg);
    }
    free(map);
    return 0;
}

static int check_opts(const mp_pkg_opts *o, mp_err *e) {
    if (!o || !o->content_id || strlen(o->content_id) != 36)
        return FAIL(NULL, NULL, "package: the content ID must be 36 characters");
    for (int i = 0; i < 36; i++)
        if ((unsigned char)o->content_id[i] < 0x21 || (unsigned char)o->content_id[i] > 0x7E)
            return FAIL(NULL, NULL, "package: the content ID must be printable ASCII, without spaces");
    if (o->passcode && o->passcode[0] && !mp_fpkg_passcode_ok(o->passcode))
        return FAIL(NULL, NULL, "package: the passcode must be 32 characters (letters, digits or signs, no spaces)");
    if ((unsigned)o->level > MP_KENC_SMALLEST) return FAIL(NULL, NULL, "package: unknown Kraken level %d", (int)o->level);
    if (o->chunks < 1 || o->chunks > MP_PKG_PLAYGO_MAX_CHUNKS)
        return FAIL(NULL, NULL, "package: PlayGo chunks must be 1 through 255, not %u", (unsigned)o->chunks);
    return 0;
}

// Which files go in the image; the CNT's given whole and once; param.json among them.
static int check_files(mp_pkg_out *w, mp_err *e) {
    const char *cnt[32];
    size_t ncnt = 0;
    w->param = NONE;
    for (size_t i = 0; i < w->n; i++) {
        const mp_pkg_file *f = &w->files[i];
        if (!f->path) return FAIL(w, NULL, "package: a file without a path");
        int role = mp_pkg_cnt_role(f->path);
        if (role != MP_PKG_IMAGE && f->size && !f->bytes)
            return FAIL(w, NULL, "package: %s goes in the CNT and must be given whole", f->path);
        if (role == MP_PKG_IMAGE || role == MP_PKG_BOTH) w->nimg++;
        if (role == MP_PKG_IMAGE) continue;
        for (size_t k = 0; k < ncnt; k++)
            if (!strcmp(cnt[k], f->path)) return FAIL(w, NULL, "package: %s is given twice", f->path);
        if (ncnt == 32) return FAIL(w, NULL, "package: too many files for the CNT");   // it carries 16 paths
        cnt[ncnt++] = f->path;
        if (!strcmp(f->path, "sce_sys/param.json")) w->param = i;
    }
    if (w->param == NONE || !w->files[w->param].size) return FAIL(w, NULL, "package: no sce_sys/param.json");
    return 0;
}

static int plan(mp_pkg_out *w, mp_err *e) {
    size_t m = w->nimg ? w->nimg : 1;
    mp_pkg_in_file *in = malloc(m * sizeof *in);
    w->img = malloc(m * sizeof *w->img);
    w->starts = malloc(m * sizeof *w->starts);
    w->ext = malloc(m * sizeof *w->ext);
    w->sha = calloc(w->n ? w->n : 1, sizeof *w->sha);
    if (!in || !w->img || !w->starts || !w->ext || !w->sha) {
        free(in);
        return FAIL(w, NULL, "out of memory");
    }
    size_t k = 0;
    for (size_t i = 0; i < w->n; i++) {
        const mp_pkg_file *f = &w->files[i];
        int role = mp_pkg_cnt_role(f->path);
        if (role != MP_PKG_IMAGE && role != MP_PKG_BOTH) {   // the CNT's alone: digested now
            sha256_of(bytes_of(f), (size_t)f->size, w->sha[i]);
            continue;
        }
        in[k] = (mp_pkg_in_file){f->path, f->size, 0, f->module};   // every date 0 (D11)
        w->img[k++] = i;
    }
    for (size_t a = 0; a < w->nimg; a++) {
        w->ext[a][0] = UINT64_MAX;
        w->ext[a][1] = 0;
    }
    mp_err pe = {{0}};
    int rc = mp_pkg_inner_plan(in, w->nimg, 0, &w->p, &pe);
    free(in);
    if (rc != 0)   // a tree the inner image cannot hold, as mp_pkg_pack's check_size has it
        return FAIL(w, strcmp(pe.msg, "out of memory") ? "too_big" : NULL, "%s", pe.msg);
    w->data_end = mp_pkg_inner_data_end(w->p);
    w->meta_base = mp_pkg_inner_meta_base(w->p);
    w->mount = mp_pkg_inner_mount(w->p);
    return plan_blocks(w, e);
}

static int start_workers(mp_pkg_out *w, mp_err *e) {
    unsigned t = w->o.threads ? w->o.threads : 1;
    if (t > MAX_THREADS) t = MAX_THREADS;
    w->nslots = 2 * t;
    w->slots = calloc(w->nslots, sizeof *w->slots);
    w->mu = mp_mutex_new();
    w->work = mp_cond_new();
    w->ready = mp_cond_new();
    w->crc = mp_pkg_crc_new();
    if (!w->slots || !w->mu || !w->work || !w->ready || !w->crc) return FAIL(w, NULL, "out of memory");
    for (unsigned i = 0; i < NWBUF; i++)
        if (!(w->wb[i].p = malloc(WBUF_UNITS * BLK))) return FAIL(w, NULL, "out of memory");
    for (unsigned i = 0; i < w->nslots; i++)
        if (!(w->slots[i].in = malloc(UBLOCK)) || !(w->slots[i].out = malloc(MP_KENC_OUT_MAX)))
            return FAIL(w, NULL, "out of memory");
    for (; w->nk < t; w->nk++)
        if (!(w->k[w->nk] = mp_kenc_new())) return FAIL(w, NULL, "out of memory");
    // A worker that cannot start only makes it slower; with none, the caller's thread encodes.
    for (; w->nth < t; w->nth++) {
        w->wa[w->nth] = (worker_arg){w, w->nth};
        if (mp_thread_start(&w->th[w->nth], worker, &w->wa[w->nth]) != 0) break;
    }
    return 0;
}

static void discard(mp_pkg_out *w);

// The writer stopped at open: given back stopped, its output deleted, when it says why (mp_pkg_out_code), else freed.
static int open_failed(mp_pkg_out *w, mp_pkg_out **out) {
    if (!w->code) {
        mp_pkg_out_close(w);
        return -1;
    }
    stop_workers(w);
    discard(w);
    *out = w;
    return -1;
}

int mp_pkg_out_open(const char *dst, const mp_pkg_file *files, size_t n, const mp_pkg_opts *o, mp_pkg_out **out,
                    mp_err *e) {
    if (out) *out = NULL;
    if (!out || !dst || !*dst || (n && !files)) return FAIL(NULL, NULL, "package: bad arguments");
    if (check_opts(o, e) != 0) return -1;
    if (mp_path_kind(dst) != 0) return FAIL(NULL, NULL, "the output package already exists: %s", dst);
    mp_pkg_out *w = calloc(1, sizeof *w);
    if (!w || !(w->dst = mp_strdup(dst))) {
        free(w);
        return FAIL(NULL, NULL, "out of memory");
    }
    w->o = *o;
    w->files = files;
    w->n = n;
    w->cur = NONE;
    if (check_files(w, e) != 0 || plan(w, e) != 0 || start_workers(w, e) != 0 ||
        mp_wfile_create(dst, &w->f, e) != 0)
        return open_failed(w, out);
    w->created = 1;
    if (take_whole(w, e) != 0) return open_failed(w, out);
    *out = w;
    return 0;
}

// ---- the caller's stream -----------------------------------------------------------------------

static int usable(mp_pkg_out *w, mp_err *e) {
    if (!w) return FAIL(NULL, NULL, "package: no writer");
    if (w->broken || w->finished) {
        mp_err_set(e, "package: the writer %s", w->finished ? "is finished" : "stopped after an error");
        return -1;
    }
    return 0;
}

size_t mp_pkg_out_next(const mp_pkg_out *w) { return !w || w->broken || w->finished ? NONE : w->cur; }

int mp_pkg_out_write(mp_pkg_out *w, const void *p, size_t len, mp_err *e) {
    if (usable(w, e) != 0) return -1;
    if (w->cur == NONE) return FAIL(w, NULL, "package: no file is being written");
    if (len && !p) return FAIL(w, NULL, "package: no bytes");
    return len ? feed(w, p, len, e) : 0;
}

int mp_pkg_out_file_end(mp_pkg_out *w, uint8_t sha256[32], mp_err *e) {
    if (usable(w, e) != 0) return -1;
    if (w->cur == NONE) return FAIL(w, NULL, "package: no file is being written");
    size_t i = w->cur;
    if (file_close(w, e) != 0) return -1;
    if (sha256) memcpy(sha256, w->sha[i], 32);
    return take_whole(w, e);
}

// ---- the read-back (D13) -----------------------------------------------------------------------

typedef struct {
    size_t entry;
    uint64_t size;
    const uint8_t *want;   // its SHA-256
} rjob;

typedef struct {
    mp_source *s;
    rjob *jobs;
    size_t nj, next;
    mp_mutex *mu;
    uint64_t done, total;
    unsigned active;
    int stop;
    mp_err err;            // why it stopped: the first failure
} rb;

static void rb_stop(rb *r, const mp_err *why) {
    mp_mutex_lock(r->mu);
    if (!r->stop) {
        r->stop = 1;
        r->err = *why;
    }
    mp_mutex_unlock(r->mu);
}

// Reads the next entry and compares its SHA-256; w on the caller's thread (progress, cancel). 0 when
// none is left or the read-back stopped.
static int rb_one(rb *r, uint8_t *buf, const mp_pkg_out *w) {
    mp_mutex_lock(r->mu);
    rjob *j = !r->stop && r->next < r->nj ? &r->jobs[r->next++] : NULL;
    mp_mutex_unlock(r->mu);
    if (!j) return 0;
    const char *path = mp_source_entry(r->s, j->entry)->path;
    mp_err e = {{0}};
    mp_sha256 h;
    mp_sha256_init(&h);
    for (uint64_t off = 0; off < j->size;) {
        size_t n = j->size - off < PIECE ? (size_t)(j->size - off) : PIECE;
        mp_err re = {{0}};
        if (mp_source_read(r->s, j->entry, off, buf, n, &re) != 0) {
            mp_err_set(&e, "the package does not read back: %s: %s", path, re.msg);
            rb_stop(r, &e);
            return 0;
        }
        mp_sha256_update(&h, buf, n);
        off += n;
        mp_mutex_lock(r->mu);
        r->done += n;
        int stop = r->stop;
        uint64_t done = r->done;
        mp_mutex_unlock(r->mu);
        if (stop) return 0;
        if (w && w->o.step) w->o.step(w->o.step_ctx, done, r->total);
        if (w && w->o.cancelled && w->o.cancelled(w->o.cancel_ctx)) {
            mp_err_set(&e, "cancelled");
            rb_stop(r, &e);
            return 0;
        }
    }
    uint8_t got[32];
    mp_sha256_final(&h, got);
    if (memcmp(got, j->want, 32) != 0) {
        mp_err_set(&e, "the package does not read back: %s comes back different", path);
        rb_stop(r, &e);
    }
    return 1;
}

static void rb_worker(void *arg) {
    rb *r = arg;
    uint8_t *buf = malloc(PIECE);
    if (buf) {
        while (rb_one(r, buf, NULL)) {
        }
    } else {
        mp_err e = {{0}};
        mp_err_set(&e, "out of memory");
        rb_stop(r, &e);
    }
    free(buf);
    mp_mutex_lock(r->mu);
    r->active--;
    mp_mutex_unlock(r->mu);
}

// The largest first.
static int cmp_job(const void *a, const void *b) {
    const rjob *x = a, *y = b;
    return x->size != y->size ? (x->size > y->size ? -1 : 1) : (x->entry > y->entry) - (x->entry < y->entry);
}

// Every entry the reader gives must be one of the files, with its size, or an addition it may make:
// the generated PlayGo tables, an empty icon the game has none of. Then each is read and digested.
static int read_back(mp_pkg_out *w, const mp_pkg_playgo *pg, mp_err *e) {
    static const char *const TABLES[4] = {"sce_sys/playgo-chunk.dat", "sce_sys/playgo-hash-table.dat",
                                          "sce_sys/playgo-ficm.dat", "sce_sys/playgo-scenario.json"};
    const uint8_t *tb[4] = {pg->chunk_dat, pg->hash_table, pg->ficm, pg->scenario};
    const size_t tl[4] = {pg->chunk_dat_len, pg->hash_table_len, pg->ficm_len, pg->scenario_len};
    uint8_t tsha[4][32], empty[32];
    for (int t = 0; t < 4; t++) sha256_of(tb[t] ? tb[t] : EMPTY, tl[t], tsha[t]);
    sha256_of(EMPTY, 0, empty);
    rb r;
    memset(&r, 0, sizeof r);
    const char **paths = malloc((w->n ? w->n : 1) * sizeof *paths);
    size_t *idx = malloc((w->n ? w->n : 1) * sizeof *idx);
    uint8_t *seen = calloc(w->n ? w->n : 1, 1), *buf = malloc(PIECE);
    mp_thread *th[MAX_THREADS];
    unsigned nth = 0;
    int rc = -1;
    if (!paths || !idx || !seen || !buf || !(r.mu = mp_mutex_new())) {
        FAIL(w, NULL, "out of memory");
        goto done;
    }
    if (w->o.cancelled && w->o.cancelled(w->o.cancel_ctx)) {
        FAIL(w, "cancelled", "cancelled");
        goto done;
    }
    mp_err se = {{0}};
    if (mp_source_open_passcode(w->dst, w->o.passcode, &r.s, &se) != 0) {
        FAIL(w, VERIFY, "the package does not read back: %s", se.msg);
        goto done;
    }
    for (size_t i = 0; i < w->n; i++) paths[i] = w->files[i].path;
    qsort(paths, w->n, sizeof *paths, cmp_path);
    for (size_t i = 0; i < w->n; i++) {   // the sorted paths' indexes into files
        const char **at = bsearch(&w->files[i].path, paths, w->n, sizeof *paths, cmp_path);
        idx[at - paths] = i;
    }
    size_t count = mp_source_count(r.s);
    if (!(r.jobs = malloc((count ? count : 1) * sizeof *r.jobs))) {
        FAIL(w, NULL, "out of memory");
        goto done;
    }
    for (size_t k = 0; k < count; k++) {
        const mp_entry *en = mp_source_entry(r.s, k);
        const char **hit = bsearch(&en->path, paths, w->n, sizeof *paths, cmp_path);
        rjob j = {k, en->size, NULL};
        if (hit) {
            size_t i = idx[hit - paths];
            seen[i] = 1;
            if (en->size != w->files[i].size) {
                FAIL(w, VERIFY, "the package does not read back: %s comes back another size", en->path);
                goto done;
            }
            j.want = w->sha[i];
        } else {
            for (int t = 0; t < 4 && !j.want; t++)
                if (tl[t] && !strcmp(en->path, TABLES[t]) && en->size == tl[t]) j.want = tsha[t];
            if (!j.want && en->size == 0 &&
                (!strcmp(en->path, "sce_sys/icon0.png") || !strcmp(en->path, "sce_sys/icon0.dds")))
                j.want = empty;
            if (!j.want) {
                FAIL(w, VERIFY, "the package does not read back: it has %s, which did not go in", en->path);
                goto done;
            }
        }
        r.jobs[r.nj++] = j;
        r.total += en->size;
    }
    for (size_t i = 0; i < w->n; i++)
        if (!seen[i]) {
            FAIL(w, VERIFY, "the package does not read back: %s is not in it", w->files[i].path);
            goto done;
        }
    // The largest first, on up to `threads` threads, the caller's among them.
    qsort(r.jobs, r.nj, sizeof *r.jobs, cmp_job);
    unsigned t = w->o.threads ? w->o.threads : 1;
    if (t > MAX_THREADS) t = MAX_THREADS;
    if (w->o.step) w->o.step(w->o.step_ctx, 0, r.total);
    for (; nth + 1 < t; nth++) {
        mp_mutex_lock(r.mu);
        r.active++;
        mp_mutex_unlock(r.mu);
        if (mp_thread_start(&th[nth], rb_worker, &r) != 0) {
            mp_mutex_lock(r.mu);
            r.active--;
            mp_mutex_unlock(r.mu);
            break;
        }
    }
    for (;;) {
        int more = rb_one(&r, buf, w);
        mp_mutex_lock(r.mu);
        unsigned active = r.active;
        uint64_t done = r.done;
        mp_mutex_unlock(r.mu);
        if (w->o.step) w->o.step(w->o.step_ctx, done, r.total);
        if (!more && !active) break;
        if (!more) {   // the others' last files: wait, still taking a cancel
            if (w->o.cancelled && w->o.cancelled(w->o.cancel_ctx)) {
                mp_err ce = {{0}};
                mp_err_set(&ce, "cancelled");
                rb_stop(&r, &ce);
            }
            mp_sleep_ms(20);
        }
    }
    if (r.stop) {
        FAIL(w, !strcmp(r.err.msg, "cancelled") ? "cancelled" : VERIFY, "%s", r.err.msg);
        goto done;
    }
    rc = 0;
done:
    for (unsigned i = 0; i < nth; i++) mp_thread_join(th[i]);
    mp_source_close(r.s);
    mp_mutex_free(r.mu);
    free(r.jobs);
    free(paths);
    free(idx);
    free(seen);
    free(buf);
    return rc;
}

// ---- the end of the package --------------------------------------------------------------------

// Closes dst and deletes it unless the package is finished.
static void discard(mp_pkg_out *w) {
    if (w->f) mp_wfile_close(w->f, NULL);
    w->f = NULL;
    if (w->created && !w->finished) mp_remove_file(w->dst);
    w->created = 0;
}

// The gap's zeros and the metadata region, through the encoders; then every block is written out.
static int tail(mp_pkg_out *w, const uint8_t *meta, mp_err *e) {
    while (w->queued < w->nb) {
        const mp_pkg_block *b = &w->b[w->queued];
        slot *s = acquire(w, NOT_A_FILE, e);
        if (!s) return -1;
        if (b->logical >= w->meta_base) {
            memcpy(s->in, meta + (b->logical - w->meta_base), b->len);
            w->ffill = b->len;
        }
        if (queue(w, s, e) != 0) return -1;
    }
    if (drain(w, w->queued, e) != 0) return -1;
    return w->nbw == w->nb ? 0 : FAIL(w, NULL, "package writer: %zu blocks of %zu written", w->nbw, w->nb);
}

// stream.rs mount_files for a compressed image: each file's stored extent (where its first block is
// stored, up to the end of its last), or, for a file without blocks, where the next block is stored
// (kraken_image.rs file_stored_at) and 0.
static void stored_extent(const mp_pkg_out *w, size_t a, uint64_t *at, uint64_t *len) {
    uint64_t lo = w->ext[a][0], hi = w->ext[a][1];
    if (lo == UINT64_MAX) {
        size_t l = 0, h = w->nb;
        while (l < h) {
            size_t m = l + (h - l) / 2;
            if (w->b[m].logical < w->starts[a]) l = m + 1;
            else h = m;
        }
        lo = l < w->nb ? w->b[l].stored_at : w->cursor;
        hi = 0;
    }
    *at = BLK + lo;
    *len = hi > lo ? hi - lo : 0;
}

int mp_pkg_out_finish(mp_pkg_out *w, mp_err *e) {
    if (usable(w, e) != 0) return -1;
    if (w->cur != NONE) return FAIL(w, NULL, "%s was planned but not written", w->files[w->cur].path);
    uint8_t *meta = NULL, *naps = NULL, *ometa = NULL, *fih = NULL, *cnt = NULL, *crc = NULL, *xml = NULL, *zip = NULL;
    size_t mlen = 0, nlen = 0, olen = 0, clen = 0, crc_len = 0, xlen = 0, zlen = 0;
    mp_pkg_outer *o = NULL;
    mp_pkg_playgo pg;
    mp_pkg_cnt_facts facts;
    memset(&pg, 0, sizeof pg);
    memset(&facts, 0, sizeof facts);
    const char **paths = NULL;
    uint64_t *moff = NULL, *msize = NULL;
    mp_pkg_member *members = NULL;
    const mp_pkg_file *param = &w->files[w->param];
    int rc = -1;

    // 1. The gap and the metadata region (inner.rs metadata_region), then the stored image's last unit.
    if (mp_pkg_inner_metadata(w->p, &meta, &mlen, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    if (mlen != w->mount - w->meta_base) {
        FAIL(w, NULL, "package writer: the metadata region is %zu bytes, not the mount above its base", mlen);
        goto done;
    }
    if (tail(w, meta, e) != 0 || pad_unit(w, e) != 0 || sync_units(w, e) != 0) goto done;
    stop_workers(w);   // the encoders' memory goes before the rest; what is left is digested here
    const uint64_t inner_blocks = w->ndig, image_len = inner_blocks * BLK;

    // 2. The layout map (kraken_image.rs layout), checked, after the stored image.
    if (mp_pkg_naps_build(w->b, w->nb, w->starts, w->nimg, w->data_end, w->meta_base, w->mount, image_len, &naps,
                          &nlen, e) != 0 ||
        mp_pkg_naps_check(naps, nlen, e) != 0) {
        broke(w, VERIFY);
        goto done;
    }
    if (emit(w, naps, nlen, e) != 0 || pad_unit(w, e) != 0 || sync_units(w, e) != 0) goto done;

    // 3. The outer PFS's metadata (outer_write.rs metadata_blocks), its dates 0, then the game digest.
    if (mp_pkg_outer_new(image_len, nlen, 0, &o, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    mp_pkg_outer_set_mount(o, w->mount);
    if (mp_pkg_outer_data_blocks(o) != w->ndig) {
        FAIL(w, NULL, "package writer: the outer PFS's data blocks are not the ones written");
        goto done;
    }
    if (mp_pkg_outer_metadata(o, (const uint8_t (*)[32])w->dig, &ometa, &olen, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    if (emit(w, ometa, olen, e) != 0 || sync_units(w, e) != 0) goto done;
    if (w->ndig != mp_pkg_outer_blocks(o)) {
        FAIL(w, NULL, "package writer: the outer PFS is not the blocks written");
        goto done;
    }
    const uint64_t outer_size = w->ndig * BLK, cnt_offset = BLK + outer_size;
    const uint8_t *sb = mp_pkg_outer_superblock(o);
    uint8_t game[32];
    mp_sha3_256(sb, BLK, game);

    // 4. The FIH, which needs the game digest.
    if (!(fih = malloc(BLK))) {
        FAIL(w, NULL, "out of memory");
        goto done;
    }
    mp_pkg_fih fh;
    memset(&fh, 0, sizeof fh);
    fh.outer_size = outer_size;
    fh.sb_block = mp_pkg_outer_sb_block(o);
    fh.cnt_offset = cnt_offset;
    fh.inner_mount = w->mount;
    fh.meta_base = w->meta_base;
    memcpy(fh.game_digest, game, 32);
    fh.naps = naps;
    fh.naps_len = nlen;
    fh.inner_blocks = (uint32_t)inner_blocks;
    fh.content_inodes = mp_pkg_inner_content_inodes(w->p);
    fh.content_version = w->o.content_version;
    fh.app_files = mp_pkg_inner_app_files(w->p);
    fh.flt_count = mp_pkg_inner_flt_count(w->p);
    mp_pkg_fih_write(&fh, fih);
    if (put(w, fih, BLK, 0, e) != 0) goto done;
    mp_pkg_crc_unit(w->crc, 0, fih, BLK);

    // 5. PlayGo, from where the files' blocks are stored (stream.rs mount_files).
    size_t m = w->nimg ? w->nimg : 1;
    paths = malloc(m * sizeof *paths);
    moff = malloc(m * sizeof *moff);
    msize = malloc(m * sizeof *msize);
    if (!paths || !moff || !msize) {
        FAIL(w, NULL, "out of memory");
        goto done;
    }
    for (size_t a = 0; a < w->nimg; a++) {
        paths[a] = w->files[w->img[mp_pkg_inner_by_afid(w->p, a)]].path;
        stored_extent(w, a, &moff[a], &msize[a]);
    }
    if ((w->o.own_layout ? mp_pkg_playgo_build_own : mp_pkg_playgo_build)(
            w->o.content_id, paths, moff, msize, w->nimg, cnt_offset, w->o.chunks, w->o.game_scenario, w->o.scen_len,
            w->o.game_chunk_dat, w->o.chunk_len, bytes_of(param), (size_t)param->size, &pg, e) != 0) {
        broke(w, NULL);
        goto done;
    }

    // 6. The CNT: param.json apart, every other file whose role is not the image's alone.
    size_t nm = 0;
    if (!(members = malloc((w->n ? w->n : 1) * sizeof *members))) {
        FAIL(w, NULL, "out of memory");
        goto done;
    }
    for (size_t i = 0; i < w->n; i++)
        if (i != w->param && mp_pkg_cnt_role(w->files[i].path) != MP_PKG_IMAGE)
            members[nm++] = (mp_pkg_member){w->files[i].path, bytes_of(&w->files[i]), (size_t)w->files[i].size};
    mp_pkg_cnt_in ci;
    memset(&ci, 0, sizeof ci);
    ci.content_id = w->o.content_id;
    ci.passcode = w->o.passcode;
    ci.param_json = bytes_of(param);
    ci.param_len = (size_t)param->size;
    ci.members = members;
    ci.nmembers = nm;
    ci.playgo = &pg;
    ci.imagedigs = (const uint8_t (*)[32])w->dig;
    ci.nimagedigs = (size_t)w->ndig;
    memcpy(ci.game_digest, game, 32);
    ci.fih = fih;
    ci.outer_size = outer_size;
    ci.cnt_offset = cnt_offset;
    ci.inner_size = w->mount;
    if (mp_pkg_cnt_write(&ci, &cnt, &clen, &facts, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    if (facts.container_size != clen || clen % BLK) {
        FAIL(w, NULL, "package writer: the CNT's length is not its container size");
        goto done;
    }
    if (put(w, cnt, clen, cnt_offset, e) != 0) goto done;
    for (size_t u = 0; u < clen / BLK; u++) mp_pkg_crc_unit(w->crc, 1 + w->ndig + u, cnt + u * BLK, BLK);
    if (mp_pkg_crc_end(w->crc, 1 + w->ndig + clen / BLK, &crc, &crc_len) != 0) {
        FAIL(w, NULL, "package writer: the CRC table misses a block");
        goto done;
    }

    // 7. The install manifest and the SI (dated gen_mtime: the only date in the package).
    mp_pkg_pfsimage_in pi;
    memset(&pi, 0, sizeof pi);
    uint32_t flags = 0;
    pi.facts = &facts;
    pi.content_id = w->o.content_id;
    mp_pkg_content_class(bytes_of(param), (size_t)param->size, 1, &pi.content_type, &flags);
    pi.param_json = bytes_of(param);
    pi.param_len = (size_t)param->size;
    pi.content_version = w->o.content_version;
    pi.cnt_offset = cnt_offset;
    pi.si_offset = cnt_offset + facts.container_size;
    pi.outer_size = outer_size;
    pi.inner_size = w->mount;
    memcpy(pi.game_digest, game, 32);
    memcpy(pi.icv, sb + 0x380, 32);
    pi.playgo = &pg;
    pi.outer = o;
    pi.naps_len = nlen;
    pi.inner = w->p;
    if (mp_pkg_pfsimage_build(&pi, &xml, &xlen, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    mp_pkg_si_in si = {w->o.content_id, w->mount, pg.chunk_dat, pg.chunk_dat_len, crc, crc_len, xml, xlen,
                       w->o.gen_mtime};
    if (mp_pkg_si_build(&si, &zip, &zlen, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    if (put(w, zip, zlen, cnt_offset + clen, e) != 0) goto done;
    const uint64_t size = cnt_offset + clen + zlen;

    // 8. Synced (stream.rs: out.sync_all()) and closed, then read back (D13), so what is read back is what reached
    // the disk as far as the system can tell. The blocks' records and digests are not needed any more.
    if (mp_wfile_sync(w->f, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    mp_wfile *f = w->f;
    w->f = NULL;
    if (mp_wfile_close(f, e) != 0) {
        broke(w, NULL);
        goto done;
    }
    free(w->b);
    free(w->dig);
    w->b = NULL;
    w->dig = NULL;
    w->nb = w->ndig = w->capdig = 0;
    if (w->o.before_read_back) w->o.before_read_back(w->o.hook_ctx, w->dst);
    if (read_back(w, &pg, e) != 0) goto done;
    w->size = size;
    w->finished = 1;
    rc = 0;
done:
    free(meta);
    free(naps);
    free(ometa);
    free(fih);
    free(cnt);
    free(crc);
    free(xml);
    free(zip);
    free(paths);
    free(moff);
    free(msize);
    free(members);
    mp_pkg_outer_free(o);
    mp_pkg_playgo_free(&pg);
    mp_pkg_cnt_facts_free(&facts);
    if (rc != 0) {
        broke(w, NULL);
        stop_workers(w);
        discard(w);
    }
    return rc;
}

const char *mp_pkg_out_code(const mp_pkg_out *w) { return w ? w->code : NULL; }

uint64_t mp_pkg_out_size(const mp_pkg_out *w) { return w && w->finished ? w->size : 0; }

void mp_pkg_out_close(mp_pkg_out *w) {
    if (!w) return;
    stop_workers(w);
    discard(w);
    mp_cond_free(w->work);
    mp_cond_free(w->ready);
    mp_mutex_free(w->mu);
    mp_pkg_crc_free(w->crc);
    mp_pkg_inner_free(w->p);
    for (unsigned i = 0; i < NWBUF; i++) free(w->wb[i].p);
    free(w->dig);
    free(w->b);
    free(w->ext);
    free(w->starts);
    free(w->sha);
    free(w->img);
    free(w->dst);
    free(w);
}
