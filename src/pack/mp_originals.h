// SPDX-License-Identifier: GPL-3.0-or-later
// The original files of a game, from any source that gives them whole: a .p5z (its manifest's files), a MaxPack
// image whose maxpack.sums lists no replaced original (checked against it first, then each file as it is copied), or
// anything else mp_import_open reads (a dump, another tool's image or package, a game packed by another tool, read
// from its packs). What pack --ffpfsc (mp_ffpfsc_pack.c) and pack --pkg (mp_pkg_pack.c) share; and the progress bar
// of a phase whose progress comes as done of total. The PC's only (mp_cancel_check, mp_progress).
#ifndef MP_ORIGINALS_H
#define MP_ORIGINALS_H

#include <stddef.h>
#include <stdint.h>

#include "mp_complete.h"
#include "mp_err.h"
#include "mp_p5z.h"
#include "mp_pack.h"
#include "mp_parallel.h"
#include "mp_source.h"
#include "mp_sums.h"

// One original file: where it is in the source (i), its path (the source's, valid while it is open), and its date;
// and the record of maxpack.sums it must match (a MaxPack image's), or NULL.
typedef struct {
    size_t i;
    const char *path;
    int64_t mtime;
    const mp_manifest_entry *want;
} mp_original;

// A phase whose progress comes as done of total (a quick verify's, a package's), through mp_progress: on stderr
// when print, and to the hook (--progress json). Set phase and print, the rest 0.
typedef struct {
    const char *phase;
    int print, on;
    uint64_t done;
    mp_progress p;
} mp_originals_bar;

// The step callback (ctx an mp_originals_bar): starts the bar at its first call, then adds what done grew by (a done
// that goes back is not counted).
void mp_originals_bar_step(void *ctx, uint64_t done, uint64_t total);
// Its end: "<phase>: 100.0 %" said when it ran to its end (whole) and prints; a bar that never started says nothing.
void mp_originals_bar_end(mp_originals_bar *b, int whole);
// Asked before each piece a verify (or a package) reads or writes: while paused it waits there; 1 once cancelled.
int mp_originals_cancelled(void *ctx);
// "the source image does not match its maxpack.sums: <path>: verify it" in e. -1.
int mp_originals_mismatch(const char *path, mp_err *e);

// The source of the original files of src: *p5z (closed after *s) for a .p5z; sums filled for a MaxPack image
// (*maxpack 1), checked first ("Checking the source image" on stderr when progress): its maxpack.sums must list no
// replaced original (else *code "not_whole") but those left_out_anyway (may be NULL) names, files the output leaves out
// anyway (pack --pkg: mp_pkg_image_left_out; mp_originals_gather skips them too), and the image must match it (else
// "bad_input"); any other source through mp_import_open (its codes kept). 0, or -1 with e and *code set (NULL for a
// cancel).
int mp_originals_open(const char *src, int progress, mp_p5z **p5z, mp_source **s, mp_sums *sums, int *maxpack,
                      const char *(*left_out_anyway)(const char *path), const char **code, mp_err *e);

// The originals of s: it[0..*n) (it holds mp_source_count(s) entries) in the source's order, without the leftovers
// when they are proven not the game's and leave_out; for a MaxPack image (maxpack), the originals its maxpack.sums
// lists, each found in s with its size and given its record. One the image does not give (mp_import_open leaves a
// packed image's fakelib/libSceAmpr.sprx out, its dump's own runtime among them) is refused ("the source image does
// not keep <path>, a file of its original dump, whole"), unless left_out_anyway (may be NULL) names it: a file the
// output leaves out anyway (pack --pkg: mp_pkg_image_left_out), which is then not in it[]. One of another size does not
// match maxpack.sums (mp_originals_mismatch). *skipped (may be NULL) the originals it went through and did not put in
// it[]: those left_out_anyway names and the leftovers left out, files of the source the output does not carry.
// *checked the completeness of s (counts only). 0, or -1 with e set (*code "bad_input" for an image that lacks one or
// does not match).
int mp_originals_gather(mp_source *s, const mp_sums *sums, int maxpack, int leave_out,
                        const char *(*left_out_anyway)(const char *path), mp_original *it, size_t *n, size_t *skipped,
                        mp_complete *checked, const char **code, mp_err *e);

// The manifest's TITLE_ID, version and name from sce_sys/param.json among it[0..n) (ASCII case aside), when it reads.
void mp_originals_title(mp_source *s, const mp_original *it, size_t n, mp_pack_manifest *man);

#endif
