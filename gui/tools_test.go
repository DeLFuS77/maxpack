// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// toolPage is a page that keeps what the window tells of a comparison or a measure.
type toolPage struct {
	mutex  sync.Mutex
	events map[string][]any
}

func (p *toolPage) emit(event string, data any) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if p.events == nil {
		p.events = map[string][]any{}
	}
	p.events[event] = append(p.events[event], data)
}

func (p *toolPage) count(event string) int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return len(p.events[event])
}

// Compress gives the engine the threads of Settings (from Measure this PC); none is all of them,
// and Decompress always takes all.
func TestQueueThreadsFromSettings(t *testing.T) {
	useSettings(t, t.TempDir())
	it := jobs.Item{Path: t.TempDir(), TitleID: "PPSA10001", Name: "Starfall Odyssey", Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
	a := &App{fs: realFS{}}
	has := func(args []string) bool { return strings.Contains(strings.Join(args, " "), "--threads 24") }
	plans, _, _ := a.plans("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir(), Threads: 24}})
	if strings.Contains(strings.Join(plans[0].Args, " "), "--threads") {
		t.Errorf("the page chose the threads: %q", plans[0].Args)
	}
	saveSettings(t, func(s *settings.Settings) { s.Threads = 24 })
	plans, _, _ = a.plans("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir()}})
	if !has(plans[0].Args) {
		t.Errorf("compress: %q", plans[0].Args)
	}
	p5z := jobs.Item{Path: touchFile(t, "Starfall.p5z"), TitleID: "PPSA10001", Name: "Starfall Odyssey", Kind: "p5z", OriginalSize: 10}
	plans, _, _ = a.plans("decompress", []jobs.Item{p5z}, Choices{Options: jobs.Options{Dest: t.TempDir()}})
	if strings.Contains(strings.Join(plans[0].Args, " "), "--threads") {
		t.Errorf("decompress: %q", plans[0].Args)
	}
}

func touchFile(t *testing.T, name string) string { return touch(t, t.TempDir(), name, 10) }

// Compare levels: the table of the engine, each level told as it comes and the progress, with the
// threads of Settings.
func TestCompareLevelsTellsThePage(t *testing.T) {
	useSettings(t, t.TempDir())
	saveSettings(t, func(s *settings.Settings) { s.Threads = 6 })
	t.Setenv(fakecore.Env, "levels")
	page := &toolPage{}
	a := &App{core: os.Args[0], emit: page.emit}
	got, err := a.CompareLevels(jobs.Item{Path: t.TempDir(), Kind: "folder"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 2 || got.Rows[1].Level != 19 || got.Threads != 6 {
		t.Errorf("%+v", got)
	}
	if page.count("tool:level") != 2 || page.count("tool:progress") != 2 {
		t.Errorf("told: %v", page.events)
	}
}

// Measure this PC: the result, and the threads recommended kept in Settings, which Compress then
// uses; all of them recommended keeps "all" (0).
func TestMeasureKeepsTheThreads(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "measure")
	page := &toolPage{}
	a := &App{core: os.Args[0], emit: page.emit}
	saveSettings(t, func(s *settings.Settings) { s.Level = 12 })
	got, err := a.MeasurePC(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got.Recommended != 6 || got.Level != 12 || !got.DiskMeasured || got.Threads != 6 {
		t.Errorf("%+v", got)
	}
	if saved, _ := settings.Load(); saved.Threads != 6 || saved.Level != 12 {
		t.Errorf("kept: %+v", saved)
	}
	if page.count("tool:trial") != 4 || page.count("tool:progress") != 4 {
		t.Errorf("told: %v", page.events)
	}
}

// One comparison or measure at a time, never with a queue: the other is refused until it ends, and
// a cancel ends it as cancelled.
func TestToolsOneAtATime(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "waits")
	a := &App{core: os.Args[0], emit: (&toolPage{}).emit, fs: realFS{}}
	ended := make(chan error, 1)
	go func() {
		_, err := a.CompareLevels(jobs.Item{Path: t.TempDir(), Kind: "folder"})
		ended <- err
	}()
	for start := time.Now(); !a.toolRunning(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the comparison did not start")
		}
	}
	if _, err := a.MeasurePC(""); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Errorf("a measure meanwhile: %v", err)
	}
	it := jobs.Item{Path: t.TempDir(), TitleID: "PPSA10001", Name: "Starfall Odyssey", Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
	if err := a.Start("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Dest: t.TempDir()}}); err == nil {
		t.Error("a queue started during a measure")
	}
	a.CancelTool()
	select {
	case err := <-ended:
		if !errors.Is(err, jobs.ErrCancelled) {
			t.Errorf("cancelled: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the cancel did not stop it")
	}
	if a.toolRunning() {
		t.Error("still running")
	}
	// with a queue at work, no measure
	a.queue = &queue{section: "compress"}
	if _, err := a.CompareLevels(jobs.Item{Path: t.TempDir()}); err == nil {
		t.Error("a comparison during a queue")
	}
	a.queue = nil
}

// The estimate before Start: it writes nothing, answers at the level asked with the threads of Settings, and is
// stopped by a queue that starts, a comparison or a measure; none starts while a queue runs.
func TestEstimateBeforeStart(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "levels")
	folder := t.TempDir()
	pkg := touch(t, folder, "Copper Vale.pkg", 10)
	a := &App{core: os.Args[0], emit: (&toolPage{}).emit, fs: realFS{}}
	got, err := a.Estimate(jobs.Item{Path: pkg, Kind: "fpkg", ImageSize: 10}, 3)
	if err != nil || got.Level != 3 || got.P5zSize != 520 {
		t.Errorf("%+v %v", got, err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 1 {
		t.Errorf("written next to it: %v", entries)
	}
	t.Setenv(fakecore.Env, "waits")
	for name, stop := range map[string]func(){
		"a queue": func() {
			it := jobs.Item{Path: t.TempDir(), TitleID: "PPSA01234", Name: "Copper Vale", Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
			if err := a.Start("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir()}}); err != nil {
				t.Errorf("a queue during an estimate: %v", err)
			}
		},
		"a comparison": func() { go a.CompareLevels(jobs.Item{Path: t.TempDir(), Kind: "folder"}) },
		"Cancel":       func() { a.CancelEstimate(pkg) },
	} {
		ended := make(chan error, 1)
		go func() { _, err := a.Estimate(jobs.Item{Path: pkg, Kind: "fpkg"}, 19); ended <- err }()
		for start := time.Now(); !a.estimating(); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 10*time.Second {
				t.Fatalf("%s: the estimate did not start", name)
			}
		}
		stop()
		select {
		case err := <-ended:
			if !errors.Is(err, jobs.ErrCancelled) {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s did not stop the estimate", name)
		}
		// what was started meanwhile ends before the next one
		a.CancelTool()
		a.Cancel()
		busy := func() bool { a.mutex.Lock(); defer a.mutex.Unlock(); return a.queue != nil || a.toolCancel != nil }
		for start := time.Now(); busy(); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 30*time.Second {
				t.Fatalf("%s: still at work", name)
			}
		}
	}
	a.queue = &queue{section: "compress"}
	if _, err := a.Estimate(jobs.Item{Path: pkg, Kind: "fpkg"}, 19); err == nil {
		t.Error("an estimate during a queue")
	}
	a.queue = nil
	// a cancel for another row leaves it at work; one for its row (in any case on Windows) stops it
	ended := make(chan error, 1)
	go func() { _, err := a.Estimate(jobs.Item{Path: pkg, Kind: "fpkg"}, 19); ended <- err }()
	for start := time.Now(); !a.estimating(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the estimate did not start")
		}
	}
	a.CancelEstimate(filepath.Join(folder, "Other.pkg"))
	select {
	case err := <-ended:
		t.Fatalf("a cancel of another row stopped it: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	a.CancelEstimate(pkg)
	if err := <-ended; !errors.Is(err, jobs.ErrCancelled) {
		t.Errorf("cancelled for its row: %v", err)
	}
}

// The updater (and Rename) wait for an estimate: engineIdle stops it and gives way once it ended; with a queue at
// work it refuses. The close of the window and the leftovers' offer are not held by it (working counts queues).
func TestUpdateStopsTheEstimate(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "waits")
	a := &App{core: os.Args[0], emit: (&toolPage{}).emit, fs: realFS{}}
	ended := make(chan error, 1)
	go func() { _, err := a.Estimate(jobs.Item{Path: touchFile(t, "Copper Vale.pkg"), Kind: "fpkg"}, 19); ended <- err }()
	for start := time.Now(); !a.estimating(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the estimate did not start")
		}
	}
	if err := a.engineIdle(); err != nil {
		t.Errorf("the estimate did not give way: %v", err)
	}
	if err := <-ended; !errors.Is(err, jobs.ErrCancelled) || a.estimating() {
		t.Errorf("stopped: %v", err)
	}
	a.queue = &queue{section: "compress"}
	if err := a.engineIdle(); err == nil {
		t.Error("idle with a queue at work")
	}
	a.queue = nil
}

// estimatePage keeps what the window tells of the Estimate button's run.
func estimateRows(p *toolPage) []EstimateResult {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	var rows []EstimateResult
	for _, e := range p.events["estimate:row"] {
		rows = append(rows, e.(EstimateResult))
	}
	return rows
}

// The Estimate button: every game given, in order, at the level asked, each told as it ends ("estimate:row"), and
// nothing written; a game the engine refuses says why and the others go on.
func TestEstimateGamesInOrder(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "levels")
	folder := t.TempDir()
	items := []jobs.Item{{Path: touch(t, folder, "Copper Vale.pkg", 10), Kind: "fpkg"}, {Path: t.TempDir(), Kind: "folder"}, {Path: touch(t, folder, "Iron Harbor.exfat", 20), Kind: "exfat"}}
	page := &toolPage{}
	a := &App{core: os.Args[0], emit: page.emit, fs: realFS{}}
	got, err := a.EstimateGames(items, 3)
	if err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	for n, r := range got {
		if r.I != n || r.Path != items[n].Path || r.Level != 3 || r.Row.P5zSize != 520 || r.Error != "" {
			t.Errorf("game %d: %+v", n, r)
		}
	}
	if told := estimateRows(page); len(told) != 3 || told[0].Path != items[0].Path || told[2].Path != items[2].Path {
		t.Errorf("told: %+v", told)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 2 {
		t.Errorf("written: %v", entries)
	}
	// level 12, which the stand-in engine does not tell: each says why, none stops the others
	got, err = a.EstimateGames(items[:2], 12)
	if err != nil || len(got) != 2 || got[0].Error == "" || got[1].Error == "" {
		t.Errorf("refused: %+v %v", got, err)
	}
}

// Stop estimating ends the run at the game at work: the ones after it are not asked, and it ends as cancelled; a
// queue that starts stops it too.
func TestEstimateGamesStop(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "waits")
	page := &toolPage{}
	a := &App{core: os.Args[0], emit: page.emit, fs: realFS{}}
	items := []jobs.Item{{Path: touchFile(t, "a.pkg"), Kind: "fpkg"}, {Path: touchFile(t, "b.pkg"), Kind: "fpkg"}}
	for name, stop := range map[string]func(){
		"Stop": a.StopEstimates,
		"a queue": func() {
			it := jobs.Item{Path: t.TempDir(), TitleID: "PPSA01234", Name: "Copper Vale", Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
			if err := a.Start("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir()}}); err != nil {
				t.Errorf("a queue during the estimates: %v", err)
			}
		},
	} {
		ended := make(chan error, 1)
		var got []EstimateResult
		go func() { var err error; got, err = a.EstimateGames(items, 19); ended <- err }()
		for start := time.Now(); !a.estimating(); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 10*time.Second {
				t.Fatalf("%s: the estimates did not start", name)
			}
		}
		// the automatic estimate of a row waits for the button's run
		if _, err := a.Estimate(items[1], 19); err == nil {
			t.Errorf("%s: an automatic estimate during the button's", name)
		}
		stop()
		select {
		case err := <-ended:
			if !errors.Is(err, jobs.ErrCancelled) || len(got) > 1 {
				t.Errorf("%s: %v %+v", name, err, got)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s did not stop the estimates", name)
		}
		a.Cancel()
		busy := func() bool { a.mutex.Lock(); defer a.mutex.Unlock(); return a.queue != nil }
		for start := time.Now(); busy(); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 30*time.Second {
				t.Fatalf("%s: still at work", name)
			}
		}
	}
	if len(estimateRows(page)) != 0 {
		t.Errorf("told of a game it did not end: %+v", estimateRows(page))
	}
}

// What an estimate found is kept per game and level while the file is as it was: the button asks the engine again
// only for another level or a changed file, or when what was kept came from an automatic estimate (fewer threads,
// so not its time); an automatic estimate takes any.
func TestEstimateCache(t *testing.T) {
	useSettings(t, t.TempDir())
	folder := t.TempDir()
	pkg := touch(t, folder, "Copper Vale.pkg", 10)
	other := touch(t, folder, "Iron Harbor.pkg", 10)
	a := &App{core: os.Args[0], emit: (&toolPage{}).emit, fs: realFS{}}
	t.Setenv(fakecore.Env, "levels")
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 19); len(got) != 1 || got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	if _, err := a.Estimate(jobs.Item{Path: other, Kind: "fpkg"}, 19); err != nil {
		t.Fatal(err)
	}
	// the engine now fails whatever it is asked
	t.Setenv(fakecore.Env, "exists")
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 19); got[0].Error != "" || got[0].Row.P5zSize != 400 {
		t.Errorf("the same game and level asked again: %+v", got)
	}
	if row, err := a.Estimate(jobs.Item{Path: pkg, Kind: "fpkg"}, 19); err != nil || row.P5zSize != 400 {
		t.Errorf("the automatic one of what the button found: %+v %v", row, err)
	}
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 3); got[0].Error == "" {
		t.Errorf("another level was not asked: %+v", got)
	}
	if got, _ := a.EstimateGames([]jobs.Item{{Path: other, Kind: "fpkg"}}, 19); got[0].Error == "" {
		t.Errorf("the button took an automatic estimate: %+v", got)
	}
	if err := os.WriteFile(pkg, []byte("changed, and longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 19); got[0].Error == "" {
		t.Errorf("a changed file was not asked again: %+v", got)
	}
}

// What the button found is kept with the threads it ran with: once Settings gives Compress other threads (Measure
// this PC, or chosen), the time it said is not the one Compress would take, and the button asks the engine again.
func TestEstimateCacheThreads(t *testing.T) {
	useSettings(t, t.TempDir())
	pkg := touch(t, t.TempDir(), "Copper Vale.pkg", 10)
	a := &App{core: os.Args[0], emit: (&toolPage{}).emit, fs: realFS{}}
	t.Setenv(fakecore.Env, "levels")
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 19); len(got) != 1 || got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	t.Setenv(fakecore.Env, "exists")
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 19); got[0].Error != "" {
		t.Errorf("the same threads asked again: %+v", got)
	}
	saveSettings(t, func(s *settings.Settings) { s.Threads = 6 })
	if got, _ := a.EstimateGames([]jobs.Item{{Path: pkg, Kind: "fpkg"}}, 19); got[0].Error == "" {
		t.Errorf("other threads took what was kept: %+v", got)
	}
	// an automatic estimate takes it whatever the threads
	if row, err := a.Estimate(jobs.Item{Path: pkg, Kind: "fpkg"}, 19); err != nil || row.P5zSize != 400 {
		t.Errorf("the automatic one: %+v %v", row, err)
	}
}

// Stop estimating ends the run also when the games left were estimated before (kept): it gives what it told and
// ErrCancelled.
func TestEstimateGamesStopWithKept(t *testing.T) {
	useSettings(t, t.TempDir())
	folder := t.TempDir()
	items := []jobs.Item{{Path: touch(t, folder, "a.pkg", 10), Kind: "fpkg"}, {Path: touch(t, folder, "b.pkg", 10), Kind: "fpkg"}}
	var a *App
	stops := 0
	a = &App{core: os.Args[0], fs: realFS{}, emit: func(event string, data any) {
		if event == "estimate:row" && stops == 1 {
			a.StopEstimates()
		}
	}}
	t.Setenv(fakecore.Env, "levels")
	if got, err := a.EstimateGames(items, 19); err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	stops = 1
	got, err := a.EstimateGames(items, 19)
	if !errors.Is(err, jobs.ErrCancelled) || len(got) != 1 {
		t.Errorf("stopped with the rest kept: %+v %v", got, err)
	}
}

// A queue that starts during an estimate waits for its engine to end before its own starts: they never run at once.
func TestStartWaitsForTheEstimate(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "waits")
	a := &App{core: os.Args[0], emit: (&toolPage{}).emit, fs: realFS{}}
	ended := make(chan error, 1)
	go func() { _, err := a.EstimateGames([]jobs.Item{{Path: touchFile(t, "a.pkg"), Kind: "fpkg"}}, 19); ended <- err }()
	for start := time.Now(); !a.estimating(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the estimates did not start")
		}
	}
	it := jobs.Item{Path: t.TempDir(), TitleID: "PPSA01234", Name: "Copper Vale", Kind: "folder", OriginalSize: 10, HasZstdRuntime: true}
	if err := a.Start("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	if a.estimating() {
		t.Error("the queue started with the estimate still at work")
	}
	if err := <-ended; !errors.Is(err, jobs.ErrCancelled) {
		t.Errorf("the estimates: %v", err)
	}
	a.Cancel()
	busy := func() bool { a.mutex.Lock(); defer a.mutex.Unlock(); return a.queue != nil }
	for start := time.Now(); busy(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("still at work")
		}
	}
}
