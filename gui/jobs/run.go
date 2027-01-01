// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/internal/watch"
)

// removeAll is how leftovers are deleted (a variable so the tests can make it fail).
var removeAll = os.RemoveAll

// lstat and readDir are how an output is looked at (variables so the tests can make them fail).
var (
	lstat   = os.Lstat
	readDir = os.ReadDir
)

// The states of a game in the queue.
const (
	StateWaiting   = "waiting"
	StateQueued    = "queued" // added to a queue that runs, waiting for its turn
	StatePacking   = "packing"
	StateVerifying = "verifying"
	StateUnpacking = "unpacking"
	// the engine reads an .exfat back against its maxpack.sums before it ends (the window's verify comes next)
	StateReadingBack = "reading_back"
	// a .p5z becoming an .exfat, its packs copied as they are
	StateConverting = "converting"
	// making the repair data of a .p5z, and repairing one with it (see repair.go)
	StateProtecting = "protecting"
	StateRepairing  = "repairing"
	// adding to a .p5z (DLC, or what a new dump changes; see grow.go)
	StateGrowing = "growing"
	// copying a .p5z that grew without the room it no longer uses (see compact.go)
	StateCompacting = "compacting"
	// sending a .p5z to the console (see send.go); then verifying while the console verifies it
	StateSending   = "sending"
	StateOK        = "ok"
	StateError     = "error"
	StateSkipped   = "skipped"
	StateCancelled = "cancelled"
)

// TopItem is a game of the ones that saved the most (see Summary for what Saved is against).
type TopItem struct {
	Name, TitleID string
	Saved         uint64
}

// Summary is what a queue did. Saved is what the games done take less than before: a dump folder
// against the game, an image against its file (Item.SizeBefore). NoZstdRuntime are the folders and .exfat done
// that will not start until given
// a libSceAmpr.sprx that reads zstd (they have none, or one that does not); a .p5z is never one.
// Trashed, Deleted and Kept are the originals that went to the recycle bin, were deleted for good
// or stayed although Options.Originals said they would go (their drive has no bin, or they do not fit in
// it; or their .exfat lacks files of them: each one's detail says why), and TrashedSize and
// DeletedSize what they take. Protected are the games done that got repair data, ProtectedSize what
// it takes, and Unprotected the ones done that did not get the repair data asked for (their .p5z is
// good: why is in their detail); Repaired, the .p5z repaired.
type Summary struct {
	Done, Failed, Skipped, Cancelled int
	NoZstdRuntime                    int
	Saved                            uint64
	Top                              []TopItem
	Duration                         time.Duration
	Trashed, Deleted, Kept           int
	TrashedSize, DeletedSize         uint64
	Protected, Unprotected           int
	ProtectedSize                    uint64
	Repaired                         int
}

// Journal keeps what a queue writes apart while it works (the new one of a game while it is made,
// and an old one it replaced that could not be deleted), so what a crash or a power cut leaves is
// found at the next start (see Leftovers).
type Journal interface {
	Add(path string)
	Remove(path string)
}

// BadName is a name of a game that an .exfat cannot hold, as the engine says it on stderr: the path of the
// file or folder in the game, and why (forbidden_char, case_clash, too_long...).
type BadName struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// maxBadNames is how many of the names an .exfat cannot hold go to the page: the detail says how many there are.
const maxBadNames = 100

// parseBadNames reads the names an .exfat cannot hold from what the engine wrote on stderr: its lines
// "bad name: <path>: <why>" (the lines split at \n and at \r, as its progress is written over itself), each
// split at its last ": ", as a name may hold one. It gives the first maxBadNames of them, and how many there are.
func parseBadNames(stderr string) (names []BadName, total int) {
	lines := strings.FieldsFunc(stderr, func(r rune) bool { return r == '\n' || r == '\r' })
	for _, line := range lines {
		rest, ok := strings.CutPrefix(line, "bad name: ")
		at := strings.LastIndex(rest, ": ")
		if !ok || at < 0 {
			continue
		}
		total++
		if len(names) < maxBadNames {
			names = append(names, BadName{Path: rest[:at], Why: strings.TrimSpace(rest[at+len(": "):])})
		}
	}
	return names, total
}

// Runner runs the plans one at a time. OnEvent gets the progress of the engine (and of par2) for the
// game i of the plans; OnItem, each change of its state, and with an error or a skip, why; OnNames, the
// names an .exfat of it cannot hold (the first maxBadNames), right before OnItem says the error bad_names;
// OnRenamed, the new name of a .p5z that took one once DLC went into it, right before OnItem says it ended.
// Journal, when there is one, is told what is written apart; Log gets a line for each original removed or
// kept. Par2 is maxpack-par2, "" when there is none (then no repair data is made). Pause, when there is
// one, is the pause of the queue: while it is on, the engine at work pauses, maxpack-par2 is suspended,
// and no game, step or run of either starts.
type Runner struct {
	Core    string
	Par2    string
	OnEvent func(i int, e core.Event)
	OnItem  func(i int, state, detail string)
	OnNames func(i int, names []BadName)
	// OnRenamed is told where a .p5z is now, once DLC went into it and it took the name that says them
	OnRenamed func(i int, to string)
	// OnCompact is told of a .p5z about to be compacted, while it is still as it was; what it gives back (when not nil)
	// is told where the copy is once it is in its place (the .p5z's own, or another folder's), so that what is
	// remembered of the .p5z by its archive_id goes over to the copy's
	OnCompact func(i int, p Plan) (placed func(to string))
	Journal   Journal
	Log       func(line string)
	Pause     *core.Pause
	// Redo decides again, when its turn comes and right before the swap, whether a game the watched folder brought
	// may be made again in place of its .p5z (Plan.ReplaceIf): "" yes, else why not (the window's record of what
	// it made, see watch.go). Without it, no such game is ever replaced
	Redo func(p Plan) string
}

// redoMadeOf is why what was made of p (its .p5z apart) may not replace the .p5z there, "" when it may: both say
// (info --json) they are the game and the version planned. An unknown version is never the same.
func (r *Runner) redoMadeOf(p Plan) string {
	made, errMade := Describe(r.Core, p.Tmp)
	old, errOld := Describe(r.Core, p.Out)
	switch {
	case errMade != nil || errOld != nil || made.Kind != "p5z" || old.Kind != "p5z" || made.TitleID == "" ||
		!strings.EqualFold(made.TitleID, old.TitleID) || !strings.EqualFold(made.TitleID, p.Item.TitleID):
		return "watch_redo_refused"
	case made.Version == "" || old.Version == "" || made.Version != old.Version || made.Version != p.Item.Version:
		if skip := VersionSkip(old.Version, made.Version); skip != "watch_exists" {
			return skip
		}
		return "watch_redo_refused"
	}
	return ""
}

// putAside is what becomes of the .p5z a redo replaced, set apart at <out>.maxpack-old: under a dated name
// (<out>.maxpack-old-<date>), to the recycle bin; where there is none, it stays beside it under that name. Never
// deleted for good. It gives the note of the row.
func (r *Runner) putAside(out string) string {
	old := out + OldSuffix
	dated := old + "-" + time.Now().Format("20060102-150405")
	if err := os.Rename(old, dated); err != nil {
		r.keep(old)
		return "old_not_deleted: " + old
	}
	r.forget(old)
	if err := moveToTrash(dated); err == nil {
		r.log("The .p5z made before, to the recycle bin: %s", dated)
		return "watch_old_in_bin"
	}
	r.log("The .p5z made before, kept beside it (no recycle bin there): %s", dated)
	return "watch_old_kept: " + dated
}

// redoRefused is why the .p5z the watched folder made of p may not be replaced now, "" when it may: the window's
// record says so, and the file there is still that one.
func (r *Runner) redoRefused(p Plan) string {
	if r.Redo == nil || p.ReplaceIf == nil || !p.ReplaceIf.Matches(p.Out) {
		return "watch_redo_refused"
	}
	return r.Redo(p)
}

// hold waits while the queue is paused, before anything starts; an error once ctx ended.
func (r *Runner) hold(ctx context.Context) error {
	if err := r.Pause.Wait(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

func (r *Runner) item(i int, state, detail string) {
	if r.OnItem != nil {
		r.OnItem(i, state, detail)
	}
}

func (r *Runner) log(format string, args ...any) {
	if r.Log != nil {
		r.Log(fmt.Sprintf(format, args...))
	}
}

// keep tells the journal a path written apart, and forget that it is gone.
func (r *Runner) keep(path string) {
	if r.Journal != nil {
		r.Journal.Add(path)
	}
}

func (r *Runner) forget(path string) {
	if _, err := lstat(path); r.Journal != nil && errors.Is(err, fs.ErrNotExist) {
		r.Journal.Remove(path)
	}
}

// EngineSaid starts the part of a detail with the engine's own words of a failure it gave no code of its own ("io"),
// as core.EngineError gives them: "io; engine_said: <words>".
const EngineSaid = "engine_said: "

// engine runs one command of the engine; ok is whether it said so. onEvent, when given, sees
// each line first.
func (r *Runner) engine(ctx context.Context, i int, args []string, o Options, onEvent func(core.Event)) (result core.Event, ok bool, failure string) {
	return r.engineStderr(ctx, i, args, o, onEvent, nil)
}

// engineStderr is engine, with what the engine writes on stderr also given to stderr when there is one.
func (r *Runner) engineStderr(ctx context.Context, i int, args []string, o Options, onEvent func(core.Event), stderr io.Writer) (result core.Event, ok bool, failure string) {
	if r.hold(ctx) != nil {
		return result, false, "cancelled"
	}
	options := core.RunOptions{Low: o.LowPriority, Pause: r.Pause, Stderr: stderr}
	if len(args) > 0 && args[0] == "send" && o.ConsoleCode != "" {
		options.Env = []string{SendCodeEnv + "=" + o.ConsoleCode}
	}
	result, code, err := core.RunWith(ctx, r.Core, args, options, func(e core.Event) {
		if onEvent != nil {
			onEvent(e)
		}
		if r.OnEvent != nil {
			r.OnEvent(i, e)
		}
	})
	if err != nil {
		return result, false, err.Error()
	}
	if okay, _ := result.Raw["ok"].(bool); okay && code == 0 {
		return result, true, ""
	}
	if code == 130 || ctx.Err() != nil {
		return result, false, "cancelled"
	}
	if e, _ := result.Raw["error"].(string); e != "" {
		// "io" is any failure the engine gives no code of its own: its words of why go with it, for the report
		if said, _ := result.Raw[core.EngineErrorKey].(string); e == "io" && said != "" {
			return result, false, e + "; " + EngineSaid + said
		}
		return result, false, e
	}
	if bad, _ := result.Raw["files_bad"].(float64); bad > 0 {
		return result, false, fmt.Sprintf("files_bad:%d", int(bad))
	}
	return result, false, fmt.Sprintf("exit_%d", code)
}

func number(e core.Event, key string) uint64 {
	n, _ := e.Raw[key].(float64)
	return uint64(n)
}

// skippedOf is how many files of the dump an event says what was made lacks (key: files_skipped of the verify of an
// .exfat, left_out of the end of a .pkg), and whether it says so plainly: a whole number, of none or more, that a
// count can be. When it does not, unsaid is what it says instead ("missing" when it says nothing), and what was made
// is to be taken as lacking files of its dump.
func skippedOf(checked core.Event, key string) (skipped uint64, plain bool, unsaid string) {
	said, there := checked.Raw[key]
	n, isNumber := said.(float64)
	switch {
	case !there:
		return 0, false, "missing"
	case !isNumber || n < 0 || n != math.Trunc(n) || n > 1<<53:
		as, _ := json.Marshal(said)
		return 0, false, string(as)
	}
	return uint64(n), true, ""
}

// outcome is how a game ended: its state, why, what it saved and what became of its original.
type outcome struct {
	saved         uint64
	state, detail string
	original      originalFate
	// the repair data made for it (what it takes), and whether some was asked for
	protected uint64
	protect   bool
}

// Run does the plans in order: a game is packed and then verified (or unpacked, or only
// verified, as o.Mode says), and the next one begins whatever happened to it. A plan with a
// Block is skipped. Every game is made apart, in Tmp, verified, and only then takes its name (with
// Replace, the place of the old one, which stays whole if anything fails or is cancelled). An .exfat is
// read back by the engine before it is verified. With o.Originals, the original of a game compressed goes
// once its new one is in its place, and never when that lacks files of it (an .exfat whose verify skipped some).
func (r *Runner) Run(ctx context.Context, plans []Plan, o Options) Summary {
	return r.RunQueue(ctx, NewQueue(plans), o)
}

// RunQueue is Run with a queue that may take more games while it runs (see Queue): each one goes
// as the ones that were there, and one taken out before its turn is neither done nor counted. A plan with a
// Mode (a Convert queue's, see PlanTo) runs with OptionsFor(o, its Mode), the others with o.
func (r *Runner) RunQueue(ctx context.Context, q *Queue, o Options) Summary {
	started := time.Now()
	var sum Summary
	for i, n := 0, q.Len(); i < n; i++ {
		r.item(i, StateWaiting, "")
	}
	for {
		// the next game waits while paused; cancelled meanwhile, it is cancelled as the others. With none left the
		// queue ends now, paused or not: nothing would be resumed
		i, p, more, wait := q.take(r.Pause.On() && ctx.Err() == nil)
		if wait {
			r.hold(ctx)
			continue
		}
		if !more {
			break
		}
		switch {
		case p.Block != "":
			q.end(i)
			sum.Skipped++
			r.item(i, StateSkipped, p.Block)
			continue
		case o.Mode == ModePerRow && p.Mode == "":
			// a game of a Convert queue with no pair of its own is never run (it would run as no section did)
			q.end(i)
			sum.Skipped++
			r.item(i, StateSkipped, "no_destination")
			continue
		case ctx.Err() != nil:
			q.end(i)
			sum.Cancelled++
			r.item(i, StateCancelled, "")
			continue
		}
		// a game of a Convert queue runs with the options of its own pair (Ruling 4)
		po := o
		if p.Mode != "" {
			po = OptionsFor(o, p.Mode)
		}
		// each game runs with a context of its own, so that it alone can be skipped (Queue.Skip): stopped as a
		// cancel stops it, it ends Skipped and the queue goes on. A cancel of the queue still cancels it
		game, stop := context.WithCancelCause(ctx)
		q.working(i, stop)
		end := r.one(game, i, p, po)
		q.end(i)
		if end.state == StateCancelled && errors.Is(context.Cause(game), ErrSkipped) {
			end.state, end.detail = StateSkipped, skippedDetail(end.detail)
		}
		stop(nil)
		r.item(i, end.state, end.detail)
		switch end.state {
		case StateOK:
			sum.Done++
			if hasPart(end.detail, "runtime_without_zstd") {
				sum.NoZstdRuntime++
			}
			sum.Saved += end.saved
			if end.saved > 0 {
				sum.Top = append(sum.Top, TopItem{Name: p.Item.Name, TitleID: p.Item.TitleID, Saved: end.saved})
			}
			switch end.original.how {
			case originalTrashed:
				sum.Trashed++
				sum.TrashedSize += end.original.size
			case originalDeleted:
				sum.Deleted++
				sum.DeletedSize += end.original.size
			case originalKept:
				sum.Kept++
			}
			switch {
			case end.protected > 0:
				sum.Protected++
				sum.ProtectedSize += end.protected
			case end.protect:
				sum.Unprotected++
			}
			if po.Mode == ModeRepair && hasPart(end.detail, "repaired") {
				sum.Repaired++
			}
		case StateCancelled:
			sum.Cancelled++
		case StateSkipped:
			sum.Skipped++
		default:
			sum.Failed++
		}
	}
	sort.SliceStable(sum.Top, func(a, b int) bool { return sum.Top[a].Saved > sum.Top[b].Saved })
	if len(sum.Top) > 3 {
		sum.Top = sum.Top[:3]
	}
	sum.Duration = time.Since(started)
	return sum
}

// writesFolder tells whether the output of a mode is a folder (else it is a file: a .p5z or an image).
func writesFolder(mode Mode) bool { return !(mode == ModeP5z || writesImage(mode)) }

// readingBack is the hook of a pack to an image (.exfat, .ffpkg, .ffpfs, .ffpfsc or .pkg): then sees each line, and the
// first progress of the engine's read-back of the image (its phase "verifying") says state: StateReadingBack, or for a
// .pkg, whose read-back is all its engine verifies of it, StateVerifying.
func (r *Runner) readingBack(i int, state string, then func(core.Event)) func(core.Event) {
	said := false
	return func(e core.Event) {
		then(e)
		if !said && e.Kind == "progress" && e.Phase == "verifying" {
			said = true
			r.item(i, state, "")
		}
	}
}

// engineError is the reason the engine gave on stderr for stopping: the words of its last "error: " line, kept on one
// line and without "; " (which parts a row's detail), so that it stays one part; "" when it gave none.
func engineError(stderr string) string {
	said := ""
	for _, line := range strings.FieldsFunc(stderr, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if rest, ok := strings.CutPrefix(line, "error: "); ok {
			said = strings.TrimSpace(rest)
		}
	}
	return strings.ReplaceAll(said, "; ", ", ")
}

// imageFailure is the detail of an image or a .pkg the engine did not make (mode says which) of the game it, from its
// failure and what it wrote on stderr: the names the image cannot hold go to OnNames, and the detail says how many
// there are ("bad_names:<n>" of an .exfat, "bad_names_ffpkg:<n>" of a .ffpkg, "bad_names_pfs:<n>" of an .ffpfs or an
// .ffpfsc, "bad_names_pkg:<n>" of a .pkg); what is not a game is "exfat_not_a_game", "ffpkg_not_a_game",
// "pfs_not_a_game" or "pkg_not_a_game", as the window's not_a_game is Update's. An .ffpfsc refused as its dump is not
// whole is "ffpfsc_not_whole", and as its source is damaged "ffpfsc_source_damaged" (Ruling 5). A .pkg has codes of its
// own (Ruling 4): "pkg_not_whole", "pkg_<code>" of what only a package refuses, and for "bad_input"
// "pkg_source_damaged" only when it comes from a MaxPack image (its maxpack.sums does not match), else
// "pkg_bad_input:<the engine's reason>" (a param.json the package cannot take, an sce_sys file too big for its header,
// a damaged .p5z...). Any other failure stays as it is.
func (r *Runner) imageFailure(i int, it Item, mode Mode, failure, stderr string) string {
	format := "exfat"
	switch {
	case ffpkgMode(mode):
		format = "ffpkg"
	case pfsMode(mode):
		format = "pfs"
	case mode == ModePkg:
		format = "pkg"
	}
	switch {
	case failure == "bad_names":
		names, total := parseBadNames(stderr)
		if r.OnNames != nil {
			r.OnNames(i, names)
		}
		if format == "exfat" {
			return fmt.Sprintf("bad_names:%d", total)
		}
		return fmt.Sprintf("bad_names_%s:%d", format, total)
	case failure == "not_a_game":
		return format + "_not_a_game"
	case mode == ModeFfpfsc && failure == "not_whole":
		return "ffpfsc_not_whole"
	case mode == ModeFfpfsc && failure == "bad_input":
		return "ffpfsc_source_damaged"
	case mode == ModePkg:
		// what only a package says (Ruling 4)
		switch failure {
		case "not_whole":
			return "pkg_not_whole"
		case "bad_input":
			// the engine says bad_input for more than an image that does not match its maxpack.sums: its own reason
			// says which, in its words (English, as it writes them)
			if maxpackImage(it) {
				return "pkg_source_damaged"
			}
			said := engineError(stderr)
			if said == "" {
				said = failure
			}
			return "pkg_bad_input:" + said
		case "unsigned_executables", "no_licence", "no_keystone", "too_big":
			return "pkg_" + failure
		}
	}
	return failure
}

// one does a plan.
func (r *Runner) one(ctx context.Context, i int, p Plan, o Options) outcome {
	fail := func(state, detail string) outcome { return outcome{state: state, detail: detail} }
	switch o.Mode {
	case ModeVerify:
		r.item(i, StateVerifying, "")
		result, ok, failure := r.engine(ctx, i, p.Args, o, nil)
		// an .exfat whole that lacks files of its dump (the ones only a .p5z keeps): good, and it says how many
		if skipped := number(result, "files_skipped"); ok && skipped > 0 {
			return fail(StateOK, fmt.Sprintf("files_skipped:%d", skipped))
		}
		return fail(endState(ok, failure), failure)
	case ModeRepair:
		return r.repairOne(ctx, i, p, o)
	case ModeProtect:
		return r.protectOne(ctx, i, p, o)
	case ModeAddDLC, ModeUpdate:
		return r.growOne(ctx, i, p, o)
	case ModeCompact:
		return r.compactOne(ctx, i, p, o)
	case ModeSend:
		return r.sendOne(ctx, i, p, o)
	}
	// the drive may be gone (a USB taken out): say so instead of making its folders again. A conversion is made
	// where its Out is: the destination, or next to its source when there is none
	dest := o.Dest
	if isConversion(o.Mode) {
		dest = filepath.Dir(p.Out)
	}
	if info, err := os.Stat(dest); err != nil || !info.IsDir() {
		return fail(StateError, "dest_missing")
	}
	// the .p5z the watched folder made of it, made again: only while the window's record still says so (fail
	// closed), decided now before anything is made, and again before the swap
	redo := len(p.Replace) > 0 && p.ReplaceIf != nil
	var before string
	var beforeBusy bool
	if redo {
		if why := r.redoRefused(p); why != "" {
			return fail(StateSkipped, why)
		}
		// the source must still be what was handed over and planned: else (a copy that went on meanwhile, another
		// version written over it) it is not compressed now, and comes again as it is then
		if before, beforeBusy, _ = watch.Signature(p.Item.Path); beforeBusy || p.HandedSig == "" || before != p.HandedSig {
			r.log("Not made again now, it changed since it was planned: %s", p.Item.Path)
			return fail(StateSkipped, "watch_redo_changed")
		}
	}
	if p.Tmp == "" {
		p.Tmp = p.Out + TmpSuffix
	}
	r.keep(p.Tmp)
	defer r.forget(p.Tmp)
	// a leftover of an earlier run: if it cannot go, say so, not "exists" from the engine
	if err := removeAll(p.Tmp); err != nil {
		return fail(StateError, "tmp_not_deleted: "+p.Tmp+": "+err.Error())
	}
	// anything that does not end well takes away what was written apart, whoever wrote it (the
	// engine for its own failures, but not when it is killed, nor for a verification that fails):
	// what is at Out is never touched. When it cannot be taken away, why goes with the detail
	discard := func(detail string) string {
		if err := removeAll(p.Tmp); err != nil {
			return detail + "; tmp_not_deleted: " + p.Tmp + ": " + err.Error()
		}
		return detail
	}
	if err := os.MkdirAll(filepath.Dir(p.Out), 0o755); err != nil {
		return fail(StateError, "io: "+err.Error())
	}
	// what is made is hidden until it is verified and has its name: a folder is made here (the
	// engine writes in an empty one), a file (a .p5z, an image) as soon as the engine tells its first progress
	hidden := false
	if writesFolder(o.Mode) {
		if err := os.Mkdir(p.Tmp, 0o755); err != nil {
			return fail(StateError, "io: "+err.Error())
		}
		hidden = system.SetHidden(p.Tmp, true) == nil
	}
	hide := func(core.Event) {
		if !hidden {
			hidden = system.SetHidden(p.Tmp, true) == nil
		}
	}

	working, compress := StateUnpacking, Compresses(o.Mode)
	// whether its original may go once it is done (a .p5z made into an .ffpfsc keeps it: Ruling 14)
	loses := LosesOriginal(p.Item, o.Mode)
	// what makes an image (.exfat, .ffpkg, .ffpfs or .ffpfsc): compressed, or the packs of a .p5z or another image
	// copied into one
	image := writesImage(o.Mode)
	switch {
	case compress:
		working = StatePacking
	case isConversion(o.Mode):
		working = StateConverting
	}
	r.item(i, working, "")
	// what the watched folder brought: as it is now, to tell whether it changed while it was compressed
	ro := originalsFor(p, o)
	if compress && p.Item.Watched && !redo {
		before, beforeBusy, _ = watch.Signature(p.Item.Path)
	}
	// an image is read back by the engine before it ends, a step of its own; and the names it cannot hold are
	// only on the engine's stderr
	onPack, said := hide, &bytes.Buffer{}
	var stderr io.Writer
	if image {
		readBack := StateReadingBack
		if o.Mode == ModePkg {
			readBack = StateVerifying
		}
		onPack, stderr = r.readingBack(i, readBack, hide), said
	}
	result, ok, failure := r.engineStderr(ctx, i, p.Args, o, onPack, stderr)
	if !ok {
		if image {
			failure = r.imageFailure(i, p.Item, o.Mode, failure, said.String())
		}
		return fail(endState(false, failure), discard(failure))
	}
	// a folder or an image made with a runtime that does not read zstd will not start: said, and it goes on.
	// A .p5z is not: MaxPack for the console puts its own ampr-emu-ng in when it plays one
	var notes []string
	// a .p5z that grew has its packs laid out again in the image, in the order of a .p5z made at once (nothing is
	// compressed again): said
	if relaid, _ := result.Raw["relaid"].(bool); relaid && isConversion(o.Mode) {
		notes = append(notes, "relaid")
	}
	if bad, _ := result.Raw["runtime_without_zstd"].(bool); bad && (o.Mode == ModeFolder || image) {
		notes = append(notes, "runtime_without_zstd")
	}
	// made from a game packed already: compressed again, or with its packs kept at their level
	if from, _ := result.Raw["from_packed"].(bool); from && compress {
		if kept, _ := result.Raw["kept_packs"].(bool); kept {
			notes = append(notes, fmt.Sprintf("from_packed_kept:%d", number(result, "packed_level")))
		} else {
			notes = append(notes, "from_packed")
		}
	}
	// the original dump of an .exfat lacks the files of it the image does not keep (the ones only a .p5z keeps):
	// said, how many
	if stored, _ := result.Raw["not_stored"].([]any); o.Mode == ModeOriginal && len(stored) > 0 {
		notes = append(notes, fmt.Sprintf("not_stored:%d", len(stored)))
	}
	// "unpack --original" checks every file against its SHA-256 as it writes it; the others are
	// verified by the engine before they take their name (an .exfat, read back already, wholly too)
	saved, skipped := uint64(0), uint64(0)
	// whether the verify (of a .pkg, the engine's end) said plainly how many files of the dump it skipped (left out);
	// when it did not, an .exfat or a .pkg is taken as lacking some, and its original stays (why is unsaid, for the log)
	plain, unsaid := true, ""
	if o.Mode == ModePkg {
		if over, _ := result.Raw["warning"].(string); over == "over_450_gib" {
			notes = append(notes, "pkg_over_450")
		}
	}
	if o.Mode != ModeOriginal {
		// the engine read a package back before it ended (its phase "verifying"), as far as it can: the window's
		// verify is of a .p5z or an image, so a package has none; what it left out of the dump (left_out) is what an
		// image's files_skipped is: said, and the original stays; an end that does not say it plainly keeps the
		// original too (fail closed)
		if o.Mode == ModePkg {
			skipped, plain, unsaid = skippedOf(result, "left_out")
			if skipped > 0 {
				notes = append(notes, fmt.Sprintf("files_skipped:%d", skipped))
			}
		} else {
			r.item(i, StateVerifying, "")
			var checked core.Event
			checked, ok, failure = r.engine(ctx, i, []string{"verify", p.Tmp}, o, nil)
			if !ok {
				state := endState(false, failure)
				if failure != "cancelled" {
					failure = "verify_failed: " + failure
				}
				return fail(state, discard(failure))
			}
			// the files of the dump an image does not hold, which only a .p5z keeps (the dump tool's
			// ampr_emu.index, a fakelib/libSceAmpr.sprx the runtime replaced): said, and its original stays
			if image && compress {
				skipped, plain, unsaid = skippedOf(checked, "files_skipped")
			} else {
				skipped = number(checked, "files_skipped")
			}
			if skipped > 0 && compress {
				notes = append(notes, fmt.Sprintf("files_skipped:%d", skipped))
			}
		}
		// against what the game took before: an image's file, what the disk gets back (an .ffpfsc is
		// compressed, and the game in it is bigger than the file), else the game the engine read; and,
		// as what was made holds them too, the DLC that went inside it (the engine's count has them).
		// Only a game whose original goes saves anything: a .p5z made into an .ffpfsc keeps its source
		// and saves nothing, as a conversion does
		if original, output := number(result, "original_size"), number(result, "output_size"); loses {
			// (the engine's is the game's files unpacked: of a game packed already, what it takes on disk too)
			// (the package's result has no original_size: it is what the game took before)
			if IsImage(p.Item.Kind) || p.Item.PackedAlready() || o.Mode == ModePkg {
				if original = p.Item.SizeBefore(); original > 0 {
					original += p.Item.AddDLCSize
				}
			}
			if original > output {
				saved = original - output
			}
		}
	}
	if ctx.Err() != nil {
		return fail(StateCancelled, discard("cancelled"))
	}
	// still arriving while it was compressed: what was made is not what will be there
	if compress && p.Item.Watched && sourceChanged(p, before, beforeBusy) {
		r.log("Changed while it was compressed, nothing made of it kept: %s", p.Item.Path)
		return fail(StateError, discard("source_changed"))
	}
	system.SetHidden(p.Tmp, false)
	// the .p5z the watched folder made of it is made again only while that very file is there and the window's
	// record still says so: else the .p5z there stays, and the new one goes
	var check func(old string) bool
	if redo {
		if why := r.redoRefused(p); why != "" {
			r.log("Not made again in its place, its record or the file there no longer says so: %s", p.Out)
			return fail(StateSkipped, discard(why))
		}
		// what was made, and what it would replace, as they say themselves: the game and the version planned, both
		if why := r.redoMadeOf(p); why != "" {
			r.log("Not made again in its place, what was made or what is there is another game or version: %s", p.Out)
			return fail(StateSkipped, discard(why))
		}
		check = p.ReplaceIf.Matches           // once set aside too (a rename keeps size and date)
		notes = append(notes, "watch_redone") // it changed after it was compressed: compressed again
	}
	if len(p.Replace) > 0 {
		// the repair data of the old .p5z or image (.exfat or .ffpkg) goes with it: it protected that one
		oldSet := (o.Mode == ModeP5z || image) && par2.Inspect(p.Out).State == par2.StateMatch
		// the old one is in the journal while it is apart: a cut between the renames puts it back (Clean)
		r.keep(p.Out + OldSuffix)
		var leftover bool
		var err error
		if redo {
			err = swapKeeping(p.Out, p.Tmp, check) // the old one stays apart: it is never deleted for good
		} else {
			leftover, err = swapIf(p.Out, p.Tmp, check)
		}
		if !leftover && !redo {
			r.forget(p.Out + OldSuffix)
		}
		if errors.Is(err, errNotTheOne) {
			r.forget(p.Out + OldSuffix)
			return fail(StateSkipped, discard("watch_redo_refused"))
		}
		if err != nil {
			r.forget(p.Out + OldSuffix)
			return fail(StateError, discard("swap_failed: "+err.Error()))
		}
		if redo {
			notes = append(notes, r.putAside(p.Out))
		}
		if leftover {
			r.keep(p.Out + OldSuffix)
			notes = append(notes, "old_not_deleted: "+p.Out+OldSuffix)
		}
		if oldSet {
			if note := removeSet(p.Out); note != "" {
				notes = append(notes, note)
			} else {
				r.log("Repair data of the old one deleted with it: %s", p.Out)
			}
		}
	} else if err := place(p.Out, p.Tmp); err != nil {
		if errors.Is(err, errInTheWay) {
			return fail(StateError, discard("exists"))
		}
		return fail(StateError, discard("io: "+err.Error()))
	}
	end := outcome{saved: saved, state: StateOK}
	switch {
	case loses && p.Item.Watched:
		notes = append(notes, "original_kept_watched") // the watched folder never takes an original away
	case loses && ro.Originals != OriginalsKeep && !p.KeepOriginal && (skipped > 0 || !plain):
		// what was made lacks files of it, or may: the original is the only copy of them, and is never taken away
		switch {
		case plain && o.Mode == ModePkg:
			r.log("Kept, %d of its files are not in %s (a package leaves them out): %s", skipped, p.Out, p.Item.Path)
		case plain:
			r.log("Kept, %d of its files are not in %s (only a .p5z keeps them): %s", skipped, p.Out, p.Item.Path)
		case o.Mode == ModePkg:
			r.log("Kept, the engine did not say how many of its files %s leaves out (left_out %s): %s", p.Out, unsaid, p.Item.Path)
		default:
			r.log("Kept, the verify of %s did not say how many of its files it lacks (files_skipped %s): %s", p.Out, unsaid, p.Item.Path)
		}
		end.original = originalFate{how: originalKept, note: "original_kept_not_stored"}
		notes = append(notes, end.original.note)
	case loses && ro.Originals != OriginalsKeep && !p.KeepOriginal:
		end.original = r.removeOriginal(p, ro)
		if end.original.note != "" {
			notes = append(notes, end.original.note)
		}
	}
	// the repair data comes last: the .p5z or image compressed is done and good whatever becomes of it
	if takesRepair(o.Mode) && o.Repair > 0 {
		end.protect = true
		r.item(i, StateProtecting, "")
		made, note := r.protect(ctx, i, p.Out, o)
		end.protected = made
		if note != "" {
			notes = append(notes, note)
		}
	}
	end.detail = strings.Join(notes, "; ")
	return end
}

// What an output is before a game starts.
const (
	outMissing = iota // nothing there
	outEmpty          // an empty folder
	outFull           // a file, or a folder with something in it (or that cannot be read)
)

func outState(path string) int {
	info, err := lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return outMissing
	case err != nil, !info.IsDir():
		return outFull // not being able to look is not "nothing there"
	}
	if entries, err := readDir(path); err == nil && len(entries) == 0 {
		return outEmpty
	}
	return outFull
}

// hasPart tells whether a detail ("code; code: path; ...") has the code.
func hasPart(detail, code string) bool {
	for _, part := range strings.Split(detail, "; ") {
		if part == code || strings.HasPrefix(part, code+": ") {
			return true
		}
	}
	return false
}

// skippedDetail is the detail of a game cancelled because it was skipped: "skipped_now" in place of its
// "cancelled", keeping what else it says (a temporary output that could not be taken away).
func skippedDetail(detail string) string {
	parts := strings.Split(detail, "; ")
	for n, part := range parts {
		if part == "cancelled" {
			parts[n] = "skipped_now"
			return strings.Join(parts, "; ")
		}
	}
	if detail == "" {
		return "skipped_now"
	}
	return "skipped_now; " + detail
}

func endState(ok bool, failure string) string {
	switch {
	case ok:
		return StateOK
	case failure == "cancelled":
		return StateCancelled
	}
	return StateError
}
