// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Compare the levels on this PC (Compress) and Measure this PC (Settings): one at a time, never
// while a queue runs, told to the page as they go and cancelled with CancelTool. And the estimate of a
// row of Compress before Start, which gives way to any of them.

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strconv"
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
// come out no smaller. One at a time, never while a queue, a comparison, a measure or the Estimate button runs; any
// of them that starts stops it (ErrCancelled), as CancelEstimate of its path and the updater do. What an estimate
// of the game at that level found already (see estimateCache) is given as it is.
func (a *App) Estimate(it jobs.Item, level int) (jobs.LevelRow, error) {
	if row, ok := a.cachedEstimate(it.Path, level, false, 0); ok {
		return row, nil
	}
	engine, err := a.engine()
	if err != nil {
		return jobs.LevelRow{}, err
	}
	ctx, done, err := a.startEstimate(it.Path, false)
	if err != nil {
		return jobs.LevelRow{}, err
	}
	defer done()
	saved, _ := settings.Load()
	row, err := jobs.Estimate(ctx, engine, it, level, jobs.EstimateThreads(runtime.NumCPU(), saved.Threads))
	if err == nil {
		a.keepEstimate(it.Path, level, row, false, 0)
	}
	return row, err
}

// EstimateResult is what the Estimate button found of game I of the list it was given: its estimate at Level, or
// why there is none (Error: "cancelled" for the game at work when it was stopped is never told).
type EstimateResult struct {
	I     int
	Path  string
	Level int
	Row   jobs.LevelRow
	Error string
}

// EstimateGames is the Estimate button of Compress: each game given, one after another, at level, with the threads
// of Settings at the priority of the window (as Compare levels: the time it gives is the one Compress would take),
// and nothing written. Each game is told as it ends ("estimate:row"); one the engine refuses says why, and the next
// goes on. StopEstimates, a queue, a comparison, a measure or the updater stop it at the game at work: it then gives
// what it found and ErrCancelled. An automatic estimate at work gives way to it.
func (a *App) EstimateGames(items []jobs.Item, level int) ([]EstimateResult, error) {
	engine, err := a.engine()
	if err != nil {
		return nil, err
	}
	ctx, done, err := a.startEstimate("", true)
	if err != nil {
		return nil, err
	}
	defer done()
	saved, _ := settings.Load()
	results := []EstimateResult{}
	for i, it := range items {
		// stopped: also when the games left were kept
		if ctx.Err() != nil {
			return results, jobs.ErrCancelled
		}
		r := EstimateResult{I: i, Path: it.Path, Level: level}
		row, ok := a.cachedEstimate(it.Path, level, true, saved.Threads)
		if !ok {
			row, err = jobs.EstimateAsked(ctx, engine, it, level, saved.Threads)
			if ctx.Err() != nil || errors.Is(err, jobs.ErrCancelled) {
				return results, jobs.ErrCancelled
			}
			if err == nil {
				a.keepEstimate(it.Path, level, row, true, saved.Threads)
			}
		}
		r.Row = row
		if err != nil && !ok {
			r.Error = err.Error()
		}
		results = append(results, r)
		a.send("estimate:row", r)
	}
	return results, nil
}

// StopEstimates stops the Estimate button's run, if it is at work.
func (a *App) StopEstimates() {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.estimateCancel != nil && a.estimateList {
		a.estimateCancel(nil)
	}
}

// startEstimate takes the place of an estimate: the automatic one of path, or the button's run (list), which stops
// an automatic one at work first (and waits for it, estimateWait at most). errBusy while a queue, a comparison, a
// measure or another estimate that does not give way runs. done gives the place back.
func (a *App) startEstimate(path string, list bool) (context.Context, func(), error) {
	a.mutex.Lock()
	if list && a.estimateCancel != nil && !a.estimateList {
		a.estimateCancel(nil)
		ended := a.estimateEnded
		a.mutex.Unlock()
		select {
		case <-ended:
		case <-time.After(estimateWait):
		}
		a.mutex.Lock()
	}
	if a.queue != nil || a.toolCancel != nil || a.estimateCancel != nil {
		a.mutex.Unlock()
		return nil, nil, errBusy
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	ended := make(chan struct{})
	a.estimateCancel, a.estimatePath, a.estimateList, a.estimateEnded = cancel, path, list, ended
	a.mutex.Unlock()
	return ctx, func() {
		a.mutex.Lock()
		a.estimateCancel, a.estimatePath, a.estimateList, a.estimateEnded = nil, "", false, nil
		a.mutex.Unlock()
		cancel(nil)
		close(ended)
	}, nil
}

// estimateKept is an estimate found, of a file as it was then (size and time), and whether the Estimate button
// found it (full: with threads, the ones of Settings then, so its time is Compress's while Settings keeps them; an
// automatic one ran with fewer).
type estimateKept struct {
	size    int64
	modTime time.Time
	row     jobs.LevelRow
	full    bool
	threads int
}

// estimateKey is where an estimate of the game at path and level is kept.
func estimateKey(path string, level int) string { return pathKey(path) + "\x00" + strconv.Itoa(level) }

// cachedEstimate gives what an estimate of the game at path and level found, while the game is as it was then;
// full asks for one of the Estimate button made with threads (the ones of Settings now).
func (a *App) cachedEstimate(path string, level int, full bool, threads int) (jobs.LevelRow, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return jobs.LevelRow{}, false
	}
	a.mutex.Lock()
	defer a.mutex.Unlock()
	kept, ok := a.estimates[estimateKey(path, level)]
	if !ok || kept.size != info.Size() || !kept.modTime.Equal(info.ModTime()) || (full && (!kept.full || kept.threads != threads)) {
		return jobs.LevelRow{}, false
	}
	return kept.row, true
}

// keepEstimate keeps what an estimate of the game at path and level found, with the game as it is now (and, for
// the Estimate button's, the threads it ran with).
func (a *App) keepEstimate(path string, level int, row jobs.LevelRow, full bool, threads int) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.estimates == nil {
		a.estimates = map[string]estimateKept{}
	}
	if old, ok := a.estimates[estimateKey(path, level)]; ok && old.full && !full && old.size == info.Size() && old.modTime.Equal(info.ModTime()) {
		return
	}
	a.estimates[estimateKey(path, level)] = estimateKept{size: info.Size(), modTime: info.ModTime(), row: row, full: full, threads: threads}
}

// CancelEstimate stops the estimate of the game at path, if it is at work (another one goes on); it ends with
// the error "cancelled".
func (a *App) CancelEstimate(path string) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.estimateCancel != nil && !a.estimateList && pathKey(a.estimatePath) == pathKey(path) {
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
