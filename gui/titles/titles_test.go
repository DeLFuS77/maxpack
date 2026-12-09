// SPDX-License-Identifier: GPL-3.0-or-later

package titles

import (
	"sort"
	"strings"
	"testing"
)

// TestRegion: the first letter of the publisher's code says the region; Sony's own code and anything else say none.
func TestRegion(t *testing.T) {
	for code, want := range map[string]string{"UP": "US", "EP": "EU", "JP": "JP", "HP": "Asia", "KP": "KR", "UB": "US", "EB": "EU", "HB": "Asia",
		"IP": "", "": "", "U": "", "UPX": "", "UX": "", "up": ""} {
		if got := Region(code); got != want {
			t.Errorf("Region(%q) = %q, want %q", code, got, want)
		}
	}
}

// TestLine: a row of PlayStation-Titles becomes a line of the table, or none.
func TestLine(t *testing.T) {
	if got, ok := Line("PPSA01285_00", "10000176", "Returnal", "EP"); !ok || got != "PPSA01285\t10000176\tEU\tReturnal" {
		t.Errorf("a row gave %q, %v", got, ok)
	}
	// a name never breaks the table; a concept that is no number is left out
	if got, ok := Line("CUSA00001_00", "x1", " A\tgame\nof  two lines ", ""); !ok || got != "CUSA00001\t\t\tA game of two lines" {
		t.Errorf("a row with tabs gave %q, %v", got, ok)
	}
	for _, bad := range [][2]string{{"PPSA0128_00", "A"}, {"ppsa01285_00", "A"}, {"PPSA01285_00", "  "}, {"", "A"}, {"PPSA012850", "A"}} {
		if got, ok := Line(bad[0], "1", bad[1], "EP"); ok {
			t.Errorf("Line(%q, %q) gave %q", bad[0], bad[1], got)
		}
	}
}

// TestTable: the table that comes with MaxPack is sorted with each title once, every line is whole, and it knows the
// same game of two regions by one concept.
func TestTable(t *testing.T) {
	if Count() < 50000 {
		t.Fatalf("the table has %d titles", Count())
	}
	if !sort.StringsAreSorted(lines) {
		t.Fatal("the table is not sorted")
	}
	for i, line := range lines {
		f := strings.Split(line, "\t")
		if len(f) != 4 || !validID(f[0]) || f[3] == "" || (i > 0 && strings.HasPrefix(lines[i-1], f[0]+"\t")) {
			t.Fatalf("line %d is %q", i+1, line)
		}
	}
	eu, ok1 := Lookup("PPSA01285")
	us, ok2 := Lookup("PPSA01284")
	if !ok1 || !ok2 || eu.Name != "Returnal" || eu.Region != "EU" || us.Region != "US" || eu.Concept == "" || eu.Concept != us.Concept {
		t.Fatalf("Returnal: %+v %v, %+v %v", eu, ok1, us, ok2)
	}
	// the other title ids of the same game: the same console's first, never itself
	sib := Siblings("PPSA01285")
	if len(sib) < 3 || sib[0] != "PPSA01284" || strings.Contains(strings.Join(sib, " "), "PPSA01285") {
		t.Fatalf("the siblings of Returnal: %v", sib)
	}
	if got := Siblings("PPSA00000"); len(got) != 0 {
		t.Fatalf("the siblings of no title: %v", got)
	}
	if ps4, ok := Lookup("CUSA11260"); !ok || ps4.Name == "" {
		t.Fatalf("a PS4 title: %+v %v", ps4, ok)
	}
	for _, id := range []string{"PPSA00000", "", "PPSA0128", "PPSA01285\t", "ZZZZ99999"} {
		if got, ok := Lookup(id); ok {
			t.Errorf("Lookup(%q) gave %+v", id, got)
		}
	}
}
