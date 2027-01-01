// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/par2/par2test"
)

// grownP5z writes a .p5z of the fake engine that grew twice: compacted, it loses its "+grown".
func grownP5z(t *testing.T, dir, name string) Item {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(strings.Repeat("game ", 80_000)+"+grown+grown"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Item{Path: path, Name: "Game", TitleID: "PPSA10001", Kind: "p5z", OriginalSize: 10_000, Grown: 2, UnusedBytes: 12}
}

// A .p5z is compacted in its place, or to another folder with its name; written apart, next to where it goes. The
// other folder may not be its own (that is replacing it), nor have a file of its name already. Anything but a .p5z
// cannot go.
func TestPlanCompact(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	it := grownP5z(t, dir, "Game [PPSA10001].p5z")
	p := PlanCompact([]Item{it}, Options{Mode: ModeCompact, Threads: 6}, newFS())[0]
	if p.Block != "" || p.Out != it.Path || p.Tmp != it.Path+TmpSuffix || len(p.Replace) != 0 {
		t.Errorf("in its place: %+v", p)
	}
	if args := strings.Join(p.Args, " "); args != "compact "+it.Path+" -o "+it.Path+TmpSuffix+" --threads 6" {
		t.Errorf("in its place: %v", p.Args)
	}
	if want := fileSize(it.Path) - 12; p.Need != want {
		t.Errorf("it needs %d, not %d", p.Need, want)
	}
	p = PlanCompact([]Item{it}, Options{Mode: ModeCompact, Dest: other}, newFS())[0]
	out := filepath.Join(other, filepath.Base(it.Path))
	if p.Block != "" || p.Out != out || p.Tmp != out+TmpSuffix || slices.Contains(p.Args, "--threads") {
		t.Errorf("to another folder: %+v", p)
	}
	if p := PlanCompact([]Item{it}, Options{Mode: ModeCompact, Dest: dir}, newFS())[0]; p.Block != "same_as_source" {
		t.Errorf("to its own folder: %q", p.Block)
	}
	os.WriteFile(out, []byte("another"), 0o644)
	if p := PlanCompact([]Item{it}, Options{Mode: ModeCompact, Dest: other}, newFS())[0]; p.Block != "exists" {
		t.Errorf("to a folder with one of its name: %q", p.Block)
	}
	folder := Item{Path: dir, Kind: "folder"}
	if p := PlanCompact([]Item{folder}, Options{Mode: ModeCompact}, newFS())[0]; p.Block != "not_p5z" {
		t.Errorf("a folder: %+v", p)
	}
	// with repair data of its own, the copy gets its own too: they count
	if _, err := par2test.Write(it.Path, filepath.Base(it.Path), 4096, 10); err != nil {
		t.Fatal(err)
	}
	if p := PlanCompact([]Item{it}, Options{Mode: ModeCompact}, newFS())[0]; p.Need <= fileSize(it.Path)-12 {
		t.Errorf("with repair data it needs %d", p.Need)
	}
	if p := PlanCompact([]Item{it}, Options{Mode: ModeCompact}, fakeFS{free: 10, typ: "NTFS"})[0]; !hasWarning(p, "may_not_fit") {
		t.Errorf("with 10 bytes free: %v", p.Warnings)
	}
}

// The Runner: the copy is verified and only then takes the place of the .p5z, which keeps its name; its repair data
// go with it and the copy gets its own of the same share. Copied to another folder, the .p5z stays as it was, with
// its repair data, and the copy gets its own. What it saved is what the copy takes less.
func TestCompactRun(t *testing.T) {
	t.Setenv(fakecore.Env, "compacts")
	t.Setenv(fakecore.Par2Env, "makes")
	dir, other := t.TempDir(), t.TempDir()
	plain := grownP5z(t, dir, "Game A.p5z")
	kept := grownP5z(t, dir, "Game B.p5z")
	if _, err := par2test.Write(kept.Path, filepath.Base(kept.Path), 4096, 5); err != nil {
		t.Fatal(err)
	}
	size := fileSize(plain.Path)
	o := Options{Mode: ModeCompact}
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanCompact([]Item{plain, kept}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK || detail != "compacted" || strings.Join(rec.states[0], ",") != "waiting,compacting,verifying,ok" {
		t.Errorf("the first: %v %q", rec.states[0], detail)
	}
	if state, detail := rec.last(1); state != StateOK || detail != "compacted; repair_redone" ||
		strings.Join(rec.states[1], ",") != "waiting,compacting,verifying,protecting,ok" {
		t.Errorf("the second, with repair data: %v %q", rec.states[1], detail)
	}
	for _, it := range []Item{plain, kept} {
		if data, _ := os.ReadFile(it.Path); strings.Contains(string(data), "+grown") || !strings.HasPrefix(string(data), "game ") {
			t.Errorf("%s was not compacted in its place: %.20q", it.Path, data)
		}
		for _, left := range []string{it.Path + TmpSuffix, it.Path + OldSuffix} {
			if _, err := os.Stat(left); err == nil {
				t.Errorf("left: %s", left)
			}
		}
	}
	if info := par2.Inspect(kept.Path); info.State != par2.StateMatch || info.Percent != 5 {
		t.Errorf("its repair data now: %+v", info)
	}
	if sum.Done != 2 || sum.Protected != 1 || sum.Saved != 2*(size-fileSize(plain.Path)) || sum.Saved == 0 {
		t.Errorf("%+v", sum)
	}

	// to another folder: the .p5z is as it was, its repair data too, and the copy has its own
	again := grownP5z(t, dir, "Game C.p5z")
	if _, err := par2test.Write(again.Path, filepath.Base(again.Path), 4096, 5); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(again.Path)
	o.Dest = other
	rec = newRecorder()
	(&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanCompact([]Item{again}, o, newFS()), o)
	out := filepath.Join(other, "Game C.p5z")
	if state, detail := rec.last(0); state != StateOK || detail != "compacted_copy: "+out+"; repair_redone" {
		t.Errorf("to another folder: %s %q", state, detail)
	}
	if after, _ := os.ReadFile(again.Path); string(after) != string(before) {
		t.Error("the .p5z changed")
	}
	if info := par2.Inspect(again.Path); info.State != par2.StateMatch {
		t.Errorf("the repair data of the .p5z: %+v", info)
	}
	if data, _ := os.ReadFile(out); strings.Contains(string(data), "+grown") || len(data) == 0 {
		t.Errorf("the copy: %.20q", data)
	}
	if info := par2.Inspect(out); info.State != par2.StateMatch || info.Percent != 5 {
		t.Errorf("the repair data of the copy: %+v", info)
	}
}

// A copy that does not verify, a cancel while it is made or verified, and a .p5z that changed while it was copied:
// the copy goes, and the .p5z and its repair data stay as they were.
func TestCompactKeepsTheP5z(t *testing.T) {
	t.Setenv(fakecore.Par2Env, "makes")
	dir := t.TempDir()
	it := grownP5z(t, dir, "Game.p5z")
	if _, err := par2test.Write(it.Path, filepath.Base(it.Path), 4096, 5); err != nil {
		t.Fatal(err)
	}
	o := Options{Mode: ModeCompact}
	check := func(what string, before []byte) {
		t.Helper()
		if after, _ := os.ReadFile(it.Path); string(after) != string(before) {
			t.Errorf("%s: the .p5z changed", what)
		}
		if info := par2.Inspect(it.Path); info.State != par2.StateMatch {
			t.Errorf("%s: its repair data: %+v", what, info)
		}
		for _, left := range []string{it.Path + TmpSuffix, it.Path + OldSuffix} {
			if _, err := os.Stat(left); err == nil {
				t.Errorf("%s: left %s", what, left)
			}
		}
	}

	t.Setenv(fakecore.Env, "compacts-bad-verify")
	before, _ := os.ReadFile(it.Path)
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanCompact([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "verify_failed: files_bad:1" || sum.Failed != 1 {
		t.Errorf("a copy that does not verify: %s %q", state, detail)
	}
	check("a copy that does not verify", before)

	for at, mode := range map[string]string{StateCompacting: "compacts-waits", StateVerifying: "compacts-verify-waits"} {
		t.Setenv(fakecore.Env, mode)
		ctx, cancel := context.WithCancel(context.Background())
		rec := newRecorder()
		r := &Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: func(i int, state, detail string) {
			rec.item(i, state, detail)
			if state == at {
				cancel()
			}
		}}
		sum := r.Run(ctx, PlanCompact([]Item{it}, o, newFS()), o)
		cancel()
		if state, _ := rec.last(0); state != StateCancelled || sum.Cancelled != 1 || sum.Done != 0 {
			t.Errorf("cancelled while %s: %s %+v", at, state, sum)
		}
		check("cancelled while "+at, before)
	}

	// something else wrote to the .p5z while it was copied: it is not replaced
	t.Setenv(fakecore.Env, "compacts")
	rec = newRecorder()
	r := &Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: func(i int, state, detail string) {
		rec.item(i, state, detail)
		if state == StateVerifying {
			f, _ := os.OpenFile(it.Path, os.O_APPEND|os.O_WRONLY, 0)
			f.WriteString("+more")
			f.Close()
		}
	}}
	r.Run(context.Background(), PlanCompact([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "changed_meanwhile" {
		t.Errorf("changed meanwhile: %s %q", state, detail)
	}
	if after, _ := os.ReadFile(it.Path); string(after) != string(before)+"+more" {
		t.Error("the .p5z that changed meanwhile was replaced")
	}
	for _, left := range []string{it.Path + TmpSuffix, it.Path + OldSuffix} {
		if _, err := os.Stat(left); err == nil {
			t.Errorf("changed meanwhile: left %s", left)
		}
	}
}

// The window is told where each copy is once it is in its place: the .p5z's own, or the other folder's; a copy that
// does not verify is not told of.
func TestCompactTellsWhereTheCopyIs(t *testing.T) {
	t.Setenv(fakecore.Env, "compacts")
	dir, other := t.TempDir(), t.TempDir()
	it := grownP5z(t, dir, "Game [PPSA10001].p5z")
	told := map[int]string{}
	run := func(o Options, items ...Item) {
		t.Helper()
		(&Runner{Core: os.Args[0], Par2: os.Args[0], OnCompact: func(i int, p Plan) func(string) {
			if _, err := os.Stat(p.Item.Path); err != nil || p.Item.Path != items[i].Path {
				t.Errorf("told of %q before, as it is not", p.Item.Path)
			}
			return func(to string) { told[i] = to }
		}}).Run(context.Background(), PlanCompact(items, o, newFS()), o)
	}
	run(Options{Mode: ModeCompact}, it)
	if told[0] != it.Path {
		t.Errorf("in its place: %q", told[0])
	}
	again := grownP5z(t, dir, "Game C.p5z")
	clear(told)
	run(Options{Mode: ModeCompact, Dest: other}, again)
	if want := filepath.Join(other, "Game C.p5z"); told[0] != want {
		t.Errorf("to another folder: %q, not %q", told[0], want)
	}
	t.Setenv(fakecore.Env, "compacts-bad-verify")
	bad := grownP5z(t, dir, "Game D.p5z")
	clear(told)
	run(Options{Mode: ModeCompact}, bad)
	if len(told) != 0 {
		t.Errorf("a copy that did not verify: %v", told)
	}
}

// Remove from the file… (#9) is Compact with the dump backups out of the dump tool's list (--drop-backups): the same
// clean copy, verified and then in the place of the .p5z, with repair data of its own again when it had some. With
// no backups to remove the engine writes nothing, and the .p5z and its repair data stay as they were.
func TestCompactDropsBackups(t *testing.T) {
	t.Setenv(fakecore.Env, "compacts")
	t.Setenv(fakecore.Par2Env, "makes")
	dir := t.TempDir()
	it := Item{Path: filepath.Join(dir, "Game.p5z"), Name: "Game", TitleID: "PPSA10001", Kind: "p5z", OriginalSize: 10_000}
	if err := os.WriteFile(it.Path, []byte(strings.Repeat("game ", 80_000)+"+backup+backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := par2test.Write(it.Path, filepath.Base(it.Path), 4096, 5); err != nil {
		t.Fatal(err)
	}
	o := Options{Mode: ModeCompact, DropBackups: true, Threads: 2}
	plans := PlanCompact([]Item{it}, o, newFS())
	if args := strings.Join(plans[0].Args, " "); args != "compact "+it.Path+" -o "+it.Path+TmpSuffix+" --threads 2 --drop-backups" {
		t.Fatalf("its line: %v", plans[0].Args)
	}
	if p := PlanCompact([]Item{it}, Options{Mode: ModeCompact}, newFS())[0]; slices.Contains(p.Args, "--drop-backups") {
		t.Errorf("Compact… alone: %v", p.Args)
	}
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK || detail != "compacted; repair_redone" ||
		strings.Join(rec.states[0], ",") != "waiting,compacting,verifying,protecting,ok" {
		t.Fatalf("%v %q", rec.states[0], detail)
	}
	if data, _ := os.ReadFile(it.Path); strings.Contains(string(data), "+backup") || !strings.HasPrefix(string(data), "game ") {
		t.Errorf("not in its place: %.20q", data)
	}
	if info := par2.Inspect(it.Path); info.State != par2.StateMatch || info.Percent != 5 {
		t.Errorf("its repair data now: %+v", info)
	}
	if sum.Done != 1 || sum.Saved == 0 {
		t.Errorf("%+v", sum)
	}

	// again: nothing to remove, nothing written, nothing replaced
	before, _ := os.ReadFile(it.Path)
	rec = newRecorder()
	sum = (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanCompact([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK || detail != "no_backups" || strings.Join(rec.states[0], ",") != "waiting,compacting,ok" {
		t.Errorf("nothing to remove: %v %q", rec.states[0], detail)
	}
	if after, _ := os.ReadFile(it.Path); string(after) != string(before) {
		t.Error("the .p5z changed")
	}
	if info := par2.Inspect(it.Path); info.State != par2.StateMatch {
		t.Errorf("its repair data: %+v", info)
	}
	for _, left := range []string{it.Path + TmpSuffix, it.Path + OldSuffix} {
		if _, err := os.Stat(left); err == nil {
			t.Errorf("left: %s", left)
		}
	}
	if sum.Done != 1 || sum.Saved != 0 {
		t.Errorf("nothing to remove: %+v", sum)
	}
}

// A copy the engine refuses with no code of its own ("io", #10): the detail has its words of why after the code, each
// path in them without its folders or name, and the .p5z is as it was.
func TestCompactSaysTheEnginesWords(t *testing.T) {
	t.Setenv(fakecore.Env, "fails-io")
	dir := t.TempDir()
	it := grownP5z(t, dir, "Starfall Odyssey [PPSA10001].p5z")
	before, _ := os.ReadFile(it.Path)
	o := Options{Mode: ModeCompact, DropBackups: true}
	rec := newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanCompact([]Item{it}, o, newFS()), o)
	want := "io; " + EngineSaid + "cannot open <file>.p5z: the dump tool's list is damaged, try again"
	if state, detail := rec.last(0); state != StateError || detail != want {
		t.Errorf("%s %q, want %q", state, detail, want)
	}
	if after, _ := os.ReadFile(it.Path); string(after) != string(before) {
		t.Error("the .p5z changed")
	}
}
