// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// usePfs says, for this test only, whether the engine writes .ffpfs and .ffpfsc, each on its own.
func usePfs(t *testing.T, ffpfs, ffpfsc bool) {
	t.Helper()
	before, beforeC := CanFfpfs(), CanFfpfsc()
	SetFfpfs(ffpfs)
	SetFfpfsc(ffpfsc)
	t.Cleanup(func() { SetFfpfs(before); SetFfpfsc(beforeC) })
}

// useImages says, for this test only, that the engine writes every image: .ffpkg, .ffpfs and .ffpfsc.
func useImages(t *testing.T) {
	t.Helper()
	useFfpkg(t, true)
	usePfs(t, true, true)
}

// pfsItem is a PFS image (kind "pfs", an .ffpfs) or a PFS container (kind "pfsc", an .ffpfsc, inner the image it
// holds) in a TempDir of its own, named name: one MaxPack made (maxpack) or another tool's.
func pfsItem(t *testing.T, name, kind, inner string, maxpack bool) Item {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("a PFS image of a game"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Item{Path: path, Kind: kind, Inner: inner, Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 10, MaxpackImage: maxpack}
}

// A game To .ffpfsc takes no DLC (Ruling 11): its plan has none and no --dlc, and says so; the DLC row that would have
// gone inside it is blocked with the same code. To .ffpfs it takes them as To .exfat does.
func TestPlanFfpfscDLC(t *testing.T) {
	useImages(t)
	s := newSources(t)
	dlc := s.dlc
	dlc.Path = filepath.Join(t.TempDir(), "Copper Vale Extra")
	game := s.dump
	game.AddDLC, game.AddDLCSize = []string{dlc.Path}, 5*gib
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19, Threads: 4}

	plans := PlanTo([]Item{withTo(game, ToFfpfsc), dlc}, o, newFS())
	if p := plans[0]; p.Mode != ModeFfpfsc || p.Block != "" || hasArg(p.Args, "--dlc") || !hasWarning(p, "dlc_not_in_ffpfsc") ||
		len(p.Item.AddDLC) != 0 || p.Item.AddDLCSize != 0 || p.Need != pfscRoom(game) {
		t.Errorf("the game To .ffpfsc: %+v", p)
	}
	if p := plans[1]; p.Block != "dlc_not_in_ffpfsc" || p.Args != nil || p.Mode != "" {
		t.Errorf("its DLC: %+v", p)
	}
	// a game To .ffpfsc with no DLC is warned of nothing
	if p := PlanTo([]Item{withTo(s.dump, ToFfpfsc)}, o, newFS())[0]; hasWarning(p, "dlc_not_in_ffpfsc") {
		t.Errorf("no DLC: %+v", p)
	}

	pfs := PlanTo([]Item{withTo(game, ToFfpfs), dlc}, o, newFS())
	ex := PlanTo([]Item{withTo(game, ToExfat), dlc}, o, newFS())
	if p, e := pfs[0], ex[0]; p.Mode != ModeFfpfs || len(p.Args) < 5 || len(e.Args) < 5 || !slices.Equal(p.Args[5:], e.Args[5:]) ||
		argAfter(p.Args, "--dlc") != dlc.Path || p.Need != e.Need || hasWarning(p, "dlc_not_in_ffpfsc") || len(p.Item.AddDLC) != 1 {
		t.Errorf("the game To .ffpfs: %+v, To .exfat: %+v", p, e)
	}
	if pfs[1].Block != ex[1].Block || pfs[1].Block != "no_destination" {
		t.Errorf("its DLC To .ffpfs: %q, To .exfat: %q", pfs[1].Block, ex[1].Block)
	}
}

// An .ffpfs's and an .ffpfsc's names have at most 63 bytes before the extension, the title giving way first; a
// conversion keeps its source's stem.
func TestPfsNames(t *testing.T) {
	it := item(strings.Repeat("c", 100), "PPSA01234", 1)
	for ext, name := range map[string]string{".ffpfs": FfpfsNameAs(it, DefaultTemplate), ".ffpfsc": FfpfscNameAs(it, DefaultTemplate)} {
		stem := strings.TrimSuffix(name, ext)
		if stem == name || len(stem) < 1 || len(stem) > ExfatStemMax || !utf8.ValidString(stem) || !strings.HasSuffix(stem, "[PPSA01234]") {
			t.Errorf("a title of 100 bytes, %s: %q (%d bytes)", ext, name, len(stem))
		}
	}
	p5z := Item{Path: filepath.Join("x", "Copper Vale.p5z"), Kind: "p5z", Name: "Copper Vale", TitleID: "PPSA01234"}
	if got := convertName(p5z, DefaultTemplate, ".ffpfs"); got != "Copper Vale.ffpfs" {
		t.Errorf("a .p5z to .ffpfs: %q", got)
	}
	p5z.Path = filepath.Join("x", strings.Repeat("g", 70)+".p5z")
	if got := convertName(p5z, DefaultTemplate, ".ffpfs"); got != FfpfsNameAs(p5z, DefaultTemplate) {
		t.Errorf("a stem of 70 bytes: %q", got)
	}
	for name, want := range map[string]bool{"A.FFPFS": true, "a.ffpfs": true, "a.ffpfsc": false, "a.ffpfs.tmp": false, "ffpfs": false} {
		if IsFfpfsName(name) != want {
			t.Errorf("IsFfpfsName(%q) is %v", name, !want)
		}
	}
	for name, want := range map[string]bool{"A.FFPFSC": true, "a.ffpfsc": true, "a.ffpfs": false, "a.ffpkg": false} {
		if IsFfpfscName(name) != want {
			t.Errorf("IsFfpfscName(%q) is %v", name, !want)
		}
	}
}

// On FAT32 a game To .ffpfs or To .ffpfsc whose image may pass 4 GiB less one byte is blocked with the PFS codes;
// going on anyway warns of it and adds no --max-file-size. A game To .ffpkg keeps the .ffpkg's codes.
func TestPlanCompressPfsFat32(t *testing.T) {
	useImages(t)
	f := fakeFS{free: 1000 * gib, typ: "FAT32"}
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19}
	big := item("Copper Vale", "PPSA01234", 5*gib)
	going := o
	going.ContinueFat32 = true
	for _, to := range []string{ToFfpfs, ToFfpfsc} {
		p := PlanTo([]Item{withTo(big, to)}, o, f)[0]
		if p.Block != "fat32_too_big_pfs" || !hasWarning(p, "fat32_pfs") || hasWarning(p, "fat32_exfat") || hasWarning(p, "fat32") {
			t.Errorf("5 GiB To %s: mode %q, warnings %v, Block %q", to, p.Mode, p.Warnings, p.Block)
		}
		p = PlanTo([]Item{withTo(big, to)}, going, f)[0]
		if p.Block != "" || !hasWarning(p, "fat32_pfs") || hasArg(p.Args, "--max-file-size") {
			t.Errorf("going on To %s: warnings %v, Block %q, args %v", to, p.Warnings, p.Block, p.Args)
		}
	}
	if p := PlanTo([]Item{withTo(big, ToFfpkg)}, o, f)[0]; p.Block != "fat32_too_big_ffpkg" || !hasWarning(p, "fat32_ffpkg") || hasWarning(p, "fat32_pfs") {
		t.Errorf("5 GiB To .ffpkg: warnings %v, Block %q", p.Warnings, p.Block)
	}
	// a .p5z converted to an .ffpfs is an image too
	p5z := p5zItem(t, "Copper Vale [PPSA01234].p5z", 5<<30)
	if p := PlanTo([]Item{withTo(p5z, ToFfpfs)}, o, f)[0]; p.Mode != ModeConvertFfpfs || p.Block != "fat32_too_big_pfs" || !hasWarning(p, "fat32_pfs") {
		t.Errorf("a .p5z of 5 GiB To .ffpfs: mode %q, warnings %v, Block %q", p.Mode, p.Warnings, p.Block)
	}
	// a small game fits
	if p := PlanTo([]Item{withTo(item("Copper Vale", "PPSA01234", gib), ToFfpfsc)}, o, f)[0]; p.Block != "" || len(p.Warnings) != 0 {
		t.Errorf("1 GiB To .ffpfsc: warnings %v, Block %q", p.Warnings, p.Block)
	}
}

// The room of an .ffpfsc is an upper bound of what it can take: the game stored as it is, its files' slack and
// entries, its blocks' table and the inner image's own (F14).
func TestPfscRoom(t *testing.T) {
	it := item("Copper Vale", "PPSA01234", 8*gib)
	it.Files = 1000
	if got, want := pfscRoom(it), 8*gib+1000*128*1024+8*gib/8192+mib; got != want {
		t.Errorf("pfscRoom %d, want %d", got, want)
	}
	// a game packed already is stored unpacked
	it.UnpackedSize = 9 * gib
	if got, want := pfscRoom(it), 9*gib+1000*128*1024+9*gib/8192+mib; got != want {
		t.Errorf("packed already: pfscRoom %d, want %d", got, want)
	}
}
