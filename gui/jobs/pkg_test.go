// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

// usePkg says, for this test only, whether the engine writes .pkg.
func usePkg(t *testing.T, on bool) {
	t.Helper()
	before := CanPkg()
	SetPkg(on)
	t.Cleanup(func() { SetPkg(before) })
}

// A .pkg is offered where an .ffpfsc is, but a MaxPack image is whole for it when the files a package needs are kept
// (NotStoredForPkg), which an .ffpfsc does not look at (Ruling 1, W9); never to a DLC; a .p5z keeps every file.
func TestDestinationsPkg(t *testing.T) {
	useImages(t)
	usePkg(t, true)
	s := newSources(t)
	pack := []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFfpfsc, ToPkg, ToFolder}
	if !slices.Equal(ToOrder, []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFfpfsc, ToPkg, ToFolder, ToOriginal}) {
		t.Errorf("ToOrder: %v", ToOrder)
	}
	if got := Destinations(s.dump); !slices.Equal(got, pack) {
		t.Errorf("a dump: %v, want %v", got, pack)
	}
	if got := Destinations(s.p5z); !slices.Contains(got, ToPkg) || slices.Index(got, ToPkg) != slices.Index(got, ToFfpfsc)+1 {
		t.Errorf("a .p5z: %v", got)
	}
	// an .exfat MaxPack made whose dump lacks 2 files an .ffpfsc needs, but none a package does: .pkg only
	half := s.mineHalf
	if got := Destinations(half); !slices.Contains(got, ToPkg) || slices.Contains(got, ToFfpfsc) {
		t.Errorf("not_stored 2, not_stored_for_pkg 0: %v", got)
	}
	if mode, block := PairMode(half, ToPkg); mode != ModePkg || block != "" {
		t.Errorf("that .exfat to .pkg: (%q, %q)", mode, block)
	}
	// one that lacks a file a package needs: neither
	half.NotStoredForPkg = 1
	if got := Destinations(half); slices.Contains(got, ToPkg) || slices.Contains(got, ToFfpfsc) {
		t.Errorf("not_stored_for_pkg 1: %v", got)
	}
	if mode, block := PairMode(half, ToPkg); mode != "" || block != "no_destination" {
		t.Errorf("that .exfat to .pkg: (%q, %q)", mode, block)
	}
	// a whole one is offered both
	if got := Destinations(s.mine); !slices.Contains(got, ToPkg) || !slices.Contains(got, ToFfpfsc) {
		t.Errorf("a whole .exfat: %v", got)
	}
	// a .p5z with files not stored is still whole
	p5z := s.p5z
	p5z.NotStored, p5z.NotStoredForPkg = 2, 2
	if !slices.Contains(Destinations(p5z), ToPkg) {
		t.Errorf("a .p5z: %v", Destinations(p5z))
	}
	// a DLC and a game Compress does not take: none
	for _, it := range []Item{s.dlc, s.old} {
		if got := Destinations(it); slices.Contains(got, ToPkg) {
			t.Errorf("%s: %v", it.Name, got)
		}
	}
	// every allowed pair to .pkg is ModePkg; Convert all to .pkg gives it where it can
	for _, it := range []Item{s.dump, s.p5z, s.mine, s.mineF, s.mineS, s.mineC, s.other, s.otherF} {
		if mode, block := PairMode(it, ToPkg); mode != ModePkg || block != "" {
			t.Errorf("%s to .pkg: (%q, %q)", it.Path, mode, block)
		}
	}
	if got := DefaultTo(s.dump, ToPkg); got != ToPkg {
		t.Errorf("a dump, all .pkg: %q", got)
	}
}

// With an engine that does not write .pkg, it is offered to none, and Convert all to .pkg gives the first destination.
func TestDestinationsWithoutPkg(t *testing.T) {
	useImages(t)
	usePkg(t, false)
	s := newSources(t)
	for _, it := range []Item{s.dump, s.pkg, s.p5z, s.mine, s.other, s.mineF, s.otherF, s.mineS, s.mineC, s.otherS, s.otherC, s.mineHalf} {
		if slices.Contains(Destinations(it), ToPkg) {
			t.Errorf("without .pkg, %s: %v", it.Path, Destinations(it))
		}
		if mode, block := PairMode(it, ToPkg); mode != "" || block != "no_destination" {
			t.Errorf("without .pkg, %s to .pkg: (%q, %q)", it.Path, mode, block)
		}
	}
	if got := DefaultTo(s.dump, ToPkg); got != ToExfat {
		t.Errorf("without .pkg, a dump, all .pkg: %q", got)
	}
}

// A .pkg (another tool's or MaxPack's) is never made again, and every other destination is as it is without .pkg
// support (Ruling 1: a format is never its own destination).
func TestDestinationsPkgSource(t *testing.T) {
	useImages(t)
	s := newSources(t)
	usePkg(t, false)
	without := Destinations(s.pkg)
	usePkg(t, true)
	with := Destinations(s.pkg)
	if slices.Contains(with, ToPkg) || !slices.Equal(with, without) || len(with) == 0 {
		t.Errorf("a .pkg: %v with, %v without", with, without)
	}
	if mode, block := PairMode(s.pkg, ToPkg); mode != "" || block != "no_destination" {
		t.Errorf("a .pkg to .pkg: (%q, %q)", mode, block)
	}
	if imageTo["fpkg"] != ToPkg {
		t.Errorf("imageTo: %v", imageTo)
	}
}

// info --json says how many files a package needs that a MaxPack image does not keep.
func TestFromInfoNotStoredForPkg(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Copper Vale [PPSA01234].exfat")
	it := FromInfo(p, map[string]any{"kind": "exfat", "maxpack_image": true, "not_stored": float64(2), "not_stored_for_pkg": float64(1)})
	if it.NotStored != 2 || it.NotStoredForPkg != 1 {
		t.Errorf("%+v", it)
	}
	if it = FromInfo(p, map[string]any{"kind": "exfat"}); it.NotStoredForPkg != 0 {
		t.Errorf("%+v", it)
	}
}

// pkg names and room (Ruling 3).
func TestPkgNames(t *testing.T) {
	it := item("Copper Vale", "PPSA01234", 10)
	if got := PkgNameAs(it, DefaultTemplate); got != "Copper Vale [PPSA01234].pkg" {
		t.Errorf("%q", got)
	}
	long := item(strings.Repeat("é", 100), "PPSA01234", 10)
	got := PkgNameAs(long, DefaultTemplate)
	if stem := strings.TrimSuffix(got, ".pkg"); len(stem) > ExfatStemMax || !strings.HasSuffix(stem, "[PPSA01234]") {
		t.Errorf("%q (%d bytes)", got, len(stem))
	}
	if !IsPkgName("A.PKG") || IsPkgName("A.pkg.part") {
		t.Error("IsPkgName")
	}
	// the room: a large game in few files has room for what grows with its size (the outer digests and the block
	// records), and each file adds its own
	big := Item{OriginalSize: 500 * gib, Files: 3}
	if room := pkgRoom(big); room < big.OriginalSize+big.OriginalSize/1024+64*mib {
		t.Errorf("room of 500 GiB in 3 files: %d", room)
	}
	more := big
	more.Files = 1000
	if pkgRoom(more) < pkgRoom(big)+997*128*1024 {
		t.Errorf("room of 500 GiB in 1000 files: %d, of 3: %d", pkgRoom(more), pkgRoom(big))
	}
	if unpacked := (Item{OriginalSize: 10 * gib, UnpackedSize: 40 * gib, Files: 3}); pkgRoom(unpacked) < 40*gib+40*gib/1024+64*mib {
		t.Errorf("room of a game packed already, 40 GiB unpacked: %d", pkgRoom(unpacked))
	}
}

// A game To .pkg: the game's own files only (Ruling 2): its threads, the leftovers left out, the FPKG passcode when
// Settings has one; never a level, packs, runtime, DLC or repair data; its room is a package's (Ruling 3).
func TestPlanPkg(t *testing.T) {
	useImages(t)
	usePkg(t, true)
	t.Cleanup(func() { core.SetPasscode("") })
	core.SetPasscode("")
	it := item("Copper Vale", "PPSA01234", 8*gib)
	it.Path = filepath.Join(t.TempDir(), "Copper Vale")
	it.Files = 40
	it.Packed, it.Packs, it.HasZstdRuntime = true, "zstd", false
	dest := t.TempDir()
	o := Options{Mode: ModePerRow, Dest: dest, Level: 19, Threads: 4, KeepPacks: true, Runtime: "rt.sprx", Repair: 5}
	p := PlanTo([]Item{withTo(it, ToPkg)}, o, newFS())[0]
	out := filepath.Join(dest, "Copper Vale [PPSA01234].pkg")
	want := []string{"pack", it.Path, "-o", out + TmpSuffix, "--pkg", "--threads", "4", "--leave-out-leftovers"}
	if p.Mode != ModePkg || p.Block != "" || p.Out != out || p.Tmp != out+TmpSuffix || !slices.Equal(p.Args, want) {
		t.Errorf("the plan: %+v\nwant args %v", p, want)
	}
	if p.Need != pkgRoom(it) || len(p.Warnings) != 0 {
		t.Errorf("Need %d (room %d), warnings %v", p.Need, pkgRoom(it), p.Warnings)
	}
	for _, flag := range []string{"--level", "--keep-packs", "--dlc", "--runtime", "--pkg-level"} {
		if hasArg(p.Args, flag) {
			t.Errorf("given %s: %v", flag, p.Args)
		}
	}
	// the leftovers kept, a passcode set
	o.KeepLeftovers, o.Threads = true, 0
	pass := "ABCDEFGHIJKLMNOPQRSTUVWXYZ012345"
	core.SetPasscode(pass)
	p = PlanTo([]Item{withTo(it, ToPkg)}, o, newFS())[0]
	want = []string{"pack", it.Path, "-o", out + TmpSuffix, "--pkg", "--passcode", pass}
	if !slices.Equal(p.Args, want) {
		t.Errorf("args %v, want %v", p.Args, want)
	}
	// no repair data, though asked
	if OptionsFor(Options{Repair: 5}, ModePkg).Repair != 0 || takesRepair(ModePkg) {
		t.Error("a .pkg takes repair data")
	}
	// FAT32: a package over 4 GiB warns, then blocks, as the PFS modes do
	core.SetPasscode("")
	f := fakeFS{free: 1000 * gib, typ: "FAT32"}
	big := withTo(it, ToPkg)
	big.OriginalSize = 5 * gib
	o = Options{Mode: ModePerRow, Dest: dest, Level: 19}
	if p := PlanTo([]Item{big}, o, f)[0]; p.Block != "fat32_too_big_pkg" || !hasWarning(p, "fat32_pkg") || hasWarning(p, "fat32_pfs") {
		t.Errorf("5 GiB: %v, %q", p.Warnings, p.Block)
	}
	o.ContinueFat32 = true
	if p := PlanTo([]Item{big}, o, f)[0]; p.Block != "" || !hasWarning(p, "fat32_pkg") || hasArg(p.Args, "--max-file-size") {
		t.Errorf("going on: %v, %q, %v", p.Warnings, p.Block, p.Args)
	}
}

// A game To .pkg takes no DLC: it goes without them, warned dlc_not_in_pkg; the DLC row that would have gone inside it
// is blocked with the same code; no --dlc.
func TestPlanPkgDLC(t *testing.T) {
	useImages(t)
	usePkg(t, true)
	s := newSources(t)
	dlc := s.dlc
	dlc.Path = filepath.Join(t.TempDir(), "Copper Vale Extra")
	game := s.dump
	game.AddDLC, game.AddDLCSize = []string{dlc.Path}, 5*gib
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19, Threads: 4}
	plans := PlanTo([]Item{withTo(game, ToPkg), dlc}, o, newFS())
	if p := plans[0]; p.Mode != ModePkg || p.Block != "" || hasArg(p.Args, "--dlc") || !hasWarning(p, "dlc_not_in_pkg") ||
		hasWarning(p, "dlc_not_in_ffpfsc") || len(p.Item.AddDLC) != 0 || p.Item.AddDLCSize != 0 || p.Need != pkgRoom(game) {
		t.Errorf("the game To .pkg: %+v", p)
	}
	if p := plans[1]; p.Block != "dlc_not_in_pkg" || p.Args != nil || p.Mode != "" {
		t.Errorf("its DLC: %+v", p)
	}
	if p := PlanTo([]Item{withTo(s.dump, ToPkg)}, o, newFS())[0]; hasWarning(p, "dlc_not_in_pkg") {
		t.Errorf("no DLC: %+v", p)
	}
}

// pkgRun plans and runs one game To .pkg with the fake engine, failing as fail says.
func pkgPlan(t *testing.T, fail string, it Item, o Options) (Plan, Options) {
	t.Helper()
	useImages(t)
	usePkg(t, true)
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, fail)
	t.Setenv(fakecore.SkippedEnv, "")
	o.Mode = ModePkg
	if o.Dest == "" {
		o.Dest = t.TempDir()
	}
	return PlanCompress([]Item{it}, o, newFS())[0], o
}

// Each refusal of the engine says its own detail, leaves nothing at the destination and keeps the original. The
// engine's bad_input of a dump (its param.json is not JSON) is its own reason, in its words: never a damaged MaxPack
// image, which only a MaxPack image's bad_input says.
func TestRunPkgFailures(t *testing.T) {
	for fail, want := range map[string]string{
		"bad_names": "bad_names_pkg:3", "not_a_game": "pkg_not_a_game", "not_whole": "pkg_not_whole",
		"bad_input": "pkg_bad_input:sce_sys/param.json is not valid JSON", "unsigned_executables": "pkg_unsigned_executables",
		"no_licence": "pkg_no_licence", "no_keystone": "pkg_no_keystone", "too_big": "pkg_too_big", "verify_failed": "verify_failed",
	} {
		it, bin := dumpSource(t)
		p, o := pkgPlan(t, fail, it, Options{Originals: OriginalsDelete})
		rec := newRecorder()
		var said []BadName
		r := &Runner{Core: os.Args[0], OnItem: rec.item, OnNames: func(_ int, names []BadName) { said = names }}
		r.Run(context.Background(), []Plan{p}, o)
		if state, detail := rec.last(0); state != StateError || detail != want {
			t.Errorf("%s: %s %q, want %q", fail, state, detail, want)
		}
		if fail == "bad_names" && len(said) != 3 {
			t.Errorf("names %+v", said)
		}
		if !gone(p.Out) || !gone(p.Tmp) || !untouched(it, bin) {
			t.Errorf("%s: left: Out %v, Tmp %v, original kept %v", fail, !gone(p.Out), !gone(p.Tmp), untouched(it, bin))
		}
	}
	// a MaxPack .exfat whose bad_input is that it does not match its maxpack.sums: the source is damaged
	s := newSources(t)
	p, o := pkgPlan(t, "bad_input", s.mine, Options{})
	if p.Block != "" || !maxpackImage(p.Item) {
		t.Fatalf("a MaxPack .exfat to .pkg: %+v", p)
	}
	rec := newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if state, detail := rec.last(0); state != StateError || detail != "pkg_source_damaged" {
		t.Errorf("a MaxPack .exfat, bad_input: %s %q", state, detail)
	}
	// what the engine said, on one line and one part of a detail; nothing said, nothing
	if got := engineError("Packing:  10.0 %\r\nerror: a; b\n(nothing is left written in x)\n"); got != "a, b" {
		t.Errorf("engineError: %q", got)
	}
	if got := engineError("warning: something\n"); got != "" {
		t.Errorf("engineError of no error: %q", got)
	}
}

// A package is packed and read back by the engine (its two phases): the states are packing, verifying, then ok.
func TestRunPkgSteps(t *testing.T) {
	p, o := pkgPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{Repair: 5})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if got := strings.Join(rec.states[0], ","); got != "waiting,packing,verifying,ok" || sum.Done != 1 || sum.Protected != 0 {
		t.Fatalf("states %s, %+v (%q)", got, sum, rec.details[0])
	}
	if data, err := os.ReadFile(p.Out); err != nil || filepath.Ext(p.Out) != ".pkg" || len(data) == 0 {
		t.Errorf("Out %s: %q %v", p.Out, data, err)
	}
	if !gone(p.Tmp) {
		t.Errorf("Tmp is still there: %s", p.Tmp)
	}
}

// The package that may pass 450 GiB with its add-on space says so: the end event's over_450_gib is the row's
// pkg_over_450.
func TestRunPkgWarning(t *testing.T) {
	p, o := pkgPlan(t, "over_450_gib", item("Copper Vale", "PPSA01234", 10), Options{})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if state, detail := rec.last(0); state != StateOK || !hasPart(detail, "pkg_over_450") || sum.Done != 1 {
		t.Errorf("%s %q, %+v", state, detail, sum)
	}
	p, o = pkgPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{})
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if _, detail := rec.last(0); hasPart(detail, "pkg_over_450") {
		t.Errorf("no warning: %q", detail)
	}
}

// One queue with Delete originals on, a dump and a .p5z To .pkg: the dump loses its original once the package is made
// and read back; the .p5z keeps it.
func TestRunPkgOriginals(t *testing.T) {
	useImages(t)
	usePkg(t, true)
	bin := &fakeBin{}
	useBin(t, bin)
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, "")
	t.Setenv(fakecore.SkippedEnv, "")
	s := newSources(t)
	s.dump.Name = "Copper Vale Dump"
	p5z := p5zItem(t, "Copper Vale P5z.p5z", 4096)
	p5z.Name = "Copper Vale P5z"
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Originals: OriginalsDelete, Level: 19}
	plans := PlanTo([]Item{withTo(s.dump, ToPkg), withTo(p5z, ToPkg)}, o, newFS())
	for i, p := range plans {
		if p.Block != "" || p.Mode != ModePkg || hasWarning(p, "duplicate_target") {
			t.Fatalf("%d: %+v", i, p)
		}
	}
	rec := newRecorder()
	atEnd := ""
	r := &Runner{Core: os.Args[0], OnItem: func(i int, state, detail string) {
		rec.item(i, state, detail)
		if i == 0 && state == StateVerifying {
			atEnd = strings.Join(bin.deleted, ",")
		}
	}}
	sum := r.Run(context.Background(), plans, o)
	if sum.Done != 2 || sum.Deleted != 1 || sum.Trashed+sum.Kept != 0 {
		t.Errorf("%+v %v %v", sum, rec.states, rec.details)
	}
	if !slices.Equal(bin.deleted, []string{s.dump.Path}) || !gone(s.dump.Path) || gone(p5z.Path) {
		t.Errorf("deleted %v, trashed %v", bin.deleted, bin.trashed)
	}
	if atEnd != "" {
		t.Errorf("the dump went before its package was read back: %q", atEnd)
	}
	for _, top := range sum.Top {
		if top.Name == p5z.Name {
			t.Errorf("the .p5z made a .pkg is in Top: %+v", sum.Top)
		}
	}
	for i, p := range plans {
		if gone(p.Out) || !gone(p.Tmp) {
			t.Errorf("%d: Out %s gone %v, Tmp left %v", i, p.Out, gone(p.Out), !gone(p.Tmp))
		}
	}
	if !LosesOriginal(s.dump, ModePkg) || LosesOriginal(p5z, ModePkg) || !Compresses(ModePkg) {
		t.Error("LosesOriginal / Compresses")
	}
}

// An end of a package that does not say how many files of the dump it left out (no left_out) keeps the original
// (fail closed), with the note of one that left some out, and the log says why.
func TestRunPkgKeepsOriginalLeftOutUnsaid(t *testing.T) {
	t.Setenv(fakecore.PkgLeftOutEnv, "none")
	it, bin := dumpSource(t)
	p, o := pkgPlan(t, "", it, Options{Originals: OriginalsDelete})
	rec := newRecorder()
	var logged []string
	r := &Runner{Core: os.Args[0], OnItem: rec.item, Log: func(line string) { logged = append(logged, line) }}
	sum := r.Run(context.Background(), []Plan{p}, o)
	state, detail := rec.last(0)
	if state != StateOK || !hasPart(detail, "original_kept_not_stored") || strings.Contains(detail, "files_skipped") ||
		!untouched(it, bin) || sum.Kept != 1 || sum.Deleted+sum.Trashed != 0 {
		t.Errorf("no left_out: %s %q, %+v", state, detail, sum)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "did not say how many of its files") || !strings.Contains(logged[0], "(left_out missing)") {
		t.Errorf("the log: %q", logged)
	}
}

// A package leaves out files of the dump (left_out): then the dump is the only copy of them and stays, with the note
// an .ffpfsc's files_skipped gives, also with Keep leftovers on; with none left out it goes.
func TestRunPkgKeepsOriginalLeftOut(t *testing.T) {
	for _, c := range []struct {
		leftOut      string
		keepLeftover bool
		kept         bool
	}{{"0", false, false}, {"3", false, true}, {"3", true, true}, {"0", true, false}} {
		t.Setenv(fakecore.PkgLeftOutEnv, c.leftOut)
		it, bin := dumpSource(t)
		p, o := pkgPlan(t, "", it, Options{Originals: OriginalsDelete, KeepLeftovers: c.keepLeftover})
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		state, detail := rec.last(0)
		if c.kept {
			if state != StateOK || !hasPart(detail, "original_kept_not_stored") || !hasPart(detail, "files_skipped:3") || !untouched(it, bin) || sum.Kept != 1 || sum.Deleted != 0 {
				t.Errorf("left_out %s, keep leftovers %v: %s %q, %+v", c.leftOut, c.keepLeftover, state, detail, sum)
			}
		} else if state != StateOK || hasPart(detail, "original_kept_not_stored") || !gone(it.Path) || sum.Deleted != 1 || sum.Saved == 0 {
			t.Errorf("left_out %s, keep leftovers %v: %s %q, %+v", c.leftOut, c.keepLeftover, state, detail, sum)
		}
	}
}
