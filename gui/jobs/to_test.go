// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
)

// toSources are a game of each kind Convert takes, each in a TempDir of its own: a dump folder, a package, a .p5z,
// an .exfat MaxPack made, an .exfat of another tool, a .ffpkg MaxPack made, a .ffpkg of another tool, an .ffpfs and
// an .ffpfsc MaxPack made, an .ffpfs and an .ffpfsc (an exFAT inside) of another tool, an .exfat MaxPack made whose
// dump is not whole, a DLC and a game packed in a way Compress does not take.
type toSources struct {
	dump, pkg, p5z, mine, other, mineF, otherF, mineS, mineC, otherS, otherC, mineHalf, dlc, old Item
}

func newSources(t *testing.T) toSources {
	t.Helper()
	dump := item("Copper Vale", "PPSA01234", 8)
	dump.Path = filepath.Join(t.TempDir(), "Copper Vale")
	os.MkdirAll(filepath.Join(dump.Path, "sce_sys"), 0o755)
	os.WriteFile(filepath.Join(dump.Path, "eboot.bin"), []byte("the game"), 0o644)
	pkg := Item{Path: filepath.Join(t.TempDir(), "Copper Vale [PPSA01234].pkg"), Kind: "fpkg", Name: "Copper Vale", TitleID: "PPSA01234",
		OriginalSize: 10, HasZstdRuntime: true}
	os.WriteFile(pkg.Path, []byte("a package"), 0o644)
	dlc := item("Copper Vale Extra", "PPSA01234", 5)
	dlc.Content = "dlc"
	old := item("Copper Vale", "PPSA01234", 9)
	old.Packed = true
	mineHalf := exfatItem(t, "Copper Vale [PPSA01234].exfat", true)
	mineHalf.NotStored = 2
	return toSources{
		dump: dump, pkg: pkg,
		p5z:      p5zItem(t, "Copper Vale [PPSA01234].p5z", 4096),
		mine:     exfatItem(t, "Copper Vale [PPSA01234].exfat", true),
		other:    exfatItem(t, "foreign Copper Vale.exfat", false),
		mineF:    ffpkgItem(t, "Copper Vale [PPSA01234].ffpkg", true),
		otherF:   ffpkgItem(t, "foreign.ffpkg", false),
		mineS:    pfsItem(t, "Copper Vale [PPSA01234].ffpfs", "pfs", "", true),
		mineC:    pfsItem(t, "Copper Vale [PPSA01234].ffpfsc", "pfsc", "pfs", true),
		otherS:   pfsItem(t, "foreign.ffpfs", "pfs", "", false),
		otherC:   pfsItem(t, "foreign.ffpfsc", "pfsc", "exfat", false),
		mineHalf: mineHalf,
		dlc:      dlc, old: old,
	}
}

func withTo(it Item, to string) Item {
	it.To = to
	return it
}

// What each game can become, in the order they are offered (Ruling 1): an image MaxPack made is no image of its own
// format to make; a .p5z is no .p5z to make; an image of another tool, no image of its own format (but an .exfat,
// which Compress takes as it is) and never its original dump; a DLC and a game packed in a way Compress does not take,
// nothing.
func TestDestinations(t *testing.T) {
	useImages(t)
	s := newSources(t)
	pack := []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFfpfsc, ToFolder}
	misnamed := pfsItem(t, "Copper Vale [PPSA01234].exfat", "pfs", "", true)
	for name, c := range map[string]struct {
		it   Item
		want []string
	}{
		"dump": {s.dump, pack}, "pkg": {s.pkg, pack}, "other": {s.other, pack},
		"otherF":   {s.otherF, []string{ToExfat, ToP5z, ToFfpfs, ToFfpfsc, ToFolder}},
		"otherS":   {s.otherS, []string{ToExfat, ToP5z, ToFfpkg, ToFfpfsc, ToFolder}},
		"otherC":   {s.otherC, []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFolder}},
		"mine":     {s.mine, []string{ToP5z, ToFfpkg, ToFfpfs, ToFfpfsc, ToFolder, ToOriginal}},
		"mineF":    {s.mineF, []string{ToExfat, ToP5z, ToFfpfs, ToFfpfsc, ToFolder, ToOriginal}},
		"mineS":    {s.mineS, []string{ToExfat, ToP5z, ToFfpkg, ToFfpfsc, ToFolder, ToOriginal}},
		"mineC":    {s.mineC, []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFolder, ToOriginal}},
		"p5z":      {s.p5z, []string{ToExfat, ToFfpkg, ToFfpfs, ToFfpfsc, ToFolder, ToOriginal}},
		"misnamed": {misnamed, []string{ToP5z, ToFolder, ToOriginal}},
		"dlc":      {s.dlc, nil}, "old": {s.old, nil},
	} {
		if got := Destinations(c.it); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// With an engine that writes no .ffpfs, it is offered to none, and an .ffpfs MaxPack made is an image of another tool;
// with one that writes no .ffpfsc, it is offered to none (Ruling 1). Convert all to either gives the first destination.
func TestDestinationsWithoutPfs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	all := []Item{s.dump, s.pkg, s.p5z, s.mine, s.other, s.mineF, s.otherF, s.mineS, s.mineC, s.otherS, s.otherC, s.mineHalf}
	SetFfpfs(false)
	for _, it := range all {
		if slices.Contains(Destinations(it), ToFfpfs) {
			t.Errorf("without .ffpfs, %s: %v", it.Path, Destinations(it))
		}
		if mode, block := PairMode(it, ToFfpfs); mode != "" || block != "no_destination" {
			t.Errorf("without .ffpfs, %s to .ffpfs: (%q, %q)", it.Path, mode, block)
		}
	}
	if got, want := Destinations(s.mineS), []string{ToExfat, ToP5z, ToFfpkg, ToFfpfsc, ToFolder}; !slices.Equal(got, want) {
		t.Errorf("without .ffpfs, an .ffpfs MaxPack made: %v, want %v", got, want)
	}
	if mode, block := PairMode(s.mineS, ToOriginal); mode != "" || block != "not_maxpack" {
		t.Errorf("without .ffpfs, an .ffpfs to its original: (%q, %q)", mode, block)
	}
	if got := DefaultTo(s.dump, ToFfpfs); got != ToExfat {
		t.Errorf("without .ffpfs, a dump, all .ffpfs: %q", got)
	}
	SetFfpfs(true)
	SetFfpfsc(false)
	for _, it := range all {
		if slices.Contains(Destinations(it), ToFfpfsc) {
			t.Errorf("without .ffpfsc, %s: %v", it.Path, Destinations(it))
		}
	}
	if got, want := Destinations(s.mineC), []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFolder}; !slices.Equal(got, want) {
		t.Errorf("without .ffpfsc, an .ffpfsc MaxPack made: %v, want %v", got, want)
	}
	if got := DefaultTo(s.dump, ToFfpfsc); got != ToExfat {
		t.Errorf("without .ffpfsc, a dump, all .ffpfsc: %q", got)
	}
}

// An .ffpfsc is made only of a whole dump (Ruling 13): never of an image MaxPack made that does not keep every file
// of its dump, whose other destinations stay; a .p5z keeps every one.
func TestDestinationsWhole(t *testing.T) {
	useImages(t)
	s := newSources(t)
	if got, want := Destinations(s.mineHalf), []string{ToP5z, ToFfpkg, ToFfpfs, ToFolder, ToOriginal}; !slices.Equal(got, want) {
		t.Errorf("an .exfat not whole: %v, want %v", got, want)
	}
	if mode, block := PairMode(s.mineHalf, ToFfpfsc); mode != "" || block != "no_destination" {
		t.Errorf("an .exfat not whole to .ffpfsc: (%q, %q)", mode, block)
	}
	p5z := s.p5z
	p5z.NotStored = 2
	if !slices.Contains(Destinations(p5z), ToFfpfsc) {
		t.Errorf("a .p5z: %v", Destinations(p5z))
	}
}

// With an engine that does not write .ffpkg, every list is today's, and a .ffpkg, MaxPack's or not, is an image of
// another tool (Ruling 1): Convert all to .ffpkg gives each game its first destination.
func TestDestinationsWithoutFfpkg(t *testing.T) {
	useFfpkg(t, false)
	usePfs(t, false, false)
	s := newSources(t)
	pack := []string{ToExfat, ToP5z, ToFolder}
	for name, c := range map[string]struct {
		it   Item
		want []string
	}{
		"dump": {s.dump, pack}, "pkg": {s.pkg, pack}, "other": {s.other, pack}, "mineF": {s.mineF, pack}, "otherF": {s.otherF, pack},
		"mine": {s.mine, []string{ToP5z, ToFolder, ToOriginal}},
		"p5z":  {s.p5z, []string{ToExfat, ToFolder, ToOriginal}},
		"dlc":  {s.dlc, nil}, "old": {s.old, nil},
	} {
		if got := Destinations(c.it); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if mode, block := PairMode(c.it, ToFfpkg); mode != "" || block != "no_destination" {
			t.Errorf("%s to .ffpkg: (%q, %q)", name, mode, block)
		}
	}
	if got := DefaultTo(s.dump, ToFfpkg); got != ToExfat {
		t.Errorf("a dump, all .ffpkg: %q", got)
	}
	if mode, block := PairMode(s.mineF, ToOriginal); mode != "" || block != "not_maxpack" {
		t.Errorf("a .ffpkg to its original: (%q, %q)", mode, block)
	}
}

// Every source with every destination (Ruling 2): the mode of today's section, or why it cannot be.
func TestPairMode(t *testing.T) {
	useImages(t)
	s := newSources(t)
	// row is the pair of each To of ToOrder (exfat, p5z, ffpkg, ffpfs, ffpfsc, pkg, folder, original): its mode (a .pkg is no destination here: the engine does not write it), or no
	// (no_destination), or foreign (not_maxpack)
	type row [8]Mode
	const no, foreign = Mode(""), Mode("!")
	pack := row{ModeExfat, ModeP5z, ModeFfpkg, ModeFfpfs, ModeFfpfsc, no, ModeFolder, no}
	for name, c := range map[string]struct {
		it   Item
		want row
	}{
		"dump": {s.dump, pack}, "pkg": {s.pkg, pack},
		"other":  {s.other, row{ModeExfat, ModeP5z, ModeFfpkg, ModeFfpfs, ModeFfpfsc, no, ModeFolder, foreign}},
		"otherF": {s.otherF, row{ModeExfat, ModeP5z, no, ModeFfpfs, ModeFfpfsc, no, ModeFolder, foreign}},
		"otherS": {s.otherS, row{ModeExfat, ModeP5z, ModeFfpkg, no, ModeFfpfsc, no, ModeFolder, foreign}},
		"otherC": {s.otherC, row{ModeExfat, ModeP5z, ModeFfpkg, ModeFfpfs, no, no, ModeFolder, foreign}},
		"mine":   {s.mine, row{no, ModeP5z, ModeConvertFfpkg, ModeConvertFfpfs, ModeFfpfsc, no, ModeFolder, ModeOriginal}},
		"mineF":  {s.mineF, row{ModeConvert, ModeP5z, no, ModeConvertFfpfs, ModeFfpfsc, no, ModeFolder, ModeOriginal}},
		"mineS":  {s.mineS, row{ModeConvert, ModeP5z, ModeConvertFfpkg, no, ModeFfpfsc, no, ModeFolder, ModeOriginal}},
		// an .ffpfsc is compressed again from its game's files, never copied (D13)
		"mineC": {s.mineC, row{ModeExfat, ModeP5z, ModeFfpkg, ModeFfpfs, no, no, ModeFolder, ModeOriginal}},
		"p5z":   {s.p5z, row{ModeConvert, no, ModeConvertFfpkg, ModeConvertFfpfs, ModeFfpfsc, no, ModeConsole, ModeOriginal}},
		"dlc":   {s.dlc, row{}}, "old": {s.old, row{}},
	} {
		for n, to := range ToOrder {
			wantMode, wantBlock := c.want[n], ""
			switch wantMode {
			case no:
				wantBlock = "no_destination"
			case foreign:
				wantMode, wantBlock = "", "not_maxpack"
			}
			if mode, block := PairMode(c.it, to); mode != wantMode || block != wantBlock {
				t.Errorf("%s to %s: (%q, %q), want (%q, %q)", name, to, mode, block, wantMode, wantBlock)
			}
		}
		if mode, block := PairMode(c.it, ""); mode != "" || block != "no_destination" {
			t.Errorf("%s to nothing: (%q, %q)", name, mode, block)
		}
	}
}

// Convert all to's value when the game has it, else its first destination, else nothing.
func TestDefaultTo(t *testing.T) {
	useImages(t)
	s := newSources(t)
	for _, c := range []struct {
		name string
		it   Item
		all  string
		want string
	}{
		{"dump", s.dump, ToOriginal, ToExfat}, {"p5z", s.p5z, ToP5z, ToExfat}, {"mine", s.mine, ToExfat, ToP5z},
		{"mine", s.mine, ToOriginal, ToOriginal}, {"dump", s.dump, ToFolder, ToFolder}, {"dlc", s.dlc, ToExfat, ""},
		{"dump", s.dump, ToFfpkg, ToFfpkg}, {"otherF", s.otherF, ToFfpkg, ToExfat}, {"mine", s.mine, ToExfat, ToP5z},
		{"dump", s.dump, ToFfpfs, ToFfpfs}, {"mineS", s.mineS, ToFfpfs, ToExfat}, {"p5z", s.p5z, ToFfpfsc, ToFfpfsc},
		{"mineHalf", s.mineHalf, ToFfpfsc, ToP5z}, {"mineC", s.mineC, ToFfpfsc, ToExfat},
	} {
		if got := DefaultTo(c.it, c.all); got != c.want {
			t.Errorf("%s, all %s: %q, want %q", c.name, c.all, got, c.want)
		}
	}
}

// The options of each pair are the ones its section gave: originals only when compressing, repair data only for a
// .p5z or an .exfat compressed, all the CPU's threads to unpack.
func TestOptionsFor(t *testing.T) {
	o := Options{Mode: ModePerRow, Originals: OriginalsTrash, OriginalsNoBin: true, Repair: 5, Threads: 8}
	for _, c := range []struct {
		mode      Mode
		originals string
		noBin     bool
		repair    int
		threads   int
	}{
		{ModeExfat, OriginalsTrash, true, 5, 8}, {ModeP5z, OriginalsTrash, true, 5, 8}, {ModeFolder, OriginalsTrash, true, 0, 8},
		{ModeConvert, OriginalsKeep, false, 0, 8}, {ModeOriginal, OriginalsKeep, false, 0, 0}, {ModeConsole, OriginalsKeep, false, 0, 0},
		{ModeFfpkg, OriginalsTrash, true, 5, 8}, {ModeConvertFfpkg, OriginalsKeep, false, 0, 8},
		{ModeFfpfs, OriginalsTrash, true, 5, 8}, {ModeFfpfsc, OriginalsTrash, true, 5, 8}, {ModeConvertFfpfs, OriginalsKeep, false, 0, 8},
	} {
		got := OptionsFor(o, c.mode)
		if got.Mode != c.mode || got.Originals != c.originals || got.OriginalsNoBin != c.noBin || got.Repair != c.repair || got.Threads != c.threads {
			t.Errorf("%s: %+v", c.mode, got)
		}
	}
	if !Compresses(ModeExfat) || !Compresses(ModeP5z) || !Compresses(ModeFolder) || !Compresses(ModeFfpkg) || Compresses(ModeConvert) ||
		Compresses(ModeConvertFfpkg) || Compresses(ModeOriginal) || Compresses(ModeConsole) || Compresses(ModePerRow) ||
		!Compresses(ModeFfpfs) || !Compresses(ModeFfpfsc) || Compresses(ModeConvertFfpfs) {
		t.Error("Compresses")
	}
}

// planOf is the plan today's planner of a mode makes of one game, with the options of that pair.
func planOf(it Item, o Options, fs FS) Plan {
	switch o.Mode {
	case ModeOriginal, ModeConsole:
		return PlanDecompress([]Item{it}, o, fs)[0]
	case ModeConvert, ModeConvertFfpkg, ModeConvertFfpfs:
		return PlanConvert([]Item{it}, o, fs)[0]
	}
	return PlanCompress([]Item{it}, o, fs)[0]
}

// Each pair is planned as today's section plans it: the same arguments, place, room and warnings, with its mode.
func TestPlanToArgs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	s.mine.HasZstdRuntime, s.mineF.HasZstdRuntime = true, true
	d := t.TempDir()
	o := Options{Mode: ModePerRow, Dest: d, Level: 19, Threads: 4, Runtime: "R", Repair: 5, Originals: OriginalsTrash}
	got := map[string]Plan{}
	for name, src := range map[string]Item{"dump": s.dump, "pkg": s.pkg, "other": s.other, "mine": s.mine, "p5z": s.p5z, "mineF": s.mineF,
		"otherF": s.otherF, "mineS": s.mineS, "mineC": s.mineC, "otherS": s.otherS, "otherC": s.otherC, "mineHalf": s.mineHalf} {
		for _, to := range Destinations(src) {
			it := withTo(src, to)
			p := PlanTo([]Item{it}, o, newFS())[0]
			mode, _ := PairMode(it, to)
			want := planOf(it, OptionsFor(o, mode), newFS())
			if p.Mode != mode || p.Out != want.Out || p.Need != want.Need || p.Block != want.Block || !slices.Equal(p.Args, want.Args) ||
				!slices.Equal(p.Warnings, want.Warnings) || p.Tmp != want.Tmp {
				t.Errorf("%s to %s: %+v, want %+v", name, to, p, want)
			}
			got[name+">"+to] = p
		}
	}
	head := func(key string, want ...string) {
		t.Helper()
		if a := got[key].Args; len(a) < len(want) || !slices.Equal(a[:len(want)], want) {
			t.Errorf("%s: %v", key, a)
		}
	}
	head("dump>exfat", "pack", s.dump.Path, "-o", filepath.Join(d, "Copper Vale [PPSA01234].exfat.maxpack-tmp"), "--exfat", "--level", "19")
	if a, want := got["p5z>exfat"].Args, []string{"pack", s.p5z.Path, "-o", filepath.Join(d, "Copper Vale [PPSA01234].exfat.maxpack-tmp"), "--exfat",
		"--threads", "4"}; !slices.Equal(a, want) {
		t.Errorf("p5z>exfat: %v", a)
	}
	bare := withTo(s.p5z, ToExfat)
	bare.HasZstdRuntime = false
	if a := PlanTo([]Item{bare}, o, newFS())[0].Args; !slices.Equal(a[len(a)-2:], []string{"--runtime", "R"}) {
		t.Errorf("p5z>exfat with no runtime that reads zstd: %v", a)
	}
	head("p5z>folder", "unpack", s.p5z.Path, "--folder", "-o")
	head("mine>original", "unpack", s.mine.Path, "--original", "-o")
	if slices.Contains(got["mine>original"].Args, "--threads") || slices.Contains(got["p5z>folder"].Args, "--threads") {
		t.Errorf("unpacking with threads: %v %v", got["mine>original"].Args, got["p5z>folder"].Args)
	}
	if !slices.Contains(got["dump>p5z"].Args, "--p5z") || !slices.Contains(got["mine>folder"].Args, "--folder") || got["mine>folder"].Args[0] != "pack" {
		t.Errorf("dump>p5z %v, mine>folder %v", got["dump>p5z"].Args, got["mine>folder"].Args)
	}

	// to a .ffpkg: a game compressed as to an .exfat; a .p5z or a MaxPack image converted, its packs as they are
	ffpkgTmp := filepath.Join(d, "Copper Vale [PPSA01234].ffpkg"+TmpSuffix)
	if a, ex := got["dump>ffpkg"].Args, got["dump>exfat"].Args; len(a) < 5 || !slices.Equal(a[:5], []string{"pack", s.dump.Path, "-o", ffpkgTmp, "--ffpkg"}) ||
		len(ex) < 5 || !slices.Equal(a[5:], ex[5:]) || argAfter(a, "--level") != "19" {
		t.Errorf("dump>ffpkg: %v, dump>exfat: %v", a, ex)
	}
	if a, want := got["p5z>ffpkg"].Args, []string{"pack", s.p5z.Path, "-o", ffpkgTmp, "--ffpkg", "--threads", "4"}; !slices.Equal(a, want) {
		t.Errorf("p5z>ffpkg: %v", a)
	}
	if a, want := PlanTo([]Item{withTo(bare, ToFfpkg)}, o, newFS())[0].Args, []string{"pack", s.p5z.Path, "-o", ffpkgTmp, "--ffpkg", "--threads", "4",
		"--runtime", "R"}; !slices.Equal(a, want) {
		t.Errorf("p5z>ffpkg with no runtime that reads zstd: %v", a)
	}
	if a, want := got["mine>ffpkg"].Args, []string{"pack", s.mine.Path, "-o", ffpkgTmp, "--ffpkg", "--threads", "4"}; !slices.Equal(a, want) {
		t.Errorf("mine>ffpkg: %v", a)
	}
	if a, want := got["mineF>exfat"].Args, []string{"pack", s.mineF.Path, "-o", filepath.Join(d, "Copper Vale [PPSA01234].exfat"+TmpSuffix), "--exfat",
		"--threads", "4"}; !slices.Equal(a, want) {
		t.Errorf("mineF>exfat: %v", a)
	}
	// the room of each image: what it holds and exfatRoom, with repair data only for a game compressed
	base := s.dump.OriginalSize + exfatRoom(s.dump.OriginalSize, s.dump.Files)
	if p := got["dump>ffpkg"]; p.Need != base+par2.SetSize(base, 5) {
		t.Errorf("dump>ffpkg: Need %d, want %d", p.Need, base+par2.SetSize(base, 5))
	}
	for key, src := range map[string]Item{"p5z>ffpkg": s.p5z, "mine>ffpkg": s.mine, "mineF>exfat": s.mineF, "p5z>ffpfs": s.p5z, "mineS>ffpkg": s.mineS} {
		size := fileSize(src.Path)
		if p := got[key]; size == 0 || p.Need != size+exfatRoom(size, src.Files) {
			t.Errorf("%s: Need %d, want %d", key, p.Need, size+exfatRoom(size, src.Files))
		}
	}

	// to an .ffpfs: a game compressed as to an .exfat; a .p5z or a MaxPack image converted, its packs as they are, the
	// runtime only to a .p5z without one that reads zstd
	ffpfsTmp := filepath.Join(d, "Copper Vale [PPSA01234].ffpfs"+TmpSuffix)
	if a, ex := got["dump>ffpfs"].Args, got["dump>exfat"].Args; len(a) < 5 || !slices.Equal(a[:5], []string{"pack", s.dump.Path, "-o", ffpfsTmp, "--ffpfs"}) ||
		len(ex) < 5 || !slices.Equal(a[5:], ex[5:]) || argAfter(a, "--level") != "19" || got["dump>ffpfs"].Mode != ModeFfpfs {
		t.Errorf("dump>ffpfs: %v, dump>exfat: %v", a, ex)
	}
	if a, want := got["p5z>ffpfs"].Args, []string{"pack", s.p5z.Path, "-o", ffpfsTmp, "--ffpfs", "--threads", "4"}; !slices.Equal(a, want) {
		t.Errorf("p5z>ffpfs: %v", a)
	}
	if a, want := PlanTo([]Item{withTo(bare, ToFfpfs)}, o, newFS())[0].Args, []string{"pack", s.p5z.Path, "-o", ffpfsTmp, "--ffpfs", "--threads", "4",
		"--runtime", "R"}; !slices.Equal(a, want) {
		t.Errorf("p5z>ffpfs with no runtime that reads zstd: %v", a)
	}
	// an image is copied with its threads only: the engine takes no runtime there (mineS has none that reads zstd)
	if p, want := got["mineS>ffpkg"], []string{"pack", s.mineS.Path, "-o", ffpkgTmp, "--ffpkg", "--threads", "4"}; !slices.Equal(p.Args, want) ||
		p.Mode != ModeConvertFfpkg {
		t.Errorf("mineS>ffpkg: %s %v", p.Mode, p.Args)
	}
	if a, want := got["mine>ffpfs"].Args, []string{"pack", s.mine.Path, "-o", ffpfsTmp, "--ffpfs", "--threads", "4"}; !slices.Equal(a, want) {
		t.Errorf("mine>ffpfs: %v", a)
	}
	// to an .ffpfsc: the game's own files compressed, with its threads and leaving out the leftovers, nothing else
	ffpfscTmp := filepath.Join(d, "Copper Vale [PPSA01234].ffpfsc"+TmpSuffix)
	for key, src := range map[string]Item{"dump>ffpfsc": s.dump, "p5z>ffpfsc": s.p5z, "mine>ffpfsc": s.mine} {
		p := got[key]
		if want := []string{"pack", src.Path, "-o", ffpfscTmp, "--ffpfsc", "--threads", "4", "--leave-out-leftovers"}; !slices.Equal(p.Args, want) ||
			p.Mode != ModeFfpfsc || hasWarning(p, "needs_runtime") {
			t.Errorf("%s: %s %v %v", key, p.Mode, p.Args, p.Warnings)
		}
	}
	room := pfscRoom(s.dump)
	if p := got["dump>ffpfsc"]; p.Need != room+par2.SetSize(room, 5) {
		t.Errorf("dump>ffpfsc: Need %d, want %d", p.Need, room+par2.SetSize(room, 5))
	}
	// an .ffpfsc MaxPack made becomes an .exfat compressed from its game's files (D13)
	if p := got["mineC>exfat"]; p.Mode != ModeExfat || len(p.Args) < 7 || !slices.Equal(p.Args[:7], []string{"pack", s.mineC.Path, "-o",
		filepath.Join(d, "Copper Vale [PPSA01234].exfat"+TmpSuffix), "--exfat", "--level", "19"}) {
		t.Errorf("mineC>exfat: %s %v", p.Mode, p.Args)
	}
	if _, offered := got["mineHalf>ffpfsc"]; offered {
		t.Error("mineHalf>ffpfsc was offered")
	}
}

// A pair a game does not have is blocked, with nothing to run, and the room it would take counts for no other.
func TestPlanToBlocks(t *testing.T) {
	s := newSources(t)
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19}
	big := p5zItem(t, "Copper Vale Big [PPSA01234].p5z", 4096)
	big.OriginalSize = 900 * gib
	other := s.other
	other.OriginalSize = 900 * gib
	room := planOf(withTo(s.dump, ToP5z), OptionsFor(o, ModeP5z), newFS()).Need
	f := fakeFS{free: room, typ: "NTFS"}
	plans := PlanTo([]Item{withTo(big, ToP5z), withTo(other, ToOriginal), withTo(s.dump, ToP5z)}, o, f)
	if p := plans[0]; p.Block != "no_destination" || p.Args != nil || p.Mode != "" {
		t.Errorf("a .p5z to a .p5z: %+v", p)
	}
	if p := plans[1]; p.Block != "not_maxpack" || p.Args != nil || p.Mode != "" {
		t.Errorf("another tool's .exfat to its original: %+v", p)
	}
	if p := plans[2]; p.Block != "" || p.Mode != ModeP5z || hasWarning(p, "may_not_fit") {
		t.Errorf("the dump: %+v", p)
	}
}

// count is how many times w is in the warnings of p.
func count(p Plan, w string) int {
	n := 0
	for _, x := range p.Warnings {
		if x == w {
			n++
		}
	}
	return n
}

// Two games to the same place warn of it, whatever their pairs.
func TestPlanToDuplicateAcrossPairs(t *testing.T) {
	s := newSources(t)
	o := Options{Mode: ModePerRow, Dest: t.TempDir()}
	plans := PlanTo([]Item{withTo(s.dump, ToP5z), withTo(s.mine, ToP5z)}, o, newFS())
	if plans[0].Out != plans[1].Out || count(plans[0], "duplicate_target") != 1 || count(plans[1], "duplicate_target") != 1 {
		t.Errorf("a dump and an .exfat to one .p5z: %+v", plans)
	}
	plans = PlanTo([]Item{withTo(s.p5z, ToExfat), withTo(s.dump, ToExfat)}, o, newFS())
	if plans[0].Out != plans[1].Out || count(plans[0], "duplicate_target") != 1 || count(plans[1], "duplicate_target") != 1 {
		t.Errorf("a .p5z and a dump to one .exfat: %+v", plans)
	}
	plans = PlanTo([]Item{withTo(s.p5z, ToExfat), withTo(s.dump, ToP5z)}, o, newFS())
	if hasWarning(plans[0], "duplicate_target") || hasWarning(plans[1], "duplicate_target") {
		t.Errorf("two places: %+v", plans)
	}
}

// A game whose output would be another game's source is blocked as duplicate_target, whichever comes first: it
// would replace what the other reads (and, with Delete originals, the other's original could be what it made).
func TestPlanToOutIsASource(t *testing.T) {
	s := newSources(t)
	o := Options{Mode: ModePerRow, Dest: filepath.Dir(s.mine.Path)}
	plans := PlanTo([]Item{withTo(s.p5z, ToExfat), withTo(s.mine, ToP5z)}, o, newFS())
	if !same(plans[0].Out, s.mine.Path) || plans[0].Block != "duplicate_target" || plans[1].Block != "" {
		t.Errorf("a .p5z to the .exfat of the list: %+v", plans)
	}
	plans = PlanTo([]Item{withTo(s.mine, ToP5z), withTo(s.p5z, ToExfat)}, o, newFS())
	if plans[0].Block != "" || plans[1].Block != "duplicate_target" {
		t.Errorf("the other way round: %+v", plans)
	}
	// the same game twice reads one source: neither replaces it
	plans = PlanTo([]Item{withTo(s.mine, ToP5z), withTo(s.mine, ToFolder)}, o, newFS())
	if plans[0].Block != "" || plans[1].Block != "" {
		t.Errorf("one game to two places: %+v", plans)
	}
}

// A plan with no Mode of its own in a queue of Convert is skipped, never run: it has no pair.
func TestRunPerRowWithoutMode(t *testing.T) {
	s := newSources(t)
	plans := []Plan{{Item: withTo(s.p5z, ToExfat), Args: []string{"pack", s.p5z.Path}, Out: filepath.Join(t.TempDir(), "x.exfat")}}
	rec := newRecorder()
	sum := (&Runner{Core: filepath.Join(t.TempDir(), "none.exe"), OnItem: rec.item}).Run(context.Background(), plans, Options{Mode: ModePerRow})
	if state, detail := rec.last(0); sum.Skipped != 1 || state != StateSkipped || detail != "no_destination" {
		t.Errorf("%+v %s %s", sum, state, detail)
	}
}

// The plans come back in the order of the games, whatever their pairs.
func TestPlanToOrder(t *testing.T) {
	s := newSources(t)
	second := p5zItem(t, "Copper Vale Two [PPSA01234].p5z", 4096)
	items := []Item{withTo(s.p5z, ToFolder), withTo(s.dump, ToExfat), withTo(s.mine, ToOriginal), withTo(s.pkg, ToP5z), withTo(second, ToExfat)}
	plans := PlanTo(items, Options{Mode: ModePerRow, Dest: t.TempDir()}, newFS())
	if len(plans) != len(items) {
		t.Fatalf("%d plans", len(plans))
	}
	for i, p := range plans {
		mode, _ := PairMode(items[i], items[i].To)
		if p.Item.Path != items[i].Path || p.Item.To != items[i].To || p.Mode != mode || p.Block != "" {
			t.Errorf("%d: %s %s %q", i, p.Item.Path, p.Mode, p.Block)
		}
	}
}

// perRowQueue is a queue of Convert of each kind of pair, planned to a destination of its own, for the stand-in
// engine in mode exfat (fail says how it fails), whose calls go to a file.
func perRowQueue(t *testing.T, s toSources, fail string, o Options, tos ...[2]string) ([]Plan, Options, string) {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, fail)
	t.Setenv(fakecore.CallsEnv, calls)
	t.Setenv(fakecore.SkippedEnv, "")
	o.Mode, o.Dest = ModePerRow, t.TempDir()
	byName := map[string]Item{"dump": s.dump, "pkg": s.pkg, "p5z": s.p5z, "mine": s.mine}
	var items []Item
	for _, to := range tos {
		items = append(items, withTo(byName[to[0]], to[1]))
	}
	plans := PlanTo(items, o, newFS())
	for i, p := range plans {
		if p.Block != "" || hasWarning(p, "duplicate_target") {
			t.Fatalf("%d: %+v", i, p)
		}
	}
	return plans, o, calls
}

// sourcesApart are the sources with names of their own, so that what each makes goes to a place of its own.
func sourcesApart(t *testing.T) (toSources, *fakeBin) {
	t.Helper()
	bin := &fakeBin{}
	useBin(t, bin)
	s := newSources(t)
	s.dump.Name = "Copper Vale Dump"
	s.pkg.Name = "Copper Vale Pkg"
	return s, bin
}

// A queue of Convert runs each game by its pair: its steps, and the engine given its plan's arguments.
func TestRunPerRow(t *testing.T) {
	s, _ := sourcesApart(t)
	plans, o, calls := perRowQueue(t, s, "", Options{Threads: 2},
		[2]string{"dump", ToExfat}, [2]string{"p5z", ToExfat}, [2]string{"p5z", ToFolder}, [2]string{"mine", ToOriginal})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, o)
	want := []string{"waiting,packing,reading_back,verifying,ok", "waiting,converting,reading_back,verifying,ok",
		"waiting,unpacking,verifying,ok", "waiting,unpacking,ok"}
	for i := range plans {
		if got := strings.Join(rec.states[i], ","); got != want[i] {
			t.Errorf("%d (%s): %s, want %s (%q)", i, plans[i].Mode, got, want[i], rec.details[i])
		}
		if gone(plans[i].Out) {
			t.Errorf("%d: nothing at %s", i, plans[i].Out)
		}
	}
	if sum.Done != 4 {
		t.Errorf("%+v", sum)
	}
	logged, _ := os.ReadFile(calls)
	for i, p := range plans {
		found := false
		for _, line := range strings.Split(string(logged), "\n") {
			found = found || strings.HasPrefix(line, strings.Join(p.Args, "\t")+"\t--progress")
		}
		if !found {
			t.Errorf("%d: the engine was not given %v:\n%s", i, p.Args, logged)
		}
	}
}

// fileState is a file as its contents and date tell it.
func fileState(t *testing.T, path string) ([32]byte, time.Time) {
	t.Helper()
	data, err := os.ReadFile(path)
	info, errStat := os.Stat(path)
	if err != nil || errStat != nil {
		t.Fatalf("%s: %v %v", path, err, errStat)
	}
	return sha256.Sum256(data), info.ModTime()
}

// With Delete originals, in a queue of every pair, only the games packed lose their originals, and only once what
// was made of them is verified; a .p5z converted or unpacked and an .exfat unpacked are as they were. A game whose
// verify fails, and every game of a queue cancelled, keep theirs.
func TestRunPerRowOriginals(t *testing.T) {
	queue := [][2]string{{"dump", ToExfat}, {"p5z", ToExfat}, {"p5z", ToFolder}, {"mine", ToOriginal}, {"pkg", ToP5z}}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	prepare := func(s toSources) map[string][32]byte {
		sums := map[string][32]byte{}
		for _, path := range []string{s.p5z.Path, s.mine.Path} {
			os.Chtimes(path, old, old)
			sums[path], _ = fileState(t, path)
		}
		return sums
	}
	unchanged := func(what string, sums map[string][32]byte) {
		t.Helper()
		for path, sum := range sums {
			if got, at := fileState(t, path); got != sum || !at.Equal(old) {
				t.Errorf("%s: %s changed (%v)", what, path, at)
			}
		}
	}

	s, bin := sourcesApart(t)
	sums := prepare(s)
	plans, o, _ := perRowQueue(t, s, "", Options{Originals: OriginalsDelete}, queue...)
	rec := newRecorder()
	// what was deleted when each game began its verify
	atVerify := map[int]string{}
	r := &Runner{Core: os.Args[0], OnItem: func(i int, state, detail string) {
		rec.item(i, state, detail)
		if state == StateVerifying {
			atVerify[i] = strings.Join(bin.deleted, ",")
		}
	}}
	sum := r.Run(context.Background(), plans, o)
	if sum.Done != len(queue) || sum.Deleted != 2 || sum.Trashed+sum.Kept != 0 {
		t.Errorf("%+v %v", sum, rec.states)
	}
	if !slices.Equal(bin.deleted, []string{s.dump.Path, s.pkg.Path}) || len(bin.trashed) != 0 || !gone(s.dump.Path) || !gone(s.pkg.Path) {
		t.Errorf("deleted %v, trashed %v", bin.deleted, bin.trashed)
	}
	// each original went after its verify, never before
	if v0, ok0 := atVerify[0]; !ok0 || v0 != "" || atVerify[4] != s.dump.Path {
		t.Errorf("states %v, deleted at each verify %v", rec.states, atVerify)
	}
	unchanged("all ok", sums)

	// the package's verify fails: it keeps its original
	s, bin = sourcesApart(t)
	sums = prepare(s)
	plans, o, _ = perRowQueue(t, s, "files_bad:Pkg", Options{Originals: OriginalsDelete}, queue...)
	rec = newRecorder()
	sum = (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(4); state != StateError || !strings.HasPrefix(detail, "verify_failed") {
		t.Errorf("the package: %s %q", state, detail)
	}
	if !slices.Equal(bin.deleted, []string{s.dump.Path}) || gone(s.pkg.Path) || sum.Failed != 1 || sum.Deleted != 1 {
		t.Errorf("deleted %v, %+v", bin.deleted, sum)
	}
	unchanged("a verify failed", sums)

	// cancelled while the first game is read back: no original goes
	s, bin = sourcesApart(t)
	sums = prepare(s)
	plans, o, _ = perRowQueue(t, s, "waits", Options{Originals: OriginalsDelete}, queue...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec = newRecorder()
	sum = (&Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: func(i int, e core.Event) {
		if i == 0 && e.Phase == "verifying" {
			cancel()
		}
	}}).Run(ctx, plans, o)
	if sum.Cancelled != len(queue) || len(bin.deleted)+len(bin.trashed) != 0 || gone(filepath.Join(s.dump.Path, "eboot.bin")) || gone(s.pkg.Path) {
		t.Errorf("%+v, deleted %v, trashed %v", sum, bin.deleted, bin.trashed)
	}
	unchanged("cancelled", sums)
}

// With the engine: one queue makes an .exfat and the original dump of a .p5z, and a folder of an .exfat, to the
// destination; the .p5z is as it was.
func TestRealEnginePerRow(t *testing.T) {
	engine, fixtures := needCore(t)
	basic := describe(t, engine, filepath.Join(fixtures, "basic.exfat"))
	o := Options{Mode: ModeP5z, Dest: t.TempDir(), Level: 3}
	plans := PlanCompress([]Item{basic}, o, newFS())
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK {
		t.Fatalf("the .p5z: %s %q", state, detail)
	}
	p5z := describe(t, engine, plans[0].Out)
	before, _ := fileState(t, p5z.Path)
	o = Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 3}
	plans = PlanTo([]Item{withTo(p5z, ToExfat), withTo(p5z, ToOriginal), withTo(basic, ToFolder)}, o, newFS())
	rec = newRecorder()
	sum := (&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	for i, mode := range []Mode{ModeConvert, ModeOriginal, ModeFolder} {
		if state, detail := rec.last(i); state != StateOK || plans[i].Mode != mode || filepath.Dir(plans[i].Out) != o.Dest {
			t.Errorf("%d (%s): %s %q, %s", i, plans[i].Mode, state, detail, plans[i].Out)
		}
	}
	if sum.Done != 3 {
		t.Errorf("%+v", sum)
	}
	if made := describe(t, engine, plans[0].Out); made.Kind != "exfat" || !made.MaxpackImage {
		t.Errorf("the .exfat: %+v", made)
	}
	if after, _ := fileState(t, p5z.Path); after != before {
		t.Error("the .p5z changed")
	}
}

// With the engine: a game To .ffpkg is a .ffpkg MaxPack made; in one queue that .ffpkg becomes an .exfat MaxPack
// made, its original dump and a .p5z, and a .p5z becomes a .ffpkg, the sources as they were. A .ffpkg another tool
// made is no MaxPack image, and offers no .ffpkg nor its original.
func TestRealEngineFfpkg(t *testing.T) {
	engine, fixtures := needCore(t)
	can, err := core.Capabilities(engine)
	if err != nil {
		t.Fatal(err)
	}
	if !can["ffpkg"] {
		t.Skip("this engine does not write .ffpkg")
	}
	useFfpkg(t, true)
	game := describe(t, engine, filepath.Join(fixtures, "game"))
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 3}
	plans := PlanTo([]Item{withTo(game, ToFfpkg), withTo(game, ToP5z)}, o, newFS())
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	for i := range plans {
		if state, detail := rec.last(i); state != StateOK {
			t.Fatalf("%d (%s): %s %q, states %v", i, plans[i].Mode, state, detail, rec.states[i])
		}
	}
	ffpkg := describe(t, engine, plans[0].Out)
	if plans[0].Mode != ModeFfpkg || ffpkg.Kind != "ufs2" || !ffpkg.MaxpackImage || !slices.Contains(rec.states[0], StateReadingBack) {
		t.Fatalf("the .ffpkg: %s, %+v, states %v", plans[0].Mode, ffpkg, rec.states[0])
	}
	p5z := describe(t, engine, plans[1].Out)
	sums := map[string][32]byte{}
	for _, path := range []string{ffpkg.Path, p5z.Path} {
		sums[path], _ = fileState(t, path)
	}
	o = Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 3}
	plans = PlanTo([]Item{withTo(ffpkg, ToExfat), withTo(ffpkg, ToOriginal), withTo(ffpkg, ToP5z), withTo(p5z, ToFfpkg)}, o, newFS())
	rec = newRecorder()
	sum := (&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	for i, mode := range []Mode{ModeConvert, ModeOriginal, ModeP5z, ModeConvertFfpkg} {
		if state, detail := rec.last(i); state != StateOK || plans[i].Mode != mode {
			t.Errorf("%d (%s): %s %q, states %v", i, plans[i].Mode, state, detail, rec.states[i])
		}
	}
	if sum.Done != 4 {
		t.Errorf("%+v", sum)
	}
	if made := describe(t, engine, plans[0].Out); made.Kind != "exfat" || !made.MaxpackImage {
		t.Errorf("the .exfat: %+v", made)
	}
	if made := describe(t, engine, plans[3].Out); made.Kind != "ufs2" || !made.MaxpackImage {
		t.Errorf("the .ffpkg of the .p5z: %+v", made)
	}
	for path, before := range sums {
		if after, _ := fileState(t, path); after != before {
			t.Errorf("%s changed", path)
		}
	}
	other := describe(t, engine, filepath.Join(fixtures, "basic.ffpkg"))
	if other.Kind != "ufs2" || other.MaxpackImage || !slices.Equal(Destinations(other), []string{ToExfat, ToP5z, ToFolder}) {
		t.Errorf("basic.ffpkg: %+v, destinations %v", other, Destinations(other))
	}
}

// With the engine: a game To .ffpfs and To .ffpfsc are an .ffpfs and an .ffpfsc MaxPack made; in one queue the
// .ffpfs becomes an .exfat, its original dump and an .ffpfsc, and the .ffpfsc a .p5z and its original dump, the
// sources as they were. An .ffpfs another tool made is no MaxPack image, and offers neither .ffpfs nor its original.
func TestRealEnginePfs(t *testing.T) {
	engine, fixtures := needCore(t)
	can, err := core.Capabilities(engine)
	if err != nil {
		t.Fatal(err)
	}
	if !can["ffpfs"] || !can["ffpfsc"] || !can["ffpkg"] {
		t.Skip("this engine does not write .ffpfs, .ffpfsc and .ffpkg")
	}
	useFfpkg(t, can["ffpkg"])
	usePfs(t, can["ffpfs"], can["ffpfsc"])
	game := describe(t, engine, filepath.Join(fixtures, "game"))
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 3}
	plans := PlanTo([]Item{withTo(game, ToFfpfs), withTo(game, ToFfpfsc)}, o, newFS())
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	for i, want := range []struct {
		mode Mode
		kind string
	}{{ModeFfpfs, "pfs"}, {ModeFfpfsc, "pfsc"}} {
		if state, detail := rec.last(i); state != StateOK || plans[i].Mode != want.mode {
			t.Fatalf("%d (%s): %s %q, states %v", i, plans[i].Mode, state, detail, rec.states[i])
		}
		if made := describe(t, engine, plans[i].Out); made.Kind != want.kind || !made.MaxpackImage || !slices.Contains(rec.states[i], StateReadingBack) {
			t.Fatalf("%d: %+v, states %v", i, made, rec.states[i])
		}
	}
	ffpfs, ffpfsc := describe(t, engine, plans[0].Out), describe(t, engine, plans[1].Out)
	sums := map[string][32]byte{}
	for _, path := range []string{ffpfs.Path, ffpfsc.Path} {
		sums[path], _ = fileState(t, path)
	}
	// the original dumps of both would have one name: each queue's own destination
	for _, q := range []struct {
		it    Item
		tos   []string
		modes []Mode
	}{
		{ffpfs, []string{ToExfat, ToOriginal, ToFfpfsc}, []Mode{ModeConvert, ModeOriginal, ModeFfpfsc}},
		{ffpfsc, []string{ToP5z, ToOriginal}, []Mode{ModeP5z, ModeOriginal}},
	} {
		o = Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 3}
		var items []Item
		for _, to := range q.tos {
			items = append(items, withTo(q.it, to))
		}
		plans = PlanTo(items, o, newFS())
		rec = newRecorder()
		sum := (&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
		for i, mode := range q.modes {
			if state, detail := rec.last(i); state != StateOK || plans[i].Mode != mode {
				t.Errorf("%s %d (%s): %s %q, states %v", q.it.Kind, i, plans[i].Mode, state, detail, rec.states[i])
			}
		}
		if sum.Done != len(q.tos) {
			t.Errorf("%s: %+v", q.it.Kind, sum)
		}
	}
	for path, before := range sums {
		if after, _ := fileState(t, path); after != before {
			t.Errorf("%s changed", path)
		}
	}
	other := describe(t, engine, filepath.Join(fixtures, "mkpfs_plain.ffpfs"))
	if want := []string{ToExfat, ToP5z, ToFfpkg, ToFfpfsc, ToFolder}; other.Kind != "pfs" || other.MaxpackImage || !slices.Equal(Destinations(other), want) {
		t.Errorf("mkpfs_plain.ffpfs: %+v, destinations %v", other, Destinations(other))
	}
}

func TestSetFfpkg(t *testing.T) {
	if CanFfpkg() {
		t.Fatal("CanFfpkg is true before anything sets it")
	}
	t.Cleanup(func() { SetFfpkg(false) })
	SetFfpkg(true)
	if !CanFfpkg() {
		t.Fatal("SetFfpkg(true) did not take")
	}
	SetFfpkg(false)
	if CanFfpkg() {
		t.Fatal("SetFfpkg(false) did not take")
	}
}

// The engine's .ffpfs and .ffpfsc are off until Setup says them, each on its own.
func TestSetPfs(t *testing.T) {
	before, beforeC := CanFfpfs(), CanFfpfsc()
	t.Cleanup(func() { SetFfpfs(before); SetFfpfsc(beforeC) })
	if CanFfpfs() || CanFfpfsc() {
		t.Fatalf("default: %v %v", CanFfpfs(), CanFfpfsc())
	}
	SetFfpfs(true)
	if !CanFfpfs() || CanFfpfsc() {
		t.Errorf("ffpfs only: %v %v", CanFfpfs(), CanFfpfsc())
	}
	SetFfpfsc(true)
	SetFfpfs(false)
	if CanFfpfs() || !CanFfpfsc() {
		t.Errorf("ffpfsc only: %v %v", CanFfpfs(), CanFfpfsc())
	}
}
