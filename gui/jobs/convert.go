// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

// Converting a .p5z to an .exfat, a .ffpkg or an .ffpfs, or a MaxPack image to another of those formats: the engine
// copies its packs into an image as they are, nothing compressed again, and reads the image back; the window then
// verifies it as it verifies any image. The image goes to the destination (Convert's), or next to its source when there
// is none. The source is only read: the engine undoes an append to a .p5z that had stopped, as it does whenever it
// opens one, and changes nothing else. No passcode (the engine takes none with a .p5z), no repair data and no original
// removed: the source stays as it was. An .ffpfsc is never converted, to or from: it is always compressed from the
// game's own files (D13).

import (
	"path/filepath"
	"strconv"
	"strings"
)

// convertName is the name of the image (ext, ".exfat", ".ffpkg" or ".ffpfs") a game converted becomes: its source's
// own stem when the image's name can hold it (1 to ExfatStemMax bytes), else the template's (imageNameAs), which keeps
// its TITLE_ID.
func convertName(it Item, template, ext string) string {
	base := filepath.Base(it.Path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if len(stem) >= 1 && len(stem) <= ExfatStemMax {
		return stem + ext
	}
	return imageNameAs(it, template, ext)
}

// PlanConvert plans conversions to images: to .exfat (o.Mode ModeConvert), to .ffpkg (ModeConvertFfpkg) or to .ffpfs
// (ModeConvertFfpfs); any other mode reads ModeConvert. Each goes to o.Dest, or next to its source when there is none;
// its FAT32 and its room are asked of that folder. Need is the source's size with the room of its image (exfatRoom),
// as the packs go in as they are; on FAT32 an image over 4 GiB is blocked as one compressed is. The runtime goes only
// to a .p5z without one that reads zstd (an image is copied as it is: the engine takes no runtime there). A .p5z goes,
// and a MaxPack image named by its kind (namedImage) whose kind is not the target's, but an .ffpfsc; anything else
// cannot ("not_p5z").
func PlanConvert(items []Item, o Options, fs FS) []Plan {
	if !isConversion(o.Mode) {
		o.Mode = ModeConvert
	}
	to := imageFormats[o.Mode]
	plans := make([]Plan, len(items))
	var going []Item
	var at []int
	for i, it := range items {
		if !isP5z(it) && !(namedImage(it) && maxpackImage(it) && it.Kind != to.kind && it.Kind != "pfsc") {
			plans[i] = Plan{Item: it, Block: "not_p5z"}
			continue
		}
		going, at = append(going, it), append(at, i)
	}
	out := func(it Item) string {
		if o.Dest != "" {
			return filepath.Join(o.Dest, convertName(it, o.NameTemplate, to.ext))
		}
		return filepath.Join(filepath.Dir(it.Path), convertName(it, o.NameTemplate, to.ext))
	}
	args := func(it Item, target string) []string {
		a := []string{"pack", it.Path, "-o", target, to.flag}
		if o.Threads > 0 {
			a = append(a, "--threads", strconv.Itoa(o.Threads))
		}
		if isP5z(it) && !it.HasZstdRuntime && o.Runtime != "" {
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
