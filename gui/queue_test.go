// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// smallFS is a drive with little room: 100 bytes free, its root the folder given.
type smallFS struct{ root string }

func (s smallFS) Free(string) (uint64, error) { return 100, nil }
func (s smallFS) Type(string) (string, error) { return "NTFS", nil }
func (s smallFS) Root(string) string          { return s.root }

func saveSettings(t *testing.T, change func(*settings.Settings)) {
	t.Helper()
	s := settings.Defaults()
	change(&s)
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// The plans of a queue take from Settings what the page does not choose: the names of the files and
// the priority of the engine. The originals go only when compressing, as the page asked and as
// Settings says (to the recycle bin, or for good).
func TestQueueOptionsFromSettings(t *testing.T) {
	useSettings(t, t.TempDir())
	saveSettings(t, func(s *settings.Settings) {
		s.LowPriority, s.NameTemplate, s.DeletePermanently = true, "{title} [{id}] [v{version}]", true
	})
	a := &App{fs: realFS{}}
	it := jobs.Item{Path: t.TempDir(), TitleID: "PPSA10001", Name: "Starfall Odyssey", Version: "01.000.021", Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
	dest := t.TempDir()
	plans, o, err := a.plans("convert", withTo("p5z", it), Choices{Options: jobs.Options{Dest: dest}, DeleteOriginals: true, DeleteNoBin: true})
	if err != nil || !o.LowPriority || o.Originals != jobs.OriginalsDelete || o.OriginalsNoBin {
		t.Fatalf("%+v %v", o, err)
	}
	if filepath.Base(plans[0].Out) != "Starfall Odyssey [PPSA10001] [v01.000.021].p5z" {
		t.Errorf("the template of Settings: %q", plans[0].Out)
	}
	saveSettings(t, func(s *settings.Settings) { s.DeletePermanently = false })
	if _, o, _ := a.plans("convert", []jobs.Item{it}, Choices{Options: jobs.Options{Dest: dest}, DeleteOriginals: true, DeleteNoBin: true}); o.Originals != jobs.OriginalsTrash || !o.OriginalsNoBin {
		t.Errorf("to the recycle bin: %+v", o)
	}
	if _, o, _ := a.plans("convert", []jobs.Item{it}, Choices{Options: jobs.Options{Dest: dest, Originals: jobs.OriginalsDelete}}); o.Originals != jobs.OriginalsKeep {
		t.Errorf("not asked by the page: %+v", o)
	}
	if _, o, _ := a.plans("verify", []jobs.Item{it}, Choices{Options: jobs.Options{Dest: dest}, DeleteOriginals: true}); o.Originals != jobs.OriginalsKeep {
		t.Errorf("verify takes originals away: %+v", o)
	}
}

// Before a queue that sends the originals to the recycle bin starts, the page is told what each
// one takes, and which ones cannot go there (their drive has none, or they do not fit in it).
func TestPlanTellsTheOriginals(t *testing.T) {
	useSettings(t, t.TempDir())
	source := makeDump(t, t.TempDir(), "Starfall", "PPSA10001", "Starfall Odyssey")
	touch(t, source, "eboot.bin", 1000)
	it := jobs.Item{Path: source, TitleID: "PPSA10001", Name: "Starfall Odyssey", Kind: "folder", OriginalSize: 1000, HasZstdRuntime: true}
	a := &App{fs: realFS{}, trashCheck: func(string) string { return "too_big" }}
	opts := Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir()}, DeleteOriginals: true}
	views, err := a.Plan("convert", withTo(string(opts.Mode), it), opts)
	if err != nil || views[0].SourceSize != jobs.SizeOf(source) || views[0].SourceSize < 1000 || views[0].NoBin != "too_big" {
		t.Fatalf("%+v %v", views, err)
	}
	saveSettings(t, func(s *settings.Settings) { s.DeletePermanently = true })
	if views, _ := a.Plan("convert", withTo(string(opts.Mode), it), opts); views[0].NoBin != "" || views[0].SourceSize == 0 {
		t.Errorf("deleted for good, the bin is not asked: %+v", views[0])
	}
	opts.DeleteOriginals = false
	if views, _ := a.Plan("convert", withTo(string(opts.Mode), it), opts); views[0].NoBin != "" || views[0].SourceSize != 0 {
		t.Errorf("originals kept: %+v", views[0])
	}
}

// The space of the whole queue is told before it starts, by drive, with the numbers.
func TestSpaceOfAQueue(t *testing.T) {
	useSettings(t, t.TempDir())
	dest := t.TempDir()
	a := &App{fs: smallFS{root: dest}}
	items := []jobs.Item{
		{Path: t.TempDir(), TitleID: "PPSA10001", Name: "Starfall Odyssey", Kind: "folder", OriginalSize: 60, HasZstdRuntime: true},
		{Path: t.TempDir(), TitleID: "PPSA10002", Name: "Iron Harbor", Kind: "folder", OriginalSize: 50, HasZstdRuntime: true},
	}
	short, err := a.Space("convert", withTo("p5z", items...), Choices{Options: jobs.Options{Dest: dest}})
	if err != nil || len(short) != 1 || short[0].Need != 110 || short[0].Free != 100 || short[0].Root != dest {
		t.Fatalf("%+v %v", short, err)
	}
	if short, _ := a.Space("convert", withTo("p5z", items[:1]...), Choices{Options: jobs.Options{Dest: dest}}); len(short) != 0 {
		t.Errorf("one fits: %+v", short)
	}
	if short, _ := a.Space("verify", items, Choices{}); len(short) != 0 {
		t.Errorf("verify: %+v", short)
	}
}

// A queue with the originals to delete for good: each goes once its new one is in its place, and
// the log in the folder of the settings says what was removed. Without it, or for a .p5z unpacked,
// nothing goes.
func TestStartRemovesOriginals(t *testing.T) {
	t.Setenv(fakecore.Env, "writes")
	folder := t.TempDir()
	useSettings(t, folder)
	saveSettings(t, func(s *settings.Settings) { s.DeletePermanently = true })
	for _, c := range []struct {
		to   string
		ask  bool
		gone bool
	}{{"p5z", false, false}, {"original", true, false}, {"p5z", true, true}} {
		source := makeDump(t, t.TempDir(), "Starfall", "PPSA10001", "Starfall Odyssey")
		kind := "folder"
		if c.to == "original" {
			source = touch(t, t.TempDir(), "Starfall.p5z", 10)
			kind = "p5z"
		}
		it := jobs.Item{Path: source, TitleID: "PPSA10001", Name: "Starfall Odyssey", Kind: kind, OriginalSize: 10, HasZstdRuntime: true}
		events := newPageEvents()
		a := pageApp(os.Args[0], events)
		if err := a.Start("convert", withTo(c.to, it), Choices{Options: jobs.Options{Dest: t.TempDir()}, DeleteOriginals: c.ask}); err != nil {
			t.Fatal(err)
		}
		sum := events.wait(t)
		_, err := os.Stat(source)
		if gone := errors.Is(err, fs.ErrNotExist); sum.Done != 1 || gone != c.gone || (sum.Deleted == 1) != c.gone {
			t.Errorf("%s ask=%v: %+v, gone %v", c.to, c.ask, sum, gone)
		}
		if c.gone && !strings.Contains(events.last(0).Detail, "original_deleted") {
			t.Errorf("the detail: %+v", events.last(0))
		}
	}
	log, err := os.ReadFile(filepath.Join(folder, "maxpack.log"))
	if err != nil || strings.Count(string(log), "Deleted for good") != 1 || !strings.Contains(string(log), "Starfall") {
		t.Errorf("log: %q %v", log, err)
	}
}

// What a queue cut short left apart is offered when MaxPack opens again, with what it takes, and
// taken away when the user says so.
func TestLeftoversOffered(t *testing.T) {
	folder := t.TempDir()
	useSettings(t, folder)
	a := &App{}
	if found := a.Leftovers(); len(found) != 0 {
		t.Fatalf("%+v", found)
	}
	tmp := touch(t, t.TempDir(), "Starfall Odyssey [PPSA10001].p5z"+jobs.TmpSuffix, 7)
	journal := a.journal()
	journal.Add(tmp)
	found := a.Leftovers()
	if len(found) != 1 || found[0].Path != tmp || found[0].Size != 7 {
		t.Fatalf("%+v", found)
	}
	if failed := a.CleanLeftovers(); len(failed) != 0 {
		t.Fatalf("%v", failed)
	}
	if _, err := os.Stat(tmp); !errors.Is(err, fs.ErrNotExist) || len(a.Leftovers()) != 0 {
		t.Errorf("still there: %v", err)
	}
}

// The report of a game for an issue: what MaxPack, its engine and the PC are, the settings that
// matter and how the game is, never its name, title ID or path, whatever its detail says.
func TestReportHasNoNames(t *testing.T) {
	useSettings(t, t.TempDir())
	saveSettings(t, func(s *settings.Settings) { s.LowPriority, s.Level, s.Threads = true, 12, 24 })
	// the engine of the test knows no game: the report says what the page told
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, filepath.Join(t.TempDir(), "none.json"))
	out := filepath.Join(t.TempDir(), "Starfall Odyssey [PPSA10001].p5z")
	request := ReportRequest{Section: "convert", Mode: "p5z", Games: []ReportGame{{
		Kind: "folder", OriginalSize: 8 << 30, OutSize: 2400 << 20, Volumes: 1, State: "ok",
		Detail: "old_not_deleted: " + out + ".maxpack-old; original_trashed", Out: out,
	}, {
		Kind: "exfat", OriginalSize: 168 << 30, State: "error",
		Detail: "verify_failed: files_bad:2; tmp_not_deleted: E:\\Starfall Odyssey [PPSA10001].p5z.maxpack-tmp: Access is denied.",
	}, {
		Kind: "p5z", Packed: true, OriginalSize: 69 << 30, P5zSize: 33 << 30, Volumes: 9,
	}, {
		// the engine's words of a failure with no code of its own (#10), a path in them whatever came
		Kind: "p5z", Packed: true, State: "error",
		Detail: "io; " + jobs.EngineSaid + "cannot open E:\\Juegos\\Starfall Odyssey [PPSA10001].p5z: the list is damaged",
	}}}
	a := &App{core: os.Args[0]}
	text := a.reportText(request)
	for _, banned := range []string{"Starfall", "PPSA10001", "Odyssey", out, "Access is denied", "E:\\"} {
		if strings.Contains(text, banned) {
			t.Errorf("the report says %q:\n%s", banned, text)
		}
	}
	for _, want := range []string{
		"MaxPack: " + version, "Engine: maxpack", "System: ", runtime.GOARCH, "CPU threads: ", "RAM: ",
		"level 12", "threads 24", "low priority on", "originals kept", "{title} [{id}]",
		"dump folder", "exFAT image", "8.0 GiB", "2.3 GiB", "Volumes: 1", "Volumes: 9",
		"Result: ok (old_not_deleted, original_trashed)", "Result: error (verify_failed, files_bad:2, tmp_not_deleted)",
		"Result: error (io)\nEngine said: cannot open <file>.p5z: the list is damaged\n",
		"| 8.0 → 2.3 GiB (−71 %) | p5z | 1 | ? | ? | ? | ? | ? | ? |  |",
		"| 69.0 → 33.0 GiB (−52 %) | p5z | 9 | ? | ? | ? | ? | ? | ? |  |",
		"github.com/DeLFuS77/maxpack/issues/new?template=bug_report.yml",
		"github.com/DeLFuS77/maxpack-ps5/issues/new?template=game_report.yml",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not say %q:\n%s", want, text)
		}
	}
	// without a game, what MaxPack and the PC are
	if text := a.reportText(ReportRequest{}); !strings.Contains(text, "CPU threads: ") || strings.Contains(text, "Game 1") {
		t.Errorf("without games:\n%s", text)
	}
	// it goes to the clipboard
	var copied string
	a.clipboard = func(text string) error { copied = text; return nil }
	if text, err := a.CopyReport(request); err != nil || copied != text || text == "" {
		t.Errorf("copied %d bytes, %v", len(copied), err)
	}
}

// The window opens only its own links, in the browser of the system.
func TestOpenLink(t *testing.T) {
	var opened []string
	a := &App{openURL: func(url string) { opened = append(opened, url) }}
	for _, name := range []string{"bug", "game"} {
		if err := a.OpenLink(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := a.OpenLink("https://example.com"); err == nil {
		t.Error("a link of the page was opened")
	}
	if len(opened) != 2 || !strings.HasSuffix(opened[0], "template=bug_report.yml") || !strings.HasSuffix(opened[1], "template=game_report.yml") {
		t.Errorf("%v", opened)
	}
}

// The preview of a template in Settings: with a game of the list, or an invented one; a folder
// for the console keeps its TITLE_ID; a template that is not one says so.
func TestNamePreview(t *testing.T) {
	a := &App{}
	p := a.NamePreview("{title} [{id}] [{region}] [v{version}]", nil)
	if p.P5z != "Starfall Odyssey [PPSA10001] [EUR] [v01.000.021].p5z" || p.Original != "Starfall Odyssey [PPSA10001] [EUR] [v01.000.021]" || p.Folder != "PPSA10001" ||
		p.Exfat != "Starfall Odyssey [PPSA10001] [EUR] [v01.000.021].exfat" || p.Error {
		t.Errorf("%+v", p)
	}
	it := jobs.Item{Path: "x", Name: "Iron Harbor", TitleID: "PPSA10002", Version: "01.000.000", Kind: "exfat"}
	if p := a.NamePreview("{title} [{id}] [{region}] [v{version}]", &it); p.P5z != "Iron Harbor [PPSA10002] [v01.000.000].p5z" || p.Folder != "PPSA10002" ||
		p.Exfat != "Iron Harbor [PPSA10002] [v01.000.000].exfat" {
		t.Errorf("%+v", p)
	}
	if p := a.NamePreview("{name}", nil); !p.Error || p.P5z != "Starfall Odyssey [PPSA10001].p5z" {
		t.Errorf("a bad template: %+v", p)
	}
}

// The names preview says the .ffpkg of the game as its .exfat's, with the other extension.
func TestNamePreviewFfpkg(t *testing.T) {
	a := &App{}
	p := a.NamePreview("{title} [{id}] [{region}] [v{version}]", nil)
	if p.Ffpkg != "Starfall Odyssey [PPSA10001] [EUR] [v01.000.021].ffpkg" || strings.TrimSuffix(p.Ffpkg, ".ffpkg") != strings.TrimSuffix(p.Exfat, ".exfat") {
		t.Errorf("%+v", p)
	}
	long := jobs.Item{Path: "x", Name: strings.Repeat("Long ", 30), TitleID: "PPSA10002", Version: "01.000.000", Kind: "exfat"}
	if p := a.NamePreview("{title} [{id}]", &long); len(strings.TrimSuffix(p.Ffpkg, ".ffpkg")) > jobs.ExfatStemMax || !strings.Contains(p.Ffpkg, "PPSA10002") {
		t.Errorf("a long title: %q", p.Ffpkg)
	}
}
// Rename with the engine of the test: what each game is comes from info, as Details reads it;
// the names are shown before anything changes, and renaming does what was shown.
func TestRenameWithTheFakeCore(t *testing.T) {
	useSettings(t, t.TempDir())
	saveSettings(t, func(s *settings.Settings) { s.NameTemplate = "{title} [{id}] [{region}] [v{version}]" })
	dir := t.TempDir()
	p5z := touch(t, dir, "starfall.p5z", 3)
	image := touch(t, dir, "harbor.exfat", 3)
	dump := makeDump(t, dir, "neon", "PPSA10003", "Neon Meridian")
	os.WriteFile(filepath.Join(dump, "sce_sys", "param.json"), []byte(`{"titleId":"PPSA10003","contentId":"JP0003-PPSA10003_00-NEONMERIDIAN0000"}`), 0o644)
	broken := touch(t, dir, "broken.p5z", 3)
	infos := map[string]map[string]any{
		"starfall.p5z": {"kind": "p5z", "title_id": "PPSA10001", "name": "Starfall Odyssey", "version": "01.000.021", "packed": true},
		"harbor.exfat": {"kind": "exfat", "title_id": "PPSA10002", "name": "Iron Harbor", "version": ""},
		"neon":         {"kind": "folder", "title_id": "PPSA10003", "name": "Neon Meridian", "version": "01.000.000"},
	}
	data, _ := json.Marshal(infos)
	file := filepath.Join(t.TempDir(), "infos.json")
	os.WriteFile(file, data, 0o644)
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, file)
	a := &App{core: os.Args[0]}
	var items []jobs.Item
	for _, path := range []string{p5z, image, dump, broken} {
		game, err := a.Describe(path)
		if path == broken {
			if err == nil {
				t.Fatal("a game the engine cannot read was read")
			}
			items = append(items, jobs.Item{Path: path})
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, game.Item)
	}
	plans := a.RenamePlan(items)
	want := []string{"Starfall Odyssey [PPSA10001] [v01.000.021].p5z", "Iron Harbor [PPSA10002].exfat", "Neon Meridian [PPSA10003] [JPN] [v01.000.000]", ""}
	for i, w := range want {
		if got := filepath.Base(plans[i].To); w != "" && got != w || w == "" && plans[i].Block != "cannot_read" {
			t.Errorf("%d: %q %q, expected %q", i, got, plans[i].Block, w)
		}
	}
	if _, err := os.Stat(p5z); err != nil {
		t.Fatal("the plan renamed something")
	}
	results, err := a.Rename(items)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range want[:3] {
		if results[i].State != jobs.StateOK {
			t.Errorf("%d: %+v", i, results[i])
		}
		if _, err := os.Stat(filepath.Join(dir, w)); err != nil {
			t.Errorf("%s is not there: %v", w, err)
		}
	}
	if results[3].State != jobs.StateSkipped || results[3].Detail != "cannot_read" {
		t.Errorf("the broken one: %+v", results[3])
	}
	// nothing is renamed while a queue runs
	a.queue = &queue{}
	if _, err := a.Rename(items); err == nil {
		t.Error("renamed while a queue runs")
	}
}

// Games added to the section whose queue runs join it: told as queued, done after the others with
// its options, and counted in its summary; one taken out before its turn is not done. Another
// section, or a queue that ended, takes nothing.
func TestAppendJoinsTheQueue(t *testing.T) {
	t.Setenv(fakecore.Env, "writes")
	useSettings(t, t.TempDir())
	dest := t.TempDir()
	events := newPageEvents()
	a := pageApp(os.Args[0], events)
	it := func(id, name string) jobs.Item {
		return jobs.Item{Path: makeDump(t, t.TempDir(), name, id, name), TitleID: id, Name: name, Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
	}
	var appended int
	var appendErr, otherErr error
	var removed, removedAgain bool
	done := false
	a.onItem = func(i int, state, detail string) {
		if i != 0 || state != jobs.StatePacking || done {
			return
		}
		done = true
		appended, appendErr = a.Append("convert", withTo("p5z", it("PPSA10002", "Iron Harbor"), it("PPSA10003", "Neon Meridian")), nil, nil, false)
		_, otherErr = a.Append("verify", []jobs.Item{it("PPSA10004", "Lost Signal")}, nil, nil, false)
		removed = a.Unqueue("convert", appended+1)
		removedAgain = a.Unqueue("convert", 0)
	}
	if err := a.Start("convert", withTo("p5z", it("PPSA10001", "Starfall Odyssey")), Choices{Options: jobs.Options{Dest: dest}}); err != nil {
		t.Fatal(err)
	}
	sum := events.wait(t)
	if appendErr != nil || appended != 1 || otherErr == nil || !removed || removedAgain {
		t.Fatalf("append %d %v, other %v, removed %v %v", appended, appendErr, otherErr, removed, removedAgain)
	}
	if sum.Done != 2 || sum.Skipped+sum.Failed+sum.Cancelled != 0 {
		t.Fatalf("%+v", sum)
	}
	if got := strings.Join(events.states(1), " "); got != "queued packing verifying ok" {
		t.Errorf("the one added: %s", got)
	}
	if got := strings.Join(events.states(2), " "); got != "queued" {
		t.Errorf("the one taken out: %s", got)
	}
	if last := events.last(1); filepath.Base(last.Out) != "Iron Harbor [PPSA10002].p5z" {
		t.Errorf("not made with the options of the queue: %+v", last)
	}
	if _, err := a.Append("convert", []jobs.Item{it("PPSA10005", "Quiet Tide")}, nil, nil, false); err == nil {
		t.Error("added to a queue that ended")
	}
}

// Several folders, files and dumps given at once (dropped on the window, or chosen together) are
// each taken as one folder is: a game, or the games right below it.
func TestSeveralFoldersAtOnce(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	a1 := makeDump(t, first, "Starfall", "PPSA10001", "Starfall Odyssey")
	a2 := makeDump(t, first, "Harbor", "PPSA10002", "Iron Harbor")
	b1 := makeDump(t, second, "Neon", "PPSA10003", "Neon Meridian")
	single := makeDump(t, t.TempDir(), "Signal", "PPSA10004", "Lost Signal")
	image := touch(t, t.TempDir(), "tide.exfat", 1)
	a := &App{}
	got := a.Expand([]string{first, second, single, image}, "convert")
	want := []string{a2, a1, b1, single, image}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%v\nexpected %v", got, want)
	}
	given := routeFiles(launch{files: []string{first, second, image, touch(t, t.TempDir(), "x.p5z", 1)}})
	if len(given.Convert) != 4 || len(given.Details) != 0 {
		t.Errorf("given to MaxPack: %+v", given)
	}
	// the dialog of several folders gives each to Expand
	a.ctx = context.Background()
	a.chooseFolders = func() ([]string, error) { return []string{first, single}, nil }
	if got, err := a.ChooseFolder("convert"); err != nil || strings.Join(got, "|") != strings.Join([]string{a2, a1, single}, "|") {
		t.Errorf("%v %v", got, err)
	}
}

// A report says what each image is (its kind, what a container holds, whether it is compressed),
// never "dump folder", and nothing of its name; its sizes before are the image's file, which the row
// for the compatibility list is against (no row when it is not known), a folder's the game's.
func TestReportSaysTheImage(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, filepath.Join(t.TempDir(), "none.json"))
	a := &App{core: os.Args[0]}
	games := []ReportGame{
		{Kind: "exfat", OriginalSize: 10 << 30},
		{Kind: "ufs2", OriginalSize: 10 << 30},
		{Kind: "pfs", Compressed: true, OriginalSize: 10 << 30},
		{Kind: "pfsc", Inner: "exfat", Compressed: true, OriginalSize: 10 << 30, ImageSize: 6 << 30, OutSize: 4 << 30, State: "ok"},
		{Kind: "pfsc", Inner: "ufs2", OriginalSize: 10 << 30},
		{Kind: "pfsc", Inner: "pfs", Compressed: true, OriginalSize: 10 << 30},
		{Kind: "later", OriginalSize: 10 << 30},
		{Kind: "Iron Harbor", OriginalSize: 10 << 30},
		// an image whose file is not known: no row, as nothing it saved is known
		{Kind: "ufs2", OriginalSize: 12 << 30, OutSize: 3 << 30, State: "ok"},
		{Kind: "folder", OriginalSize: 8 << 30, OutSize: 2 << 30, State: "ok"},
	}
	text := a.reportText(ReportRequest{Section: "convert", Mode: "p5z", Games: games})
	for _, want := range []string{
		"Kind: exFAT image (.exfat)\n", "Kind: UFS2 image (.ffpkg)\n", "Kind: PFS image (.ffpfs), compressed\n",
		"Kind: PFS container (.ffpfsc) with an exFAT image inside, compressed\n",
		"Kind: PFS container (.ffpfsc) with a UFS2 image inside\n",
		"Kind: PFS container (.ffpfsc) with a PFS image inside, compressed\n",
		"Kind: image (later)\n", "Kind: image\n",
		// the image's file, and the row for the compatibility list against it; a folder's, the game's
		"Image file: 6.0 GiB (6442450944 bytes)\n",
		"| 6.0 → 4.0 GiB (−33 %) | p5z | ? |",
		"| 8.0 → 2.0 GiB (−75 %) | p5z | ? |",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not say %q:\n%s", want, text)
		}
	}
	for _, banned := range []string{"Iron Harbor", "10.0 → 4.0", "12.0 → 3.0"} {
		if strings.Contains(text, banned) {
			t.Errorf("the report says %q:\n%s", banned, text)
		}
	}
	// only the folder is a dump folder
	if strings.Count(text, "dump folder") != 1 {
		t.Errorf("the report calls an image a dump folder:\n%s", text)
	}
}

// A game added to a queue of Convert that runs is planned by its own pair, whatever the rows there are: a .p5z To a
// folder is unpacked and verified while a dump is packed to an .exfat, and with Delete originals on only the dump goes.
// One with no To gets Settings' Mode; a pair it cannot be is skipped, never run.
func TestAppendPerRow(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	useSettings(t, t.TempDir())
	saveSettings(t, func(s *settings.Settings) { s.DeletePermanently = true })
	dest := t.TempDir()
	events := newPageEvents()
	a := pageApp(os.Args[0], events)
	dump := jobs.Item{Path: makeDump(t, t.TempDir(), "Copper Vale", "PPSA01234", "Copper Vale"), TitleID: "PPSA01234", Name: "Copper Vale",
		Kind: "folder", OriginalSize: 10, HasZstdRuntime: true, To: jobs.ToExfat}
	p5z := jobs.Item{Path: touchFile(t, "Copper Vale.p5z"), TitleID: "PPSA01235", Name: "Copper Vale", Kind: "p5z", OriginalSize: 10,
		Packed: true, HasZstdRuntime: true, To: jobs.ToFolder}
	other := jobs.Item{Path: touchFile(t, "Other.exfat"), TitleID: "PPSA01236", Name: "Copper Vale", Kind: "exfat", OriginalSize: 10,
		To: jobs.ToOriginal}
	var modes []jobs.Mode
	var appendErr error
	done := false
	a.onItem = func(i int, state, detail string) {
		if i != 0 || state != jobs.StatePacking || done {
			return
		}
		done = true
		var first int
		first, appendErr = a.Append("convert", []jobs.Item{p5z, other}, nil, nil, false)
		a.mutex.Lock()
		q := a.queue
		a.mutex.Unlock()
		for n := first; n < q.jobs.Len(); n++ {
			p, _ := q.jobs.Plan(n)
			modes = append(modes, p.Mode)
		}
	}
	if err := a.Start("convert", []jobs.Item{dump}, Choices{Options: jobs.Options{Dest: dest}, DeleteOriginals: true}); err != nil {
		t.Fatal(err)
	}
	sum := events.wait(t)
	if appendErr != nil || !reflect.DeepEqual(modes, []jobs.Mode{jobs.ModeConsole, ""}) {
		t.Fatalf("%v %v", modes, appendErr)
	}
	if sum.Done != 2 || sum.Skipped != 1 || sum.Failed != 0 {
		t.Fatalf("%+v %+v", sum, events.items)
	}
	if got := strings.Join(events.states(1), " "); got != "queued unpacking verifying ok" {
		t.Errorf("the .p5z added: %s", got)
	}
	if last := events.last(2); last.State != jobs.StateSkipped || last.Detail != "not_maxpack" {
		t.Errorf("an .exfat of another tool to its original: %+v", last)
	}
	if _, err := os.Stat(dump.Path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the dump packed is still there: %v", err)
	}
	if _, err := os.Stat(p5z.Path); err != nil {
		t.Errorf("the .p5z unpacked went: %v", err)
	}
}

// A game added to a queue of Convert whose output would be the source of a game there not yet done (at work or
// waiting), or whose source such a game would make, is skipped as duplicate_target: one would replace what the
// other reads. A game that ended (done, or skipped as blocked) or was taken out reads nothing more: what it made, or
// its source, may be converted again in the same queue.
func TestAppendOutIsASource(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	useSettings(t, t.TempDir())
	dest := t.TempDir()
	events := newPageEvents()
	a := pageApp(os.Args[0], events)
	mine := jobs.Item{Path: touch(t, dest, "Copper Vale [PPSA01234].exfat", 10), TitleID: "PPSA01234", Name: "Copper Vale", Kind: "exfat",
		MaxpackImage: true, OriginalSize: 10, HasZstdRuntime: true, To: jobs.ToP5z}
	dump := jobs.Item{Path: makeDump(t, t.TempDir(), "Copper Vale", "PPSA01235", "Copper Vale"), TitleID: "PPSA01235", Name: "Copper Vale",
		Kind: "folder", OriginalSize: 10, HasZstdRuntime: true, To: jobs.ToExfat}
	// blocked (not_maxpack): it never runs
	other := jobs.Item{Path: touch(t, dest, "Other.exfat", 10), TitleID: "PPSA01236", Name: "Copper Vale", Kind: "exfat", OriginalSize: 10,
		To: jobs.ToOriginal}
	// taken out before its turn
	third := jobs.Item{Path: touch(t, dest, "Third.exfat", 10), TitleID: "PPSA01237", Name: "Copper Vale", Kind: "exfat", MaxpackImage: true,
		OriginalSize: 10, HasZstdRuntime: true, To: jobs.ToFolder}
	p5zTo := func(name, id string) jobs.Item {
		return jobs.Item{Path: touchFile(t, name+".p5z"), TitleID: id, Name: "Copper Vale", Kind: "p5z", OriginalSize: 10, Packed: true,
			HasZstdRuntime: true, To: jobs.ToExfat}
	}
	var appendErr error
	removed, done := false, false
	a.onItem = func(i int, state, detail string) {
		// once the first game ended and the second is at work
		if i != 1 || state != jobs.StatePacking || done {
			return
		}
		done = true
		removed = a.Unqueue("convert", 3)
		a.mutex.Lock()
		q := a.queue
		a.mutex.Unlock()
		running, _ := q.jobs.Plan(1)
		items := []jobs.Item{
			// to the .exfat the first game read, which ended: allowed
			p5zTo("Copper Vale [PPSA01234]", "PPSA01234"),
			// from what the game at work makes: skipped
			{Path: running.Out, TitleID: "PPSA01235", Name: "Copper Vale", Kind: "exfat", MaxpackImage: true, OriginalSize: 10,
				HasZstdRuntime: true, To: jobs.ToFolder},
			// to the source of the blocked game, and of the one taken out: allowed
			p5zTo("Other", "PPSA01236"),
			p5zTo("Third", "PPSA01237"),
		}
		_, appendErr = a.Append("convert", items, []string{mine.Path, other.Path, third.Path}, nil, false)
	}
	if err := a.Start("convert", []jobs.Item{mine, dump, other, third}, Choices{Options: jobs.Options{Dest: dest}}); err != nil {
		t.Fatal(err)
	}
	sum := events.wait(t)
	if appendErr != nil || !removed || sum.Done != 5 || sum.Skipped != 2 {
		t.Fatalf("%v %v %+v %+v", appendErr, removed, sum, events.items)
	}
	for i, want := range map[int]string{0: "ok", 1: "ok", 2: "skipped not_maxpack", 4: "ok", 5: "skipped duplicate_target", 6: "ok", 7: "ok"} {
		last := events.last(i)
		if got := strings.TrimSpace(last.State + " " + last.Detail); !strings.HasPrefix(got, want) {
			t.Errorf("%d: %+v, want %s", i, last, want)
		}
	}
}

// The watched folder only ever packs, to Settings' Mode, whatever the page sends: a game it brought whose To unpacks
// is never run, and one that cannot become Settings' Mode (an .exfat MaxPack made, in a folder watched for .exfat) is
// left alone rather than packed to something else; Start writes why in the log. A game not watched goes as its To says.
func TestWatchedOnlyPacks(t *testing.T) {
	t.Setenv(fakecore.Env, "writes")
	folder := t.TempDir()
	useSettings(t, folder)
	saveSettings(t, func(s *settings.Settings) { s.Mode = jobs.ModeExfat })
	dest := t.TempDir()
	p5z := func(name string, to string, watched bool) jobs.Item {
		return jobs.Item{Path: touchFile(t, name+".p5z"), TitleID: "PPSA01234", Name: name, Kind: "p5z", OriginalSize: 10, Packed: true,
			HasZstdRuntime: true, To: to, Watched: watched}
	}
	mine := jobs.Item{Path: touchFile(t, "Mine.exfat"), TitleID: "PPSA01235", Name: "Mine", Kind: "exfat", MaxpackImage: true,
		OriginalSize: 10, HasZstdRuntime: true, Watched: true}
	dump := jobs.Item{Path: makeDump(t, t.TempDir(), "Copper Vale", "PPSA01236", "Copper Vale"), TitleID: "PPSA01236", Name: "Copper Vale",
		Kind: "folder", OriginalSize: 10, HasZstdRuntime: true, Watched: true}
	items := []jobs.Item{p5z("Original", jobs.ToOriginal, true), p5z("Folder", jobs.ToFolder, true), mine, dump, p5z("Mine Too", jobs.ToOriginal, false)}
	want := []string{"watch_never_unpacks", "watch_never_unpacks", "watch_not_destination", "", ""}
	a := &App{fs: realFS{}}
	views, err := a.Plan("convert", items, Choices{Options: jobs.Options{Dest: dest}})
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range want {
		if views[i].Block != w {
			t.Errorf("%d (%s, To %q): %q, want %q", i, filepath.Base(items[i].Path), views[i].Item.To, views[i].Block, w)
		}
	}
	events := newPageEvents()
	b := pageApp(os.Args[0], events)
	if err := b.Start("convert", items, Choices{Options: jobs.Options{Dest: dest}}); err != nil {
		t.Fatal(err)
	}
	if sum := events.wait(t); sum.Skipped != 3 || sum.Done != 2 {
		t.Fatalf("%+v %+v", sum, events.items)
	}
	log, _ := os.ReadFile(filepath.Join(folder, "maxpack.log"))
	for _, path := range []string{items[0].Path, items[1].Path, mine.Path} {
		if !strings.Contains(string(log), "Watched folder: left alone") || !strings.Contains(string(log), path) {
			t.Errorf("the log does not say %s:\n%s", path, log)
		}
	}
	if strings.Contains(string(log), dump.Path) || strings.Contains(string(log), items[4].Path) {
		t.Errorf("the log names a game that went:\n%s", log)
	}
}

// A saved Mode of ffpkg with an engine that does not write .ffpkg reads as exfat: a watched game is planned To exfat
// and not blocked, and Settings keeps what it had.
func TestWatchedSavedFfpkgWithoutEngine(t *testing.T) {
	before := jobs.CanFfpkg()
	jobs.SetFfpkg(false)
	t.Cleanup(func() { jobs.SetFfpkg(before) })
	folder := t.TempDir()
	useSettings(t, folder)
	saveSettings(t, func(s *settings.Settings) { s.Mode = jobs.ModeFfpkg })
	dump := jobs.Item{Path: makeDump(t, t.TempDir(), "Copper Vale", "PPSA01236", "Copper Vale"), TitleID: "PPSA01236", Name: "Copper Vale",
		Kind: "folder", OriginalSize: 10, HasZstdRuntime: true, Watched: true}
	a := &App{fs: realFS{}}
	views, err := a.Plan("convert", []jobs.Item{dump}, Choices{Options: jobs.Options{Dest: t.TempDir()}})
	if err != nil || len(views) != 1 {
		t.Fatal(views, err)
	}
	if views[0].Block != "" || views[0].Item.To != jobs.ToExfat {
		t.Errorf("block %q, To %q", views[0].Block, views[0].Item.To)
	}
	if saved, _ := settings.Load(); saved.Mode != jobs.ModeFfpkg {
		t.Errorf("Settings changed: %q", saved.Mode)
	}
}

// The names preview says the .ffpfs and the .ffpfsc of the game as its .exfat's, with the other extension; a long title
// gives way first, the stem at most 63 bytes.
func TestNamePreviewPfs(t *testing.T) {
	a := &App{}
	p := a.NamePreview("{title} [{id}] [{region}] [v{version}]", nil)
	stem := strings.TrimSuffix(p.Exfat, ".exfat")
	if p.Ffpfs != stem+".ffpfs" || p.Ffpfsc != stem+".ffpfsc" {
		t.Errorf("%+v", p)
	}
	long := jobs.Item{Path: "x", Name: strings.Repeat("Long ", 30), TitleID: "PPSA10002", Version: "01.000.000", Kind: "exfat"}
	p = a.NamePreview("{title} [{id}]", &long)
	for name, ext := range map[string]string{p.Ffpfs: ".ffpfs", p.Ffpfsc: ".ffpfsc"} {
		if !strings.HasSuffix(name, ext) || len(strings.TrimSuffix(name, ext)) > jobs.ExfatStemMax || !strings.Contains(name, "PPSA10002") {
			t.Errorf("a long title: %q", name)
		}
	}
}

// TestNamePreviewPkg: the .pkg is named as the .exfat is, with its own extension and the same stem limit.
func TestNamePreviewPkg(t *testing.T) {
	a := &App{}
	p := a.NamePreview("{title} [{id}] [{region}] [v{version}]", nil)
	if p.Pkg != strings.TrimSuffix(p.Exfat, ".exfat")+".pkg" {
		t.Errorf("%+v", p)
	}
	long := jobs.Item{Path: "x", Name: strings.Repeat("Long ", 30), TitleID: "PPSA10002", Version: "01.000.000", Kind: "exfat"}
	if p = a.NamePreview("{title} [{id}]", &long); !strings.HasSuffix(p.Pkg, ".pkg") || len(strings.TrimSuffix(p.Pkg, ".pkg")) > jobs.ExfatStemMax || !strings.Contains(p.Pkg, "PPSA10002") {
		t.Errorf("a long title: %q", p.Pkg)
	}
}

// Skip stops the game at work of the section whose queue runs, which ends Skipped ("skipped_now"), and the queue
// goes on; with no queue, or for another section, or for a game not at work, it does nothing and says false.
func TestAppSkip(t *testing.T) {
	t.Setenv(fakecore.Env, "writes")
	useSettings(t, t.TempDir())
	events := newPageEvents()
	a := pageApp(os.Args[0], events)
	if a.Skip("convert", 0) {
		t.Fatal("skipped with no queue")
	}
	it := func(id, name string) jobs.Item {
		return jobs.Item{Path: makeDump(t, t.TempDir(), name, id, name), TitleID: id, Name: name, Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
	}
	var other, waiting, skipped bool
	done := false
	a.onItem = func(i int, state, detail string) {
		if i != 0 || state != jobs.StatePacking || done {
			return
		}
		done = true
		other = a.Skip("verify", 0)
		waiting = a.Skip("convert", 1)
		skipped = a.Skip("convert", 0)
	}
	items := withTo("p5z", it("PPSA10001", "Starfall Odyssey"), it("PPSA10002", "Iron Harbor"))
	if err := a.Start("convert", items, Choices{Options: jobs.Options{Dest: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	sum := events.wait(t)
	if other || waiting || !skipped {
		t.Fatalf("another section %v, a game waiting %v, the one at work %v", other, waiting, skipped)
	}
	if last := events.last(0); last.State != jobs.StateSkipped || last.Detail != "skipped_now" {
		t.Errorf("the one skipped: %+v", last)
	}
	if last := events.last(1); last.State != jobs.StateOK {
		t.Errorf("the next one: %+v", last)
	}
	if sum.Skipped != 1 || sum.Done != 1 {
		t.Errorf("%+v", sum)
	}
	if a.Skip("convert", 1) {
		t.Error("skipped once the queue ended")
	}
}

// CopyText puts the text on the clipboard; with no window it says so.
func TestAppCopyText(t *testing.T) {
	var got string
	a := &App{clipboard: func(text string) error { got = text; return nil }}
	if err := a.CopyText("PPSA10001"); err != nil || got != "PPSA10001" {
		t.Errorf("%v, copied %q", err, got)
	}
	if err := (&App{}).CopyText("PPSA10001"); !errors.Is(err, errNoWindow) {
		t.Errorf("with no window: %v", err)
	}
}
