// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The order a console installs several .pkg in: each game first, then its updates (the oldest first), then its
// additional content (DLC). The engine says what each package is (`maxpack pkginfo`, from its headers only);
// this file puts them in order and says, in a word the page turns into one line, which cannot go and why.

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
)

// PkgStep is one package of the queue, in the place it goes.
type PkgStep struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`  // "game", "update" or "dlc"
	Title string `json:"title"` // PPSA01234, "" when its title is not known
	// Note is "" or why the package goes with a warning: "no_game" (no game of its title in the queue: it may be
	// on the console already) or "no_title" (nothing says which game it is of).
	Note string `json:"note"`
}

// PkgProblem is a package that cannot go, with a word for why: "unreadable" (Detail has the engine's words),
// "duplicate_game" (another game of that title is in the queue already) or "same_file" (given twice).
type PkgProblem struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	Detail string `json:"detail"`
}

// PkgPlan is the queue in its order.
type PkgPlan struct {
	Steps    []PkgStep    `json:"steps"`
	Problems []PkgProblem `json:"problems"`
	Games    int          `json:"games"`
	Updates  int          `json:"updates"`
	DLC      int          `json:"dlc"`
}

var (
	titleInName   = regexp.MustCompile(`PPSA\d{5}`)
	digitsInName  = regexp.MustCompile(`\d+`)
)

// updateRank orders the updates of a game: by the version its file name says ("-A0105-V0100" is app version 1.05:
// the digits after the A, else those after the V), and then by name with its numbers as numbers, so "patch2" is before
// "patch10".
func updateRank(name string) (version int, text string) {
	text = strings.ToLower(name)
	if m := regexp.MustCompile(`(?i)-A(\d{4})-`).FindStringSubmatch(name); m != nil {
		version = atoi(m[1])
	} else if m := regexp.MustCompile(`(?i)-V(\d{4})\b`).FindStringSubmatch(name); m != nil {
		version = atoi(m[1])
	}
	text = digitsInName.ReplaceAllStringFunc(text, func(d string) string {
		for len(d) < 12 {
			d = "0" + d
		}
		return d
	})
	return version, text
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// titleOf is the title of a package: the engine's, else the one its file name says ("" if neither does).
func titleOf(info core.PackageInfo) string {
	if info.TitleID != "" {
		return info.TitleID
	}
	return titleInName.FindString(filepath.Base(info.Path))
}

// OrderPackages puts what the engine said of the packages in the order they are installed in: the games in the
// order they were given, and under each its updates and then its DLC. Updates and DLC with no game in the queue go
// after the games (updates) and last (DLC), with a note: the game may be on the console already. A package that
// cannot be read, a second game of one title, and one given twice are left out, and told in Problems.
func OrderPackages(infos []core.PackageInfo) PkgPlan {
	plan := PkgPlan{Steps: []PkgStep{}, Problems: []PkgProblem{}}
	seen := map[string]bool{}
	gameOf := map[string]*PkgStep{}
	var titles []string // the titles that have a game, in the order the games came
	updates, dlcs := map[string][]PkgStep{}, map[string][]PkgStep{}
	var orphanUpdates, orphanDLC []PkgStep
	for _, info := range infos {
		name := filepath.Base(info.Path)
		key := strings.ToLower(filepath.Clean(info.Path))
		if seen[key] {
			plan.Problems = append(plan.Problems, PkgProblem{Path: info.Path, Name: name, Reason: "same_file"})
			continue
		}
		seen[key] = true
		if info.Error != "" {
			plan.Problems = append(plan.Problems, PkgProblem{Path: info.Path, Name: name, Reason: "unreadable", Detail: info.Error})
			continue
		}
		title := titleOf(info)
		step := PkgStep{Path: info.Path, Name: name, Kind: info.Kind, Title: title}
		switch info.Kind {
		case "game":
			if g := gameOf[title]; g != nil && title != "" {
				plan.Problems = append(plan.Problems, PkgProblem{Path: info.Path, Name: name, Title: title, Reason: "duplicate_game"})
				continue
			}
			s := step
			gameOf[title] = &s
			titles = append(titles, title)
			plan.Games++
		case "update":
			plan.Updates++
			if title == "" {
				step.Note = "no_title"
				orphanUpdates = append(orphanUpdates, step)
			} else {
				updates[title] = append(updates[title], step)
			}
		default:
			plan.DLC++
			if title == "" {
				step.Note = "no_title"
				orphanDLC = append(orphanDLC, step)
			} else {
				dlcs[title] = append(dlcs[title], step)
			}
		}
	}
	byVersion := func(list []PkgStep) {
		sort.SliceStable(list, func(i, j int) bool {
			vi, ti := updateRank(list[i].Name)
			vj, tj := updateRank(list[j].Name)
			if vi != vj {
				return vi < vj
			}
			return ti < tj
		})
	}
	for _, title := range titles {
		plan.Steps = append(plan.Steps, *gameOf[title])
		byVersion(updates[title])
		plan.Steps = append(plan.Steps, updates[title]...)
		byVersion(dlcs[title])
		plan.Steps = append(plan.Steps, dlcs[title]...)
		delete(updates, title)
		delete(dlcs, title)
	}
	// of a game that is not in the queue: its updates and DLC, by title, in the order the titles came
	rest := func(m map[string][]PkgStep, first []PkgStep) []PkgStep {
		var names []string
		for title := range m {
			names = append(names, title)
		}
		sort.Strings(names)
		out := []PkgStep{}
		for _, title := range names {
			byVersion(m[title])
			for _, s := range m[title] {
				s.Note = "no_game"
				out = append(out, s)
			}
		}
		return append(out, first...)
	}
	plan.Steps = append(plan.Steps, rest(updates, orphanUpdates)...)
	plan.Steps = append(plan.Steps, rest(dlcs, orphanDLC)...)
	return plan
}
