// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

// skipQueue is a queue of three games made from real sources, the engine waiting for cancel at the one whose
// title ID is waits (the others end well), with the originals going to a recycle bin that stands in for it.
func skipQueue(t *testing.T, mode Mode, waits string) (*Queue, []Plan, []Item, Options, *fakeBin) {
	t.Helper()
	t.Setenv(fakecore.Env, "writes-one-waits")
	t.Setenv(fakecore.WaitsEnv, waits)
	bin := &fakeBin{}
	useBin(t, bin)
	items := []Item{source(t, "Starfall Odyssey", "PPSA10001"), source(t, "Iron Harbor", "PPSA10002"), source(t, "Neon Meridian", "PPSA10003")}
	o := Options{Mode: mode, Dest: t.TempDir(), Originals: OriginalsDelete}
	plans := PlanCompress(items, o, newFS())
	return NewQueue(plans), plans, items, o, bin
}

// once runs f the first time it is called.
func once(f func()) func() {
	var o sync.Once
	return func() { o.Do(f) }
}

// The game at work, skipped, stops as a cancel stops it and ends Skipped ("skipped_now"), counted as skipped; the
// queue goes on with the next ones, which end well.
func TestSkipGameAtWork(t *testing.T) {
	q, _, _, o, _ := skipQueue(t, ModeP5z, "PPSA10001")
	rec := newRecorder()
	skipped := false
	skip := once(func() { skipped = q.Skip(0) })
	r := &Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: func(i int, e core.Event) {
		if i == 0 && e.Kind == "progress" {
			skip()
		}
	}}
	sum := r.RunQueue(context.Background(), q, o)
	if !skipped {
		t.Fatal("the game at work could not be skipped")
	}
	if state, detail := rec.last(0); state != StateSkipped || detail != "skipped_now" {
		t.Errorf("the one skipped: %s %q, states %v", state, detail, rec.states[0])
	}
	for i := 1; i < 3; i++ {
		if state, detail := rec.last(i); state != StateOK {
			t.Errorf("game %d: %s %q", i, state, detail)
		}
	}
	if sum.Skipped != 1 || sum.Done != 2 || sum.Cancelled+sum.Failed != 0 {
		t.Errorf("%+v", sum)
	}
}

// A game waiting, one ended, or none at all is not skipped: false, and nothing changes.
func TestSkipWaitingOrEnded(t *testing.T) {
	q, _, _, o, _ := skipQueue(t, ModeP5z, "PPSA10002")
	if q.Skip(0) {
		t.Error("a game skipped before the queue ran")
	}
	rec := newRecorder()
	var wrong []int
	check := once(func() {
		for _, i := range []int{0, 2, 3, -1} {
			if q.Skip(i) {
				wrong = append(wrong, i)
			}
		}
		// the one at work goes, so the queue ends
		if !q.Skip(1) {
			wrong = append(wrong, 1)
		}
	})
	r := &Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: func(i int, e core.Event) {
		if i == 1 && e.Kind == "progress" {
			check()
		}
	}}
	sum := r.RunQueue(context.Background(), q, o)
	if len(wrong) > 0 {
		t.Errorf("wrong answers of Skip for %v", wrong)
	}
	for _, i := range []int{0, 2} {
		if state, detail := rec.last(i); state != StateOK {
			t.Errorf("game %d: %s %q", i, state, detail)
		}
	}
	if sum.Done != 2 || sum.Skipped != 1 {
		t.Errorf("%+v", sum)
	}
	if q.Skip(2) {
		t.Error("a game skipped once the queue ended")
	}
}

// A Skip that comes once the game ended changes nothing: its result stands.
func TestSkipAfterEnd(t *testing.T) {
	t.Setenv(fakecore.Env, "writes")
	o := Options{Mode: ModeP5z, Dest: t.TempDir()}
	q := NewQueue(PlanCompress([]Item{item("Starfall Odyssey", "PPSA10001", 10), item("Iron Harbor", "PPSA10002", 10)}, o, newFS()))
	rec := newRecorder()
	late := false
	r := &Runner{Core: os.Args[0], OnItem: func(i int, state, detail string) {
		rec.item(i, state, detail)
		if i == 0 && state == StateOK {
			late = q.Skip(0)
		}
	}}
	sum := r.RunQueue(context.Background(), q, o)
	if late {
		t.Error("a game that ended was skipped")
	}
	if state, _ := rec.last(0); state != StateOK || sum.Done != 2 || sum.Skipped != 0 {
		t.Errorf("%s, %+v", state, sum)
	}
}

// Cancel still cancels the whole queue: the game at work and the ones waiting end Cancelled, none Skipped.
func TestCancelStillCancelsAll(t *testing.T) {
	q, _, _, o, _ := skipQueue(t, ModeP5z, "PPSA10001")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := newRecorder()
	r := &Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: func(i int, e core.Event) {
		if e.Kind == "progress" {
			cancel()
		}
	}}
	sum := r.RunQueue(ctx, q, o)
	if state, detail := rec.last(0); state != StateCancelled || detail != "cancelled" {
		t.Errorf("the game at work: %s %q", state, detail)
	}
	if sum.Cancelled != 3 || sum.Skipped+sum.Done != 0 {
		t.Errorf("%+v", sum)
	}
}

// A game skipped leaves nothing of what it was making (the engine's output apart is taken away), and its
// original is untouched although the queue takes originals away; the next game's goes as asked.
func TestSkipRemovesPartOutput(t *testing.T) {
	for _, mode := range []Mode{ModeP5z, ModeFolder} {
		q, plans, items, o, bin := skipQueue(t, mode, "PPSA10001")
		written := false
		skip := once(func() {
			_, err := os.Stat(plans[0].Tmp)
			written = err == nil
			q.Skip(0)
		})
		r := &Runner{Core: os.Args[0], OnEvent: func(i int, e core.Event) {
			if i == 0 && e.Kind == "progress" {
				skip()
			}
		}}
		sum := r.RunQueue(context.Background(), q, o)
		if !written {
			t.Errorf("%s: nothing was written before the skip", mode)
		}
		if !gone(plans[0].Out) || !gone(plans[0].Tmp) {
			t.Errorf("%s: left: Out %v, Tmp %v", mode, !gone(plans[0].Out), !gone(plans[0].Tmp))
		}
		if gone(filepath.Join(items[0].Path, "sce_sys", "param.json")) {
			t.Errorf("%s: the original of the one skipped went", mode)
		}
		for _, path := range append(bin.trashed, bin.deleted...) {
			if path == items[0].Path {
				t.Errorf("%s: the original of the one skipped went to the bin", mode)
			}
		}
		if sum.Skipped != 1 || sum.Done != 2 || sum.Trashed+sum.Deleted != 2 {
			t.Errorf("%s: %+v", mode, sum)
		}
	}
}

// A paused queue's game at work can be skipped too: it ends Skipped, and the queue stays paused for the next one
// until it is resumed.
func TestSkipWhilePaused(t *testing.T) {
	q, _, _, o, _ := skipQueue(t, ModeP5z, "PPSA10001")
	pause := core.NewPause()
	said := &told{}
	skip := once(func() {
		pause.Set(true)
		q.Skip(0)
	})
	r := &Runner{Core: os.Args[0], OnItem: said.item, Pause: pause, OnEvent: func(i int, e core.Event) {
		if i == 0 && e.Kind == "progress" {
			skip()
		}
	}}
	done := make(chan Summary, 1)
	go func() { done <- r.RunQueue(context.Background(), q, o) }()
	if got := still(t, done, said); got != "0:waiting 1:waiting 2:waiting 0:packing 0:skipped" {
		t.Fatalf("told while paused: %s", got)
	}
	pause.Set(false)
	if sum := <-done; sum.Skipped != 1 || sum.Done != 2 {
		t.Fatalf("%+v, %s", sum, said.all())
	}
}
