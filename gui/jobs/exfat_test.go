// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/DeLFuS77/maxpack/gui/internal/par2"
)

// argAfter is what follows flag in the arguments, "" when flag is not there.
func argAfter(args []string, flag string) string {
	if at := slices.Index(args, flag); at >= 0 && at+1 < len(args) {
		return args[at+1]
	}
	return ""
}

// An .exfat is named by the template, made with pack --exfat and the options a .p5z gets, in their order, and needs
// the room its image takes beyond the game. It is warned of the runtime as a folder is, and never of a TITLE_ID.
func TestPlanCompressExfat(t *testing.T) {
	d := t.TempDir()
	it := item("Copper Vale", "PPSA01234", 1<<30)
	it.HasZstdRuntime = false
	p := PlanCompress([]Item{it}, Options{Mode: ModeExfat, Dest: d, Runtime: "R", Level: 19}, newFS())[0]
	if want := filepath.Join(d, "Copper Vale [PPSA01234].exfat"); p.Out != want || p.Tmp != p.Out+".maxpack-tmp" {
		t.Errorf("Out %q, Tmp %q", p.Out, p.Tmp)
	}
	if want := []string{"pack", it.Path, "-o", p.Tmp, "--exfat", "--level"}; len(p.Args) < 7 || !slices.Equal(p.Args[:6], want) || p.Args[6] != "19" {
		t.Errorf("args %v", p.Args)
	}
	if argAfter(p.Args, "--runtime") != "R" || !hasArg(p.Args, "--leave-out-leftovers") {
		t.Errorf("the runtime or the leftovers are missing: %v", p.Args)
	}
	for _, never := range []string{"--p5z", "--folder", "--max-file-size"} {
		if hasArg(p.Args, never) {
			t.Errorf("%s in %v", never, p.Args)
		}
	}
	if p.Need != 1141964800 || p.Block != "" || hasWarning(p, "needs_runtime") {
		t.Errorf("Need %d, Block %q, warnings %v", p.Need, p.Block, p.Warnings)
	}
	p = PlanCompress([]Item{it}, Options{Mode: ModeExfat, Dest: d, Runtime: ""}, newFS())[0]
	if !hasWarning(p, "needs_runtime") || hasArg(p.Args, "--runtime") {
		t.Errorf("without a runtime: warnings %v, args %v", p.Warnings, p.Args)
	}
	noID := it
	noID.TitleID = ""
	if p = PlanCompress([]Item{noID}, Options{Mode: ModeExfat, Dest: d, Runtime: "R"}, newFS())[0]; hasWarning(p, "no_title_id") {
		t.Errorf("without a TITLE_ID: warnings %v", p.Warnings)
	}
	// the options after the level are a .p5z's, in the same order
	packed := it
	packed.Packs, packed.AddDLC, packed.AddDLCSize = "zstd", []string{`D:\dlc\a.pkg`, `D:\dlc\b`}, 1<<30
	o := Options{Mode: ModeExfat, Dest: d, Runtime: "R", Level: 12, Threads: 4, KeepPacks: true}
	exfat := PlanCompress([]Item{packed}, o, newFS())[0]
	o.Mode = ModeP5z
	p5z := PlanCompress([]Item{packed}, o, newFS())[0]
	if !slices.Equal(exfat.Args[7:], p5z.Args[7:]) || !hasArg(exfat.Args, "--keep-packs") || argAfter(exfat.Args, "--threads") != "4" {
		t.Errorf("the options: %v, a .p5z's: %v", exfat.Args[7:], p5z.Args[7:])
	}
	// the DLC put inside it count, and its repair data comes on top
	if made := uint64(2 << 30); exfat.Need != made+exfatRoom(made) {
		t.Errorf("with 1 GiB of DLC: Need %d", exfat.Need)
	}
	o.Mode, o.Repair = ModeExfat, 5
	if base, p := 2<<30+exfatRoom(2<<30), PlanCompress([]Item{packed}, o, newFS())[0]; p.Need != base+par2.SetSize(base, 5) {
		t.Errorf("with repair data: Need %d, expected %d", p.Need, base+par2.SetSize(base, 5))
	}
}

// The room an image takes beyond its game: the free clusters (0.5 %, 64 MiB to 512 MiB), the FAT and the rest.
func TestExfatRoom(t *testing.T) {
	for made, want := range map[uint64]uint64{1 << 30: 68222976, 100 << 30: 544473088, 0: 68157440} {
		if got := exfatRoom(made); got != want {
			t.Errorf("exfatRoom(%d) = %d, expected %d", made, got, want)
		}
	}
}

// An .exfat's name has at most 63 bytes before .exfat, which the engine refuses more of: by every template, a long
// title, of Latin letters or not, is cut at a whole character, and the TITLE_ID stays.
func TestExfatNameStem63(t *testing.T) {
	titles := []string{strings.Repeat("銅", 30), strings.Repeat("g", 70)}
	for _, template := range Templates {
		for _, title := range titles {
			it := item(title, "PPSA01234", 1)
			it.Version, it.ContentID = "01.000.000", "EP0001-PPSA01234_00-COPPERVALE000000"
			name := ExfatNameAs(it, template)
			stem := strings.TrimSuffix(name, ".exfat")
			if stem == name || len(stem) < 1 || len(stem) > ExfatStemMax || !utf8.ValidString(stem) || !strings.Contains(stem, "[PPSA01234]") {
				t.Errorf("%q by %q: %q (%d bytes)", title[:3], template, name, len(stem))
			}
		}
	}
}

// An .exfat on FAT32 whose image (the game and exfatRoom) would pass 4 GiB less one byte is blocked as a .p5z is,
// with its own codes; going on anyway adds nothing, as the engine takes no --max-file-size with --exfat. The repair
// data, a file of its own, does not count.
func TestPlanCompressExfatFat32(t *testing.T) {
	dest := t.TempDir()
	f := fakeFS{free: 1000 * gib, typ: "FAT32"}
	big := item("Copper Vale", "PPSA01234", 5*gib)
	p := PlanCompress([]Item{big}, Options{Mode: ModeExfat, Dest: dest}, f)[0]
	if p.Block != "fat32_too_big_exfat" || !hasWarning(p, "fat32_exfat") || hasWarning(p, "fat32") {
		t.Errorf("without going on: warnings %v, Block %q", p.Warnings, p.Block)
	}
	p = PlanCompress([]Item{big}, Options{Mode: ModeExfat, Dest: dest, ContinueFat32: true}, f)[0]
	if p.Block != "" || !hasWarning(p, "fat32_exfat") || hasArg(p.Args, "--max-file-size") {
		t.Errorf("going on: warnings %v, Block %q, args %v", p.Warnings, p.Block, p.Args)
	}
	small := item("Copper Vale", "PPSA01234", 3*gib)
	p = PlanCompress([]Item{small}, Options{Mode: ModeExfat, Dest: dest}, f)[0]
	if len(p.Warnings) != 0 || p.Block != "" {
		t.Errorf("3 GiB: warnings %v, Block %q", p.Warnings, p.Block)
	}
	// just under 4 GiB: the data fits, the image does not; a .p5z of it is not warned
	under := item("Copper Vale", "PPSA01234", 4*gib-32*mib)
	p = PlanCompress([]Item{under}, Options{Mode: ModeExfat, Dest: dest}, f)[0]
	if p.Block != "fat32_too_big_exfat" || !hasWarning(p, "fat32_exfat") {
		t.Errorf("4 GiB less 32 MiB: warnings %v, Block %q", p.Warnings, p.Block)
	}
	if p = PlanCompress([]Item{under}, Options{Mode: ModeP5z, Dest: dest}, f)[0]; len(p.Warnings) != 0 || p.Block != "" {
		t.Errorf("a .p5z of 4 GiB less 32 MiB: warnings %v, Block %q", p.Warnings, p.Block)
	}
	// an image that fits, whose repair data would take it past 4 GiB with it
	fits := item("Copper Vale", "PPSA01234", 3800*mib)
	p = PlanCompress([]Item{fits}, Options{Mode: ModeExfat, Dest: dest, Repair: 10}, f)[0]
	if p.Need <= fat32Max || len(p.Warnings) != 0 || p.Block != "" {
		t.Errorf("3800 MiB with repair data: Need %d, warnings %v, Block %q", p.Need, p.Warnings, p.Block)
	}
}

// What info --json says of an .exfat: whether MaxPack made it, and how many files of the dump it does not keep.
func TestFromInfoMaxpackImage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Copper Vale [PPSA01234].exfat")
	it := FromInfo(p, map[string]any{"kind": "exfat", "maxpack_image": true, "not_stored": float64(2)})
	if !it.MaxpackImage || it.NotStored != 2 {
		t.Errorf("%+v", it)
	}
	if it = FromInfo(p, map[string]any{"kind": "exfat"}); it.MaxpackImage || it.NotStored != 0 {
		t.Errorf("another tool's: %+v", it)
	}
}

// Rename keeps an .exfat within 63 bytes before .exfat.
func TestRenameExfatStem(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "x.exfat"), []byte("image"), 0o644)
	it := Item{Kind: "exfat", Path: d + "/x.exfat", Name: strings.Repeat("g", 100), TitleID: "PPSA01234"}
	p := PlanRename([]Item{it}, DefaultTemplate)[0]
	stem := strings.TrimSuffix(filepath.Base(p.To), ".exfat")
	if p.Block != "" || !strings.HasSuffix(p.To, ".exfat") || len(stem) > ExfatStemMax || !strings.Contains(stem, "[PPSA01234]") {
		t.Errorf("%+v (%d bytes)", p, len(stem))
	}
}

// An .exfat is told by its extension, in any case.
func TestIsExfatName(t *testing.T) {
	for name, want := range map[string]bool{"Copper Vale [PPSA01234].exfat": true, `E:\a.EXFAT`: true, "a.exfat.maxpack-tmp": false,
		"a.p5z": false, "exfat": false} {
		if IsExfatName(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
