// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import "path/filepath"

// Drive is what a queue asks of one drive: its root, the most its games may take there (each one
// at most its original size, as a .p5z or a folder is never bigger, with its repair data; a repair,
// a whole copy of its .p5z) and what is free on it. The original size is the game's, as the engine
// says it: a compressed image takes less than the game in it, and what is made of it may not.
type Drive struct {
	Root       string
	Need, Free uint64
}

// Space adds up, by drive, what the plans that go may take, and gives the drives where that is
// more than is free: the queue may not fit there, and the user is told before anything starts. A repair and
// repair data are written next to the file they start from, and so is a conversion with no destination, and a .p5z
// compacted in its place.
// Each game alone is warned of in its plan (may_not_fit); a game that replaces another needs both
// at once, which its plan already tells (no_space).
func Space(plans []Plan, o Options, fs FS) []Drive {
	short := []Drive{}
	beside := o.Mode == ModeRepair || o.Mode == ModeProtect || (isConversion(o.Mode) || o.Mode == ModeCompact) && o.Dest == ""
	if o.Mode == ModeVerify || o.Dest == "" && !beside {
		return short
	}
	need := map[string]uint64{}
	at := map[string]string{}
	var roots []string
	for _, p := range plans {
		// a repair, or the repair data added to a .p5z, is written next to it
		where := o.Dest
		if beside {
			where = filepath.Dir(p.Item.Path)
		} else if p.Out == "" {
			continue
		}
		if p.Block != "" {
			continue
		}
		root := fs.Root(where)
		if _, seen := need[root]; !seen {
			roots = append(roots, root)
			at[root] = where
		}
		if p.Need > 0 {
			need[root] += p.Need
		} else {
			need[root] += p.Item.OriginalSize
		}
	}
	for _, root := range roots {
		free, err := fs.Free(at[root])
		if err == nil && need[root] > free {
			short = append(short, Drive{Root: root, Need: need[root], Free: free})
		}
	}
	return short
}
