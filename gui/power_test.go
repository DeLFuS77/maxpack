// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// powerEvents keeps the shutdown events the page was told, in order.
type powerEvents struct {
	mutex sync.Mutex
	told  []string
}

func (p *powerEvents) emit(event string, data any) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if event == "shutdown:failed" {
		text, _ := data.(string)
		event += "=" + text
	}
	p.told = append(p.told, event)
}

func (p *powerEvents) all() []string {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return append([]string(nil), p.told...)
}

// ran counts the runs of a stand-in for turning the computer off.
type ran struct {
	mutex sync.Mutex
	count int
	err   error
}

func (r *ran) do() error {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.count++
	return r.err
}

func (r *ran) times() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return r.count
}

const powerSoon, powerLater = 30 * time.Millisecond, 250 * time.Millisecond

func TestPowerOffRunsAtItsTime(t *testing.T) {
	events, r := &powerEvents{}, &ran{}
	a := &App{emit: events.emit}
	a.powerOffIn(powerSoon, r.do, false)
	time.Sleep(powerLater)
	if r.times() != 1 {
		t.Fatalf("ran %d times, want 1", r.times())
	}
}

func TestPowerOffCancelled(t *testing.T) {
	r := &ran{}
	a := &App{emit: (&powerEvents{}).emit}
	a.powerOffIn(powerSoon, r.do, false)
	a.CancelShutDown()
	time.Sleep(powerLater)
	if r.times() != 0 {
		t.Fatalf("ran %d times after being cancelled", r.times())
	}
}

func TestPowerOffAskedAgain(t *testing.T) {
	first, second := &ran{}, &ran{}
	a := &App{emit: (&powerEvents{}).emit}
	a.powerOffIn(powerSoon, first.do, false)
	a.powerOffIn(powerSoon, second.do, false)
	time.Sleep(powerLater)
	if first.times() != 0 || second.times() != 1 {
		t.Fatalf("first ran %d times, second %d; want 0 and 1", first.times(), second.times())
	}
}

func TestPowerOffWithQueueRunning(t *testing.T) {
	for name, set := range map[string]func(a *App){
		"queue": func(a *App) { a.queue = &queue{} },
		"tool":  func(a *App) { a.toolCancel = func(error) {} },
	} {
		t.Run(name, func(t *testing.T) {
			events, r := &powerEvents{}, &ran{}
			a := &App{emit: events.emit}
			set(a)
			a.powerOffIn(powerSoon, r.do, true)
			time.Sleep(powerLater)
			if r.times() != 0 {
				t.Fatal("turned off with work running")
			}
			if got := events.all(); len(got) != 1 || got[0] != "shutdown:cancelled" {
				t.Fatalf("told %v, want shutdown:cancelled", got)
			}
		})
	}
}

func TestPowerOffFails(t *testing.T) {
	events, r := &powerEvents{}, &ran{err: errors.New("denied")}
	a := &App{emit: events.emit}
	a.powerOffIn(powerSoon, r.do, true)
	time.Sleep(powerLater)
	if got := events.all(); len(got) != 1 || got[0] != "shutdown:failed=denied" {
		t.Fatalf("told %v, want shutdown:failed with the error", got)
	}
}

// Hibernating is not watched: once it returns, the page is told the count is over.
func TestPowerOffHibernateEnds(t *testing.T) {
	events, r := &powerEvents{}, &ran{}
	a := &App{emit: events.emit}
	a.powerOffIn(powerSoon, r.do, false)
	time.Sleep(powerLater)
	if got := events.all(); len(got) != 1 || got[0] != "shutdown:cancelled" {
		t.Fatalf("told %v, want shutdown:cancelled", got)
	}
}

// ShutDownIn and HibernateIn each reach their own action, with the force the page chose.
func TestShutDownInAndHibernateIn(t *testing.T) {
	oldShut, oldHib := shutDown, hibernate
	defer func() { shutDown, hibernate = oldShut, oldHib }()
	var mutex sync.Mutex
	var got []string
	shutDown = func(force bool) error {
		mutex.Lock()
		defer mutex.Unlock()
		if force {
			got = append(got, "shutdown+force")
		} else {
			got = append(got, "shutdown")
		}
		return nil
	}
	hibernate = func() error {
		mutex.Lock()
		defer mutex.Unlock()
		got = append(got, "hibernate")
		return nil
	}
	a := &App{emit: (&powerEvents{}).emit}
	a.ShutDownIn(0, true)
	time.Sleep(powerLater)
	a.HibernateIn(0)
	time.Sleep(powerLater)
	mutex.Lock()
	defer mutex.Unlock()
	if len(got) != 2 || got[0] != "shutdown+force" || got[1] != "hibernate" {
		t.Fatalf("ran %v", got)
	}
}

func TestStartCancelsShutdown(t *testing.T) {
	events := newPageEvents()
	told := &powerEvents{}
	a := pageApp(filepath.Join(t.TempDir(), "no-existe.exe"), events)
	inner := a.emit
	a.emit = func(event string, data any) {
		told.emit(event, data)
		inner(event, data)
	}
	r := &ran{}
	a.powerOffIn(time.Hour, r.do, true)
	awake := make(chan struct{})
	a.extras.Awake = func() func() { <-awake; return func() {} }
	item := jobs.Item{Path: t.TempDir(), TitleID: "PPSA00001", Name: "x", Kind: "folder", OriginalSize: 1, HasZstdRuntime: true}
	o := Choices{Options: jobs.Options{Mode: jobs.ModeP5z, Dest: t.TempDir()}}
	if err := a.Start("convert", withTo(string(o.Mode), item), o); err != nil {
		t.Fatal(err)
	}
	a.mutex.Lock()
	stopped := a.shutdown == nil
	a.mutex.Unlock()
	if !stopped {
		t.Fatal("the shutdown is still to come")
	}
	cancelled := func() int {
		n := 0
		for _, e := range told.all() {
			if e == "shutdown:cancelled" {
				n++
			}
		}
		return n
	}
	if n := cancelled(); n != 1 {
		t.Fatalf("shutdown:cancelled told %d times, want 1", n)
	}
	a.Cancel()
	close(awake)
	events.wait(t)
	// a Start with no shutdown to come tells nothing of one
	if err := a.Start("convert", withTo(string(o.Mode), item), o); err != nil {
		t.Fatal(err)
	}
	a.Cancel()
	events.wait(t)
	if n := cancelled(); n != 1 {
		t.Fatalf("a Start with no shutdown to come told shutdown:cancelled: %d times in all, want 1", n)
	}
}

func TestSetupHibernate(t *testing.T) {
	useSettings(t, t.TempDir())
	a := &App{core: filepath.Join(t.TempDir(), "no-existe.exe"), emit: (&powerEvents{}).emit}
	if got := a.Setup().Hibernate; got != system.CanHibernate() {
		t.Fatalf("Setup().Hibernate = %v, want %v", got, system.CanHibernate())
	}
}

// The watch of a shutdown that did not happen tells the page only while that shutdown is still the one asked
// for: once kept on (CancelShutDown) or replaced by new work (Start), a late watch says nothing.
func TestPowerOffStaleWatch(t *testing.T) {
	old := shutdownWait
	defer func() { shutdownWait = old }()
	shutdownWait = 100 * time.Millisecond
	// left alone, the watch says the PC is still on
	events := &powerEvents{}
	a := &App{emit: events.emit}
	a.powerOffIn(powerSoon, (&ran{}).do, true)
	time.Sleep(powerLater)
	if got := events.all(); len(got) != 1 || got[0] != "shutdown:failed=" {
		t.Fatalf("told %v, want shutdown:failed", got)
	}
	// kept on after the shutdown was asked for: nothing
	events = &powerEvents{}
	a = &App{emit: events.emit}
	a.powerOffIn(powerSoon, (&ran{}).do, true)
	time.Sleep(powerSoon + 40*time.Millisecond)
	a.CancelShutDown()
	time.Sleep(powerLater)
	if got := events.all(); len(got) != 0 {
		t.Fatalf("told %v after Keep it on, want nothing", got)
	}
}
