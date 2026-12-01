// SPDX-License-Identifier: GPL-3.0-or-later
// mp_ufs2geom <frags>...: prints the geometry mp_ufs2_geometry gives each size (in 64 KiB frags),
// as "frags N" and then one "key value" line per field, keys named as dumpfs names them, so that
// CI can compare it with what FreeBSD's newfs makes of the same size.
#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>

#include "mp_ufs2_fmt.h"

int main(int argc, char **argv) {
    if (argc < 2) {
        fprintf(stderr, "usage: mp_ufs2geom <frags>...\n");
        return 2;
    }
    for (int i = 1; i < argc; i++) {
        char *end = NULL;
        unsigned long long frags = strtoull(argv[i], &end, 10);
        if (!end || *end || frags == 0) {
            fprintf(stderr, "error: not a frag count: %s\n", argv[i]);
            return 2;
        }
        mp_ufs2_geom g;
        mp_ufs2_geometry((uint64_t)frags, &g);
        printf("frags %llu\n", frags);
        printf("fpg %" PRIu32 "\n", g.fpg);
        printf("ipg %" PRIu32 "\n", g.ipg);
        printf("ncg %" PRIu32 "\n", g.ncg);
        printf("size %" PRIu64 "\n", g.size);
        printf("sblkno %" PRIu32 "\n", g.sblkno);
        printf("cblkno %" PRIu32 "\n", g.cblkno);
        printf("iblkno %" PRIu32 "\n", g.iblkno);
        printf("dblkno %" PRIu32 "\n", g.dblkno);
        printf("cgsize %" PRIu32 "\n", g.cgsize);
        printf("maxcontig %" PRIu32 "\n", g.maxcontig);
        printf("contigsumsize %" PRIu32 "\n", g.contigsumsize);
        printf("maxbpg %" PRIu32 "\n", g.maxbpg);
        printf("avgfilesize %" PRIu32 "\n", g.avgfilesize);
        printf("avgfpdir %" PRIu32 "\n", g.avgfpdir);
    }
    return 0;
}
