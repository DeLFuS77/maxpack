// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheatsRoundTrip(t *testing.T) {
	a, path, memory := editSample(t)
	view, _ := a.SavesEditOpen(path)
	// two changes side by side and one apart: one cheat of two lines
	patches := []SavesPatch{
		{File: "files/memory.dat", Offset: 0x1aa, Bytes: b64([]byte{0x4a})},
		{File: "files/memory.dat", Offset: 0x1ab, Bytes: b64([]byte{0x01})},
		{File: "files/memory.dat", Offset: 0x2000, Bytes: b64([]byte{0xff, 0xee})},
	}
	if err := a.SavesCheatAdd(view.ID, "Money 999", patches); err != nil {
		t.Fatal(err)
	}
	if err := a.SavesCheatAdd(view.ID, "Lives", []SavesPatch{{File: "files/memory.dat", Offset: 4, Bytes: b64([]byte{9})}}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "Cheats", "PPSA08576.savepatch"))
	for _, want := range []string{";PPSA08576", ":memory.dat", "[Money 999]", "write at 0x1AA: 0x4A01", "write at 0x2000: 0xFFEE", "[Lives]", "write at 0x4: 0x09"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("the file lacks %q:\n%s", want, text)
		}
	}
	cheats, err := a.SavesCheats("PPSA08576")
	if err != nil || len(cheats) != 2 || cheats[0].Name != "Money 999" || !cheats[0].Applicable || !cheats[1].Applicable {
		t.Fatalf("cheats %+v %v", cheats, err)
	}
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := a.SavesEditOpen(saved)
	diff, _ := a.SavesEditDiff(again.ID, "files/memory.dat", path)
	want := []SavesRange{{0x1aa, 2}, {0x2000, 2}}
	if len(diff) != 2 || diff[0] != want[0] || diff[1] != want[1] {
		t.Fatalf("the new copy differs at %v", diff)
	}
	got, _ := a.SavesEditRead(again.ID, "files/memory.dat", 0x1aa, 2)
	if got != b64([]byte{0x4a, 0x01}) {
		t.Fatalf("bytes %q", got)
	}
	_ = memory
}

func TestCheatsUnsupportedStayOff(t *testing.T) {
	p, err := parseSavePatch(";PPSA08576\n:memory.dat\n[PYTHON:Max money]\nsavedata[0] = 1\n[Save Wizard]\n2000006C 0001869F\n[Odd]\nmultiply at 0x10: 2\n[Fine]\nwrite at (16): \"AB\"\n")
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, c := range p.Cheats {
		why[c.Name] = c.Why
	}
	if why["Max money"] == "" || why["Save Wizard"] == "" || why["Odd"] == "" || why["Fine"] != "" {
		t.Fatalf("unsupported: %v", why)
	}
	a, path, _ := editSample(t)
	cheatsWrite(t, filepath.Dir(path), p.String())
	if _, err := a.SavesCheatApply(path, []int{0}); err == nil {
		t.Fatal("a cheat that needs Python was applied")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 2 { // the copy and Cheats/
		t.Fatalf("%d entries: a copy was written", len(entries))
	}
}

func cheatsWrite(t *testing.T, dir, text string) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "Cheats"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheatsSearchWrite(t *testing.T) {
	a, path, _ := editSample(t)
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n[Gold]\nsearch \"GOLD\"\nwrite next 0x4: 0x0F27\n[Missing]\nsearch 0xDEADBEEFCAFE\nwrite next 0: 0x01\n")
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := a.SavesEditOpen(saved)
	got, _ := a.SavesEditRead(view.ID, "files/memory.dat", 1<<20-3+4, 2)
	if got != b64([]byte{0x0f, 0x27}) {
		t.Fatalf("bytes after GOLD: %q", got)
	}
	if _, err := a.SavesCheatApply(path, []int{1}); err == nil || !strings.Contains(err.Error(), "Missing") {
		t.Fatalf("a search not found gives %v", err)
	}
}

func TestCheatsBounds(t *testing.T) {
	a, path, memory := editSample(t)
	dir := filepath.Dir(path)
	cheatsWrite(t, dir, ";PPSA08576\n:memory.dat\n[Past the end]\nwrite at 0x"+strings.ToUpper(strings.TrimPrefix(hexOf(int64(len(memory))-1), "0x"))+": 0x0102\n:other.dat\n[Other file]\nwrite at 0x0: 0x01\n:sce_sys\\param.sfo\n[System]\nwrite at 0x0: 0x01\n")
	for i, name := range []string{"Past the end", "Other file", "System"} {
		if _, err := a.SavesCheatApply(path, []int{i}); err == nil {
			t.Errorf("%s applied", name)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("%d entries: a copy was written", len(entries))
	}
}

func hexOf(n int64) string { return "0x" + strings.ToUpper(strconvHex(n)) }

func strconvHex(n int64) string {
	const digits = "0123456789ABCDEF"
	if n == 0 {
		return "0"
	}
	s := ""
	for ; n > 0; n /= 16 {
		s = string(digits[n%16]) + s
	}
	return s
}

func TestCheatsApolloSample(t *testing.T) {
	// the shape of an Apollo file, written here: header, options, groups, flags, every kind of code
	text := ";CUSA00000\n;Some Game\n;by someone\n\n:*.DAT\n{MONEY}000186A0=99,999;000F4240=1,000,000{/MONEY}\n" +
		"[GROUP:Money]\n[DEFAULT:Max money]\n28000004 0{MONEY}\n[group:\\]\n[INFO:Read me]\n; just a note\n" +
		"[Unlock all]\nsearch \"unlock\"\nwrite next (8): 0x01\n[PYTHON:Checksum (Required)]\npos = 0\n"
	p, err := parseSavePatch(text)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, c := range p.Cheats {
		names = append(names, c.Name)
	}
	if strings.Join(names, "|") != "Max money|Read me|Unlock all|Checksum (Required)" {
		t.Fatalf("cheats %v", names)
	}
	if !p.Cheats[0].Default || p.Cheats[0].Why == "" || p.Cheats[2].Why != "" || p.Cheats[3].Why == "" {
		t.Fatalf("flags %+v", p.Cheats)
	}
	if p.Title != "CUSA00000" {
		t.Fatalf("title %q", p.Title)
	}
}

func TestCheatsSeveralWritesAndNthMatch(t *testing.T) {
	a, path, _ := editSample(t)
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n[Two writes]\nsearch \"GOLD\"\nwrite next 4: 0x01\nwrite next 6: 0x02\n[Second match]\nsearch 0x474F4C44:2\nwrite next 0: 0x03\n")
	cheats, _ := a.SavesCheats("PPSA08576")
	if len(cheats) != 2 || !cheats[0].Applicable || !cheats[1].Applicable {
		t.Fatalf("cheats %+v", cheats)
	}
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := a.SavesEditOpen(saved)
	diff, _ := a.SavesEditDiff(view.ID, "files/memory.dat", path)
	at := int64(1<<20 - 3)
	if len(diff) != 2 || diff[0].Offset != at+4 || diff[1].Offset != at+6 {
		t.Fatalf("two writes after one search: %v", diff)
	}
	// :2 is the second match; there is only one GOLD in the sample, so it is not found
	if _, err := a.SavesCheatApply(path, []int{1}); err == nil {
		t.Fatal("a second match that is not there was applied")
	}
}

func TestCheatsRequiredAndFolder(t *testing.T) {
	a, path, _ := editSample(t)
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:sce_sdmemory\\memory.dat\n[Fix (Required)]\nwrite at 0x10: 0xAA\n[Money]\nwrite at 0x20: 0xBB\n:OTHERSAVE\\memory.dat\n[Elsewhere]\nwrite at 0x30: 0xCC\n")
	saved, err := a.SavesCheatApply(path, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := a.SavesEditOpen(saved)
	diff, _ := a.SavesEditDiff(view.ID, "files/memory.dat", path)
	if len(diff) != 2 || diff[0].Offset != 0x10 || diff[1].Offset != 0x20 {
		t.Fatalf("the required cheat goes with it: %v", diff)
	}
	if _, err := a.SavesCheatApply(path, []int{2}); err == nil {
		t.Fatal("a cheat for another save folder applied")
	}
	// a required cheat that cannot be applied stops the others of its file
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n[PYTHON:Checksum (Required)]\nx = 1\n[Money]\nwrite at 0x20: 0xBB\n")
	if _, err := a.SavesCheatApply(path, []int{1}); err == nil {
		t.Fatal("applied without its required checksum")
	}
}

func TestCheatsOverflow(t *testing.T) {
	a, path, _ := editSample(t)
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n[Huge]\nwrite at 0x7FFFFFFFFFFFFFFF: 0x0102\n")
	if _, err := a.SavesCheatApply(path, []int{0}); err == nil {
		t.Fatal("a write past the end by overflow applied")
	}
}

func TestCheatsAddNames(t *testing.T) {
	a, path, _ := editSample(t)
	view, _ := a.SavesEditOpen(path)
	if err := a.SavesCheatAdd(view.ID, "Bad [name]", []SavesPatch{{File: "files/memory.dat", Offset: 0, Bytes: b64([]byte{1})}}); err == nil {
		t.Error("a name with [ ] taken")
	}
	if err := a.SavesCheatAdd(view.ID, "Fine", []SavesPatch{{File: "files/memory.dat", Offset: 0, Bytes: b64([]byte{1})}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SavesCheatAdd(view.ID, "fine", []SavesPatch{{File: "files/memory.dat", Offset: 1, Bytes: b64([]byte{1})}}); err == nil {
		t.Error("a second cheat of the same name taken")
	}
}

func TestCheatsImport(t *testing.T) {
	a, _, _ := editSample(t)
	src := filepath.Join(t.TempDir(), "mine.savepatch")
	os.WriteFile(src, []byte("\uFEFF;PPSA08576\n;A game\n\n:memory.dat\n[Imported]\nwrite at 0x1: 0x01\n"), 0o644)
	title, err := a.cheatsImport(src)
	if err != nil || title != "PPSA08576" {
		t.Fatalf("import %q %v", title, err)
	}
	if _, err := a.cheatsImport(src); err == nil {
		t.Error("the same file imported twice")
	}
	junk := filepath.Join(t.TempDir(), "PPSA08576.savepatch")
	os.WriteFile(junk, []byte{0, 1, 2, 3, 0xff}, 0o644)
	if _, err := a.cheatsImport(junk); err == nil {
		t.Error("a file with no cheats imported")
	}
	// one with no target of its own does not take the last file's target
	loose := filepath.Join(t.TempDir(), "x.savepatch")
	os.WriteFile(loose, []byte(";PPSA08576\n[Loose]\nwrite at 0x2: 0x02\n"), 0o644)
	a.cheatsImport(loose)
	cheats, _ := a.SavesCheats("PPSA08576")
	for _, c := range cheats {
		if c.Name == "Loose" && c.Applicable {
			t.Error("a cheat with no file of its own took the file before it")
		}
	}
}
