// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"bytes"
	"context"
	"encoding/binary"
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

// pfsHead is how the stand-in engine begins an .ffpfs or an .ffpfsc it writes: a PFS header, version 2 and the magic.
var pfsHead = binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint64(nil, 2), 20130315)

// pfsPlan plans a game to an .ffpfs (ModeFfpfs) or an .ffpfsc (ModeFfpfsc) for the stand-in engine in mode exfat,
// which fails as fail says ("" ends well).
func pfsPlan(t *testing.T, mode Mode, fail string, it Item, o Options) (Plan, Options) {
	t.Helper()
	useImages(t)
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, fail)
	o.Mode = mode
	if o.Dest == "" {
		o.Dest = t.TempDir()
	}
	return PlanCompress([]Item{it}, o, newFS())[0], o
}

// A game to an .ffpfs or an .ffpfsc is packed, read back by the engine, verified by the window and given its repair
// data, as one to an .exfat; a .p5z and an .exfat MaxPack made are converted to an .ffpfs, read back and verified.
func TestRunPfsSteps(t *testing.T) {
	t.Setenv(fakecore.Par2Env, "makes")
	t.Setenv(fakecore.SkippedEnv, "")
	for _, mode := range []Mode{ModeFfpfs, ModeFfpfsc} {
		p, o := pfsPlan(t, mode, "", item("Copper Vale", "PPSA01234", 10), Options{Repair: 5})
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		if got := strings.Join(rec.states[0], ","); got != "waiting,packing,reading_back,verifying,protecting,ok" || sum.Done != 1 || sum.Protected != 1 {
			t.Fatalf("%s: states %s, %+v (%q)", mode, got, sum, rec.details[0])
		}
		if data, err := os.ReadFile(p.Out); err != nil || filepath.Ext(p.Out) != imageFormats[mode].ext || !bytes.HasPrefix(data, pfsHead) {
			t.Errorf("%s: Out %s: %q %v", mode, p.Out, data, err)
		}
		if set := par2.Inspect(p.Out); set.State != par2.StateMatch {
			t.Errorf("%s: the set of the image: %+v", mode, set)
		}
		if !gone(p.Tmp) {
			t.Errorf("%s: Tmp is still there: %s", mode, p.Tmp)
		}
	}
	for name, it := range map[string]Item{
		"p5z":  p5zItem(t, "Copper Vale [PPSA01234].p5z", 4096),
		"mine": exfatItem(t, "Copper Vale [PPSA01234].exfat", true),
	} {
		o := Options{Mode: ModeConvertFfpfs, Threads: 2}
		p := PlanConvert([]Item{it}, o, newFS())[0]
		if p.Block != "" {
			t.Fatalf("%s: %+v", name, p)
		}
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		if got := strings.Join(rec.states[0], ","); got != "waiting,converting,reading_back,verifying,ok" || sum.Done != 1 {
			t.Errorf("%s: states %s, %+v (%q)", name, got, sum, rec.details[0])
		}
		if data, err := os.ReadFile(p.Out); err != nil || !IsFfpfsName(p.Out) || !bytes.HasPrefix(data, pfsHead) {
			t.Errorf("%s: Out %s: %q %v", name, p.Out, data, err)
		}
	}
}

// The names a PFS image cannot hold are told and counted with the PFS's code, what is not a game is the PFS's, and an
// image the engine did not read back as it wrote it is verify_failed: nothing is left of any (Ruling 5).
func TestRunPfsBadNames(t *testing.T) {
	for _, mode := range []Mode{ModeFfpfs, ModeFfpfsc} {
		for fail, want := range map[string]string{"bad_names": "bad_names_pfs:3", "not_a_game": "pfs_not_a_game", "verify_failed": "verify_failed"} {
			p, o := pfsPlan(t, mode, fail, item("Copper Vale", "PPSA01234", 10), Options{})
			rec := newRecorder()
			var said []BadName
			r := &Runner{Core: os.Args[0], OnItem: rec.item, OnNames: func(_ int, names []BadName) { said = names }}
			r.Run(context.Background(), []Plan{p}, o)
			if state, detail := rec.last(0); state != StateError || detail != want {
				t.Errorf("%s %s: %s %q", mode, fail, state, detail)
			}
			if fail == "bad_names" && len(said) != 3 {
				t.Errorf("%s: names %+v", mode, said)
			}
			if !gone(p.Out) || !gone(p.Tmp) {
				t.Errorf("%s %s: left: Out %v, Tmp %v", mode, fail, !gone(p.Out), !gone(p.Tmp))
			}
		}
	}
}

// An .ffpfsc the engine refuses as its dump is not whole, or as its source is damaged, says so with codes of its own.
func TestRunFfpfscNotWhole(t *testing.T) {
	for fail, want := range map[string]string{"not_whole": "ffpfsc_not_whole", "bad_input": "ffpfsc_source_damaged"} {
		p, o := pfsPlan(t, ModeFfpfsc, fail, item("Copper Vale", "PPSA01234", 10), Options{})
		rec := newRecorder()
		(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		if state, detail := rec.last(0); state != StateError || detail != want {
			t.Errorf("%s: %s %q", fail, state, detail)
		}
		if !gone(p.Out) || !gone(p.Tmp) {
			t.Errorf("%s: left: Out %v, Tmp %v", fail, !gone(p.Out), !gone(p.Tmp))
		}
	}
}

// An .ffpfs or an .ffpfsc cancelled while the engine reads it back, with what it wrote still there, leaves nothing,
// and its original stays.
func TestRunPfsCancelLeavesNothing(t *testing.T) {
	for _, mode := range []Mode{ModeFfpfs, ModeFfpfsc} {
		it, bin := dumpSource(t)
		p, o := pfsPlan(t, mode, "waits", it, Options{Originals: OriginalsDelete})
		ctx, cancel := context.WithCancel(context.Background())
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
		cancel()
		if state, detail := rec.last(0); sum.Cancelled != 1 || state != StateCancelled || detail != "cancelled" || !slices.Contains(rec.states[0], StateReadingBack) {
			t.Errorf("%s: %+v %s %q, states %v", mode, sum, state, detail, rec.states[0])
		}
		if !written {
			t.Errorf("%s: nothing was written before the cancel", mode)
		}
		if !gone(p.Out) || !gone(p.Tmp) {
			t.Errorf("%s: left: Out %v, Tmp %v", mode, !gone(p.Out), !gone(p.Tmp))
		}
		if !untouched(it, bin) {
			t.Errorf("%s: the original: %+v", mode, bin)
		}
	}
}

// With Delete originals and repair data on, in one Convert queue (the Review Focus's): only the dump to an .ffpfsc and
// the MaxPack .ffpfsc to an .exfat, both compressed from a source that is no .p5z, lose their originals, once
// verified; the .p5z (to an .ffpfsc and to an .ffpfs) and the MaxPack .ffpfs converted to a .ffpkg keep bytes and
// date (Ruling 14). Repair data goes beside the three compressed, none beside the two conversions, and none of the
// first four is given a level.
func TestRunPfsOriginals(t *testing.T) {
	useImages(t)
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
	p5z.Name = "Copper Vale P5z"
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	sums := map[string][32]byte{}
	for _, path := range []string{p5z.Path, s.mineS.Path} {
		os.Chtimes(path, old, old)
		sums[path], _ = fileState(t, path)
	}
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Originals: OriginalsDelete, Repair: 5, Level: 19}
	plans := PlanTo([]Item{withTo(s.dump, ToFfpfsc), withTo(p5z, ToFfpfsc), withTo(p5z, ToFfpfs), withTo(s.mineS, ToFfpkg),
		withTo(s.mineC, ToExfat)}, o, newFS())
	for i, want := range []Mode{ModeFfpfsc, ModeFfpfsc, ModeConvertFfpfs, ModeConvertFfpkg, ModeExfat} {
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
	if sum.Done != 5 || sum.Deleted != 2 || sum.Trashed+sum.Kept != 0 || sum.Protected != 3 {
		t.Errorf("%+v %v %v", sum, rec.states, rec.details)
	}
	if !slices.Equal(bin.deleted, []string{s.dump.Path, s.mineC.Path}) || len(bin.trashed) != 0 || !gone(s.dump.Path) || !gone(s.mineC.Path) {
		t.Errorf("deleted %v, trashed %v", bin.deleted, bin.trashed)
	}
	// a .p5z made into an .ffpfsc keeps its source, as a conversion does: it saves nothing and is not in Top
	var topSaved uint64
	for _, top := range sum.Top {
		topSaved += top.Saved
		if top.Name == p5z.Name {
			t.Errorf("the .p5z made an .ffpfsc is in Top: %+v", sum.Top)
		}
	}
	if len(sum.Top) < 3 && topSaved != sum.Saved {
		t.Errorf("Saved %d is not what Top holds (%d): %+v", sum.Saved, topSaved, sum.Top)
	}
	// each original went after its own verify, never before
	if v0, ok0 := atVerify[0]; !ok0 || v0 != "" || atVerify[4] != s.dump.Path {
		t.Errorf("deleted at each verify %v", atVerify)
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
		if files := par2.Files(p.Out); (i == 0 || i == 1 || i == 4) != (len(files) > 0) {
			t.Errorf("%d (%s): repair data %v", i, p.Mode, files)
		}
	}
	logged, _ := os.ReadFile(calls)
	for _, line := range strings.Split(string(logged), "\n") {
		for _, p := range plans[:4] {
			if strings.HasPrefix(line, "pack\t"+p.Item.Path+"\t") && strings.Contains(line, "--level") {
				t.Errorf("given a level: %q", line)
			}
		}
	}
	if strings.Count(string(logged), "pack\t") != 5 {
		t.Errorf("the calls: %q", logged)
	}
}

// LosesOriginal is Compresses but for a .p5z made into an .ffpfsc, which keeps it (Ruling 14).
func TestLosesOriginal(t *testing.T) {
	p5z, dump := Item{Kind: "p5z"}, Item{Kind: "folder"}
	for _, c := range []struct {
		it   Item
		mode Mode
		want bool
	}{
		{dump, ModeFfpfsc, true}, {p5z, ModeFfpfsc, false}, {dump, ModeFfpfs, true}, {p5z, ModeConvertFfpfs, false},
		{dump, ModeExfat, true}, {dump, ModeOriginal, false}, {Item{Kind: "pfsc"}, ModeExfat, true}, {p5z, ModeFfpfs, true},
	} {
		if got := LosesOriginal(c.it, c.mode); got != c.want {
			t.Errorf("%s %s: %v", c.it.Kind, c.mode, got)
		}
	}
}

// With Delete originals, a game whose .ffpfs or .ffpfsc the verify does not say plainly how many files of it lacks
// (files_skipped missing or not a count), or says some, keeps its original, as one to an .exfat does.
func TestRunPfsKeepsOriginalNotStored(t *testing.T) {
	for _, mode := range []Mode{ModeFfpfs, ModeFfpfsc} {
		for _, skipped := range []string{"none", "-1", "2"} {
			t.Setenv(fakecore.SkippedEnv, skipped)
			it, bin := dumpSource(t)
			p, o := pfsPlan(t, mode, "", it, Options{Originals: OriginalsDelete})
			rec := newRecorder()
			sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
			state, detail := rec.last(0)
			if state != StateOK || !hasPart(detail, "original_kept_not_stored") || !untouched(it, bin) || sum.Kept != 1 || sum.Deleted != 0 {
				t.Errorf("%s, files_skipped %s: %s %q, %+v, %+v", mode, skipped, state, detail, bin, sum)
			}
		}
	}
}

// An .ffpfs or an .ffpfsc MaxPack made is verified; one of another tool has no maxpack.sums to be verified against
// (Ruling 6).
func TestPlanVerifyPfs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	plans := PlanVerify([]Item{s.mineS, s.mineC, s.otherS, s.otherC})
	for i, it := range []Item{s.mineS, s.mineC} {
		if p := plans[i]; p.Block != "" || strings.Join(p.Args, " ") != "verify "+it.Path {
			t.Errorf("%s: %+v", it.Path, p)
		}
	}
	for _, p := range plans[2:] {
		if p.Block != "not_maxpack" || p.Args != nil {
			t.Errorf("%s: %+v", p.Item.Path, p)
		}
	}
}

// An .ffpfs or an .ffpfsc MaxPack made unpacks to its original dump; neither makes a folder for the console (an
// .ffpfs is the console's already, an .ffpfsc holds the game's own files: Ruling 6), and one of another tool is never
// unpacked.
func TestPlanDecompressPfs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	o := Options{Mode: ModeOriginal, Dest: t.TempDir()}
	for _, it := range []Item{s.mineS, s.mineC} {
		p := PlanDecompress([]Item{it}, o, newFS())[0]
		if want := "unpack " + it.Path + " --original -o " + p.Tmp; p.Block != "" || p.Tmp == "" || strings.Join(p.Args, " ") != want {
			t.Errorf("%s to its original: %+v", it.Path, p)
		}
	}
	if p := PlanDecompress([]Item{s.otherC}, o, newFS())[0]; p.Block != "not_maxpack" || p.Args != nil {
		t.Errorf("otherC: %+v", p)
	}
	o.Mode = ModeConsole
	for _, c := range []struct {
		it   Item
		want string
	}{{s.mineS, "ffpfs_is_folder"}, {s.mineC, "ffpfsc_to_folder"}} {
		if p := PlanDecompress([]Item{c.it}, o, newFS())[0]; p.Block != c.want || p.Args != nil {
			t.Errorf("%s to a folder: %+v", c.it.Path, p)
		}
	}
}

// An .ffpfs or an .ffpfsc MaxPack made gets repair data; one of another tool cannot be verified, so it gets none.
func TestPlanProtectPfs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	plans := PlanProtect([]Item{s.mineS, s.mineC, s.otherS}, Options{Repair: 5}, newFS())
	for i, it := range []Item{s.mineS, s.mineC} {
		if p := plans[i]; p.Block != "" || !isProtectable(it) || p.Need == 0 {
			t.Errorf("%s: %+v", it.Path, p)
		}
	}
	if p := plans[2]; p.Block != "not_p5z" || isProtectable(s.otherS) {
		t.Errorf("otherS: %+v", p)
	}
}

// A MaxPack PFS image whose kind and extension disagree is not sent nor given repair data, and Rename gives it the
// extension of its kind, its stem at most 63 bytes.
func TestPfsByKindAndName(t *testing.T) {
	useImages(t)
	o := sendOptions()
	for name, c := range map[string]struct {
		it  Item
		ext string
	}{
		"pfs named .ffpfsc": {pfsItem(t, "x.ffpfsc", "pfs", "", true), ".ffpfs"},
		"pfsc named .ffpfs": {pfsItem(t, "x.ffpfs", "pfsc", "pfs", true), ".ffpfsc"},
		"pfs named .exfat":  {pfsItem(t, "x.exfat", "pfs", "", true), ".ffpfs"},
	} {
		it := c.it
		it.Name = strings.Repeat("c", 100)
		if isSendable(it) || PlanSend([]Item{it}, o)[0].Block != "not_sendable" {
			t.Errorf("%s is sent", name)
		}
		if isProtectable(it) || PlanProtect([]Item{it}, Options{Repair: 5}, newFS())[0].Block != "not_p5z" {
			t.Errorf("%s gets repair data", name)
		}
		got := newName(it, DefaultTemplate)
		if stem := strings.TrimSuffix(got, c.ext); stem == got || len(stem) > ExfatStemMax || !strings.HasSuffix(stem, "[PPSA01234]") {
			t.Errorf("%s renamed: %q", name, got)
		}
	}
}

// Renaming an .ffpfsc takes its repair data with it, as an .exfat's.
func TestRenamePfsMovesSet(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "x.ffpfsc")
	for _, name := range []string{"x.ffpfsc", "x.ffpfsc.par2", "x.ffpfsc.vol0+1.par2"} {
		os.WriteFile(filepath.Join(d, name), []byte(name), 0o644)
	}
	it := Item{Kind: "pfsc", Inner: "pfs", Path: path, Name: "Copper Vale", TitleID: "PPSA01234", MaxpackImage: true}
	plans := PlanRename([]Item{it}, DefaultTemplate)
	to := filepath.Join(d, "Copper Vale [PPSA01234].ffpfsc")
	want := []Move{{From: path + ".par2", To: to + ".par2"}, {From: path + ".vol0+1.par2", To: to + ".vol0+1.par2"}}
	if plans[0].Block != "" || plans[0].To != to || !slices.Equal(plans[0].Set, want) {
		t.Fatalf("%+v", plans[0])
	}
	if results := Rename(plans); results[0].State != StateOK {
		t.Fatalf("%+v", results[0])
	}
	if got := strings.Join(names(t, d), "|"); got != "Copper Vale [PPSA01234].ffpfsc|Copper Vale [PPSA01234].ffpfsc.par2|Copper Vale [PPSA01234].ffpfsc.vol0+1.par2" {
		t.Errorf("%s", got)
	}
}
