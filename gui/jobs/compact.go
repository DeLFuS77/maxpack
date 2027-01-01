// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

// Compacting a .p5z that grew (Details › Compact…): the engine copies it (maxpack compact) without the room the
// files an update replaced still take, nothing compressed again; the copy is written apart, next to where it goes
// (<out>.maxpack-tmp, hidden), and verified. Only then does it take its place: the place of the .p5z itself, which
// keeps its name, or a file of the same name in another folder, where the .p5z stays as it was. If anything fails or
// is cancelled, the copy goes and the .p5z is untouched. Repair data the .p5z had of its own protect it as it was:
// replaced, they go with it and the copy gets its own of the same share; copied elsewhere, the copy gets its own and
// the .p5z keeps its. With o.DropBackups (Remove from the file…) the copy also has the dump backups out of the dump
// tool's list the .p5z keeps; with none to remove the engine writes nothing and the .p5z stays as it is.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
)

// PlanCompact plans the copy of each .p5z without the room it does not use. With no o.Dest it replaces the .p5z
// (Out is the .p5z itself); else it goes to o.Dest with the same name, and a file there already is left alone
// ("exists"), as is o.Dest being the .p5z's own folder ("same_as_source": replacing is the other choice). Tmp is
// where the copy is written and verified, next to Out. Need is what the copy may take (the .p5z less what it does
// not use) with the repair data it gets when the .p5z has some of its own. Anything but a .p5z cannot go
// ("not_p5z").
func PlanCompact(items []Item, o Options, fs FS) []Plan {
	plans := make([]Plan, len(items))
	for i, it := range items {
		p := Plan{Item: it, Out: it.Path}
		if !isP5z(it) {
			p.Block = "not_p5z"
			plans[i] = p
			continue
		}
		if o.Dest != "" {
			p.Out = filepath.Join(o.Dest, filepath.Base(it.Path))
			switch {
			case same(p.Out, it.Path):
				p.Block = "same_as_source"
			case outState(p.Out) != outMissing:
				p.Block = "exists"
			}
		}
		p.Tmp = p.Out + TmpSuffix
		size := fileSize(it.Path)
		if it.UnusedBytes < size {
			p.Need = size - it.UnusedBytes
		}
		if info := par2.Inspect(it.Path); info.State == par2.StateMatch {
			p.Need += par2.SetSize(p.Need, info.Percent)
		}
		a := []string{"compact", it.Path, "-o", p.Tmp}
		if o.Threads > 0 {
			a = append(a, "--threads", strconv.Itoa(o.Threads))
		}
		if o.DropBackups {
			a = append(a, "--drop-backups")
		}
		p.Args = a
		if free, err := fs.Free(filepath.Dir(p.Out)); err == nil && p.Block == "" && p.Need > free {
			p.Warnings = append(p.Warnings, "may_not_fit")
		}
		plans[i] = p
	}
	return plans
}

// compactOne copies a .p5z without the room it does not use, verifies the copy and only then puts it in its place
// (see PlanCompact). It ends "compacted" when the copy replaced the .p5z, "compacted_copy: <path>" when it went to
// another folder, with "repair_redone" when the copy got repair data as the .p5z had. What it saved is what the copy
// takes less than the .p5z. With o.DropBackups and no dump backups to remove, the engine writes no copy: it ends
// "no_backups" and nothing changes. The .p5z is replaced only while it is still the file that was copied (its size and date):
// one that changed meanwhile stays, and the copy goes ("changed_meanwhile").
func (r *Runner) compactOne(ctx context.Context, i int, p Plan, o Options) outcome {
	fail := func(state, detail string) outcome { return outcome{state: state, detail: detail} }
	source := p.Item.Path
	replace := same(p.Out, source)
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		return fail(StateError, "gone")
	}
	was := Fingerprint{Size: info.Size(), Mtime: info.ModTime().UnixNano()}
	// the repair data it has now protect it as it is: the copy gets its own, of the same share
	before := par2.Inspect(source)
	if dir, err := os.Stat(filepath.Dir(p.Out)); err != nil || !dir.IsDir() {
		return fail(StateError, "dest_missing")
	}
	r.keep(p.Tmp)
	defer r.forget(p.Tmp)
	if err := removeAll(p.Tmp); err != nil {
		return fail(StateError, "tmp_not_deleted: "+p.Tmp+": "+err.Error())
	}
	// anything that does not end well takes the copy away: the .p5z is never touched
	discard := func(detail string) string {
		if err := removeAll(p.Tmp); err != nil {
			return detail + "; tmp_not_deleted: " + p.Tmp + ": " + err.Error()
		}
		return detail
	}
	// the copy is hidden until it is verified and has its name
	hidden := false
	hide := func(core.Event) {
		if !hidden {
			hidden = system.SetHidden(p.Tmp, true) == nil
		}
	}
	var placed func(to string)
	if r.OnCompact != nil {
		placed = r.OnCompact(i, p)
	}
	r.item(i, StateCompacting, "")
	_, ok, failure := r.engine(ctx, i, p.Args, o, hide)
	if !ok {
		return fail(endState(false, failure), discard(failure))
	}
	if _, err := os.Stat(p.Tmp); o.DropBackups && errors.Is(err, os.ErrNotExist) {
		r.log("No dump backups to remove: %s", source)
		return outcome{state: StateOK, detail: "no_backups"}
	}
	r.item(i, StateVerifying, "")
	if _, ok, failure = r.engine(ctx, i, []string{"verify", p.Tmp}, o, nil); !ok {
		state := endState(false, failure)
		if failure != "cancelled" {
			failure = "verify_failed: " + failure
		}
		return fail(state, discard(failure))
	}
	if ctx.Err() != nil {
		return fail(StateCancelled, discard("cancelled"))
	}
	system.SetHidden(p.Tmp, false)
	var notes []string
	if replace {
		// the .p5z set aside is in the journal while it is apart: a cut between the renames puts it back
		r.keep(p.Out + OldSuffix)
		leftover, err := swapIf(p.Out, p.Tmp, was.Matches)
		if !leftover {
			r.forget(p.Out + OldSuffix)
		}
		switch {
		case errors.Is(err, errNotTheOne):
			r.log("Not replaced, it changed while it was copied: %s", source)
			return fail(StateError, discard("changed_meanwhile"))
		case err != nil:
			return fail(StateError, discard("swap_failed: "+err.Error()))
		}
		r.log("Compacted in its place: %s", p.Out)
		notes = append(notes, "compacted")
		if leftover {
			notes = append(notes, "old_not_deleted: "+p.Out+OldSuffix)
		}
		if before.State == par2.StateMatch {
			// they are of the .p5z as it was: they go, and the ones of the copy take their place
			if note := removeSet(p.Out); note != "" {
				notes = append(notes, note)
			} else {
				r.log("Repair data of the .p5z as it was deleted: %s", p.Out)
			}
		}
	} else {
		if err := place(p.Out, p.Tmp); err != nil {
			if errors.Is(err, errInTheWay) {
				return fail(StateError, discard("exists"))
			}
			return fail(StateError, discard("io: "+err.Error()))
		}
		r.log("Compacted to %s: %s", p.Out, source)
		notes = append(notes, "compacted_copy: "+p.Out)
	}
	if placed != nil {
		placed(p.Out)
	}
	end := outcome{state: StateOK}
	if made := fileSize(p.Out); made > 0 && uint64(was.Size) > made {
		end.saved = uint64(was.Size) - made
	}
	if before.State == par2.StateMatch {
		end.protect = true
		r.item(i, StateProtecting, "")
		again := o
		again.Repair = before.Percent
		made, note := r.protect(ctx, i, p.Out, again)
		end.protected = made
		if note != "" {
			notes = append(notes, note)
		} else if made > 0 {
			notes = append(notes, "repair_redone")
		}
	}
	end.detail = strings.Join(notes, "; ")
	return end
}
