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
	ToFfpkg    = "ffpkg"    // a .ffpkg image, only when the engine writes it (CanFfpkg)
	ToFfpfs    = "ffpfs"    // an .ffpfs (PFS) image, only when the engine writes it (CanFfpfs)
	ToFfpfsc   = "ffpfsc"   // an .ffpfsc (PFS container) of the game's own files, only when the engine writes it
	ToPkg      = "pkg"      // a .pkg (PS5 package the console installs) of the game's own files, only when the engine writes it
	ToFolder   = "folder"   // a folder for the console
	ToOriginal = "original" // its original dump
)

// ToOrder is the order the destinations are offered in.
var ToOrder = []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFfpfsc, ToPkg, ToFolder, ToOriginal}

// imageTo is the To of the format of each kind of image: what an image is already, and is never made again.
var imageTo = map[string]string{"exfat": ToExfat, "ufs2": ToFfpkg, "pfs": ToFfpfs, "pfsc": ToFfpfsc, "fpkg": ToPkg}

// Destinations are what a game can become in Convert, in ToOrder; nil when nothing.
// Ruling 1: a .p5z becomes any image, a folder or its original dump; a MaxPack image, any other format, a folder or its
// original dump (but no image when its extension is not its kind's, namedImage); another tool's image, a dump folder or
// anything else Compress takes, any image but its own format (another tool's .exfat keeps .exfat), a .p5z or a folder;
// a DLC (it goes inside its game) and a game compressed in a way Compress does not take, nothing. Each format only
// when the engine writes it, and an .ffpfsc only of a whole dump (offered).
func Destinations(it Item) []string {
	every := []string{ToExfat, ToP5z, ToFfpkg, ToFfpfs, ToFfpfsc, ToPkg, ToFolder}
	switch {
	case it.IsDLC():
		return nil
	case it.Kind == "p5z":
		return offered(it, ToP5z, append(every, ToOriginal)...)
	case maxpackImage(it) && !namedImage(it):
		return []string{ToP5z, ToFolder, ToOriginal}
	case maxpackImage(it):
		return offered(it, imageTo[it.Kind], append(every, ToOriginal)...)
	case it.CannotCompress():
		return nil
	case it.Kind == "exfat":
		return offered(it, "", every...)
	case it.Kind == "folder" || IsImage(it.Kind):
		return offered(it, imageTo[it.Kind], every...)
	}
	return nil
}

// offered is the list less own (what the game is already, "" for none) and the formats it cannot be made: each one the
// engine does not write, an .ffpfsc when its dump is not whole (Ruling 13) and a .pkg when the files a package needs
// are not all there (W9).
func offered(it Item, own string, list ...string) []string {
	can := map[string]bool{ToFfpkg: CanFfpkg(), ToFfpfs: CanFfpfs(), ToFfpfsc: CanFfpfsc() && wholeDump(it),
		ToPkg: CanPkg() && wholeDumpPkg(it)}
	out := list[:0:0]
	for _, d := range list {
		if ok, gated := can[d]; d != own && (!gated || ok) {
			out = append(out, d)
		}
	}
	return out
}

// PairMode is the mode a game runs with to become to, or "" and why it is blocked.
// Ruling 2: a .p5z, or a MaxPack image but an .ffpfsc, made into an .exfat, a .ffpkg or an .ffpfs is a conversion
// (ModeConvert, ModeConvertFfpkg, ModeConvertFfpfs), and a .p5z made a folder ModeConsole; any other pair compresses or
// unpacks (ModeExfat, ModeP5z, ModeFfpkg, ModeFfpfs, ModeFfpfsc, ModePkg, ModeFolder, ModeOriginal). A pair that is not one of
// its Destinations is blocked: "not_maxpack" for an image of another tool asked for its original dump, else
// "no_destination".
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
	converted := map[string]Mode{ToExfat: ModeConvert, ToFfpkg: ModeConvertFfpkg, ToFfpfs: ModeConvertFfpfs}
	if mode, ok := converted[to]; ok && (it.Kind == "p5z" || maxpackImage(it) && it.Kind != "pfsc") {
		return mode, ""
	}
	if it.Kind == "p5z" && to == ToFolder {
		return ModeConsole, ""
	}
	made := map[string]Mode{ToExfat: ModeExfat, ToP5z: ModeP5z, ToFfpkg: ModeFfpkg, ToFfpfs: ModeFfpfs, ToFfpfsc: ModeFfpfsc, ToPkg: ModePkg,
		ToFolder: ModeFolder, ToOriginal: ModeOriginal}
	return made[to], ""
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

// Compresses tells whether a mode packs a game (to an .exfat, a .ffpkg, an .ffpfs, an .ffpfsc, a .pkg, a .p5z or a
// folder): only then may its original go.
func Compresses(m Mode) bool {
	return m == ModeP5z || m == ModeFolder || m == ModeExfat || m == ModeFfpkg || m == ModeFfpfs || m == ModeFfpfsc || m == ModePkg
}

// LosesOriginal tells whether game it, made by mode m, may lose its original: when m compresses, but a .p5z made into
// an .ffpfsc or a .pkg keeps it (Ruling 14).
func LosesOriginal(it Item, m Mode) bool {
	return Compresses(m) && !(gameFilesOnly(m) && it.Kind == "p5z")
}

// OptionsFor are the options a plan of mode m runs with in a queue of options o, the ones the section that did it
// before gave it: the originals go only when it compresses, repair data only for a .p5z or an image compressed,
// and unpacking uses all the threads of the CPU.
func OptionsFor(o Options, m Mode) Options {
	o.Mode = m
	if !Compresses(m) {
		o.Originals, o.OriginalsNoBin = OriginalsKeep, false
	}
	if !takesRepair(m) {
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
	case ModeConvert, ModeConvertFfpkg, ModeConvertFfpfs:
		return PlanConvert(items, o, fs)
	}
	return PlanCompress(items, o, fs)
}

// PlanTo plans a Convert queue, in the order of the items, each by its pair (Item.To):
//   - a pair that is not one of its Destinations is blocked (PairMode), with no arguments, and takes no room; a DLC
//     that was to go inside a game To .ffpfsc or .pkg, which take none, is blocked "dlc_not_in_ffpfsc" or "dlc_not_in_pkg";
//   - the others are planned by mode, each group with its planner and OptionsFor(o, mode), and each Plan.Mode set;
//   - a plan's may_not_fit counts the room of its group only: Space, over the whole queue, stays the authority;
//   - duplicate_target is checked again across all the plans, whatever their pair, and blocks a plan whose output
//     is another game's source (MakesSourceOf).
func PlanTo(items []Item, o Options, fs FS) []Plan {
	plans := make([]Plan, len(items))
	var modes []Mode
	groups := map[Mode][]int{}
	for i, it := range items {
		// a newer dump, image or package told to update its game's .p5z: that .p5z's update, as Details plans it,
		// with the game itself as the plan's (its row's) item
		if it.UpdateOf != "" && !it.IsDLC() && !isP5z(it) {
			grow := Item{Path: it.UpdateOf, Kind: "p5z", Name: it.Name, TitleID: it.TitleID, Grow: []string{it.Path}}
			p := PlanGrow([]Item{grow}, OptionsFor(o, ModeUpdate), fs)[0]
			p.Item, p.Mode = it, ModeUpdate
			plans[i] = p
			continue
		}
		mode, block := PairMode(it, it.To)
		if block != "" {
			if it.IsDLC() {
				if mode := inGameFilesOnly(it, items); mode != "" {
					block = dlcNotIn(mode)
				}
			}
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

// inGameFilesOnly tells the mode (ModeFfpfsc or ModePkg) of the game of the queue the DLC dlc was given to go inside
// (its AddDLC), which takes none (Ruling 11); "" when there is none.
func inGameFilesOnly(dlc Item, items []Item) Mode {
	for _, it := range items {
		mode, _ := PairMode(it, it.To)
		if !gameFilesOnly(mode) {
			continue
		}
		for _, path := range it.AddDLC {
			if same(path, dlc.Path) {
				return mode
			}
		}
	}
	return ""
}

// ffpkg says whether the engine writes .ffpkg (Setup sets it every time it reads the engine).
var ffpkg atomic.Bool

// SetFfpkg says whether the engine writes .ffpkg; until then, it does not.
func SetFfpkg(on bool) { ffpkg.Store(on) }

// CanFfpkg tells whether the engine writes .ffpkg, so Convert may offer it.
func CanFfpkg() bool { return ffpkg.Load() }

// ffpfs and ffpfsc say whether the engine writes .ffpfs and .ffpfsc, each on its own (Setup sets them like ffpkg).
var ffpfs, ffpfsc atomic.Bool

// SetFfpfs says whether the engine writes .ffpfs; until then, it does not.
func SetFfpfs(on bool) { ffpfs.Store(on) }

// CanFfpfs tells whether the engine writes .ffpfs.
func CanFfpfs() bool { return ffpfs.Load() }

// SetFfpfsc says whether the engine writes .ffpfsc; until then, it does not.
func SetFfpfsc(on bool) { ffpfsc.Store(on) }

// CanFfpfsc tells whether the engine writes .ffpfsc.
func CanFfpfsc() bool { return ffpfsc.Load() }

// pkg says whether the engine writes .pkg (Setup sets it like ffpkg).
var pkg atomic.Bool

// SetPkg says whether the engine writes .pkg; until then, it does not.
func SetPkg(on bool) { pkg.Store(on) }

// CanPkg tells whether the engine writes .pkg.
func CanPkg() bool { return pkg.Load() }
