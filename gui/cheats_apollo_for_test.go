// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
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

// A PS4 game is asked for as before, with no copy looked at.
func TestCheatsApolloForPS4(t *testing.T) {
	asked := apolloServe(t, map[string]string{"CUSA00001": packedRecipe})
	a, path := packedSample(t, packedPlain())
	if title, err := a.SavesCheatApolloFor("CUSA00001", path); err != nil || title != "CUSA11260" || strings.Join(*asked, " ") != "CUSA00001" {
		t.Fatalf("%q %v %v", title, err, *asked)
	}
}
