// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

// Converting a .p5z to an .exfat: the engine copies its packs into an image as they are, nothing compressed again,
// and reads the image back; the window then verifies it as it verifies any .exfat. The image goes to the destination
// (Convert's), or next to the .p5z when there is none. The .p5z is only read: the engine undoes an append to it that
// had stopped, as it does whenever it opens one, and changes nothing else. No passcode (the engine takes none with a .p5z), no repair
// data and no original removed: the .p5z stays as it was.

import (
	"path/filepath"
	"strconv"
	"strings"
)

// convertName is the name of the .exfat a .p5z becomes: its own stem when an .exfat's name can hold it (1 to
// ExfatStemMax bytes), else the template's (ExfatNameAs), which keeps its TITLE_ID.
func convertName(it Item, template string) string {
	base := filepath.Base(it.Path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if len(stem) >= 1 && len(stem) <= ExfatStemMax {
		return stem + ".exfat"
	}
	return ExfatNameAs(it, template)
}

// PlanConvert plans the conversion of .p5z files to .exfat images, in o.Dest (Ruling 6), or each next to its .p5z
// when there is none; its FAT32 and its room are asked of that folder. Need is the .p5z's size
// with the room of its image (exfatRoom), as the packs go in as they are; on FAT32 an image over 4 GiB is blocked
// as an .exfat that is compressed is. The runtime goes only to a .p5z without one that reads zstd. Anything but a
// .p5z cannot go ("not_p5z").
func PlanConvert(items []Item, o Options, fs FS) []Plan {
	o.Mode = ModeConvert
	plans := make([]Plan, len(items))
	var going []Item
	var at []int
	for i, it := range items {
		if !isP5z(it) {
			plans[i] = Plan{Item: it, Block: "not_p5z"}
			continue
		}
		going, at = append(going, it), append(at, i)
	}
	out := func(it Item) string {
		if o.Dest != "" {
			return filepath.Join(o.Dest, convertName(it, o.NameTemplate))
		}
		return filepath.Join(filepath.Dir(it.Path), convertName(it, o.NameTemplate))
	}
	args := func(it Item, target string) []string {
		a := []string{"pack", it.Path, "-o", target, "--exfat"}
		if o.Threads > 0 {
			a = append(a, "--threads", strconv.Itoa(o.Threads))
		}
		if !it.HasZstdRuntime && o.Runtime != "" {
			a = append(a, "--runtime", o.Runtime)
		}
		return a
	}
	made := func(it Item) uint64 { return fileSize(it.Path) }
	for n, p := range plan(going, o, fs, out, args, made, true) {
		// an image plays with the runtime in its fakelib/, as a folder does
		if !p.Item.HasZstdRuntime && o.Runtime == "" {
			p.Warnings = append(p.Warnings, "needs_runtime")
		}
		plans[at[n]] = p
	}
	return plans
}
