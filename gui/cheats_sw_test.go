// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// swSample is the editor's sample with these cheats for memory.dat.
func swSample(t *testing.T, cheats string) (*App, string, []byte) {
	t.Helper()
	a, path, memory := editSample(t)
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n"+cheats)
	return a, path, memory
}

// swWant is bytes a cheat must leave at an offset, in hexadecimal.
type swWant struct {
	at    int64
	bytes string
}

// swCheck applies the cheats chosen and checks the new copy: the bytes wanted there, and no change outside them.
func swCheck(t *testing.T, a *App, path string, chosen []int, want ...swWant) {
	t.Helper()
	saved, err := a.SavesCheatApply(path, chosen)
	if err != nil {
		t.Fatal(err)
	}
	view, err := a.SavesEditOpen(saved)
	if err != nil {
		t.Fatal(err)
	}
	defer a.SavesEditClose(view.ID)
	for _, w := range want {
		n := int64(len(w.bytes) / 2)
		got, _ := a.SavesEditRead(view.ID, "files/memory.dat", w.at, n)
		raw, _ := base64.StdEncoding.DecodeString(got)
		if strings.ToUpper(hex.EncodeToString(raw)) != w.bytes {
			t.Errorf("at 0x%X: %X, want %s", w.at, raw, w.bytes)
		}
	}
	diff, _ := a.SavesEditDiff(view.ID, "files/memory.dat", path)
	for _, d := range diff {
		for at := d.Offset; at < d.Offset+d.Length; at++ {
			inside := false
			for _, w := range want {
				inside = inside || (at >= w.at && at < w.at+int64(len(w.bytes)/2))
			}
			if !inside {
				t.Errorf("a change outside the bytes wanted at 0x%X", at)
			}
		}
	}
}

// swFails applies the cheats chosen and wants an error that says code, and no new copy.
func swFails(t *testing.T, a *App, path string, chosen []int, code string) {
	t.Helper()
	before, _ := os.ReadDir(filepath.Dir(path))
	_, err := a.SavesCheatApply(path, chosen)
	if err == nil || !strings.Contains(err.Error(), code) {
		t.Errorf("cheats %v: %v, want %q", chosen, err, code)
	}
	if after, _ := os.ReadDir(filepath.Dir(path)); len(after) != len(before) {
		t.Errorf("cheats %v: a copy was written", chosen)
	}
}

func TestSaveWizardTypes(t *testing.T) {
	// the sample's byte at i is byte(i*7)
	a, path, memory := swSample(t, ""+
		"[Write 8]\n00000010 000000AB\n"+ // 0
		"[Write 16]\n10000020 0000BEEF\n"+ // 1
		"[BE:Write 16 BE]\n10000020 0000BEEF\n"+ // 2
		"[Write 32]\n20000030 11223344\n"+ // 3
		"[BE:Write 32 BE]\n20000030 11223344\n"+ // 4
		"[LE:Write 32 LE]\n20000030 11223344\n"+ // 5
		"[Add 1]\n30000040 00000005\n"+ // 6
		"[Subtract 2]\n35000050 00000001\n"+ // 7
		"[BE:Add 4 wraps]\n32000060 60000000\n"+ // 8
		"[Add 8 carries]\n33000049 00000001\n"+ // 9
		"[Multi-write]\n41000100 00000100\n4004000C 00000002\n"+ // 10
		"[Copy]\n50000200 00000004\n50000300 00000000\n"+ // 11
		"[Copy sees the write before it]\n20000200 DEADBEEF\n50000200 00000004\n50000300 00000000\n"+ // 12
		"[Bulk]\nA0000400 0000000A\n11223344 55667788\n99AA0000 00000000\n"+ // 13
		"[Search and write]\n80010004 474F4C44\n28000004 0000270F\n"+ // 14
		"[Long search]\n80010006 474F4C44\n070E0000 00000000\n08000000 000000AA\n") // 15
	cheats, _ := a.SavesCheats("PPSA08576")
	for _, c := range cheats {
		if !c.Applicable {
			t.Fatalf("%s is off: %s %s", c.Name, c.Why, c.Detail)
		}
	}
	gold := int64(1<<20 - 3)
	cases := []struct {
		name string
		want []swWant
	}{
		{"Write 8", []swWant{{0x10, "AB"}}},
		{"Write 16", []swWant{{0x20, "EFBE"}}},
		{"Write 16 BE", []swWant{{0x20, "BEEF"}}},
		{"Write 32", []swWant{{0x30, "44332211"}}},
		{"Write 32 BE", []swWant{{0x30, "11223344"}}},
		{"Write 32 LE", []swWant{{0x30, "44332211"}}},
		{"Add 1", []swWant{{0x40, "C5"}}},             // 0xC0 + 5
		{"Subtract 2", []swWant{{0x50, "2F37"}}},      // 0x3730 - 1, little-endian
		{"Add 4 wraps", []swWant{{0x60, "00A7AEB5"}}}, // 0xA0A7AEB5 + 0x60000000
		{"Add 8 carries", []swWant{{0x49, "0007"}}},   // 0x...06FF + 1
		{"Multi-write", []swWant{{0x100, "0001"}, {0x10C, "0201"}, {0x118, "0401"}, {0x124, "0601"}}},
		{"Copy", []swWant{{0x300, strings.ToUpper(hex.EncodeToString(memory[0x200:0x204]))}}},
		{"Copy sees the write before it", []swWant{{0x200, "EFBEADDE"}, {0x300, "EFBEADDE"}}},
		{"Bulk", []swWant{{0x400, "112233445566778899AA"}}},
		{"Search and write", []swWant{{gold + 4, "0F270000"}}},
		{"Long search", []swWant{{gold, "AA"}}},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			swCheck(t, a, path, []int{i}, c.want...)
		})
	}
}

func TestSaveWizardPointer(t *testing.T) {
	gold := int64(1<<20 - 3)
	a, path, _ := swSample(t, ""+
		"[Relative to the match]\n80010004 474F4C44\n28000002 01020304\n08000006 000000FF\n"+ // 0
		"[Set]\n95000000 00000500\n08000002 000000AA\n"+ // 1
		"[Add and subtract]\n95000000 00000500\n92000000 00000010\n93000000 00000004\n08000000 000000BB\n"+ // 2
		"[From the end]\n94000000 00000010\n08000000 000000CC\n"+ // 3
		"[Read LE]\n20000600 00000700\n91000000 00000600\n08000001 000000DD\n"+ // 4
		"[Read BE]\n20000600 00000700\n90000000 00000600\n08000000 000000EE\n"+ // 5
		"[Writes 0x700 at 0x610]\n20000610 00000700\n"+ // 6
		"[Reads what the cheat before wrote]\n91000000 00000610\n08000000 00000011\n"+ // 7
		"[Search from the pointer]\n95000000 00000010\n88010004 474F4C44\n08000000 00000022\n"+ // 8
		"[Each cheat starts at 0]\n08000020 00000033\n") // 9
	swCheck(t, a, path, []int{0}, swWant{gold + 2, "04030201"}, swWant{gold + 6, "FF"})
	swCheck(t, a, path, []int{1}, swWant{0x502, "AA"})
	swCheck(t, a, path, []int{2}, swWant{0x50C, "BB"})
	swCheck(t, a, path, []int{3}, swWant{3<<20 - 0x10, "CC"})
	swCheck(t, a, path, []int{4}, swWant{0x600, "00070000"}, swWant{0x701, "DD"})
	swCheck(t, a, path, []int{5}, swWant{0x600, "00070000"}, swWant{0x70000, "EE"})
	swCheck(t, a, path, []int{6, 7}, swWant{0x610, "00070000"}, swWant{0x700, "11"})
	swCheck(t, a, path, []int{8}, swWant{gold, "22"})
	swCheck(t, a, path, []int{1, 9}, swWant{0x502, "AA"}, swWant{0x20, "33"})
}

func TestSaveWizardSearchMissing(t *testing.T) {
	a, path, _ := swSample(t, ""+
		"[Missing]\n80010004 DEADBEEF\n28000000 00000001\n"+ // 0
		"[Second match]\n80020004 474F4C44\n28000000 00000001\n"+ // 1
		"[Past the pointer]\n95000000 00100000\n88010004 474F4C44\n28000000 00000001\n"+ // 2
		"[Fine]\n00000010 00000001\n") // 3
	for _, i := range []int{0, 1, 2} {
		swFails(t, a, path, []int{i}, "not_found")
	}
	// with a cheat that applies: still nothing written
	swFails(t, a, path, []int{3, 0}, "not_found")
}

func TestSaveWizardUnsupported(t *testing.T) {
	a, path, _ := swSample(t, ""+
		"[Pointer mega code]\n60000000 00000001\n"+
		"[Conditional]\n70000010 00000064\n"+
		"[Skip]\nD0000010 01000001\n00000010 00000001\n"+
		"[Option]\n20000010 0{MONEY}\n"+
		"[Mixed]\n00000010 00000001\nwrite at 0x20: 0x01\n"+
		"[Mixed the other way]\nwrite at 0x20: 0x01\n00000010 00000001\n"+
		"[Incremental]\n44000010 00000001\n40020001 00000001\n"+
		"[End pointer]\n9D000000 00000010\n"+
		"[Bulk short]\nA0000010 00000010\n11223344 55667788\n"+
		"[Copy alone]\n50000010 00000004\n"+
		"[Write sub-type]\n24000010 00000001\n")
	want := map[string][2]string{
		"Pointer mega code":   {"savewizard", "6"},
		"Conditional":         {"savewizard", "7"},
		"Skip":                {"savewizard", "D"},
		"Option":              {"savewizard", "2"},
		"Mixed":               {"mixed", ""},
		"Mixed the other way": {"mixed", ""},
		"Incremental":         {"savewizard", "4"},
		"End pointer":         {"savewizard", "9"},
		"Bulk short":          {"savewizard", "A"},
		"Copy alone":          {"savewizard", "5"},
		"Write sub-type":      {"savewizard", "2"},
	}
	cheats, _ := a.SavesCheats("PPSA08576")
	if len(cheats) != len(want) {
		t.Fatalf("cheats %+v", cheats)
	}
	for _, c := range cheats {
		w := want[c.Name]
		if c.Applicable || c.Why != w[0] || c.Detail != w[1] {
			t.Errorf("%s: applicable %v, why %q %q, want %q %q", c.Name, c.Applicable, c.Why, c.Detail, w[0], w[1])
		}
		swFails(t, a, path, []int{c.Index}, "off")
	}
}

func TestSaveWizardBounds(t *testing.T) {
	a, path, _ := swSample(t, ""+
		"[Write at the end]\n00300000 00000001\n"+ // 0
		"[Write across the end]\n202FFFFE 11223344\n"+ // 1
		"[Read past the end]\n90000000 00300000\n"+ // 2
		"[Pointer below 0]\n93000000 00000001\n08000000 00000001\n"+ // 3
		"[Copy to the end]\n50000000 00000010\n502FFFF8 00000000\n"+ // 4
		"[Copy from past the end]\n502FFFF8 00000010\n50000000 00000000\n"+ // 5
		"[Bulk across the end]\nA02FFFFC 00000008\n11223344 55667788\n"+ // 6
		"[Multi-write past the end]\n402FFFF0 00000001\n40020100 00000000\n"+ // 7
		"[Add past the end]\n332FFFFC 00000001\n"+ // 8
		"[Pointer far]\n95000000 FFFFFFFF\n28FFFFFF 00000001\n"+ // 9
		"[Fine]\n00000010 00000001\n") // 10
	for i := 0; i <= 9; i++ {
		swFails(t, a, path, []int{i}, "outside")
	}
	swFails(t, a, path, []int{10, 7}, "outside")
}
