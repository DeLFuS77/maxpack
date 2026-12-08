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
	saved, err := a.SavesCheatApply(path, []string{"Money 999"})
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
		why[c.Name] = c.Unsupported
	}
	if why["Max money"] == "" || why["Save Wizard"] == "" || why["Odd"] == "" || why["Fine"] != "" {
		t.Fatalf("unsupported: %v", why)
	}
	a, path, _ := editSample(t)
	cheatsWrite(t, filepath.Dir(path), p.String())
	if _, err := a.SavesCheatApply(path, []string{"Max money"}); err == nil {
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
	saved, err := a.SavesCheatApply(path, []string{"Gold"})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := a.SavesEditOpen(saved)
	got, _ := a.SavesEditRead(view.ID, "files/memory.dat", 1<<20-3+4, 2)
	if got != b64([]byte{0x0f, 0x27}) {
		t.Fatalf("bytes after GOLD: %q", got)
	}
	if _, err := a.SavesCheatApply(path, []string{"Missing"}); err == nil || !strings.Contains(err.Error(), "Missing") {
		t.Fatalf("a search not found gives %v", err)
	}
}

func TestCheatsBounds(t *testing.T) {
	a, path, memory := editSample(t)
	dir := filepath.Dir(path)
	cheatsWrite(t, dir, ";PPSA08576\n:memory.dat\n[Past the end]\nwrite at 0x"+strings.ToUpper(strings.TrimPrefix(hexOf(int64(len(memory))-1), "0x"))+": 0x0102\n:other.dat\n[Other file]\nwrite at 0x0: 0x01\n:sce_sys\\param.sfo\n[System]\nwrite at 0x0: 0x01\n")
	for _, name := range []string{"Past the end", "Other file", "System"} {
		if _, err := a.SavesCheatApply(path, []string{name}); err == nil {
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
	if !p.Cheats[0].Default || p.Cheats[0].Unsupported == "" || p.Cheats[2].Unsupported != "" || p.Cheats[3].Unsupported == "" {
		t.Fatalf("flags %+v", p.Cheats)
	}
	if p.Title != "CUSA00000" {
		t.Fatalf("title %q", p.Title)
	}
}
