// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/system"
)

// shutdownWait (a variable for the tests) is how long the computer has to turn off once asked: MaxPack still running after
// it means something kept it on, a program with work not saved most often.
var shutdownWait = 90 * time.Second

// what turns the computer off or hibernates it, which the tests stand in for
var (
	shutDown  = system.ShutDown
	hibernate = system.Hibernate
)

// ShutDownIn turns the computer off in the seconds given, unless CancelShutDown or new work
// comes first; forced, the programs left open are closed without saving. When it does not turn
// off, the page is told ("shutdown:failed"), to say so.
func (a *App) ShutDownIn(seconds int, force bool) {
	a.powerOffIn(time.Duration(seconds)*time.Second, func() error { return shutDown(force) }, true)
}

// HibernateIn hibernates the computer in the seconds given, as ShutDownIn turns it off: what is
// open waits on the disk, so no program is closed and there is nothing to force.
func (a *App) HibernateIn(seconds int) {
	a.powerOffIn(time.Duration(seconds)*time.Second, hibernate, false)
}

// powerOffIn does what turns the computer off or hibernates it after the time given, unless
// CancelShutDown or new work comes first. Turning off is watched: MaxPack still running
// shutdownWait later means it did not happen. A computer that hibernated comes back to MaxPack as
// it was, so the page is only told the count is over.
func (a *App) powerOffIn(after time.Duration, do func() error, watch bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	a.stopShutdown()
	a.shutdownRound++
	round := a.shutdownRound
	a.shutdown = time.AfterFunc(after, func() {
		if !a.shutdownDue(round) {
			return
		}
		if err := do(); err != nil {
			a.send("shutdown:failed", err.Error())
			return
		}
		if watch {
			time.AfterFunc(shutdownWait, func() {
				// kept on (CancelShutDown) or replaced by new work (Start) since: not said
				a.mutex.Lock()
				current := a.shutdownRound == round
				a.mutex.Unlock()
				if current {
					a.send("shutdown:failed", "")
				}
			})
			return
		}
		a.send("shutdown:cancelled", nil)
	})
}

// shutdownDue tells, as its time comes, whether the turning off of the request given is still to
// be done: not once cancelled or asked again, nor with a queue or a tool at work, which it would
// cut off (the page is told it is cancelled then).
func (a *App) shutdownDue(round int) bool {
	a.mutex.Lock()
	asked := a.shutdown != nil && a.shutdownRound == round
	working := a.queue != nil || a.toolCancel != nil
	if asked {
		a.shutdown = nil
	}
	a.mutex.Unlock()
	if asked && working {
		a.send("shutdown:cancelled", nil)
	}
	return asked && !working
}

// stopShutdown stops the turning off still to come, and tells whether there was one; the mutex
// is held. The request it ends is no longer the current one either, so the watch of a shutdown
// already asked for says nothing.
func (a *App) stopShutdown() bool {
	a.shutdownRound++
	if a.shutdown == nil {
		return false
	}
	a.shutdown.Stop()
	a.shutdown = nil
	return true
}

// CancelShutDown keeps the computer on.
func (a *App) CancelShutDown() {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	a.stopShutdown()
}
