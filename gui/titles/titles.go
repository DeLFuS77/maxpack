// SPDX-License-Identifier: GPL-3.0-or-later

// Package titles says what game a PlayStation title id is: its name, the region it was published in and its concept
// (the number Sony gives a game, the same for all its regions). The table comes with MaxPack, in
// playstation-titles/titles.tsv: the PS5 and PS4 titles of https://github.com/andshrew/PlayStation-Titles (MIT; SOURCE
// says which commit, LICENSE is its license), cut down by gen/ to what is used here. It is what names a game the
// console no longer has installed, whose saves only say their own titles.
package titles

import (
	_ "embed"
	"sort"
	"strings"
	"sync"
)

// One line for each title, sorted by title id: <title id> TAB <concept> TAB <region> TAB <name>.
//
//go:embed playstation-titles/titles.tsv
var table string

// Title is a game of the table.
type Title struct {
	Name    string `json:"name"`
	Region  string `json:"region"`  // "US", "EU", "JP", "Asia", "KR", or "" when the table does not say
	Concept string `json:"concept"` // the same for the same game of another region; "" when the table has none
}

var (
	once  sync.Once
	lines []string
)

// Region is the region of a publisher's code as the table gives it ("EP", "UP", "JP", "HP", "KP", and the same with
// a B): its first letter says it. "" for another code (IP is Sony's own, of no region).
func Region(code string) string {
	if len(code) != 2 || (code[1] != 'P' && code[1] != 'B') {
		return ""
	}
	switch code[0] {
	case 'U':
		return "US"
	case 'E':
		return "EU"
	case 'J':
		return "JP"
	case 'H':
		return "Asia"
	case 'K':
		return "KR"
	}
	return ""
}

// Line is a title's line of the table, from a row of PlayStation-Titles (its title id as "PPSA01284_00", its concept,
// its name and its region's code); ok false for a row that is none: a title id that is not four capitals and five
// digits, or no name. A tab or a line break in a name becomes a space.
func Line(titleID, concept, name, region string) (line string, ok bool) {
	id, _, _ := strings.Cut(titleID, "_")
	name = strings.Join(strings.Fields(name), " ")
	if !validID(id) || name == "" {
		return "", false
	}
	for _, c := range concept {
		if c < '0' || c > '9' {
			concept = ""
			break
		}
	}
	return id + "\t" + concept + "\t" + Region(region) + "\t" + name, true
}

func validID(id string) bool {
	if len(id) != 9 {
		return false
	}
	for i := 0; i < 9; i++ {
		c := id[i]
		if (i < 4 && (c < 'A' || c > 'Z')) || (i >= 4 && (c < '0' || c > '9')) {
			return false
		}
	}
	return true
}

// Lookup is the game of a title id ("PPSA07642"); ok false when the table does not have it.
func Lookup(id string) (Title, bool) {
	once.Do(func() { lines = strings.Split(strings.TrimRight(strings.ReplaceAll(table, "\r\n", "\n"), "\n"), "\n") })
	if !validID(id) {
		return Title{}, false
	}
	key := id + "\t"
	i := sort.Search(len(lines), func(i int) bool { return lines[i] >= key })
	if i == len(lines) || !strings.HasPrefix(lines[i], key) {
		return Title{}, false
	}
	f := strings.SplitN(lines[i], "\t", 4)
	if len(f) != 4 {
		return Title{}, false
	}
	return Title{Name: f[3], Region: f[2], Concept: f[1]}, true
}

var (
	conceptOnce sync.Once
	byConcept   map[string][]string
)

// Siblings are the other title ids of the same game as id (the same concept): its other regions and versions. The
// ones of the same console first, each group in the table's order; none for a title the table has not, or with no
// concept.
func Siblings(id string) []string {
	t, ok := Lookup(id)
	if !ok || t.Concept == "" {
		return nil
	}
	conceptOnce.Do(func() {
		byConcept = map[string][]string{}
		for _, line := range lines {
			f := strings.SplitN(line, "	", 3)
			if len(f) == 3 && f[1] != "" {
				byConcept[f[1]] = append(byConcept[f[1]], f[0])
			}
		}
	})
	var same, other []string
	for _, sib := range byConcept[t.Concept] {
		switch {
		case sib == id:
		case sib[:4] == id[:4]:
			same = append(same, sib)
		default:
			other = append(other, sib)
		}
	}
	return append(same, other...)
}

// Count is how many titles the table has.
func Count() int {
	Lookup("")
	return len(lines)
}
