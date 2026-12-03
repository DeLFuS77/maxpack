// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"errors"
	"sync"
)

// ErrSkipped is the cause a game at work is cancelled with when it is skipped (Queue.Skip): it ends Skipped,
// "skipped_now", and the queue goes on.
var ErrSkipped = errors.New("skipped by the user")

// Queue is the list of plans a Runner goes through, one at a time: games added while it runs go
// at the end and are done with the same options, and a game taken out before its turn is not
// done. Once the Runner found nothing more to do, the queue is closed and takes nothing. The game at work can be
// skipped (Skip): it stops and the queue goes on.
type Queue struct {
	mutex   sync.Mutex
	plans   []Plan
	removed map[int]bool
	ended   map[int]bool
	next    int
	closed  bool
	// the game at work and how to stop it (nil while none is)
	atWork int
	stop   context.CancelCauseFunc
}

// NewQueue is a queue of the plans.
func NewQueue(plans []Plan) *Queue {
	return &Queue{plans: append([]Plan{}, plans...), removed: map[int]bool{}, ended: map[int]bool{}}
}

// Add puts plans at the end of the queue, and gives the index of the first of them; ok is false
// when the queue is closed (the Runner ended).
func (q *Queue) Add(plans ...Plan) (first int, ok bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if q.closed {
		return 0, false
	}
	first = len(q.plans)
	q.plans = append(q.plans, plans...)
	return first, true
}

// Remove takes game i out of the queue before its turn; false when it started already, or there
// is no such game.
func (q *Queue) Remove(i int) bool {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if q.closed || i < q.next || i >= len(q.plans) {
		return false
	}
	q.removed[i] = true
	return true
}

// Plan gives game i of the queue.
func (q *Queue) Plan(i int) (Plan, bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if i < 0 || i >= len(q.plans) {
		return Plan{}, false
	}
	return q.plans[i], true
}

// Waiting are the games that have not started yet (and were not taken out).
func (q *Queue) Waiting() []Plan {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	waiting := []Plan{}
	for i := q.next; i < len(q.plans); i++ {
		if !q.removed[i] {
			waiting = append(waiting, q.plans[i])
		}
	}
	return waiting
}

// All are every game the queue has had, by their index.
func (q *Queue) All() []Plan {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	return append([]Plan{}, q.plans...)
}

// Open are the games still to do or at work: not ended (done, failed, skipped or cancelled), not taken out, and
// not blocked. Only these still read their source or make their output.
func (q *Queue) Open() []Plan {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	open := []Plan{}
	for i, p := range q.plans {
		if !q.removed[i] && !q.ended[i] && p.Block == "" {
			open = append(open, p)
		}
	}
	return open
}

// end tells that the Runner is done with game i, whatever became of it: it can no longer be skipped.
func (q *Queue) end(i int) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	q.ended[i] = true
	if q.stop != nil && q.atWork == i {
		q.stop = nil
	}
}

// working tells that game i is at work, and how to stop it when it is skipped.
func (q *Queue) working(i int, stop context.CancelCauseFunc) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	q.atWork, q.stop = i, stop
}

// Skip stops game i when it is the one at work: the Runner ends it Skipped ("skipped_now") and goes on with the
// next. False for a game waiting, ended or not there; a game that ends meanwhile keeps its result.
func (q *Queue) Skip(i int) bool {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if q.stop == nil || q.atWork != i {
		return false
	}
	q.stop(ErrSkipped)
	return true
}

// Removed tells whether game i was taken out before its turn.
func (q *Queue) Removed(i int) bool {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	return q.removed[i]
}

// Len is how many games the queue has had.
func (q *Queue) Len() int {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	return len(q.plans)
}

// take gives the next game to do, past the ones taken out; when there is none the queue closes (more is false),
// paused or not. While paused, a game that is left is not taken: wait says to hold and ask again. One look at
// the queue for both, so a game added meanwhile is never taken without that hold.
func (q *Queue) take(paused bool) (i int, p Plan, more, wait bool) {
	q.mutex.Lock()
	defer q.mutex.Unlock()
	for q.next < len(q.plans) && q.removed[q.next] {
		q.next++
	}
	if q.next >= len(q.plans) {
		q.closed = true
		return 0, Plan{}, false, false
	}
	if paused {
		return 0, Plan{}, true, true
	}
	i = q.next
	q.next++
	return i, q.plans[i], true, false
}
