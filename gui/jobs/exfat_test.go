// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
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
	if made := uint64(2 << 30); exfat.Need != made+exfatRoom(made, 0) {
		t.Errorf("with 1 GiB of DLC: Need %d", exfat.Need)
	}
	o.Mode, o.Repair = ModeExfat, 5
	if base, p := 2<<30+exfatRoom(2<<30, 0), PlanCompress([]Item{packed}, o, newFS())[0]; p.Need != base+par2.SetSize(base, 5) {
		t.Errorf("with repair data: Need %d, expected %d", p.Need, base+par2.SetSize(base, 5))
	}
}

// The room an image takes beyond its game: the free clusters (0.5 %, 64 MiB to 512 MiB), the FAT, the rest, and a
// cluster of 64 KiB for each file it stores (the most the end of each file can leave unused).
func TestExfatRoom(t *testing.T) {
	for made, want := range map[uint64]uint64{1 << 30: 68222976, 100 << 30: 544473088, 0: 68157440} {
		if got := exfatRoom(made, 0); got != want {
			t.Errorf("exfatRoom(%d, 0) = %d, expected %d", made, got, want)
		}
		if got := exfatRoom(made, 18); got != want+18*65536 {
			t.Errorf("exfatRoom(%d, 18) = %d, expected %d", made, got, want+18*65536)
		}
		// at most 4096 files (256 MiB): info's files counts the packed ones too, which are not stored one by one
		for _, files := range []uint64{4096, 4097, 100000} {
			if got := exfatRoom(made, files); got != want+256*mib {
				t.Errorf("exfatRoom(%d, %d) = %d, expected %d", made, files, got, want+256*mib)
			}
		}
	}
	// a plan counts the files of its game
	d := t.TempDir()
	it := item("Copper Vale", "PPSA01234", 1<<30)
	it.Files = 500
	if p := PlanCompress([]Item{it}, Options{Mode: ModeExfat, Dest: d, Runtime: "R"}, newFS())[0]; p.Need != 1<<30+exfatRoom(1<<30, 500) {
		t.Errorf("Need %d, expected %d", p.Need, 1<<30+exfatRoom(1<<30, 500))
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

// The names the engine refuses, from its stderr: each line split at its last ": " (a name may hold ": " or "; "),
// whatever else is between them (its progress, written over itself with \r), and the first 100 of them kept.
func TestParseBadNames(t *testing.T) {
	stderr := "bad name: a: b.bin: forbidden_char\r\n\rVerifying the image: 50.0 %" + "\nbad name: x; y.bin: case_clash\n"
	for n := 0; n < 150; n++ {
		stderr += fmt.Sprintf("bad name: f%03d.bin: too_long\n", n)
	}
	names, total := parseBadNames(stderr)
	if len(names) < 2 || names[0] != (BadName{Path: "a: b.bin", Why: "forbidden_char"}) || names[1] != (BadName{Path: "x; y.bin", Why: "case_clash"}) {
		t.Fatalf("%+v", names[:min(3, len(names))])
	}
	if maxBadNames != 100 || len(names) != 100 || total != 152 || names[99] != (BadName{Path: "f097.bin", Why: "too_long"}) {
		t.Errorf("%d names of %d, the last %+v", len(names), total, names[len(names)-1])
	}
	if names, total := parseBadNames("error: io\n"); names != nil || total != 0 {
		t.Errorf("without a bad name: %+v %d", names, total)
	}
}

// exfatPlan plans a game to an .exfat for the stand-in engine in mode exfat, which fails as fail says ("" ends well).
func exfatPlan(t *testing.T, fail string, it Item, o Options) (Plan, Options) {
	t.Helper()
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, fail)
	o.Mode = ModeExfat
	if o.Dest == "" {
		o.Dest = t.TempDir()
	}
	return PlanCompress([]Item{it}, o, newFS())[0], o
}

// gone tells whether nothing is at path.
func gone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// An .exfat is packed, read back by the engine against its maxpack.sums (a step of its own, said at the first
// progress of that read), verified by the window, and only then takes its name.
func TestRunExfatSteps(t *testing.T) {
	p, o := exfatPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if got := strings.Join(rec.states[0], ","); got != "waiting,packing,reading_back,verifying,ok" || sum.Done != 1 {
		t.Fatalf("states %s, %+v (%q)", got, sum, rec.details[0])
	}
	if data, err := os.ReadFile(p.Out); err != nil || !bytes.HasPrefix(data, []byte("\xEB\x76\x90EXFAT   ")) {
		t.Errorf("Out: %q %v", data, err)
	}
	if !gone(p.Tmp) {
		t.Errorf("Tmp is still there: %s", p.Tmp)
	}
}

// The names an .exfat cannot hold are told (OnNames) before the error, which says how many there are; the engine
// writes nothing, and nothing is left.
func TestRunExfatBadNames(t *testing.T) {
	p, o := exfatPlan(t, "bad_names", item("Copper Vale", "PPSA01234", 10), Options{})
	rec := newRecorder()
	var said []BadName
	var before []string
	r := &Runner{Core: os.Args[0], OnItem: rec.item, OnNames: func(i int, names []BadName) {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		if i == 0 {
			said, before = names, append([]string{}, rec.states[0]...)
		}
	}}
	r.Run(context.Background(), []Plan{p}, o)
	if state, detail := rec.last(0); state != StateError || detail != "bad_names:3" {
		t.Errorf("%s %q", state, detail)
	}
	want := []BadName{{"a:b.bin", "forbidden_char"}, {"q?.bin", "forbidden_char"}, {"x/ä.bin", "case_clash"}}
	if !slices.Equal(said, want) || len(before) == 0 || slices.Contains(before, StateError) {
		t.Errorf("names %+v, told after %v", said, before)
	}
	if !gone(p.Out) || !gone(p.Tmp) {
		t.Errorf("left: Out %v, Tmp %v", !gone(p.Out), !gone(p.Tmp))
	}
}

// dumpSource is a dump of its own to compress (a folder in a TempDir, never the fixtures), for the tests that
// take originals away, and the stand-in of the recycle bin they go to.
func dumpSource(t *testing.T) (Item, *fakeBin) {
	t.Helper()
	bin := &fakeBin{}
	useBin(t, bin)
	source := filepath.Join(t.TempDir(), "Copper Vale")
	os.MkdirAll(filepath.Join(source, "sce_sys"), 0o755)
	os.WriteFile(filepath.Join(source, "eboot.bin"), []byte("the game"), 0o644)
	it := item("Copper Vale", "PPSA01234", 8)
	it.Path = source
	return it, bin
}

// untouched tells whether the original of it is there, and neither went to the recycle bin nor was deleted.
func untouched(it Item, bin *fakeBin) bool {
	return !gone(filepath.Join(it.Path, "eboot.bin")) && len(bin.trashed)+len(bin.deleted) == 0
}

// What is not a game is the window's exfat_not_a_game (its not_a_game is Update's), an image the engine did not
// read back as it wrote it is verify_failed, and one the window's verify finds damaged is verify_failed with what
// it found: nothing is left of any, and with Delete originals on, the original is never taken away.
func TestRunExfatRefusals(t *testing.T) {
	for fail, want := range map[string]string{"not_a_game": "exfat_not_a_game", "verify_failed": "verify_failed",
		"files_bad": "verify_failed: files_bad:1", "bad_names": "bad_names:3"} {
		it, bin := dumpSource(t)
		p, o := exfatPlan(t, fail, it, Options{Originals: OriginalsDelete})
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		if state, detail := rec.last(0); state != StateError || detail != want || sum.Failed != 1 {
			t.Errorf("%s: %s %q", fail, state, detail)
		}
		if !gone(p.Out) || !gone(p.Tmp) {
			t.Errorf("%s: left: Out %v, Tmp %v", fail, !gone(p.Out), !gone(p.Tmp))
		}
		if !untouched(it, bin) || sum.Trashed+sum.Deleted+sum.Kept != 0 {
			t.Errorf("%s: the original: %+v, %+v", fail, bin, sum)
		}
	}
}

// An .exfat cancelled while the engine reads it back, with what it wrote still there, leaves nothing; with Delete
// originals on, the original is never taken away.
func TestRunExfatCancelLeavesNothing(t *testing.T) {
	it, bin := dumpSource(t)
	p, o := exfatPlan(t, "waits", it, Options{Originals: OriginalsDelete})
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
	if !untouched(it, bin) || sum.Trashed+sum.Deleted+sum.Kept != 0 {
		t.Errorf("the original: %+v, %+v", bin, sum)
	}
}

// With Delete originals, an original whose .exfat lacks files of it (the window's verify skipped them: the dump's
// own ampr_emu.index, a fakelib/libSceAmpr.sprx the runtime replaced, which only a .p5z keeps) is never taken
// away, to the recycle bin or for good: it is counted as kept, and the row says why. So is one whose verify does
// not say plainly how many it skipped (no files_skipped, or not a whole number of none or more). One the image has
// whole goes.
func TestRunExfatKeepsOriginalNotStored(t *testing.T) {
	for _, c := range []struct {
		originals, skipped string
		note               string // the note of the files skipped, "" for none
	}{
		{OriginalsDelete, "2", "files_skipped:2"}, {OriginalsTrash, "2", "files_skipped:2"},
		{OriginalsDelete, "none", ""}, {OriginalsTrash, "none", ""}, {OriginalsDelete, "-1", ""}, {OriginalsDelete, "1.5", ""},
		{OriginalsDelete, `"2"`, ""}, {OriginalsDelete, "null", ""}, {OriginalsDelete, "1e300", ""},
	} {
		t.Setenv(fakecore.SkippedEnv, c.skipped)
		it, bin := dumpSource(t)
		p, o := exfatPlan(t, "", it, Options{Originals: c.originals})
		rec := newRecorder()
		var logged []string
		r := &Runner{Core: os.Args[0], OnItem: rec.item, Log: func(line string) { logged = append(logged, line) }}
		sum := r.Run(context.Background(), []Plan{p}, o)
		state, detail := rec.last(0)
		if state != StateOK || !hasPart(detail, "original_kept_not_stored") || !untouched(it, bin) || sum.Kept != 1 || sum.Trashed+sum.Deleted != 0 {
			t.Errorf("%s, files_skipped %s: %s %q, %+v, %+v", c.originals, c.skipped, state, detail, bin, sum)
		}
		// the log says why it stayed
		why := "of its files are not in"
		if c.note == "" {
			why = "did not say how many of its files it lacks (files_skipped " + map[string]string{"none": "missing"}[c.skipped]
		}
		if len(logged) != 1 || !strings.HasPrefix(logged[0], "Kept, ") || !strings.Contains(logged[0], why) || !strings.HasSuffix(logged[0], it.Path) {
			t.Errorf("%s, files_skipped %s: the log %q", c.originals, c.skipped, logged)
		}
		if strings.Contains(detail, "files_skipped") != (c.note != "") || c.note != "" && !hasPart(detail, c.note) {
			t.Errorf("%s, files_skipped %s: the note of the files skipped in %q", c.originals, c.skipped, detail)
		}
	}
	for _, originals := range []string{OriginalsDelete, OriginalsTrash} {
		t.Setenv(fakecore.SkippedEnv, "")
		it, _ := dumpSource(t)
		p, o := exfatPlan(t, "", it, Options{Originals: originals})
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		state, detail := rec.last(0)
		if state != StateOK || hasPart(detail, "original_kept_not_stored") || strings.Contains(detail, "files_skipped") || !gone(it.Path) ||
			sum.Trashed+sum.Deleted != 1 || sum.Kept != 0 {
			t.Errorf("%s, none skipped: %s %q, the source gone %v, %+v", originals, state, detail, gone(it.Path), sum)
		}
	}
}

// An .exfat gets its repair data as a .p5z does, last, and it is the image's own; a new image takes the set of the
// one it replaces away with it.
func TestRunExfatRepairData(t *testing.T) {
	t.Setenv(fakecore.Par2Env, "makes")
	p, o := exfatPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{Repair: 5})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
	if got := strings.Join(rec.states[0], ","); got != "waiting,packing,reading_back,verifying,protecting,ok" || sum.Protected != 1 {
		t.Fatalf("states %s, %+v (%q)", got, sum, rec.details[0])
	}
	if info := par2.Inspect(p.Out); info.State != par2.StateMatch {
		t.Errorf("the set of the image: %+v", info)
	}
	// made again over it, without repair data: its old set goes with it
	o.Repair = 0
	again := PlanCompress([]Item{p.Item}, o, newFS())[0]
	if files := par2.Files(p.Out); len(again.Replace) == 0 || len(files) != 2 {
		t.Fatalf("Replace %v, the set %v", again.Replace, files)
	}
	on, state, detail := lastDetail()
	(&Runner{Core: os.Args[0], OnItem: on}).Run(context.Background(), []Plan{again}, o)
	if *state != StateOK || len(par2.Files(p.Out)) != 0 {
		t.Errorf("%s %q, the set %v", *state, *detail, par2.Files(p.Out))
	}
}

// An .exfat MaxPack made, compressed again with Delete originals on: its repair data goes with it, once the new image
// is verified and in its place (to the recycle bin with it, or deleted for good with it); kept, the set stays.
func TestRunExfatOriginalTakesItsSet(t *testing.T) {
	for _, originals := range []string{OriginalsDelete, OriginalsTrash, OriginalsKeep} {
		t.Setenv(fakecore.Par2Env, "makes")
		t.Setenv(fakecore.SkippedEnv, "")
		first, o := exfatPlan(t, "", item("Copper Vale", "PPSA01234", 10), Options{Repair: 5})
		(&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: func(int, string, string) {}}).Run(context.Background(), []Plan{first}, o)
		set := par2.Files(first.Out)
		if len(set) != 2 {
			t.Fatalf("the set of the first image: %v", set)
		}
		bin := &fakeBin{}
		useBin(t, bin)
		source := Item{Path: first.Out, Kind: "exfat", Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 10, ImageSize: fileSize(first.Out),
			Packed: true, Packs: "zstd", MaxpackImage: true, HasZstdRuntime: true}
		p, o := exfatPlan(t, "", source, Options{Originals: originals})
		rec := newRecorder()
		(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{p}, o)
		state, detail := rec.last(0)
		if state != StateOK || gone(p.Out) {
			t.Fatalf("%s: %s %q", originals, state, detail)
		}
		left := par2.Files(first.Out)
		switch originals {
		case OriginalsKeep:
			if gone(first.Out) || len(left) != 2 {
				t.Errorf("kept: the image gone %v, its set %v", gone(first.Out), left)
			}
		case OriginalsTrash:
			if !gone(first.Out) || len(left) != 0 || !slices.Equal(bin.trashed, append([]string{first.Out}, set...)) {
				t.Errorf("to the recycle bin: %v, left %v (%q)", bin.trashed, left, detail)
			}
		default:
			if !gone(first.Out) || len(left) != 0 || !slices.Equal(bin.deleted, append([]string{first.Out}, set...)) {
				t.Errorf("deleted: %v, left %v (%q)", bin.deleted, left, detail)
			}
		}
	}
}

// Rename takes an .exfat's repair data with it, as a .p5z's.
func TestRenameExfatMovesSet(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "x.exfat")
	for _, name := range []string{"x.exfat", "x.exfat.par2", "x.exfat.vol0+1.par2"} {
		os.WriteFile(filepath.Join(d, name), []byte(name), 0o644)
	}
	it := Item{Kind: "exfat", Path: path, Name: "Copper Vale", TitleID: "PPSA01234"}
	plans := PlanRename([]Item{it}, DefaultTemplate)
	to := filepath.Join(d, "Copper Vale [PPSA01234].exfat")
	want := []Move{{From: path + ".par2", To: to + ".par2"}, {From: path + ".vol0+1.par2", To: to + ".vol0+1.par2"}}
	if plans[0].Block != "" || plans[0].To != to || !slices.Equal(plans[0].Set, want) {
		t.Fatalf("%+v", plans[0])
	}
	if results := Rename(plans); results[0].State != StateOK {
		t.Fatalf("%+v", results[0])
	}
	if got := strings.Join(names(t, d), "|"); got != "Copper Vale [PPSA01234].exfat|Copper Vale [PPSA01234].exfat.par2|Copper Vale [PPSA01234].exfat.vol0+1.par2" {
		t.Errorf("%s", got)
	}
}

// With the engine: an .exfat made of a game is one MaxPack made, read back as its own step; and a game whose names
// an image cannot hold says each of them.
func TestRealEngineExfat(t *testing.T) {
	engine, fixtures := needCore(t)
	it := describe(t, engine, filepath.Join(fixtures, "basic.exfat"))
	o := Options{Mode: ModeExfat, Dest: t.TempDir(), Level: 19}
	plans := PlanCompress([]Item{it}, o, newFS())
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK || !slices.Contains(rec.states[0], StateReadingBack) {
		t.Fatalf("%s %q, states %v", state, detail, rec.states[0])
	}
	if made := describe(t, engine, plans[0].Out); made.Kind != "exfat" || !made.MaxpackImage {
		t.Errorf("what was made: %+v", made)
	}
	// the room it is given holds the image, with a cluster of slack for each file (a game of small loose files)
	for _, game := range []string{"basic.exfat", filepath.Join("dumpindex", "ok")} {
		it := describe(t, engine, filepath.Join(fixtures, game))
		o := Options{Mode: ModeExfat, Dest: t.TempDir(), Level: 3}
		plans := PlanCompress([]Item{it}, o, newFS())
		rec := newRecorder()
		(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
		if state, detail := rec.last(0); state != StateOK {
			t.Fatalf("%s: %s %q", game, state, detail)
		}
		if image := fileSize(plans[0].Out); image == 0 || image > plans[0].Need {
			t.Errorf("%s: the image takes %d, its room was %d", game, image, plans[0].Need)
		}
	}
	bad := describe(t, engine, filepath.Join(fixtures, "badnames.exfat"))
	plans = PlanCompress([]Item{bad}, o, newFS())
	rec = newRecorder()
	var paths []string
	r := &Runner{Core: engine, OnItem: rec.item, OnNames: func(_ int, names []BadName) {
		for _, n := range names {
			paths = append(paths, n.Path)
		}
	}}
	r.Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateError || detail != "bad_names:3" {
		t.Errorf("%s %q", state, detail)
	}
	if !slices.Equal(paths, []string{"a:b.bin", "q?.bin", "x/ä.bin"}) {
		t.Errorf("names %q", paths)
	}
	if !gone(plans[0].Out) || !gone(plans[0].Tmp) {
		t.Errorf("left: Out %v, Tmp %v", !gone(plans[0].Out), !gone(plans[0].Tmp))
	}
}

// exfatItem is an .exfat in a TempDir of its own, named name: one MaxPack made (maxpack) or another tool's.
func exfatItem(t *testing.T, name string, maxpack bool) Item {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("\xEB\x76\x90EXFAT   an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Item{Path: path, Kind: "exfat", Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 10, MaxpackImage: maxpack}
}

// Verify takes an .exfat MaxPack made, as the engine verifies it against its maxpack.sums; one of another tool has
// none, and is blocked before the engine runs: it cannot be verified.
func TestPlanVerifyExfat(t *testing.T) {
	mine := exfatItem(t, "Copper Vale [PPSA01234].exfat", true)
	p := PlanVerify([]Item{mine})[0]
	if p.Block != "" || !slices.Equal(p.Args, []string{"verify", mine.Path}) {
		t.Errorf("MaxPack's: %+v", p)
	}
	other := exfatItem(t, "foreign.exfat", false)
	p = PlanVerify([]Item{other})[0]
	if p.Block != "not_maxpack" || len(p.Args) != 0 {
		t.Errorf("another tool's: %+v", p)
	}
	// a .p5z and a folder stay as they were
	for _, it := range []Item{{Path: "D:/a.p5z", Kind: "p5z"}, {Path: "D:/Game", Kind: "folder", Packed: true}} {
		if p := PlanVerify([]Item{it})[0]; p.Block != "" || !slices.Equal(p.Args, []string{"verify", it.Path}) {
			t.Errorf("%s: %+v", it.Kind, p)
		}
	}
}

// Decompress › Original dump takes an .exfat MaxPack made; › Folder for the PS5 does not (an .exfat is that folder
// already); and one of another tool is never unpacked.
func TestPlanDecompressExfat(t *testing.T) {
	mine := exfatItem(t, "Copper Vale [PPSA01234].exfat", true)
	d := t.TempDir()
	p := PlanDecompress([]Item{mine}, Options{Mode: ModeOriginal, Dest: d}, newFS())[0]
	if p.Block != "" || p.Tmp == "" || !slices.Equal(p.Args, []string{"unpack", mine.Path, "--original", "-o", p.Tmp}) {
		t.Errorf("Original dump: %+v", p)
	}
	if p := PlanDecompress([]Item{mine}, Options{Mode: ModeConsole, Dest: d}, newFS())[0]; p.Block != "exfat_is_folder" || len(p.Args) != 0 {
		t.Errorf("Folder for the PS5: %+v", p)
	}
	other := exfatItem(t, "foreign.exfat", false)
	for _, mode := range []Mode{ModeOriginal, ModeConsole} {
		want := map[Mode]string{ModeOriginal: "not_maxpack", ModeConsole: "exfat_is_folder"}[mode]
		if p := PlanDecompress([]Item{other}, Options{Mode: mode, Dest: d}, newFS())[0]; p.Block != want || len(p.Args) != 0 {
			t.Errorf("another tool's, %s: %+v", mode, p)
		}
	}
	// a .p5z still goes to both
	p5z := Item{Path: filepath.Join(t.TempDir(), "a.p5z"), Kind: "p5z", Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 10}
	for _, mode := range []Mode{ModeOriginal, ModeConsole} {
		if p := PlanDecompress([]Item{p5z}, Options{Mode: mode, Dest: d}, newFS())[0]; p.Block != "" || len(p.Args) == 0 {
			t.Errorf(".p5z, %s: %+v", mode, p)
		}
	}
}

// The verify of an .exfat that lacks files of its dump (the ones only a .p5z keeps) ends well, and says how many;
// one of another tool that reaches the engine is not_maxpack.
func TestRunVerifyExfatSkipped(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.SkippedEnv, "2")
	plans := PlanVerify([]Item{exfatItem(t, "Copper Vale [PPSA01234].exfat", true)})
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, Options{Mode: ModeVerify})
	if state, detail := rec.last(0); state != StateOK || detail != "files_skipped:2" || sum.Done != 1 {
		t.Errorf("%s %q %+v", state, detail, sum)
	}
	t.Setenv(fakecore.SkippedEnv, "")
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, Options{Mode: ModeVerify})
	if state, detail := rec.last(0); state != StateOK || detail != "" {
		t.Errorf("none skipped: %s %q", state, detail)
	}
	foreign := exfatItem(t, "foreign.exfat", false)
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), []Plan{{Item: foreign, Args: []string{"verify", foreign.Path}}}, Options{Mode: ModeVerify})
	if state, detail := rec.last(0); state != StateError || detail != "not_maxpack" {
		t.Errorf("another tool's: %s %q", state, detail)
	}
}

// An .exfat unpacked to its original dump ends well, and says how many files of the dump it did not keep.
func TestRunUnpackExfatNotStored(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.SkippedEnv, "2")
	o := Options{Mode: ModeOriginal, Dest: t.TempDir()}
	plans := PlanDecompress([]Item{exfatItem(t, "Copper Vale [PPSA01234].exfat", true)}, o, newFS())
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK || detail != "not_stored:2" || sum.Done != 1 {
		t.Fatalf("%s %q %+v", state, detail, sum)
	}
	if _, err := os.Stat(filepath.Join(plans[0].Out, "eboot.bin")); err != nil || !gone(plans[0].Tmp) {
		t.Errorf("the dump: %v, Tmp left %v", err, !gone(plans[0].Tmp))
	}
	t.Setenv(fakecore.SkippedEnv, "")
	o.Dest = t.TempDir()
	plans = PlanDecompress([]Item{exfatItem(t, "Copper Vale [PPSA01234].exfat", true)}, o, newFS())
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK || detail != "" {
		t.Errorf("all kept: %s %q", state, detail)
	}
}

// Add repair data and Repair take an .exfat MaxPack made, as a .p5z; one of another tool gets none.
func TestPlanProtectRepairExfat(t *testing.T) {
	mine := exfatItem(t, "Copper Vale [PPSA01234].exfat", true)
	other := exfatItem(t, "foreign.exfat", false)
	o := Options{Mode: ModeProtect, Repair: 5}
	plans := PlanProtect([]Item{mine, other}, o, newFS())
	if plans[0].Block != "" || plans[0].Need == 0 {
		t.Errorf("MaxPack's: %+v", plans[0])
	}
	if plans[1].Block != "not_p5z" {
		t.Errorf("another tool's: %+v", plans[1])
	}
	// a file named .exfat that the engine says is something else is not one
	odd := mine
	odd.Kind = "p5z"
	if p := PlanProtect([]Item{odd}, o, newFS())[0]; p.Block != "not_p5z" {
		t.Errorf("an .exfat the engine says is a .p5z: %+v", p)
	}
	o.Mode = ModeRepair
	plans = PlanRepair([]Item{mine, other}, o, newFS())
	if plans[0].Block != "no_repair_data" || plans[1].Block != "not_p5z" {
		t.Errorf("Repair: %q %q", plans[0].Block, plans[1].Block)
	}
}

// With the engine: an .exfat MaxPack made verifies, and unpacks to its original dump; the fixture basic.exfat, an
// exFAT image made by another tool, is not MaxPack's, and is blocked; the engine itself says not_maxpack of it.
func TestRealEngineVerifyExfat(t *testing.T) {
	engine, fixtures := needCore(t)
	source := describe(t, engine, filepath.Join(fixtures, "basic.exfat"))
	if source.MaxpackImage {
		t.Fatalf("basic.exfat is MaxPack's: %+v", source)
	}
	if p := PlanVerify([]Item{source})[0]; p.Block != "not_maxpack" {
		t.Errorf("basic.exfat: %+v", p)
	}
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), []Plan{{Item: source, Args: []string{"verify", source.Path}}}, Options{Mode: ModeVerify})
	if state, detail := rec.last(0); state != StateError || detail != "not_maxpack" {
		t.Errorf("the engine of basic.exfat: %s %q", state, detail)
	}
	o := Options{Mode: ModeExfat, Dest: t.TempDir(), Level: 3}
	plans := PlanCompress([]Item{source}, o, newFS())
	rec = newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK {
		t.Fatalf("made: %s %q", state, detail)
	}
	made := describe(t, engine, plans[0].Out)
	verify := PlanVerify([]Item{made})
	if verify[0].Block != "" {
		t.Fatalf("what was made: %+v", verify[0])
	}
	rec = newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), verify, Options{Mode: ModeVerify})
	if state, detail := rec.last(0); state != StateOK || !(detail == "" || strings.HasPrefix(detail, "files_skipped:")) {
		t.Errorf("verify: %s %q", state, detail)
	}
	o = Options{Mode: ModeOriginal, Dest: t.TempDir()}
	unpack := PlanDecompress([]Item{made}, o, newFS())
	rec = newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), unpack, o)
	if state, detail := rec.last(0); state != StateOK || !(detail == "" || strings.HasPrefix(detail, "not_stored:")) {
		t.Errorf("unpack --original: %s %q", state, detail)
	}
	if _, err := os.Stat(filepath.Join(unpack[0].Out, "eboot.bin")); err != nil {
		t.Errorf("the dump: %v", err)
	}
}
