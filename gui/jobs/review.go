// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import "regexp"

// Finding is something the reviewer of Details says of a game, by its code (the page puts it in words):
//   - "newer_version": a newer dump, image or package of its game is next to it (Paths[0], its Version);
//   - "missing_dlc": DLC of its title are next to it and not inside it (Paths, Count);
//   - "missing_files": its list of files says some are missing (Missing of Listed);
//   - "carries_dlc": a .p5z that carries DLC (Count).
type Finding struct {
	Code    string   `json:"code"`
	Paths   []string `json:"paths,omitempty"`
	Version string   `json:"version,omitempty"`
	Count   int      `json:"count,omitempty"`
	Missing uint64   `json:"missing,omitempty"`
	Listed  uint64   `json:"listed,omitempty"`
}

// contentIDShape is a content ID dlc_emu takes, as the engine checks it (mp_dlc_content_id_ok): 36 characters,
// XXXXXX-TITLEID00_00-LABEL of 16, letters and digits.
var contentIDShape = regexp.MustCompile(`^[A-Za-z0-9]{6}-[A-Za-z0-9]{9}_[A-Za-z0-9]{2}-[A-Za-z0-9]{16}$`)

// TitleOf is the title ID a game or a DLC goes by: its own, else its content ID's ("PPSA00000" of
// "UP0000-PPSA00000_00-..."), as the engine matches a DLC to its game.
func TitleOf(it Item) string {
	if it.TitleID != "" {
		return it.TitleID
	}
	if len(it.ContentID) >= 16 {
		return it.ContentID[7:16]
	}
	return ""
}

// Review is what the reviewer of Details says of game, given the games and DLC next to it (others, in the order to
// tell them): a newer version of it, DLC of its title it does not carry, missing files, and the DLC a .p5z carries, in
// that order. A DLC is not reviewed. Others may hold game itself, which is left out.
func Review(game Item, others []Item) []Finding {
	if game.IsDLC() {
		return nil
	}
	findings := []Finding{}
	title := TitleOf(game)
	var newer *Item
	carried := map[string]bool{}
	for _, d := range game.DLC {
		carried[d.ContentID] = true
	}
	var missing []string
	for i := range others {
		o := others[i]
		if same(o.Path, game.Path) || title == "" || TitleOf(o) != title {
			continue
		}
		if o.IsDLC() {
			// a DLC as it was dumped, that dlc_emu takes, and not inside the game yet, once by its content ID; one with the
			// game's own content ID is that game, not a DLC of it
			if o.Packed || o.Packs != "" || !contentIDShape.MatchString(o.ContentID) || carried[o.ContentID] ||
				(game.ContentID != "" && o.ContentID == game.ContentID) {
				continue
			}
			carried[o.ContentID] = true
			missing = append(missing, o.Path)
			continue
		}
		// a newer dump, image or package of the game (a .p5z next to it is made already), whole: one that lacks files of
		// its list is never offered, as one click would put it into a good .p5z
		if isP5z(o) || o.Completeness.MissingFiles() > 0 {
			continue
		}
		if c, ok := CompareVersions(o.Version, game.Version); !ok || c <= 0 {
			continue
		}
		if newer == nil {
			newer = &others[i]
		} else if c, ok := CompareVersions(o.Version, newer.Version); ok && c > 0 {
			newer = &others[i]
		}
	}
	if newer != nil {
		findings = append(findings, Finding{Code: "newer_version", Paths: []string{newer.Path}, Version: newer.Version})
	}
	if len(missing) > 0 {
		findings = append(findings, Finding{Code: "missing_dlc", Paths: missing, Count: len(missing)})
	}
	if lacks := game.Completeness.MissingFiles(); lacks > 0 {
		findings = append(findings, Finding{Code: "missing_files", Missing: lacks, Listed: game.Completeness.Listed})
	}
	if isP5z(game) && len(game.DLC) > 0 {
		findings = append(findings, Finding{Code: "carries_dlc", Count: len(game.DLC)})
	}
	return findings
}

// UpdateTarget is the .p5z among others that it, a newer dump, image or package of a game, can update in its place
// with only what changed: the newest .p5z of its game older than it. None for a .p5z or a DLC, or when no .p5z of its
// game is older (versions that cannot be compared are not).
func UpdateTarget(it Item, others []Item) (Item, bool) {
	title := TitleOf(it)
	if it.IsDLC() || isP5z(it) || title == "" {
		return Item{}, false
	}
	var best *Item
	for i := range others {
		o := others[i]
		if !isP5z(o) || TitleOf(o) != title || same(o.Path, it.Path) {
			continue
		}
		if c, ok := CompareVersions(it.Version, o.Version); !ok || c <= 0 {
			continue
		}
		if best == nil {
			best = &others[i]
		} else if c, ok := CompareVersions(o.Version, best.Version); ok && c > 0 {
			best = &others[i]
		}
	}
	if best == nil {
		return Item{}, false
	}
	return *best, true
}
