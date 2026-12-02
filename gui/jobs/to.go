// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import "sync/atomic"

// Convert: each game is planned and run by its own pair, what it is (its source) and what it becomes (its To). A
// pair is only where a conversion is chosen: each one plans with the planner, and runs with the options, it has in
// the section that made it before (Compress, Decompress, Details › Convert to .exfat), so it does what it did there.

// ModePerRow is the mode of a Convert queue: each of its plans carries its own Mode (Plan.Mode). Never saved.
const ModePerRow Mode = "per_row"

// What a game becomes in Convert (Item.To).
const (
	ToExfat    = "exfat"    // an .exfat image
	ToP5z      = "p5z"      // a .p5z installer
	ToFolder   = "folder"   // a folder for the console
	ToOriginal = "original" // its original dump
)

// ToOrder is the order the destinations are offered in.
var ToOrder = []string{ToExfat, ToP5z, ToFolder, ToOriginal}

// Destinations are what a game can become in Convert, in ToOrder; nil when nothing. A .p5z becomes an .exfat, a
// folder or its original dump; an .exfat MaxPack made, a .p5z, a folder or its original dump (it is an .exfat
// already: packing it again is no conversion); a dump folder, an image Compress takes or an .exfat of another tool,
// an .exfat, a .p5z or a folder. A DLC (it goes inside its game) and a game compressed in a way Compress does not
// take become nothing.
func Destinations(it Item) []string {
	switch {
	case it.IsDLC():
		return nil
	case it.Kind == "p5z":
		return []string{ToExfat, ToFolder, ToOriginal}
	case it.Kind == "exfat" && it.MaxpackImage:
		return []string{ToP5z, ToFolder, ToOriginal}
	case it.CannotCompress():
		return nil
	case it.Kind == "folder" || IsImage(it.Kind):
		return []string{ToExfat, ToP5z, ToFolder}
	}
	return nil
}

// PairMode is the mode a game runs with to become to: a .p5z to an .exfat is ModeConvert, to a folder ModeConsole
// and to its original ModeOriginal; any other game to an .exfat, a .p5z or a folder is ModeExfat, ModeP5z or
// ModeFolder, and to its original ModeOriginal. A pair that is not one of its Destinations gives "" and why it is
// blocked: "not_maxpack" for an .exfat of another tool asked for its original dump, else "no_destination".
func PairMode(it Item, to string) (Mode, string) {
	allowed := false
	for _, d := range Destinations(it) {
		allowed = allowed || d == to
	}
	if !allowed {
		if notMaxpack(it) && to == ToOriginal {
			return "", "not_maxpack"
		}
		return "", "no_destination"
	}
	if it.Kind == "p5z" {
		switch to {
		case ToExfat:
			return ModeConvert, ""
		case ToFolder:
			return ModeConsole, ""
		}
		return ModeOriginal, ""
	}
	switch to {
	case ToExfat:
		return ModeExfat, ""
	case ToP5z:
		return ModeP5z, ""
	case ToFolder:
		return ModeFolder, ""
	}
	return ModeOriginal, ""
}

// DefaultTo is what a game becomes when nothing else is said: all (Convert all to) when it can, else the first of
// its Destinations, else "".
func DefaultTo(it Item, all string) string {
	list := Destinations(it)
	for _, d := range list {
		if d == all {
			return all
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return ""
}

// Compresses tells whether a mode packs a game (to an .exfat, a .p5z or a folder): only then may its original go.
func Compresses(m Mode) bool { return m == ModeP5z || m == ModeFolder || m == ModeExfat }

// OptionsFor are the options a plan of mode m runs with in a queue of options o, the ones the section that did it
// before gave it: the originals go only when it compresses, repair data only for a .p5z or an .exfat compressed,
// and unpacking uses all the threads of the CPU.
func OptionsFor(o Options, m Mode) Options {
	o.Mode = m
	if !Compresses(m) {
		o.Originals, o.OriginalsNoBin = OriginalsKeep, false
	}
	if m != ModeP5z && m != ModeExfat {
		o.Repair = 0
	}
	if m == ModeOriginal || m == ModeConsole {
		o.Threads = 0
	}
	return o
}

// planWithMode plans games of one mode with its planner.
func planWithMode(items []Item, o Options, fs FS) []Plan {
	switch o.Mode {
	case ModeOriginal, ModeConsole:
		return PlanDecompress(items, o, fs)
	case ModeConvert:
		return PlanConvert(items, o, fs)
	}
	return PlanCompress(items, o, fs)
}

// PlanTo plans a Convert queue, in the order of the items, each by its pair (Item.To):
//   - a pair that is not one of its Destinations is blocked (PairMode), with no arguments, and takes no room;
//   - the others are planned by mode, each group with its planner and OptionsFor(o, mode), and each Plan.Mode set;
//   - a plan's may_not_fit counts the room of its group only: Space, over the whole queue, stays the authority;
//   - duplicate_target is checked again across all the plans, whatever their pair, and blocks a plan whose output
//     is another game's source (MakesSourceOf).
func PlanTo(items []Item, o Options, fs FS) []Plan {
	plans := make([]Plan, len(items))
	var modes []Mode
	groups := map[Mode][]int{}
	for i, it := range items {
		mode, block := PairMode(it, it.To)
		if block != "" {
			plans[i] = Plan{Item: it, Block: block}
			continue
		}
		if _, seen := groups[mode]; !seen {
			modes = append(modes, mode)
		}
		groups[mode] = append(groups[mode], i)
	}
	for _, mode := range modes {
		at := groups[mode]
		group := make([]Item, len(at))
		for n, i := range at {
			group[n] = items[i]
		}
		for n, p := range planWithMode(group, OptionsFor(o, mode), fs) {
			p.Mode = mode
			plans[at[n]] = p
		}
	}
	// two games to the same place, of two pairs: the second would meet the first
	for i := range plans {
		for j := range plans {
			if i != j && plans[i].Out != "" && same(plans[i].Out, plans[j].Out) && !hasFlag(plans[i].Warnings, "duplicate_target") {
				plans[i].Warnings = append(plans[i].Warnings, "duplicate_target")
			}
		}
	}
	// a game whose output is the source of another would replace what that one reads (and, with the originals to
	// go, that one's original could be what it made): it is blocked, whichever comes first
	for i := range plans {
		if plans[i].Block == "" && MakesSourceOf(plans[i], items) {
			plans[i].Block = "duplicate_target"
		}
	}
	return plans
}

// MakesSourceOf tells whether p would make, or replace, the source of another of the games (a game is never its
// own: one game planned twice reads one source).
func MakesSourceOf(p Plan, items []Item) bool {
	if p.Out == "" {
		return false
	}
	for _, it := range items {
		if same(p.Out, it.Path) && !same(p.Item.Path, it.Path) {
			return true
		}
	}
	return false
}

// ffpkg says whether the engine writes .ffpkg (Setup sets it every time it reads the engine).
var ffpkg atomic.Bool

// SetFfpkg says whether the engine writes .ffpkg; until then, it does not.
func SetFfpkg(on bool) { ffpkg.Store(on) }

// CanFfpkg tells whether the engine writes .ffpkg, so Convert may offer it.
func CanFfpkg() bool { return ffpkg.Load() }
