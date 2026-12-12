// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/md5"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// apolloServe answers for Apollo's collection with the files given (by PS4 title id) and tells what was asked for.
func apolloServe(t *testing.T, files map[string]string) *[]string {
	t.Helper()
	asked := &[]string{}
	apolloForget()
	t.Cleanup(apolloForget)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/PS4/"), ".savepatch")
		*asked = append(*asked, id)
		text, ok := files[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, text)
	}))
	oldURL, oldSiblings := apolloPatchesURL, apolloSiblings
	apolloPatchesURL = server.URL
	// the sample copy's game, with two PS4 versions and another region of its own
	apolloSiblings = func(id string) []string {
		if id == "PPSA08576" {
			return []string{"PPSA08577", "CUSA00001", "CUSA00002"}
		}
		return nil
	}
	t.Cleanup(func() {
		server.Close()
		apolloPatchesURL, apolloSiblings = oldURL, oldSiblings
	})
	return asked
}

// a file with no checksum lines: a cheat that writes at a fixed place, one that searches bytes the sample save has,
// and one that searches bytes it has not
const (
	apolloNoSum  = "; CUSA00002\n:*.dat\n[Fixed]\n28000504 0001869F\n"
	apolloSearch = "; CUSA00002\n; a note\n:*.dat\n[Fixed]\n28000504 0001869F\n[Gold]\n80010004 474F4C44\n28000004 0001869F\n" +
		"[Gone]\n80010004 DEADBEEF\n28000004 00000001\n[Gold again]\nsearch \"GOLD\"\nwrite next 0x4: 0x0F27\n"
)

// With nothing to check by, the cheats that find their own place in the copy are taken, named as unchecked; the
// ones that write at a fixed place, or whose search finds nothing, are not.
func TestCheatsApolloForFound(t *testing.T) {
	apolloServe(t, map[string]string{"CUSA00001": apolloSearch})
	a, path := packedSample(t, packedPlain())
	title, err := a.SavesCheatApolloFor("PPSA08576", path)
	if err != nil || title != "PPSA08576" {
		t.Fatalf("%q %v", title, err)
	}
	list, _ := a.SavesCheats("PPSA08576")
	if len(list) != 2 || list[0].Name != "Gold (PS4, unchecked)" || list[1].Name != "Gold again (PS4, unchecked)" {
		t.Fatalf("%+v", list)
	}
	text, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "Cheats", "PPSA08576.savepatch"))
	if strings.Contains(string(text), "DEADBEEF") || strings.Contains(string(text), "28000504") || !strings.Contains(string(text), "; a note") {
		t.Fatalf("%s", text)
	}
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	if back := savesUnpack(fileOf(t, saved, "files/checkpoint.dat")); back == nil || back.plain[0x504] != 0x9f {
		t.Fatal("the cheat was not applied")
	}
	// a file that fits is taken before one that only has cheats that find their place
	apolloServe(t, map[string]string{"CUSA00001": apolloSearch, "CUSA00002": packedRecipe})
	a, path = packedSample(t, packedPlain())
	if _, err := a.SavesCheatApolloFor("PPSA08576", path); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.SavesCheats("PPSA08576"); len(list) != 3 || list[0].Name != "Gold (PS4, not confirmed)" {
		t.Fatalf("%+v", list)
	}
}

// For a PS5 game MaxPack asks Apollo's collection for the game's PS4 versions, and takes the file whose lines compute
// the checksum the copy came with: its cheats come named as of PS4 and not confirmed.
func TestCheatsApolloForFits(t *testing.T) {
	asked := apolloServe(t, map[string]string{"CUSA00002": packedRecipe})
	a, path := packedSample(t, packedPlain())
	if !a.SavesCheatApolloHas("PPSA08576") || a.SavesCheatApolloHas("PPSA00001") {
		t.Fatal("which games Apollo may have something for")
	}
	title, err := a.SavesCheatApolloFor("PPSA08576", path)
	if err != nil || title != "PPSA08576" || strings.Join(*asked, " ") != "CUSA00001 CUSA00002" {
		t.Fatalf("%q %v, asked %v", title, err, *asked)
	}
	list, _ := a.SavesCheats("PPSA08576")
	if len(list) != 3 || list[0].Name != "Gold (PS4, not confirmed)" || !list[2].Required {
		t.Fatalf("%+v", list)
	}
	if _, err := a.SavesCheatApply(path, []int{0}); err != nil {
		t.Fatal(err)
	}
}

// A file whose lines compute another checksum is for a save laid out otherwise, and one with no such lines cannot
// be checked: neither is added, and the error says which.
func TestCheatsApolloForDoesNotFit(t *testing.T) {
	cheats := func(path string) string {
		return filepath.Join(filepath.Dir(path), "Cheats", "PPSA08576.savepatch")
	}
	wrong := packedPlain()
	wrong[0x1ec] ^= 1
	for name, c := range map[string]struct {
		plain []byte
		files map[string]string
		want  string
	}{
		"another checksum":      {wrong, map[string]string{"CUSA00001": packedRecipe}, "cheat:apollo_unfit:"},
		"another file's name":   {packedPlain(), map[string]string{"CUSA00001": strings.ReplaceAll(packedRecipe, ":*.dat", ":other.bin")}, "cheat:apollo_unfit:"},
		"no checksum lines":     {packedPlain(), map[string]string{"CUSA00002": apolloNoSum}, "cheat:apollo_unsure:"},
		"one unfit, one unsure": {wrong, map[string]string{"CUSA00001": packedRecipe, "CUSA00002": apolloNoSum}, "cheat:apollo_unsure:"},
		"nothing in Apollo":     {packedPlain(), nil, "cheat:apollo_none:"},
	} {
		apolloServe(t, c.files)
		a, path := packedSample(t, c.plain)
		if title, err := a.SavesCheatApolloFor("PPSA08576", path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %q %v", name, title, err)
		}
		if _, err := os.Stat(cheats(path)); err == nil {
			t.Fatalf("%s: a cheats file was written", name)
		}
	}
}

// The copy must be of the game the cheats are asked for: one of another game adds nothing, and asks for nothing.
func TestCheatsApolloForAnotherGamesCopy(t *testing.T) {
	asked := apolloServe(t, map[string]string{"CUSA00001": packedRecipe})
	a, path := packedSample(t, packedPlain())
	if title, err := a.SavesCheatApolloFor("CUSA00001", path); err == nil || !strings.Contains(err.Error(), "cheat:no_title:") || len(*asked) != 0 {
		t.Fatalf("%q %v %v", title, err, *asked)
	}
}

// Every file of the save the cheats name must have lines that check it: lines that fit one file do not make the
// cheats for another, which nothing checks, taken as they come. Of those only the ones that find their place are.
func TestCheatsApolloForEveryFileChecked(t *testing.T) {
	a := []byte("0123456789abcdef0123456789abcdef")
	sum := md5.Sum(a[0x10:])
	a = append(sum[:], a[0x10:]...)
	b := make([]byte, 64)
	copy(b[0x20:], "GOLD")
	recipe := "; CUSA00001\n:a.dat\n[Sum (Required)]\nset range:0x10,0x1F\nset [h]:md5\nwrite at 0x0:[h]\n" +
		":b.dat\n[Fixed]\nwrite at 0x30: 0xFF\n[Gold]\nsearch \"GOLD\"\nwrite next 0x4: 0x0F27\n"
	apolloServe(t, map[string]string{"CUSA00001": recipe})
	dir := t.TempDir()
	files := map[string][]byte{"files/a.dat": a, "files/b.dat": b, "files/sce_sys/param.sfo": make([]byte, 64)}
	path := editFixtureDir(t, dir, "PPSA08576_SAVE_11dcf0c6_20120116-210804_o.mpsave", "decrypted", "SAVE", files, []string{"files/a.dat", "files/b.dat", "files/sce_sys/param.sfo"})
	app := &App{}
	app.savesFolder = func() string { return dir }
	c, _ := savesOpenCopy(path)
	p, _ := parseSavePatch(recipe)
	if got := app.apolloVerdict(c, &p); got != apolloUnsure {
		t.Fatalf("verdict %q", got)
	}
	if _, err := app.SavesCheatApolloFor("PPSA08576", path); err != nil {
		t.Fatal(err)
	}
	list, _ := app.SavesCheats("PPSA08576")
	if len(list) != 2 || !list[0].Required || list[1].Name != "Gold (PS4, unchecked)" {
		t.Fatalf("%+v", list)
	}
	// with the cheats of the checked file alone, it fits
	only, _ := parseSavePatch(strings.SplitN(recipe, ":b.dat", 2)[0] + "[Money]\nwrite at 0x18: 0xFF\n")
	if got := app.apolloVerdict(c, &only); got != apolloFits {
		t.Fatalf("verdict of the checked file alone %q", got)
	}
}

// A PS4 game with no file under its own id takes the file of another region of the game when it fits the copy, its
// cheats named as of another region; its own file, when there is one, is taken whole as before.
func TestCheatsApolloOtherRegion(t *testing.T) {
	asked := apolloServe(t, map[string]string{"CUSA00002": packedRecipe})
	apolloSiblings = func(id string) []string {
		if id == "CUSA00009" {
			return []string{"CUSA00001", "CUSA00002", "PPSA08577"}
		}
		return nil
	}
	a, path := packedSample(t, packedPlain())
	c, _ := savesOpenCopy(path)
	if got := apolloRegions("CUSA00009"); strings.Join(got, " ") != "CUSA00001 CUSA00002" || apolloCandidates("CUSA00009") != nil {
		t.Fatalf("%v", got)
	}
	title, other, err := a.apolloFor(c, "CUSA00009")
	if err != nil || other || title != "CUSA00009" || strings.Join(*asked, " ") != "CUSA00009 CUSA00001 CUSA00002" {
		t.Fatalf("%q %v %v, asked %v", title, other, err, *asked)
	}
	list, _ := a.SavesCheats("CUSA00009")
	if len(list) != 3 || list[0].Name != "Gold (another region, not confirmed)" || !list[2].Required {
		t.Fatalf("%+v", list)
	}
	// its own file: whole, with no copy looked at
	*asked = nil
	if title, _, err := a.apolloFor(c, "CUSA00002"); err != nil || title != "CUSA11260" || strings.Join(*asked, " ") != "CUSA00002" {
		t.Fatalf("%q %v, asked %v", title, err, *asked)
	}
	// no file under any of its ids
	apolloSiblings = func(id string) []string { return []string{"CUSA00001"} }
	if _, _, err := a.apolloFor(c, "CUSA00007"); err == nil || !strings.Contains(err.Error(), "cheat:apollo_none:") {
		t.Fatalf("%v", err)
	}
}
