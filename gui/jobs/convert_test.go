// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"bytes"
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
)

// p5zItem is a .p5z of size bytes (a sparse file) in a TempDir of its own, named name.
func p5zItem(t *testing.T, name string, size int64) Item {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("MAXPKP5Z"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	return Item{Path: path, Kind: "p5z", Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 3 << 30, HasZstdRuntime: true}
}

// A .p5z becomes an .exfat next to it, of its own stem, made with pack --exfat and nothing of a compression: no
// level, no passcode, the threads of Settings, and the runtime only when the .p5z has none that reads zstd. It needs
// the .p5z's size and the room of its image; an image already there is replaced once asked; what is not a .p5z
// cannot go.
func TestPlanConvert(t *testing.T) {
	core.SetPasscode(strings.Repeat("A", 32))
	t.Cleanup(func() { core.SetPasscode("") })
	it := p5zItem(t, "Copper Vale [PPSA01234].p5z", 2<<30)
	d := filepath.Dir(it.Path)
	o := Options{Mode: ModeConvert, Threads: 4, Runtime: "R"}
	p := PlanConvert([]Item{it}, o, newFS())[0]
	if want := filepath.Join(d, "Copper Vale [PPSA01234].exfat"); p.Out != want || p.Tmp != p.Out+".maxpack-tmp" {
		t.Errorf("Out %q, Tmp %q", p.Out, p.Tmp)
	}
	if want := []string{"pack", it.Path, "-o", p.Tmp, "--exfat", "--threads", "4"}; !slices.Equal(p.Args, want) {
		t.Errorf("args %v", p.Args)
	}
	if p.Need != 2147483648+exfatRoom(2147483648, 0) || p.Block != "" || len(p.Replace) != 0 {
		t.Errorf("Need %d, Block %q, Replace %v", p.Need, p.Block, p.Replace)
	}
	noRuntime := it
	noRuntime.HasZstdRuntime = false
	if p := PlanConvert([]Item{noRuntime}, o, newFS())[0]; !slices.Equal(p.Args[len(p.Args)-2:], []string{"--runtime", "R"}) {
		t.Errorf("without a runtime that reads zstd: %v", p.Args)
	}
	if err := os.WriteFile(p.Out, []byte("an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := PlanConvert([]Item{it}, o, newFS())[0]; !slices.Equal(p.Replace, []string{p.Out}) || p.Block != "" {
		t.Errorf("an image there: Replace %v, Block %q", p.Replace, p.Block)
	}
	folder := Item{Path: t.TempDir(), Kind: "folder", Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 10}
	if p := PlanConvert([]Item{folder}, o, newFS())[0]; p.Block != "not_p5z" || p.Args != nil {
		t.Errorf("a folder: %+v", p)
	}
	// on FAT32, as an .exfat is: by the image's size
	if p := PlanConvert([]Item{it}, o, fakeFS{free: 1000 * gib, typ: "FAT32"})[0]; p.Block != "" || len(p.Warnings) != 0 {
		t.Errorf("2 GiB on FAT32: %+v", p)
	}
	big := p5zItem(t, "Copper Vale [PPSA01234].p5z", 5<<30)
	if p := PlanConvert([]Item{big}, o, fakeFS{free: 1000 * gib, typ: "FAT32"})[0]; p.Block != "fat32_too_big_exfat" || !hasWarning(p, "fat32_exfat") {
		t.Errorf("5 GiB on FAT32: %+v", p)
	}
}

// The .exfat keeps the .p5z's stem, whatever the case of its extension; a stem longer than an .exfat's name takes is
// named by the template instead.
func TestConvertName(t *testing.T) {
	it := Item{Path: filepath.Join("D:", "games", "Copper Vale [PPSA01234].P5Z"), Kind: "p5z", Name: "Copper Vale", TitleID: "PPSA01234"}
	if got := convertName(it, DefaultTemplate, ".exfat"); got != "Copper Vale [PPSA01234].exfat" {
		t.Errorf("%q", got)
	}
	it.Path = filepath.Join("D:", "games", strings.Repeat("g", 70)+".p5z")
	if got := convertName(it, DefaultTemplate, ".exfat"); got != ExfatNameAs(it, DefaultTemplate) {
		t.Errorf("a stem of 70 bytes: %q", got)
	}
	it.Path = filepath.Join("D:", "games", strings.Repeat("銅", 21)+".p5z") // 63 bytes
	if got := convertName(it, DefaultTemplate, ".exfat"); got != strings.Repeat("銅", 21)+".exfat" {
		t.Errorf("a stem of 63 bytes: %q", got)
	}
}

// convertPlan is a .p5z to convert for the stand-in engine in mode exfat, whose calls go to a file.
func convertPlan(t *testing.T) (Plan, Options, string) {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, "")
	t.Setenv(fakecore.CallsEnv, calls)
	core.SetPasscode(strings.Repeat("A", 32))
	t.Cleanup(func() { core.SetPasscode("") })
	it := p5zItem(t, "Copper Vale [PPSA01234].p5z", 4096)
	o := Options{Mode: ModeConvert, Threads: 2}
	return PlanConvert([]Item{it}, o, newFS())[0], o, calls
}

// A .p5z is converted, read back by the engine and verified by the window; the image is next to it and the .p5z is
// as it was. The engine is never given the passcode.
func TestRunConvert(t *testing.T) {
	p, o, calls := convertPlan(t)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(p.Item.Path, old, old)
	before, _ := os.ReadFile(p.Item.Path)
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if got := strings.Join(rec.states[0], ","); got != "waiting,converting,reading_back,verifying,ok" || sum.Done != 1 {
		t.Fatalf("states %s, %+v (%q)", got, sum, rec.details[0])
	}
	if state, detail := rec.last(0); state != StateOK || detail != "" || sum.Saved != 0 || sum.Trashed+sum.Deleted+sum.Kept != 0 {
		t.Errorf("%s %q, %+v", state, detail, sum)
	}
	if data, err := os.ReadFile(p.Out); err != nil || !bytes.HasPrefix(data, []byte("\xEB\x76\x90EXFAT   ")) || filepath.Dir(p.Out) != filepath.Dir(p.Item.Path) {
		t.Errorf("Out %s: %q %v", p.Out, data, err)
	}
	after, _ := os.ReadFile(p.Item.Path)
	if info, err := os.Stat(p.Item.Path); err != nil || !info.ModTime().Equal(old) || sha256.Sum256(after) != sha256.Sum256(before) {
		t.Errorf("the .p5z changed: %v %v", info.ModTime(), err)
	}
	if !gone(p.Tmp) {
		t.Errorf("Tmp is still there: %s", p.Tmp)
	}
	logged, _ := os.ReadFile(calls)
	var pack string
	for _, line := range strings.Split(string(logged), "\n") {
		if strings.HasPrefix(line, "pack\t") {
			pack = line
		}
	}
	if pack == "" || strings.Contains(string(logged), "--passcode") || strings.Contains(pack, "--level") {
		t.Errorf("the calls: %q", logged)
	}
}

// A .p5z that grew has its packs laid out again in the image: the row says so.
func TestRunConvertRelaid(t *testing.T) {
	p, o, _ := convertPlan(t)
	t.Setenv(fakecore.RelaidEnv, "1")
	rec := newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if state, detail := rec.last(0); state != StateOK || detail != "relaid" {
		t.Errorf("%s %q", state, detail)
	}
}

// With the engine: a .p5z made of a game becomes an .exfat MaxPack made, and the .p5z is as it was.
func TestRealEngineConvert(t *testing.T) {
	engine, fixtures := needCore(t)
	it := describe(t, engine, filepath.Join(fixtures, "basic.exfat"))
	o := Options{Mode: ModeP5z, Dest: t.TempDir(), Level: 3}
	plans := PlanCompress([]Item{it}, o, newFS())
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK {
		t.Fatalf("the .p5z: %s %q", state, detail)
	}
	p5z := describe(t, engine, plans[0].Out)
	sum := func() [32]byte {
		data, err := os.ReadFile(p5z.Path)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(data)
	}
	before := sum()
	o = Options{Mode: ModeConvert}
	plans = PlanConvert([]Item{p5z}, o, newFS())
	rec = newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK || strings.Join(rec.states[0], ",") != "waiting,converting,reading_back,verifying,ok" {
		t.Fatalf("%s %q, states %v", state, detail, rec.states[0])
	}
	if made := describe(t, engine, plans[0].Out); made.Kind != "exfat" || !made.MaxpackImage {
		t.Errorf("what was made: %+v", made)
	}
	// the room it was given holds the image, with a cluster of slack for each file
	if image := fileSize(plans[0].Out); image == 0 || image > plans[0].Need {
		t.Errorf("the image takes %d, its room was %d", image, plans[0].Need)
	}
	if sum() != before {
		t.Error("the .p5z changed")
	}
}

// The room of a conversion is asked of the drive of each .p5z, as Convert has no destination.
func TestSpaceConvert(t *testing.T) {
	it := p5zItem(t, "Copper Vale [PPSA01234].p5z", 2<<30)
	o := Options{Mode: ModeConvert}
	f := fakeFS{free: 1 << 30, typ: "NTFS"}
	short := Space(PlanConvert([]Item{it}, o, f), o, f)
	if len(short) != 1 || short[0].Need != 2<<30+exfatRoom(2<<30, 0) {
		t.Errorf("%+v", short)
	}
	// with a cluster of slack for each file of the .p5z's game
	it.Files = 300
	if p := PlanConvert([]Item{it}, o, f)[0]; p.Need != 2<<30+exfatRoom(2<<30, 300) || exfatRoom(2<<30, 300) != exfatRoom(2<<30, 0)+300*65536 {
		t.Errorf("with 300 files: Need %d", p.Need)
	}
}

// askedFS is a fakeFS that keeps every path it was asked of.
type askedFS struct {
	fakeFS
	asked *[]string
}

func (f askedFS) Free(path string) (uint64, error) {
	*f.asked = append(*f.asked, path)
	return f.fakeFS.Free(path)
}

func (f askedFS) Type(path string) (string, error) {
	*f.asked = append(*f.asked, path)
	return f.fakeFS.Type(path)
}

// With a destination (Convert's), a .p5z becomes its .exfat there, of the same name, and its FAT32 and room are
// asked of that drive, by the plan and by Space; with none, it goes next to the .p5z as before.
func TestPlanConvertToDest(t *testing.T) {
	it := p5zItem(t, "Copper Vale [PPSA01234].p5z", 2<<30)
	d := t.TempDir()
	o := Options{Mode: ModeConvert, Dest: d, Threads: 4}
	var asked []string
	f := askedFS{fakeFS{free: 1 << 30, typ: "NTFS"}, &asked}
	p := PlanConvert([]Item{it}, o, f)[0]
	if want := filepath.Join(d, "Copper Vale [PPSA01234].exfat"); p.Out != want || p.Tmp != want+TmpSuffix || p.Args[3] != p.Tmp {
		t.Errorf("Out %q, Tmp %q, args %v", p.Out, p.Tmp, p.Args)
	}
	if len(asked) < 2 || slices.ContainsFunc(asked, func(path string) bool { return path != d }) {
		t.Errorf("the plan asked %v", asked)
	}
	if !hasWarning(p, "may_not_fit") {
		t.Errorf("1 GiB free for 2 GiB: %+v", p)
	}
	asked = nil
	if short := Space([]Plan{p}, o, f); len(short) != 1 || short[0].Need != p.Need || !slices.Equal(asked, []string{d}) {
		t.Errorf("Space: %+v, asked %v", short, asked)
	}
	big := p5zItem(t, "Copper Vale [PPSA01234].p5z", 5<<30)
	if p := PlanConvert([]Item{big}, o, fakeFS{free: 1000 * gib, typ: "FAT32"})[0]; p.Block != "fat32_too_big_exfat" || filepath.Dir(p.Out) != d {
		t.Errorf("5 GiB to FAT32: %+v", p)
	}
	o.Dest = ""
	if p := PlanConvert([]Item{it}, o, newFS())[0]; filepath.Dir(p.Out) != filepath.Dir(it.Path) {
		t.Errorf("with no destination: %s", p.Out)
	}
}

// A .p5z becomes a .ffpkg as it becomes an .exfat: with no destination next to it, which Space counts there; warned of
// the runtime when it has none that reads zstd and none is given. An .exfat MaxPack made becomes a .ffpkg too; what is
// not a .p5z nor a MaxPack image of the other format cannot go ("not_p5z").
func TestPlanConvertFfpkg(t *testing.T) {
	useFfpkg(t, true)
	it := p5zItem(t, "Copper Vale [PPSA01234].p5z", 2<<30)
	o := Options{Mode: ModeConvertFfpkg, Threads: 4}
	f := fakeFS{free: 1 << 30, typ: "NTFS"}
	p := PlanConvert([]Item{it}, o, f)[0]
	if want := filepath.Join(filepath.Dir(it.Path), "Copper Vale [PPSA01234].ffpkg"); p.Out != want || p.Tmp != want+TmpSuffix || p.Block != "" {
		t.Errorf("Out %q, Tmp %q, Block %q", p.Out, p.Tmp, p.Block)
	}
	if want := []string{"pack", it.Path, "-o", p.Tmp, "--ffpkg", "--threads", "4"}; !slices.Equal(p.Args, want) {
		t.Errorf("args %v", p.Args)
	}
	if p.Need != 2<<30+exfatRoom(2<<30, 0) || hasWarning(p, "needs_runtime") {
		t.Errorf("Need %d, warnings %v", p.Need, p.Warnings)
	}
	if short := Space([]Plan{p}, o, f); len(short) != 1 || short[0].Need != p.Need {
		t.Errorf("Space: %+v", short)
	}
	noRuntime := it
	noRuntime.HasZstdRuntime = false
	if p := PlanConvert([]Item{noRuntime}, o, newFS())[0]; !hasWarning(p, "needs_runtime") || hasArg(p.Args, "--runtime") {
		t.Errorf("without a runtime: %+v", p)
	}
	mine := exfatItem(t, "Copper Vale [PPSA01234].exfat", true)
	if p := PlanConvert([]Item{mine}, o, newFS())[0]; p.Block != "" || filepath.Base(p.Out) != "Copper Vale [PPSA01234].ffpkg" {
		t.Errorf("an .exfat MaxPack made: %+v", p)
	}
	mineF := ffpkgItem(t, "Copper Vale [PPSA01234].ffpkg", true)
	asExfat := o
	asExfat.Mode = ModeConvert
	if p := PlanConvert([]Item{mineF}, asExfat, newFS())[0]; p.Block != "" || filepath.Base(p.Out) != "Copper Vale [PPSA01234].exfat" ||
		!hasArg(p.Args, "--exfat") {
		t.Errorf("a .ffpkg MaxPack made to .exfat: %+v", p)
	}
	otherF := ffpkgItem(t, "foreign.ffpkg", false)
	dump := item("Copper Vale", "PPSA01234", 8)
	for name, c := range map[string]struct {
		it Item
		o  Options
	}{
		"otherF": {otherF, o}, "dump": {dump, o}, "mineF": {mineF, o}, "mine to .exfat": {mine, asExfat},
		"another tool's .exfat": {exfatItem(t, "foreign.exfat", false), o},
	} {
		if p := PlanConvert([]Item{c.it}, c.o, newFS())[0]; p.Block != "not_p5z" || p.Args != nil {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// any other mode reads ModeConvert
	if p := PlanConvert([]Item{it}, Options{Mode: ModeP5z}, newFS())[0]; !hasArg(p.Args, "--exfat") || filepath.Ext(p.Out) != ".exfat" {
		t.Errorf("with ModeP5z: %+v", p)
	}
}

// A .p5z becomes an .ffpfs as it becomes an .exfat, next to it with no destination; an .exfat or a .ffpkg MaxPack made
// becomes one too, and an .ffpfs MaxPack made the other formats. An .ffpfs of another tool, a dump and an .ffpfs MaxPack
// made to an .ffpfs cannot ("not_p5z"), nor, to any image, an .ffpfsc, which is always compressed again from its
// game's files (D13). An image is copied with no runtime: the engine takes none there.
func TestPlanConvertFfpfs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	o := Options{Mode: ModeConvertFfpfs, Threads: 4, Runtime: "R"}
	p := PlanConvert([]Item{s.p5z}, o, newFS())[0]
	if want := filepath.Join(filepath.Dir(s.p5z.Path), "Copper Vale [PPSA01234].ffpfs"); p.Out != want || p.Tmp != want+TmpSuffix || p.Block != "" {
		t.Errorf("Out %q, Tmp %q, Block %q", p.Out, p.Tmp, p.Block)
	}
	if want := []string{"pack", s.p5z.Path, "-o", p.Tmp, "--ffpfs", "--threads", "4"}; !slices.Equal(p.Args, want) {
		t.Errorf("args %v", p.Args)
	}
	if size := fileSize(s.p5z.Path); p.Need != size+exfatRoom(size, 0) {
		t.Errorf("Need %d", p.Need)
	}
	for name, it := range map[string]Item{"mine": s.mine, "mineF": s.mineF} {
		if p := PlanConvert([]Item{it}, o, newFS())[0]; p.Block != "" || filepath.Base(p.Out) != "Copper Vale [PPSA01234].ffpfs" {
			t.Errorf("%s: %+v", name, p)
		}
	}
	for _, mode := range []Mode{ModeConvert, ModeConvertFfpkg} {
		asOther := o
		asOther.Mode = mode
		if p := PlanConvert([]Item{s.mineS}, asOther, newFS())[0]; p.Block != "" || hasArg(p.Args, "--runtime") {
			t.Errorf("an .ffpfs MaxPack made, %s: %+v", mode, p)
		}
		if p := PlanConvert([]Item{s.mineC}, asOther, newFS())[0]; p.Block != "not_p5z" || p.Args != nil {
			t.Errorf("an .ffpfsc MaxPack made, %s: %+v", mode, p)
		}
	}
	for name, it := range map[string]Item{"otherS": s.otherS, "dump": s.dump, "mineS": s.mineS, "mineC": s.mineC, "otherC": s.otherC} {
		if p := PlanConvert([]Item{it}, o, newFS())[0]; p.Block != "not_p5z" || p.Args != nil {
			t.Errorf("%s: %+v", name, p)
		}
	}
}
