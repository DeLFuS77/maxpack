// SPDX-License-Identifier: GPL-3.0-or-later
// The install manifest of a PS5 package (common/etc/pfsimage.xml, a member of the SI). The console
// reads it: ps5upload measured that a package without it is refused at GetRawContentInfo with an
// empty title ID (0x80120004). The element set, attribute names, order and number formats are the
// ones ps5upload measured on scene packages that install, filled with this package's own geometry:
// its config and param.json fields, the CNT's digests and entries, the mount image, the PlayGo chunk
// map, the outer PFS's five inodes and the inner image's tree.
//
// The seed is MP_PKG_MARKER (PPRPLAIN-NOAUTH!), the plaintext build's seed, in both places the
// manifest carries it: <pfs-image-seed> and the outer sblock's <seed>.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/pfsimage.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#ifndef MP_PKG_PFSIMAGE_H
#define MP_PKG_PFSIMAGE_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"
#include "mp_pkg_cnt.h"
#include "mp_pkg_inner.h"
#include "mp_pkg_outer.h"
#include "mp_pkg_playgo.h"

// pfsimage.rs ManifestParams. content_type: the CNT's (0x21 an add-on, else a game or an app);
// param_json: the packaged param.json (titleName, masterVersion and requiredSystemSoftwareVersion are
// repeated); content_version: the BCD word (FIH 0x9C); cnt_offset: the container's offset; si_offset:
// the SI's (the end of what the CRC table covers); outer_size: the outer PFS's length; inner_size:
// the inner image's mount size; game_digest: SHA3-256 of the outer plaintext superblock; icv: the
// superblock's ICV (its bytes at 0x380); naps_len: naps_pkg_layout.dat's length.
typedef struct {
    const mp_pkg_cnt_facts *facts;
    const char *content_id;
    uint32_t content_type;
    const uint8_t *param_json;
    size_t param_len;
    uint32_t content_version;
    uint64_t cnt_offset, si_offset, outer_size, inner_size;
    uint8_t game_digest[32], icv[32];
    const mp_pkg_playgo *playgo;
    const mp_pkg_outer *outer;
    uint64_t naps_len;
    const mp_pkg_inner *inner;
} mp_pkg_pfsimage_in;

// The document (pfsimage.rs build), malloc'd in *xml (*len bytes, no NUL counted). Refuses, with *e,
// a missing input. 0, or -1 with *xml NULL.
int mp_pkg_pfsimage_build(const mp_pkg_pfsimage_in *in, uint8_t **xml, size_t *len, mp_err *e);

#endif
