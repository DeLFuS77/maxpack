// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Compare the levels on this PC (Compress) and Measure this PC (Settings): one at a time, never
// while a queue runs, told to the page as they go and cancelled with CancelTool. And the estimate of a
// row of Compress before Start, which gives way to any of them.

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// toolProgress is "tool:progress": how far the comparison or the measure is.
type toolProgress struct {
	Done  uint64 `json:"done"`
	Total uint64 `json:"total"`
}

// MeasureResult is what Measure this PC found, and the threads Settings keeps now (0: all).
type MeasureResult struct {
	jobs.Measured
	Threads int
}

// errBusy: a queue, or another comparison or measure, is at work.
var errBusy = errors.New("busy: a queue or a measure is at work")

// startTool takes the place of the one tool that may run: its context, and done to call at its end.
func (a *App) startTool() (context.Context, func(), error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.queue != nil || a.toolCancel != nil {
		return nil, nil, errBusy
	}
	// the user's comparison or measure goes before the estimate of a row, which the page asks again later
	if a.estimateCancel != nil {
		a.estimateCancel(nil)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	a.toolCancel = cancel
	return ctx, func() {
		a.mutex.Lock()
		a.toolCancel = nil
		a.mutex.Unlock()
		cancel(nil)
	}, nil
}

// toolRunning tells whether a comparison or a measure is at work.
func (a *App) toolRunning() bool {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	return a.toolCancel != nil
}

// CancelTool stops the comparison or the measure at work; it ends with the error "cancelled".
func (a *App) CancelTool() { a.stopTool(nil) }

// stopTool cancels the tool at work, if any, with why (core.ErrClosing as the window closes: the
// engine is then never killed, and a measure takes its temporary file away itself).
func (a *App) stopTool(why error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.toolCancel != nil {
		a.toolCancel(why)
	}
}

func (a *App) toolStep(done, total uint64) {
	a.send("tool:progress", toolProgress{Done: done, Total: total})
}

// CompareLevels compares the levels of a game on this PC: the engine packs a sample of it at levels
// 3, 9, 15 and 19 with the threads of Settings, and writes nothing. The page is told each level as
// it is measured ("tool:level") and the progress ("tool:progress").
func (a *App) CompareLevels(it jobs.Item) (jobs.Levels, error) {
	engine, err := a.engine()
	if err != nil {
		return jobs.Levels{}, err
	}
	ctx, done, err := a.startTool()
	if err != nil {
		return jobs.Levels{}, err
	}
	defer done()
	saved, _ := settings.Load()
	return jobs.CompareLevels(ctx, engine, it, saved.Threads, func(row jobs.LevelRow) { a.send("tool:level", row) }, a.toolStep)
}

// MeasurePC measures this PC: how fast it packs at 25, 50, 75 and 100 % of its threads, at the level
// of Settings, and the disk of folder (the destination; none with ""). The threads it recommends
// are kept in Settings, for Compress: 0 (all of them) when it recommends them all. The page is told
// each count tried ("tool:trial") and the progress ("tool:progress").
func (a *App) MeasurePC(folder string) (MeasureResult, error) {
	engine, err := a.engine()
	if err != nil {
		return MeasureResult{}, err
	}
	ctx, done, err := a.startTool()
	if err != nil {
		return MeasureResult{}, err
	}
	defer done()
	saved, _ := settings.Load()
	m, err := jobs.Measure(ctx, engine, folder, saved.Level, func(t jobs.Trial) { a.send("tool:trial", t) }, a.toolStep)
	if err != nil {
		return MeasureResult{}, err
	}
	// read again: the page may have changed other settings meanwhile
	saved, _ = settings.Load()
	saved.Threads = m.ThreadsToKeep()
	if err := settings.Save(saved); err != nil {
		return MeasureResult{}, err
	}
	return MeasureResult{Measured: m, Threads: saved.Threads}, nil
}

// Estimate is what Compress would make of a game at level, before it starts (jobs.Estimate): the sample of
// Compare levels at that level only, below the other programs and with few threads (jobs.EstimateThreads), and
// nothing written. The page asks it of a row that is a file compressed already, to say before Start when it would
// come out no smaller. One at a time, never while a queue, a comparison or a measure runs; any of them that starts
// stops it (ErrCancelled), as CancelEstimate of its path and the updater do.
func (a *App) Estimate(it jobs.Item, level int) (jobs.LevelRow, error) {
	engine, err := a.engine()
	if err != nil {
		return jobs.LevelRow{}, err
	}
	a.mutex.Lock()
	if a.queue != nil || a.toolCancel != nil || a.estimateCancel != nil {
		a.mutex.Unlock()
		return jobs.LevelRow{}, errBusy
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	a.estimateCancel, a.estimatePath = cancel, it.Path
	ended := make(chan struct{})
	a.estimateEnded = ended
	a.mutex.Unlock()
	defer func() {
		a.mutex.Lock()
		a.estimateCancel, a.estimatePath, a.estimateEnded = nil, "", nil
		a.mutex.Unlock()
		cancel(nil)
		close(ended)
	}()
	saved, _ := settings.Load()
	return jobs.Estimate(ctx, engine, it, level, jobs.EstimateThreads(runtime.NumCPU(), saved.Threads))
}

// CancelEstimate stops the estimate of the game at path, if it is at work (another one goes on); it ends with
// the error "cancelled".
func (a *App) CancelEstimate(path string) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.estimateCancel != nil && pathKey(a.estimatePath) == pathKey(path) {
		a.estimateCancel(nil)
	}
}

// estimateWait is how long engineIdle waits for an estimate it stopped.
const estimateWait = 10 * time.Second

// engineIdle makes the engine free for the updater or Rename: errBusy while a queue runs; an estimate at work is
// stopped, and waited for (estimateWait at most).
func (a *App) engineIdle() error {
	a.mutex.Lock()
	if a.queue != nil {
		a.mutex.Unlock()
		return errBusy
	}
	ended := a.estimateEnded
	if a.estimateCancel != nil {
		a.estimateCancel(nil)
	}
	a.mutex.Unlock()
	if ended == nil {
		return nil
	}
	select {
	case <-ended:
		return nil
	case <-time.After(estimateWait):
		return errBusy
	}
}

// stopEstimate cancels the estimate at work with why (core.ErrClosing as the window closes).
func (a *App) stopEstimate(why error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.estimateCancel != nil {
		a.estimateCancel(why)
	}
}

// estimating tells whether an estimate is at work.
func (a *App) estimating() bool {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	return a.estimateCancel != nil
}
