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
