// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/md5"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A text file as the community writes them: notes, who wrote what, cheats, a template, an example after a sentence,
// marks around codes, a cheat for Save Wizard's own slots, and codes with a note after them.
const communityText = `########## RESOURCES & CODES START HERE ##########
USE THESE CODES AT YOUR OWN RISK!
Discord Server List: https://example.invalid/list

[Skiller#4741]
Max Gold: [x99999]
80010004 474F4C44 <-- the search
28000004 0001869F

Item Replacement Template
80010010 XXXXXXXX <-- X = the id
A8000000 00000010

any codes that start with the following activator:
80010004 474F4C44
are for 1.00

[Someone Else]
Max Silver
-- Start --
80010004 DEADBEEF
28000004 00000001
-- End --
Notes: needs silver

Fixed Level
28000504 0001869F

Change Level [Must Use with SW Built-in Character Slots]
28000060 00000063

Max Gold again
80010004 474f4c44
28000004 0001869f
`

func TestCommunityPatch(t *testing.T) {
	p, err := parseSavePatch(string(communityPatch([]byte(communityText), "PPSA08576", "A game [SaveWizard].txt", nil)))
	if err != nil || p.Title != "PPSA08576" {
		t.Fatalf("%v %q", err, p.Title)
	}
	var names []string
	for _, ch := range p.Cheats {
		if ch.Why != "" || ch.Target != "*" || len(ch.sw) == 0 {
			t.Fatalf("%q: %s, target %q", ch.Name, ch.Why, ch.Target)
		}
		names = append(names, ch.Name)
	}
	// (the last cheat of the text has the codes of the first: it is given once)
	want := "Max Gold - (x99999) - Skiller#4741 (community, unchecked)|Max Silver - Someone Else (community, unchecked)|" +
		"Fixed Level - Someone Else (community, unchecked)"
	if got := strings.Join(names, "|"); got != want {
		t.Fatalf("%s", got)
	}
	// a cheat the game already has, by its codes, is not given again
	have := map[string]bool{"80010004 474F4C44\n28000004 0001869F": true}
	p, _ = parseSavePatch(string(communityPatch([]byte(communityText), "PPSA08576", "f.txt", have)))
	if len(p.Cheats) != 2 || p.Cheats[0].Name != "Max Silver - Someone Else (community, unchecked)" {
		t.Fatalf("%+v", p.Cheats)
	}
	// a known wrong cheat of a game is left out
	old := communityLeftOut["PPSA08576"]
	communityLeftOut["PPSA08576"] = []string{"silver"}
	defer func() { communityLeftOut["PPSA08576"] = old }()
	if p, _ = parseSavePatch(string(communityPatch([]byte(communityText), "PPSA08576", "f.txt", nil))); len(p.Cheats) != 2 {
		t.Fatalf("%+v", p.Cheats)
	}
	if communityPatch([]byte("only words\nand no codes\n"), "PPSA08576", "f.txt", nil) != nil {
		t.Fatal("a file with no cheat gave one")
	}
}

// communityServe answers for the community's files and for Apollo's collection (with nothing in it unless given),
// for the sample copy's game.
func communityServe(t *testing.T, text string, apolloFiles map[string]string) *[]string {
	t.Helper()
	asked := apolloServe(t, apolloFiles)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, "community:"+strings.TrimPrefix(r.URL.Path, "/"))
		if text == "" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, text)
	}))
	oldURL, oldList, oldSame := communityURL, communityList, communitySame
	communityURL = server.URL
	communityList = []struct{ file, title string }{{"A game [SaveWizard].txt", "CUSA00001"}}
	communitySame = func(a, b string) bool { return a == b || (a == "PPSA08576" && b == "CUSA00001") }
	t.Cleanup(func() {
		server.Close()
		communityURL, communityList, communitySame = oldURL, oldList, oldSame
	})
	return asked
}

// When Apollo has nothing for the game, the community's codes that find their place in the copy are added, named as
// the community's and unchecked; the file is kept, and serves with no connection. Asked again, there is nothing new.
func TestCommunityFor(t *testing.T) {
	asked := communityServe(t, communityText, nil)
	a, path := packedSample(t, packedPlain())
	if !a.SavesCheatApolloHas("PPSA08576") {
		t.Fatal("no cheats to ask for")
	}
	title, err := a.SavesCheatApolloFor("PPSA08576", path)
	if err != nil || title != "PPSA08576" || !strings.Contains(strings.Join(*asked, " "), "community:A game [SaveWizard].txt") {
		t.Fatalf("%q %v, asked %v", title, err, *asked)
	}
	list, _ := a.SavesCheats("PPSA08576")
	if len(list) != 1 || list[0].Name != "Max Gold - (x99999) - Skiller#4741 (community, unchecked)" {
		t.Fatalf("%+v", list)
	}
	kept := filepath.Join(filepath.Dir(path), "Cheats", "Community", "A game [SaveWizard].txt")
	if data, _ := os.ReadFile(kept); string(data) != communityText {
		t.Fatal("the file was not kept")
	}
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	// the community's codes say nothing of the save's checksum: MaxPack found it in the copy by itself, and the
	// copy written has the changed file's
	back := savesUnpack(fileOf(t, saved, "files/checkpoint.dat"))
	if back == nil || back.plain[0x504] != 0x9f {
		t.Fatal("the cheat was not applied")
	}
	if sum := md5.Sum(back.plain[0x200:0x900]); !bytes.Equal(back.plain[0x1ec:0x1fc], sum[:]) {
		t.Fatal("the checksum was not kept right")
	}
	// again: the same cheats are not added twice, and what Apollo said is the answer
	if title, err := a.SavesCheatApolloFor("PPSA08576", path); err == nil || !strings.Contains(err.Error(), "cheat:apollo_none:") {
		t.Fatalf("%q %v", title, err)
	}
	if list, _ = a.SavesCheats("PPSA08576"); len(list) != 2 || !list[1].Required {
		t.Fatalf("%+v", list)
	}
}

// The community's codes say nothing of a save's checksum or cipher. When Apollo's file of the game says the copy is
// laid out otherwise, or needs lines MaxPack does not run, they are not offered: the save would be left wrong.
func TestCommunityNotWhenApolloSaysOtherwise(t *testing.T) {
	wrong := packedPlain()
	wrong[0x1ec] ^= 1
	blocked := "; CUSA00001\n:*.dat\n[Python:Fix custom CRC32 (Required)]\nimport loh_trails\nsavedata[8:12] = loh_trails.loh_trails_crc32(savedata, 12)\n"
	for name, c := range map[string]struct {
		plain  []byte
		apollo string
		want   string
	}{
		"another checksum":           {wrong, packedRecipe, "cheat:apollo_unfit:"},
		"lines MaxPack does not run": {packedPlain(), blocked, "cheat:apollo_unsure:"},
	} {
		asked := communityServe(t, communityText, map[string]string{"CUSA00001": c.apollo})
		a, path := packedSample(t, c.plain)
		if title, err := a.SavesCheatApolloFor("PPSA08576", path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %q %v", name, title, err)
		}
		if strings.Contains(strings.Join(*asked, " "), "community:") {
			t.Fatalf("%s: the community's file was asked for: %v", name, *asked)
		}
	}
	// Apollo's file fits: its cheats come first; asked again, the community's come beside them, with Apollo's
	// lines that keep the checksum right, and without the cheat Apollo's file already had (the same codes)
	communityServe(t, communityText, map[string]string{"CUSA00001": packedRecipe})
	a, path := packedSample(t, packedPlain())
	if _, err := a.SavesCheatApolloFor("PPSA08576", path); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.SavesCheats("PPSA08576"); len(list) != 3 {
		t.Fatalf("%+v", list)
	}
	if _, err := a.SavesCheatApolloFor("PPSA08576", path); err == nil || !strings.Contains(err.Error(), "cheat:already:") {
		t.Fatalf("the community had nothing new, yet: %v", err)
	}
}
