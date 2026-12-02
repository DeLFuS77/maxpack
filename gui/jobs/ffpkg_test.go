// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// useFfpkg says, for this test only, whether the engine writes .ffpkg.
func useFfpkg(t *testing.T, on bool) {
	t.Helper()
	before := CanFfpkg()
	SetFfpkg(on)
	t.Cleanup(func() { SetFfpkg(before) })
}

// ffpkgItem is a .ffpkg (a UFS2 image) in a TempDir of its own, named name: one MaxPack made (maxpack) or another
// tool's.
func ffpkgItem(t *testing.T, name string, maxpack bool) Item {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("a UFS2 image of a game"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Item{Path: path, Kind: "ufs2", Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 10, MaxpackImage: maxpack}
}

// A .ffpkg's name has at most 63 bytes before .ffpkg, as an .exfat's: the title gives way first and the TITLE_ID
// stays. A conversion keeps its source's stem when it fits, else takes the template's.
func TestFfpkgNameStem63(t *testing.T) {
	it := item(strings.Repeat("c", 100), "PPSA01234", 1)
	name := FfpkgNameAs(it, DefaultTemplate)
	stem := strings.TrimSuffix(name, ".ffpkg")
	if stem == name || len(stem) < 1 || len(stem) > ExfatStemMax || !utf8.ValidString(stem) || !strings.HasSuffix(stem, "[PPSA01234]") {
		t.Errorf("a title of 100 bytes: %q (%d bytes)", name, len(stem))
	}
	p5z := Item{Path: filepath.Join("x", "Copper Vale.p5z"), Kind: "p5z", Name: "Copper Vale", TitleID: "PPSA01234"}
	if got := convertName(p5z, DefaultTemplate, ".ffpkg"); got != "Copper Vale.ffpkg" {
		t.Errorf("a .p5z to .ffpkg: %q", got)
	}
	if got := convertName(p5z, DefaultTemplate, ".exfat"); got != "Copper Vale.exfat" {
		t.Errorf("a .p5z to .exfat: %q", got)
	}
	p5z.Path = filepath.Join("x", strings.Repeat("g", 70)+".p5z")
	if got := convertName(p5z, DefaultTemplate, ".ffpkg"); got != FfpkgNameAs(p5z, DefaultTemplate) {
		t.Errorf("a stem of 70 bytes: %q", got)
	}
	for name, want := range map[string]bool{"A.FFPKG": true, "a.ffpkg": true, "a.ffpkg.tmp": false, "a.exfat": false, "ffpkg": false} {
		if IsFfpkgName(name) != want {
			t.Errorf("IsFfpkgName(%q) is %v", name, !want)
		}
	}
}

// On FAT32 a game To .ffpkg whose image (the game and exfatRoom) would pass 4 GiB less one byte is blocked with the
// .ffpkg's codes; going on anyway adds no --max-file-size. A game To .exfat keeps the .exfat's codes.
func TestPlanCompressFfpkgFat32(t *testing.T) {
	useFfpkg(t, true)
	f := fakeFS{free: 1000 * gib, typ: "FAT32"}
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19}
	big := item("Copper Vale", "PPSA01234", 5*gib)
	p := PlanTo([]Item{withTo(big, ToFfpkg)}, o, f)[0]
	if p.Mode != ModeFfpkg || p.Block != "fat32_too_big_ffpkg" || !hasWarning(p, "fat32_ffpkg") || hasWarning(p, "fat32_exfat") || hasWarning(p, "fat32") {
		t.Errorf("5 GiB: mode %q, warnings %v, Block %q", p.Mode, p.Warnings, p.Block)
	}
	going := o
	going.ContinueFat32 = true
	p = PlanTo([]Item{withTo(big, ToFfpkg)}, going, f)[0]
	if p.Block != "" || !hasWarning(p, "fat32_ffpkg") || hasArg(p.Args, "--max-file-size") {
		t.Errorf("going on: warnings %v, Block %q, args %v", p.Warnings, p.Block, p.Args)
	}
	// 3.9 GiB of game fit in a file, its image does not
	under := item("Copper Vale", "PPSA01234", 39*gib/10)
	under.Files = 1000
	if under.OriginalSize > fat32Max || under.OriginalSize+exfatRoom(under.OriginalSize, under.Files) <= fat32Max {
		t.Fatalf("the game is not the case: %d", under.OriginalSize+exfatRoom(under.OriginalSize, under.Files))
	}
	if p = PlanTo([]Item{withTo(under, ToFfpkg)}, o, f)[0]; p.Block != "fat32_too_big_ffpkg" || !hasWarning(p, "fat32_ffpkg") {
		t.Errorf("3.9 GiB: warnings %v, Block %q", p.Warnings, p.Block)
	}
	if p = PlanTo([]Item{withTo(big, ToExfat)}, o, f)[0]; p.Block != "fat32_too_big_exfat" || !hasWarning(p, "fat32_exfat") || hasWarning(p, "fat32_ffpkg") {
		t.Errorf("5 GiB To .exfat: warnings %v, Block %q", p.Warnings, p.Block)
	}
	// a .p5z converted to a .ffpkg is an image too
	p5z := p5zItem(t, "Copper Vale [PPSA01234].p5z", 5<<30)
	if p = PlanTo([]Item{withTo(p5z, ToFfpkg)}, o, f)[0]; p.Mode != ModeConvertFfpkg || p.Block != "fat32_too_big_ffpkg" || !hasWarning(p, "fat32_ffpkg") {
		t.Errorf("a .p5z of 5 GiB To .ffpkg: mode %q, warnings %v, Block %q", p.Mode, p.Warnings, p.Block)
	}
}
