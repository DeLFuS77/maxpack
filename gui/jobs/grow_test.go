// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/par2/par2test"
)

// What the engine says of a .p5z that grew: how many times, the room it does not use, and an append
// that stopped and was undone when it was read.
func TestFromInfoGrown(t *testing.T) {
	it := FromInfo("g.p5z", map[string]any{"kind": "p5z", "grown": float64(2), "unused_bytes": float64(12345), "recovered": true})
	if it.Grown != 2 || it.UnusedBytes != 12345 || !it.Recovered {
		t.Errorf("%+v", it)
	}
	if it := FromInfo("x", map[string]any{"kind": "p5z"}); it.Grown != 0 || it.UnusedBytes != 0 || it.Recovered {
		t.Errorf("an engine of before: %+v", it)
	}
}

// DLC added to a .p5z, and a new dump of it: the engine works on the .p5z itself (nothing is written
// apart), with the DLC in the order given, or the dump, and --force only when asked; what it may take
// is what is given. Anything but a .p5z cannot go.
func TestPlanGrow(t *testing.T) {
	dir := t.TempDir()
	p5z := filepath.Join(dir, "Game [PPSA10001].p5z")
	os.WriteFile(p5z, []byte("a .p5z"), 0o644)
	dlc := filepath.Join(dir, "dlc.pkg")
	os.WriteFile(dlc, make([]byte, 3000), 0o644)
	it := Item{Path: p5z, Kind: "p5z", TitleID: "PPSA10001", Name: "Game", OriginalSize: 10 * gib, Grow: []string{dlc, `D:\dlc\b`}}
	plans := PlanGrow([]Item{it}, Options{Mode: ModeAddDLC}, newFS())
	p := plans[0]
	if p.Block != "" || p.Out != p5z || p.Tmp != "" || len(p.Replace) != 0 {
		t.Errorf("add: %+v", p)
	}
	if args := strings.Join(p.Args, " "); !strings.HasPrefix(args, "add "+p5z+" --dlc "+dlc+` --dlc D:\dlc\b`) || slices.Contains(p.Args, "--force") {
		t.Errorf("add: %v", p.Args)
	}
	if p.Need < 3000 {
		t.Errorf("add needs %d", p.Need)
	}
	// told to, a dlc_emu file takes the place of the one the game has
	it.Force = true
	if args := PlanGrow([]Item{it}, Options{Mode: ModeAddDLC}, newFS())[0].Args; !slices.Contains(args, "--replace") || slices.Contains(args, "--force") {
		t.Errorf("add, replacing: %v", args)
	}
	it.Force = false
	dump := filepath.Join(dir, "v2")
	os.MkdirAll(dump, 0o755)
	os.WriteFile(filepath.Join(dump, "eboot.bin"), make([]byte, 5000), 0o644)
	it.Grow, it.Force = []string{dump}, true
	plans = PlanGrow([]Item{it}, Options{Mode: ModeUpdate}, newFS())
	if args := strings.Join(plans[0].Args, " "); !strings.HasPrefix(args, "update "+p5z+" "+dump) || !slices.Contains(plans[0].Args, "--force") ||
		!slices.Contains(plans[0].Args, "--leave-out-leftovers") {
		t.Errorf("update: %v", plans[0].Args)
	}
	if plans[0].Need < 5000 {
		t.Errorf("update needs %d", plans[0].Need)
	}
	it.Force = false
	plans = PlanGrow([]Item{it}, Options{Mode: ModeUpdate, KeepLeftovers: true}, newFS())
	if slices.Contains(plans[0].Args, "--force") || slices.Contains(plans[0].Args, "--leave-out-leftovers") {
		t.Errorf("update, not forced, leftovers kept: %v", plans[0].Args)
	}
	folder := Item{Path: dir, Kind: "folder", Grow: []string{dlc}}
	if plans := PlanGrow([]Item{folder}, Options{Mode: ModeAddDLC}, newFS()); plans[0].Block != "not_p5z" {
		t.Errorf("a folder: %+v", plans[0])
	}
	none := Item{Path: p5z, Kind: "p5z"}
	if plans := PlanGrow([]Item{none}, Options{Mode: ModeUpdate}, newFS()); plans[0].Block != "nothing_given" {
		t.Errorf("nothing given: %+v", plans[0])
	}
	// with little room: DLC added are all new, and may not fit; what an update adds is known only once the
	// engine compared it, and the engine stops before writing when that does not fit, so the size of the
	// whole new dump is no reason to warn
	little := fakeFS{free: 1000, typ: "NTFS"}
	it.Grow = []string{dlc}
	if p := PlanGrow([]Item{it}, Options{Mode: ModeAddDLC}, little)[0]; !hasWarning(p, "may_not_fit") {
		t.Errorf("DLC of 3000 bytes with 1000 free: %v", p.Warnings)
	}
	it.Grow = []string{dump}
	if p := PlanGrow([]Item{it}, Options{Mode: ModeUpdate}, little)[0]; hasWarning(p, "may_not_fit") || p.Block != "" {
		t.Errorf("an update of a dump of 5000 bytes with 1000 free: %v %q", p.Warnings, p.Block)
	}
}

// The Runner: the .p5z grows in its place and is verified; with repair data of its own before, it gets
// them made again of the same share; a refusal of the engine is said with its code, the ones that
// would read as Compress's in words of their own.
func TestGrowRun(t *testing.T) {
	t.Setenv(fakecore.Env, "grows")
	t.Setenv(fakecore.Par2Env, "makes")
	dir := t.TempDir()
	items := existing(t, dir, 2)
	if _, err := par2test.Write(items[1].Path, filepath.Base(items[1].Path), 4096, 5); err != nil {
		t.Fatal(err)
	}
	for i := range items {
		items[i].Grow = []string{filepath.Join(dir, "dlc.pkg")}
	}
	// what the engine says of each, read again once its DLC went in, gives it the name it has: none is renamed (see
	// TestAddDLCRenames)
	info := filepath.Join(t.TempDir(), "info.json")
	if err := os.WriteFile(info, []byte(`{"Game A.p5z":{"kind":"p5z","name":"Game A"},"Game B.p5z":{"kind":"p5z","name":"Game B"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakecore.InfoEnv, info)
	o := Options{Mode: ModeAddDLC}
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanGrow(items, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK || detail != "grown" || strings.Join(rec.states[0], ",") != "waiting,growing,verifying,ok" {
		t.Errorf("the first: %v %q", rec.states[0], detail)
	}
	if state, detail := rec.last(1); state != StateOK || detail != "grown; repair_redone" ||
		strings.Join(rec.states[1], ",") != "waiting,growing,verifying,protecting,ok" {
		t.Errorf("the second, with repair data: %v %q", rec.states[1], detail)
	}
	if info := par2.Inspect(items[1].Path); info.State != par2.StateMatch || info.Percent != 5 {
		t.Errorf("its repair data now: %+v", info)
	}
	if sum.Done != 2 || sum.Protected != 1 {
		t.Errorf("%+v", sum)
	}
	if data, _ := os.ReadFile(items[0].Path); !strings.HasSuffix(string(data), "+grown") {
		t.Error("the .p5z did not grow in its place")
	}
	// refused: more than half changed, and the codes that mean something else for Compress
	t.Setenv(fakecore.Env, "mostly")
	o = Options{Mode: ModeUpdate}
	items[0].Grow = []string{dir}
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanGrow(items[:1], o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "mostly_changed" {
		t.Errorf("mostly changed: %s %q", state, detail)
	}
	items[0].Force = true
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanGrow(items[:1], o, newFS()), o)
	if state, _ := rec.last(0); state != StateOK {
		t.Errorf("forced: %s", state)
	}
	for code, want := range map[string]string{"no_space": "grow_no_space", "too_big": "grow_too_big", "already_packed": "dump_packed", "busy": "busy"} {
		if got := growFailure(code); got != want {
			t.Errorf("%s: %s", code, got)
		}
	}
}

// A dlc_emu setup given to Add DLC…: the engine puts it in, and the row says so; a file the game has already
// in its place stops it, the row naming that file, until it is told to replace it.
func TestGrowEmu(t *testing.T) {
	t.Setenv(fakecore.Env, "mostly")
	dir := t.TempDir()
	items := existing(t, dir, 1)
	items[0].Grow = []string{filepath.Join(dir, "dlc_emu")}
	info := filepath.Join(t.TempDir(), "info.json")
	if err := os.WriteFile(info, []byte(`{"Game A.p5z":{"kind":"p5z","name":"Game A"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakecore.InfoEnv, info)
	o := Options{Mode: ModeAddDLC}
	rec := newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanGrow(items, o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "emu_taken: libSceAppContent.sprx" {
		t.Errorf("a file of its own there: %s %q", state, detail)
	}
	if data, _ := os.ReadFile(items[0].Path); strings.HasSuffix(string(data), "+grown") {
		t.Error("it grew all the same")
	}
	items[0].Force = true
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanGrow(items, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK || detail != "grown; emu_added" {
		t.Errorf("replacing it: %s %q", state, detail)
	}
}

// Cancelled while it grows, the engine leaves the .p5z as it was and the row says cancelled. Cancelled
// during the verification after it grew, the append is the engine's already: the row says it grew and was
// not verified, as done, so Details reads it again (an update tried again would be the same version).
func TestGrowCancelled(t *testing.T) {
	dir := t.TempDir()
	items := existing(t, dir, 1)
	items[0].Grow = []string{filepath.Join(dir, "dlc.pkg")}
	o := Options{Mode: ModeAddDLC}
	for at, mode := range map[string]string{StateGrowing: "waits", StateVerifying: "grows-verify-waits"} {
		t.Setenv(fakecore.Env, mode)
		before, _ := os.ReadFile(items[0].Path)
		ctx, cancel := context.WithCancel(context.Background())
		rec := newRecorder()
		r := &Runner{Core: os.Args[0], OnItem: func(i int, state, detail string) {
			rec.item(i, state, detail)
			if state == at {
				cancel()
			}
		}}
		sum := r.Run(ctx, PlanGrow(items, o, newFS()), o)
		cancel()
		state, detail := rec.last(0)
		after, _ := os.ReadFile(items[0].Path)
		grew := len(after) > len(before) && strings.HasSuffix(string(after), "+grown")
		if at == StateGrowing && (state != StateCancelled || sum.Cancelled != 1 || sum.Done != 0 || grew) {
			t.Errorf("cancelled while growing: %s %q %+v, grew %v", state, detail, sum, grew)
		}
		if at == StateVerifying && (state != StateOK || detail != "grown_unverified" || sum.Done != 1 || sum.Cancelled != 0 || !grew) {
			t.Errorf("cancelled while verifying: %s %q %+v, grew %v", state, detail, sum, grew)
		}
	}
}

// Once DLC went into a .p5z, it takes the name the template of Settings gives it now, from what the engine says of
// it again: "[+2 DLC]" at its end, with its repair data, and the page is told before the end of the game. One whose
// name is that already keeps it; one whose new name another file has, or whose rename fails, keeps its own and says
// so (name_kept), and nothing is replaced: the DLC went in all the same; so does one the engine cannot read again. An
// update renames nothing.
func TestAddDLCRenames(t *testing.T) {
	t.Setenv(fakecore.Env, "grows")
	t.Setenv(fakecore.Par2Env, "makes")
	const named = "Game [PPSA10001] [+2 DLC].p5z"
	game := `{"kind":"p5z","name":"Game","title_id":"PPSA10001","content_id":"UP0001-PPSA10001_00-GAMEGAMEGAMEGAME",` +
		`"dlc":[{"content_id":"UP0001-PPSA10001_00-GAMEEXTRA0000001","data":true},{"content_id":"UP0001-PPSA10001_00-GAMEEXTRA0000002"}]}`
	info := filepath.Join(t.TempDir(), "info.json")
	if err := os.WriteFile(info, []byte(`{"Game A.p5z":`+game+`,"`+named+`":`+game+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakecore.InfoEnv, info)
	run := func(items []Item, o Options) (*recorder, []string, Summary) {
		rec := newRecorder()
		var renamed []string
		r := &Runner{Core: os.Args[0], Par2: os.Args[0], OnItem: rec.item, OnRenamed: func(i int, to string) {
			if state, _ := rec.last(i); state == StateOK {
				t.Errorf("the page is told of the new name after the end of the game")
			}
			renamed = append(renamed, to)
		}}
		sum := r.Run(context.Background(), PlanGrow(items, o, newFS()), o)
		return rec, renamed, sum
	}
	add := Options{Mode: ModeAddDLC, NameTemplate: DefaultTemplate}
	grown := func(path string) bool { data, _ := os.ReadFile(path); return strings.HasSuffix(string(data), "+grown") }

	// renamed, its repair data with it
	dir := t.TempDir()
	items := existing(t, dir, 1)
	if _, err := par2test.Write(items[0].Path, filepath.Base(items[0].Path), 4096, 5); err != nil {
		t.Fatal(err)
	}
	items[0].Grow = []string{filepath.Join(dir, "dlc.pkg")}
	rec, renamed, sum := run(items, add)
	want := filepath.Join(dir, named)
	if state, detail := rec.last(0); state != StateOK || detail != "grown; repair_redone" || sum.Done != 1 || strings.Join(renamed, ",") != want {
		t.Fatalf("renamed: %s %q %+v %v", state, detail, sum, renamed)
	}
	if _, err := os.Stat(items[0].Path); err == nil || !grown(want) {
		t.Error("the .p5z is not at its new name only")
	}
	if len(par2.Files(want)) == 0 || len(par2.Files(items[0].Path)) != 0 {
		t.Errorf("its repair data: %v, left behind %v", par2.Files(want), par2.Files(items[0].Path))
	}

	// named so already: nothing changes
	dir = t.TempDir()
	path := filepath.Join(dir, named)
	if err := os.WriteFile(path, []byte("p5z"), 0o644); err != nil {
		t.Fatal(err)
	}
	same := []Item{{Path: path, Name: "Game", TitleID: "PPSA10001", Kind: "p5z", OriginalSize: 100_000, Grow: []string{filepath.Join(dir, "dlc.pkg")}}}
	if rec, renamed, _ = run(same, add); len(renamed) != 0 || !grown(path) {
		t.Errorf("named so already: %v", renamed)
	}
	if state, detail := rec.last(0); state != StateOK || detail != "grown" {
		t.Errorf("named so already: %s %q", state, detail)
	}

	// another file has the new name: both stay as they are, and the row says so
	dir = t.TempDir()
	items = existing(t, dir, 1)
	items[0].Grow = []string{filepath.Join(dir, "dlc.pkg")}
	other := filepath.Join(dir, named)
	if err := os.WriteFile(other, []byte("another game"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, renamed, sum = run(items, add)
	if state, detail := rec.last(0); state != StateOK || detail != "grown; name_kept" || sum.Done != 1 || len(renamed) != 0 {
		t.Errorf("a name taken: %s %q %+v %v", state, detail, sum, renamed)
	}
	if data, _ := os.ReadFile(other); string(data) != "another game" || !grown(items[0].Path) {
		t.Errorf("a name taken: the other file %q, the .p5z grown %v", data, grown(items[0].Path))
	}

	// the rename fails: it stays as it is
	dir = t.TempDir()
	items = existing(t, dir, 1)
	items[0].Grow = []string{filepath.Join(dir, "dlc.pkg")}
	renameFile = func(from, to string) error { return errors.New("denied") }
	rec, renamed, _ = run(items, add)
	renameFile = renameNew
	if state, detail := rec.last(0); state != StateOK || detail != "grown; name_kept" || len(renamed) != 0 || !grown(items[0].Path) {
		t.Errorf("a rename that fails: %s %q %v", state, detail, renamed)
	}

	// an update renames nothing; a .p5z the engine cannot read again (Game B is not in what it says) keeps its name, and
	// says so
	dir = t.TempDir()
	items = existing(t, dir, 2)
	items[0].Grow = []string{dir}
	if rec, renamed, _ = run(items[:1], Options{Mode: ModeUpdate, NameTemplate: DefaultTemplate}); len(renamed) != 0 || !grown(items[0].Path) {
		t.Errorf("an update: %v", renamed)
	}
	items[1].Grow = []string{filepath.Join(dir, "dlc.pkg")}
	rec, renamed, _ = run(items[1:], add)
	if state, detail := rec.last(0); state != StateOK || detail != "grown; name_kept" || len(renamed) != 0 || !grown(items[1].Path) {
		t.Errorf("not read again: %s %q %v", state, detail, renamed)
	}
}

// With the real engine: DLC added to a .p5z, then a new dump of it, both verified; a second time the
// same dump is refused (the same version).
func TestGrowReal(t *testing.T) {
	engine, fixtures := needCore(t)
	dir := t.TempDir()
	p5z := filepath.Join(dir, "Game [PPSA00000].p5z")
	if _, _, err := core.RunWith(context.Background(), engine, []string{"pack", filepath.Join(fixtures, "game"), "-o", p5z, "--p5z", "--threads", "2"}, core.RunOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	it, err := Describe(engine, p5z)
	if err != nil || it.Kind != "p5z" || it.Grown != 0 {
		t.Fatalf("%+v %v", it, err)
	}
	it.Grow = []string{filepath.Join(fixtures, "dlc_data")}
	o := Options{Mode: ModeAddDLC}
	rec := newRecorder()
	renamed := ""
	sum := (&Runner{Core: engine, OnItem: rec.item, OnRenamed: func(_ int, to string) { renamed = to }}).Run(context.Background(), PlanGrow([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK || sum.Done != 1 {
		t.Fatalf("add: %s %q", state, detail)
	}
	// its name now says the DLC it carries
	if filepath.Dir(renamed) != dir || !strings.HasSuffix(renamed, " [+1 DLC].p5z") {
		t.Fatalf("its name after add: %q", renamed)
	}
	p5z = renamed
	if it, err = Describe(engine, p5z); err != nil || it.Grown != 1 || len(it.DLC) != 1 {
		t.Fatalf("after add: %+v %v", it, err)
	}
	// a new dump: the game of the fixtures in another version
	v2 := filepath.Join(dir, "v2")
	copyTree(t, filepath.Join(fixtures, "game"), v2)
	param := filepath.Join(v2, "sce_sys", "param.json")
	data, _ := os.ReadFile(param)
	os.WriteFile(param, []byte(strings.Replace(string(data), `"01.000.000"`, `"01.001.000"`, 1)), 0o644)
	it.Grow = []string{v2}
	o = Options{Mode: ModeUpdate}
	rec = newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), PlanGrow([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK {
		t.Fatalf("update: %s %q", state, detail)
	}
	if it, err = Describe(engine, p5z); err != nil || it.Grown != 2 || it.Version != "01.001.000" || len(it.DLC) != 1 {
		t.Fatalf("after update: %+v %v", it, err)
	}
	it.Grow = []string{v2}
	rec = newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), PlanGrow([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "same_version" {
		t.Errorf("the same dump again: %s %q", state, detail)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// With the real engine: a dlc_emu setup goes into a .p5z whose fakelib/ has a libSceAppContent.sprx of its own.
// It stops first, naming that file; told to replace it, it goes in, and the .p5z is named after the DLC its
// dlc_emu.ini lists.
func TestGrowEmuReal(t *testing.T) {
	engine, fixtures := needCore(t)
	dir := t.TempDir()
	game := filepath.Join(dir, "game")
	copyTree(t, filepath.Join(fixtures, "game"), game)
	os.MkdirAll(filepath.Join(game, "fakelib"), 0o755)
	os.WriteFile(filepath.Join(game, "fakelib", "libSceAppContent.sprx"), []byte("the backport's own\n"), 0o644)
	p5z := filepath.Join(dir, "Game [PPSA00000].p5z")
	if _, _, err := core.RunWith(context.Background(), engine, []string{"pack", game, "-o", p5z, "--p5z", "--threads", "2"}, core.RunOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	emu := filepath.Join(dir, "dlc_emu")
	os.MkdirAll(filepath.Join(emu, "fakelib"), 0o755)
	os.WriteFile(filepath.Join(emu, "dlc_emu.ini"), []byte("[PSAL]\ncontent_id=UP0000-PPSA00000_00-MAXPACKLICENSE01\n"), 0o644)
	os.WriteFile(filepath.Join(emu, "fakelib", "libSceAppContent.sprx"), []byte("dlc_emu's\n"), 0o644)
	os.WriteFile(filepath.Join(emu, "libSceGameUpdate.sprx"), []byte("dlc_emu's too\n"), 0o644)
	it, err := Describe(engine, p5z)
	if err != nil {
		t.Fatal(err)
	}
	it.Grow = []string{emu}
	o := Options{Mode: ModeAddDLC}
	rec := newRecorder()
	(&Runner{Core: engine, OnItem: rec.item}).Run(context.Background(), PlanGrow([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "emu_taken: libSceAppContent.sprx" {
		t.Fatalf("a file of its own there: %s %q", state, detail)
	}
	it.Force = true
	rec = newRecorder()
	renamed := ""
	(&Runner{Core: engine, OnItem: rec.item, OnRenamed: func(_ int, to string) { renamed = to }}).Run(context.Background(), PlanGrow([]Item{it}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateOK || detail != "grown; emu_added" {
		t.Fatalf("replacing it: %s %q", state, detail)
	}
	if !strings.HasSuffix(renamed, " [+1 DLC].p5z") {
		t.Errorf("its name after: %q", renamed)
	}
	if it, err = Describe(engine, renamed); err != nil || len(it.DLC) != 1 || it.Grown != 1 {
		t.Errorf("after: %+v %v", it, err)
	}
}
