// SPDX-License-Identifier: GPL-3.0-or-later
// The package writer: a PS5 debug package (.pkg) of a game, written in one pass (design D12).
//
//   0x0                    the FIH (64 KiB), written last
//   0x10000                pfs_image.dat: the inner image's blocks, Kraken-encoded, back to back,
//                          padded to 64 KiB; written as they come
//   ... + image length     naps_pkg_layout.dat, its layout map, padded to 64 KiB
//   ...                    the outer PFS's metadata (superblock, inode table, ...)
//   0x10000 + outer size   the CNT, then the SI
//
// The inner image is cut into blocks of at most 256 KiB, each file's from its own start up to the
// next file's start (mp_pkg_placed.span: the zeros between them are its blocks' too), then the zeros
// up to the metadata, then the metadata region. The blocks are encoded by up to `threads` threads at
// once and written in order; the stored image's 64 KiB blocks are digested (SHA3-256) and CRC'd as
// they are written. Held in memory: about 48 bytes per block, 36 bytes per stored 64 KiB, the plan,
// 2 x threads blocks in flight (256 KiB in and out each), 16 MiB of written blocks being digested,
// and one Kraken encoder per thread.
// At the end come the gap and metadata blocks, the layout map (it must pass mp_pkg_naps_check),
// the outer PFS's metadata, the FIH, the CNT and the SI; then the package is read back (D13).
//
// Every date in the images is 0 (D11): the files' mtime is not used; gen_mtime only dates the SI's
// members. The bytes do not depend on `threads`. No global state; OS calls through mp_platform.h.
//
// Lifetimes: the writer borrows, it does not copy. The files[] array given to mp_pkg_out_open, every
// path and every bytes buffer in it, the options struct's strings and buffers (content_id, passcode,
// game_scenario, game_chunk_dat) and the callbacks' contexts must stay valid and unchanged until
// mp_pkg_out_close: mp_pkg_out_finish and its read-back read them again. Only dst and the options
// struct itself (not what it points to) are copied.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/stream.rs and
// kraken_image.rs at 0341b87.
#ifndef MP_PKG_OUT_H
#define MP_PKG_OUT_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"
#include "mp_kraken_enc.h"

// A file of the game. module: the file starts with a SELF or ELF header (mp_pkg_in_file). bytes: the
// whole file (size bytes), or NULL for a file the caller streams. Every file whose mp_pkg_cnt_role is
// not MP_PKG_IMAGE must be given whole, sce_sys/param.json (the package's own, rewritten) among them.
// The writer asks mp_pkg_cnt_role where each goes: MP_PKG_IMAGE and MP_PKG_BOTH files are in the
// inner image, the others in the CNT only. mtime is not used (D11). path and bytes are borrowed until
// mp_pkg_out_close.
typedef struct {
    const char *path;
    uint64_t size;
    int64_t mtime;
    uint8_t module;
    const uint8_t *bytes;
} mp_pkg_file;

// content_id: the package's (36 characters); passcode: NULL or "" for MP_PKG_DEFAULT_PASSCODE.
// level: how the blocks are encoded; threads: how many threads encode them (0 is 1, at most 64), while
// the caller's thread hashes and writes them. gen_mtime: the game's newest date (the SI's ZIP times).
// chunks: PlayGo chunks (1-255, mp_pkg_playgo_chunks_for_game); game_scenario and game_chunk_dat: the
// game's own sce_sys/playgo-scenario.json and playgo-chunk.dat, for the languages (may be NULL).
// own_layout: 1 keeps the game's own PlayGo layout (chunks is mp_pkg_playgo_own's count, and files hold a holder for
// every chunk past 0); the holders are stored raw, each from a 64 KiB unit of its own, after the game's data.
// content_version: the BCD word of param.json's contentVersion (FIH 0x9C). The struct itself is
// copied by mp_pkg_out_open; what its pointers point to is borrowed until mp_pkg_out_close.
// step (may be NULL): while the image is written, the mount's bytes written so far out of the mount
// (mp_pkg_inner_mount); then, in mp_pkg_out_finish's read-back, the bytes read back so far out of
// all the files' (a new count from 0). cancelled (may be NULL): 1 stops the writing or the read-back
// (-1, "cancelled"). Both are called on the caller's thread only.
// before_read_back (may be NULL; for tests): called with dst complete and closed, before the read-back.
typedef struct {
    const char *content_id, *passcode;
    mp_kenc_level level;
    unsigned threads;
    int64_t gen_mtime;
    uint16_t chunks;
    uint8_t own_layout;
    const uint8_t *game_scenario, *game_chunk_dat;
    size_t scen_len, chunk_len;
    uint32_t content_version;
    void (*step)(void *ctx, uint64_t done, uint64_t total);
    void *step_ctx;
    int (*cancelled)(void *ctx);
    void *cancel_ctx;
    void (*before_read_back)(void *ctx, const char *dst);
    void *hook_ctx;
} mp_pkg_opts;

typedef struct mp_pkg_out mp_pkg_out;

// Plans the inner image (mp_pkg_inner_plan, every date 0) and creates dst (refused if it exists).
// dst is copied; files[0..n), their paths and bytes, and what o points to are borrowed until
// mp_pkg_out_close (see Lifetimes above), never copied. Refuses
// first, with *e, what would fail only after the stream: a content ID or passcode not of the CNT's
// form, a chunk count outside 1-255, an unknown level, no sce_sys/param.json, a file that must be
// given whole and is not, a CNT file given twice, a tree the inner image's plan refuses
// (mp_pkg_inner_plan), and a game whose layout map would be refused (its blocks are known before
// they are encoded: mp_pkg_naps_build is run on them stored raw). The files given whole that come first in
// the stream are encoded here. 0, or -1 with *out NULL; but a refusal that has a code leaves in *out the
// writer, stopped and its output deleted, for mp_pkg_out_code to say why and mp_pkg_out_close to free:
// "too_big" when the plan or the layout map refuses the game for anything but memory (the plan also
// refuses a tree without sce_sys/keystone or with names a package cannot hold, which the caller refuses
// first, as mp_pkg_pack does), "cancelled" when a cancel stops the files encoded here.
int mp_pkg_out_open(const char *dst, const mp_pkg_file *files, size_t n, const mp_pkg_opts *o, mp_pkg_out **out,
                    mp_err *e);

// The index into files of the next file to stream (the inner image's afid order), even an empty one
// (it takes mp_pkg_out_file_end alone), or (size_t)-1 when every streamed file is done (or w broke).
// Files given whole are taken from their bytes as the stream reaches them, without being asked.
size_t mp_pkg_out_next(const mp_pkg_out *w);
// Bytes of that file, in order (any lengths). More than its size is refused.
int mp_pkg_out_write(mp_pkg_out *w, const void *p, size_t len, mp_err *e);
// The end of that file: refused if shorter than planned. sha256 (may be NULL) gets the SHA-256 of
// its bytes. Then the files given whole up to the next streamed one are taken.
int mp_pkg_out_file_end(mp_pkg_out *w, uint8_t sha256[32], mp_err *e);

// Once mp_pkg_out_next gives (size_t)-1: the rest of the package (stream.rs write_package's order),
// synced to the disk (mp_wfile_sync) and closed, then the read-back (D13): dst is opened with
// mp_source_open_passcode and every file that went in must come back with its size and SHA-256 (the
// dates are 0 and not compared). Of the files the reader adds, only the generated PlayGo tables
// (sce_sys/playgo-chunk.dat, playgo-hash-table.dat, playgo-ficm.dat, playgo-scenario.json), equal to
// what was generated, and an empty sce_sys/icon0.png or icon0.dds when the game has none are allowed.
// A failure there, or a layout map that does not pass mp_pkg_naps_check, is -1 with mp_pkg_out_code
// "verify_failed". On any failure dst is deleted.
int mp_pkg_out_finish(mp_pkg_out *w, mp_err *e);

// Why it stopped: NULL, "too_big" (at mp_pkg_out_open), "verify_failed" or "cancelled".
const char *mp_pkg_out_code(const mp_pkg_out *w);
// The package's length once finished (0 before).
uint64_t mp_pkg_out_size(const mp_pkg_out *w);

// Stops the threads and frees w (NULL is fine); deletes dst unless mp_pkg_out_finish succeeded.
void mp_pkg_out_close(mp_pkg_out *w);

#endif
