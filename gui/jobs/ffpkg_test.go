// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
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

// ufs2Head is how the stand-in engine begins a .ffpkg it writes.
var ufs2Head = []byte("\x19\x01\x54\x19UFS2 ")

// ffpkgPlan plans a game to a .ffpkg for the stand-in engine in mode exfat, which fails as fail says ("" ends well).
func ffpkgPlan(t *testing.T, fail string, it Item, o Options) (Plan, Options) {
	t.Helper()
	useFfpkg(t, true)
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, fail)
	o.Mode = ModeFfpkg
	if o.Dest == "" {
		o.Dest = t.TempDir()
	}
	return PlanCompress([]Item{it}, o, newFS())[0], o
}

// A game to a .ffpkg is packed, read back by the engine, verified by the window and given its repair data, as one
// to an .exfat; a .p5z and an .exfat MaxPack made are converted to one, read back and verified.
func TestRunFfpkgSteps(t *testing.T) {
	t.Setenv(fakecore.Par2Env, "makes")
	t.Setenv(fakecore.SkippedEnv, "")
	p, o := ffpkgPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{Repair: 5})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if got := strings.Join(rec.states[0], ","); got != "waiting,packing,reading_back,verifying,protecting,ok" || sum.Done != 1 || sum.Protected != 1 {
		t.Fatalf("states %s, %+v (%q)", got, sum, rec.details[0])
	}
	if data, err := os.ReadFile(p.Out); err != nil || !IsFfpkgName(p.Out) || !bytes.HasPrefix(data, ufs2Head) {
		t.Errorf("Out %s: %q %v", p.Out, data, err)
	}
	if files := par2.Files(p.Out); len(files) != 2 {
		t.Errorf("the set of the image: %v", files)
	}
	if info := par2.Inspect(p.Out); info.State != par2.StateMatch {
		t.Errorf("the set of the image is not its own: %+v", info)
	}
	if !gone(p.Tmp) {
		t.Errorf("Tmp is still there: %s", p.Tmp)
	}
	for name, it := range map[string]Item{
		"p5z":  p5zItem(t, "Copper Vale [PPSA01234].p5z", 4096),
		"mine": exfatItem(t, "Copper Vale [PPSA01234].exfat", true),
	} {
		o := Options{Mode: ModeConvertFfpkg, Threads: 2}
		p := PlanConvert([]Item{it}, o, newFS())[0]
		if p.Block != "" {
			t.Fatalf("%s: %+v", name, p)
		}
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		if got := strings.Join(rec.states[0], ","); got != "waiting,converting,reading_back,verifying,ok" || sum.Done != 1 {
			t.Errorf("%s: states %s, %+v (%q)", name, got, sum, rec.details[0])
		}
		if data, err := os.ReadFile(p.Out); err != nil || !IsFfpkgName(p.Out) || !bytes.HasPrefix(data, ufs2Head) {
			t.Errorf("%s: Out %s: %q %v", name, p.Out, data, err)
		}
	}
}

// The names a .ffpkg cannot hold are told and counted with the .ffpkg's code, what is not a game is the .ffpkg's,
// and an image the engine did not read back as it wrote it is verify_failed: nothing is left of any. A game to an
// .exfat keeps the .exfat's codes.
func TestRunFfpkgBadNames(t *testing.T) {
	for _, c := range []struct {
		mode       Mode
		fail, want string
	}{
		{ModeFfpkg, "bad_names", "bad_names_ffpkg:3"}, {ModeFfpkg, "not_a_game", "ffpkg_not_a_game"},
		{ModeFfpkg, "verify_failed", "verify_failed"},
		{ModeExfat, "bad_names", "bad_names:3"}, {ModeExfat, "not_a_game", "exfat_not_a_game"},
	} {
		p, o := ffpkgPlan(t, c.fail, item("Copper Vale", "PPSA01234", 10), Options{})
		if c.mode == ModeExfat {
			p, o = exfatPlan(t, c.fail, item("Copper Vale", "PPSA01234", 10), Options{})
		}
		rec := newRecorder()
		var said []BadName
		r := &Runner{Core: os.Args[0], OnItem: rec.item, OnNames: func(_ int, names []BadName) { said = names }}
		r.Run(context.Background(), []Plan{p}, o)
		if state, detail := rec.last(0); state != StateError || detail != c.want {
			t.Errorf("%s %s: %s %q", c.mode, c.fail, state, detail)
		}
		if c.fail == "bad_names" && len(said) != 3 {
			t.Errorf("%s: names %+v", c.mode, said)
		}
		if !gone(p.Out) || !gone(p.Tmp) {
			t.Errorf("%s %s: left: Out %v, Tmp %v", c.mode, c.fail, !gone(p.Out), !gone(p.Tmp))
		}
	}
}

// A .ffpkg cancelled while the engine reads it back, with what it wrote still there, leaves nothing.
func TestRunFfpkgCancelLeavesNothing(t *testing.T) {
	it, bin := dumpSource(t)
	p, o := ffpkgPlan(t, "waits", it, Options{Originals: OriginalsDelete})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := newRecorder()
	written := false
	r := &Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: func(_ int, e core.Event) {
		if e.Phase == "verifying" {
			_, err := os.Stat(p.Tmp)
			written = written || err == nil
			cancel()
		}
	}}
	sum := r.Run(ctx, []Plan{p}, o)
	if state, detail := rec.last(0); sum.Cancelled != 1 || state != StateCancelled || detail != "cancelled" || !slices.Contains(rec.states[0], StateReadingBack) {
		t.Errorf("%+v %s %q, states %v", sum, state, detail, rec.states[0])
	}
	if !written {
		t.Error("nothing was written before the cancel")
	}
	if !gone(p.Out) || !gone(p.Tmp) {
		t.Errorf("left: Out %v, Tmp %v", !gone(p.Out), !gone(p.Tmp))
	}
	if !untouched(it, bin) {
		t.Errorf("the original: %+v", bin)
	}
}

// With Delete originals and repair data on, in one Convert queue, only a game compressed to a .ffpkg loses its
// original, once verified; a .p5z and an .exfat MaxPack made converted to a .ffpkg, and a .ffpkg MaxPack made
// converted to an .exfat, are as they were, with no repair data, and none of them is given a level.
func TestRunFfpkgOriginals(t *testing.T) {
	useFfpkg(t, true)
	bin := &fakeBin{}
	useBin(t, bin)
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, "")
	t.Setenv(fakecore.CallsEnv, calls)
	t.Setenv(fakecore.SkippedEnv, "")
	t.Setenv(fakecore.Par2Env, "makes")
	s := newSources(t)
	s.dump.Name = "Copper Vale Dump"
	p5z := p5zItem(t, "Copper Vale P5z.p5z", 4096)
	mine := exfatItem(t, "Copper Vale Mine.exfat", true)
	mineF := ffpkgItem(t, "Copper Vale MineF.ffpkg", true)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	sums := map[string][32]byte{}
	for _, path := range []string{p5z.Path, mine.Path, mineF.Path} {
		os.Chtimes(path, old, old)
		sums[path], _ = fileState(t, path)
	}
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Originals: OriginalsDelete, Repair: 5, Level: 19}
	plans := PlanTo([]Item{withTo(s.dump, ToFfpkg), withTo(p5z, ToFfpkg), withTo(mine, ToFfpkg), withTo(mineF, ToExfat)}, o, newFS())
	for i, want := range []Mode{ModeFfpkg, ModeConvertFfpkg, ModeConvertFfpkg, ModeConvert} {
		if p := plans[i]; p.Block != "" || p.Mode != want || hasWarning(p, "duplicate_target") {
			t.Fatalf("%d: %+v", i, p)
		}
	}
	rec := newRecorder()
	atVerify := map[int]string{}
	r := &Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: func(i int, state, detail string) {
		rec.item(i, state, detail)
		if state == StateVerifying {
			atVerify[i] = strings.Join(bin.deleted, ",")
		}
	}}
	sum := r.Run(context.Background(), plans, o)
	if sum.Done != 4 || sum.Deleted != 1 || sum.Trashed+sum.Kept != 0 || sum.Protected != 1 {
		t.Errorf("%+v %v %v", sum, rec.states, rec.details)
	}
	if !slices.Equal(bin.deleted, []string{s.dump.Path}) || len(bin.trashed) != 0 || !gone(s.dump.Path) {
		t.Errorf("deleted %v, trashed %v", bin.deleted, bin.trashed)
	}
	if v, ok := atVerify[0]; !ok || v != "" {
		t.Errorf("deleted at its verify: %q (%v)", v, ok)
	}
	for path, sum := range sums {
		if got, at := fileState(t, path); got != sum || !at.Equal(old) {
			t.Errorf("%s changed (%v)", path, at)
		}
	}
	for i, p := range plans {
		if gone(p.Out) {
			t.Errorf("%d: nothing at %s", i, p.Out)
		}
		if files := par2.Files(p.Out); (i == 0) != (len(files) > 0) {
			t.Errorf("%d: repair data %v", i, files)
		}
	}
	for i, p := range plans {
		if files := par2.Files(p.Item.Path); i > 0 && len(files) > 0 {
			t.Errorf("%d: the source got repair data %v", i, files)
		}
	}
	logged, _ := os.ReadFile(calls)
	for _, line := range strings.Split(string(logged), "\n") {
		for _, p := range plans[1:] {
			if strings.HasPrefix(line, "pack\t"+p.Item.Path+"\t") && strings.Contains(line, "--level") {
				t.Errorf("a conversion given a level: %q", line)
			}
		}
	}
	if !strings.Contains(string(logged), "pack\t"+s.dump.Path+"\t") || strings.Count(string(logged), "pack\t") != 4 {
		t.Errorf("the calls: %q", logged)
	}
}

// With Delete originals, a game whose .ffpkg lacks files of it keeps its original, as one to an .exfat does.
func TestRunFfpkgKeepsOriginalNotStored(t *testing.T) {
	t.Setenv(fakecore.SkippedEnv, "2")
	it, bin := dumpSource(t)
	p, o := ffpkgPlan(t, "", it, Options{Originals: OriginalsDelete})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	state, detail := rec.last(0)
	if state != StateOK || !hasPart(detail, "files_skipped:2") || !hasPart(detail, "original_kept_not_stored") || !untouched(it, bin) || sum.Kept != 1 {
		t.Errorf("%s %q, %+v, %+v", state, detail, bin, sum)
	}
}

// A .ffpkg made again over one, without repair data: the old one's set goes with it, as an .exfat's does.
func TestRunFfpkgReplacesItsSet(t *testing.T) {
	t.Setenv(fakecore.Par2Env, "makes")
	p, o := ffpkgPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{Repair: 5})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if sum.Protected != 1 || par2.Inspect(p.Out).State != par2.StateMatch {
		t.Fatalf("%+v (%q), the set %+v", sum, rec.details[0], par2.Inspect(p.Out))
	}
	o.Repair = 0
	again := PlanCompress([]Item{p.Item}, o, newFS())[0]
	if files := par2.Files(p.Out); len(again.Replace) == 0 || len(files) != 2 {
		t.Fatalf("Replace %v, the set %v", again.Replace, files)
	}
	on, state, detail := lastDetail()
	(&Runner{Core: os.Args[0], OnItem: on}).Run(context.Background(), []Plan{again}, o)
	if *state != StateOK || len(par2.Files(p.Out)) != 0 || gone(p.Out) {
		t.Errorf("%s %q, the set %v", *state, *detail, par2.Files(p.Out))
	}
}

// A .ffpkg MaxPack made is verified; one of another tool has no maxpack.sums to be verified against.
func TestPlanVerifyFfpkg(t *testing.T) {
	useFfpkg(t, true)
	s := newSources(t)
	plans := PlanVerify([]Item{s.mineF, s.otherF})
	if p := plans[0]; p.Block != "" || strings.Join(p.Args, " ") != "verify "+s.mineF.Path {
		t.Errorf("mineF: %+v", p)
	}
	if p := plans[1]; p.Block != "not_maxpack" || p.Args != nil {
		t.Errorf("otherF: %+v", p)
	}
}

// A .ffpkg MaxPack made unpacks to its original dump; it is no folder for the console to make (it is the console's
// already: "ffpkg_is_folder"), and one of another tool is never unpacked.
func TestPlanDecompressFfpkg(t *testing.T) {
	useFfpkg(t, true)
	s := newSources(t)
	o := Options{Mode: ModeOriginal, Dest: t.TempDir()}
	p := PlanDecompress([]Item{s.mineF}, o, newFS())[0]
	if want := "unpack " + s.mineF.Path + " --original -o " + p.Tmp; p.Block != "" || p.Tmp == "" || strings.Join(p.Args, " ") != want {
		t.Errorf("mineF to its original: %+v", p)
	}
	if p := PlanDecompress([]Item{s.otherF}, o, newFS())[0]; p.Block != "not_maxpack" || p.Args != nil {
		t.Errorf("otherF: %+v", p)
	}
	o.Mode = ModeConsole
	if p := PlanDecompress([]Item{s.mineF}, o, newFS())[0]; p.Block != "ffpkg_is_folder" || p.Args != nil {
		t.Errorf("mineF to a folder: %+v", p)
	}
}

// A .ffpkg MaxPack made gets repair data; one of another tool cannot be verified, so it gets none.
func TestPlanProtectFfpkg(t *testing.T) {
	useFfpkg(t, true)
	s := newSources(t)
	plans := PlanProtect([]Item{s.mineF, s.otherF}, Options{Repair: 5}, newFS())
	if p := plans[0]; p.Block != "" || !isProtectable(s.mineF) || p.Need == 0 {
		t.Errorf("mineF: %+v", p)
	}
	if p := plans[1]; p.Block != "not_p5z" || isProtectable(s.otherF) {
		t.Errorf("otherF: %+v", p)
	}
}

// A MaxPack image whose kind and extension disagree (a UFS2 one named .exfat, an exFAT one named .ffpkg) is not
// sent nor given repair data, is offered no conversion PlanConvert would block, and Rename gives it the extension
// of its kind (a .ffpkg's stem at most 63 bytes).
func TestFfpkgByKindAndName(t *testing.T) {
	useFfpkg(t, true)
	ufs2 := ffpkgItem(t, "x.exfat", true)
	ufs2.Name = strings.Repeat("c", 100)
	exfat := exfatItem(t, "x.ffpkg", true)
	o := sendOptions()
	for name, it := range map[string]Item{"ufs2 named .exfat": ufs2, "exfat named .ffpkg": exfat} {
		if isSendable(it) || PlanSend([]Item{it}, o)[0].Block != "not_sendable" {
			t.Errorf("%s is sent", name)
		}
		if isProtectable(it) || PlanProtect([]Item{it}, Options{Repair: 5}, newFS())[0].Block != "not_p5z" {
			t.Errorf("%s gets repair data", name)
		}
		dests := Destinations(it)
		if !slices.Equal(dests, []string{ToP5z, ToFolder, ToOriginal}) {
			t.Errorf("%s: Destinations %v", name, dests)
		}
		for _, to := range dests {
			p := PlanTo([]Item{withTo(it, to)}, Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19}, newFS())[0]
			if p.Block == "not_p5z" || p.Block == "no_destination" {
				t.Errorf("%s To %s is offered and blocked %q", name, to, p.Block)
			}
		}
		if mode, _ := PairMode(it, ToExfat); mode == ModeConvert {
			t.Errorf("%s: To .exfat is a conversion", name)
		}
		if mode, _ := PairMode(it, ToFfpkg); mode == ModeConvertFfpkg {
			t.Errorf("%s: To .ffpkg is a conversion", name)
		}
	}
	got := newName(ufs2, DefaultTemplate)
	if stem := strings.TrimSuffix(got, ".ffpkg"); stem == got || len(stem) > ExfatStemMax || !strings.HasSuffix(stem, "[PPSA01234]") {
		t.Errorf("the ufs2 one renamed: %q", got)
	}
	if got := newName(exfat, DefaultTemplate); got != "Copper Vale [PPSA01234].exfat" {
		t.Errorf("the exfat one renamed: %q", got)
	}
}

// Renaming a .ffpkg takes its repair data with it, as an .exfat's.
func TestRenameFfpkgMovesSet(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "x.ffpkg")
	for _, name := range []string{"x.ffpkg", "x.ffpkg.par2", "x.ffpkg.vol0+1.par2"} {
		os.WriteFile(filepath.Join(d, name), []byte(name), 0o644)
	}
	it := Item{Kind: "ufs2", Path: path, Name: "Copper Vale", TitleID: "PPSA01234", MaxpackImage: true}
	plans := PlanRename([]Item{it}, DefaultTemplate)
	to := filepath.Join(d, "Copper Vale [PPSA01234].ffpkg")
	want := []Move{{From: path + ".par2", To: to + ".par2"}, {From: path + ".vol0+1.par2", To: to + ".vol0+1.par2"}}
	if plans[0].Block != "" || plans[0].To != to || !slices.Equal(plans[0].Set, want) {
		t.Fatalf("%+v", plans[0])
	}
	if results := Rename(plans); results[0].State != StateOK {
		t.Fatalf("%+v", results[0])
	}
	if got := strings.Join(names(t, d), "|"); got != "Copper Vale [PPSA01234].ffpkg|Copper Vale [PPSA01234].ffpkg.par2|Copper Vale [PPSA01234].ffpkg.vol0+1.par2" {
		t.Errorf("%s", got)
	}
}
