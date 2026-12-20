// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/apollo"
)

// apolloCollection stands for Apollo's collection: its listing (GitHub's tree) and its files, both made from files,
// and what was asked of it.
type apolloCollection struct {
	files  map[string]string
	asked  []string
	listed int
}

func apolloCollectionServe(t *testing.T, files map[string]string) (*apolloCollection, *httptest.Server) {
	t.Helper()
	c := &apolloCollection{files: files}
	apolloForget()
	t.Cleanup(apolloForget)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tree" {
			c.listed++
			var tree []map[string]string
			for id, text := range c.files {
				tree = append(tree, map[string]string{"path": "PS4/" + id + ".savepatch", "type": "blob", "sha": apollo.Blob([]byte(text))})
			}
			tree = append(tree, map[string]string{"path": "PS3/BLES00001.savepatch", "type": "blob", "sha": strings.Repeat("0", 40)},
				map[string]string{"path": "PS4", "type": "tree", "sha": strings.Repeat("1", 40)})
			json.NewEncoder(w).Encode(map[string]any{"truncated": false, "tree": tree})
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/PS4/"), ".savepatch")
		c.asked = append(c.asked, id)
		text, ok := c.files[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, text)
	}))
	oldURL, oldIndex := apolloPatchesURL, apolloIndexURL
	apolloPatchesURL, apolloIndexURL = server.URL, server.URL+"/tree"
	t.Cleanup(func() {
		server.Close()
		apolloPatchesURL, apolloIndexURL = oldURL, oldIndex
	})
	return c, server
}

func apolloApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	a := &App{}
	a.savesFolder = func() string { return dir }
	return a, dir
}

// A file that comes with MaxPack is not fetched while the collection lists that very file; one the collection has
// changed, or that MaxPack has not, is fetched once and kept; one the collection does not list is none.
func TestCheatsApolloKept(t *testing.T) {
	with, _, _ := apollo.File("CUSA11260")
	changed := string(with) + "\n[New]\nwrite at 0x10: 0xFF\n"
	keyed := "; CUSA07820\n:USR-DATA\n[Decrypt (Required)]\nset range:0x10,EOF\nDECRYPT blowfish_ecb(\"made-up\")\n"
	c, _ := apolloCollectionServe(t, map[string]string{"CUSA11260": string(with), "CUSA07820": keyed})
	a, dir := apolloApp(t)
	kept := func(id string) string { return filepath.Join(dir, "Cheats", "Apollo", id+".savepatch") }

	got, err := a.apolloGet("CUSA11260")
	if err != nil || string(got) != string(with) || len(c.asked) != 0 {
		t.Fatalf("the file that comes with MaxPack: %v, asked %v", err, c.asked)
	}
	if got, err := a.apolloGet("CUSA00004"); err != nil || got != nil || len(c.asked) != 0 {
		t.Fatalf("a file the collection no longer lists: %d bytes %v, asked %v", len(got), err, c.asked)
	}
	// a file with keys is fetched, kept, and not fetched again
	for i := 0; i < 2; i++ {
		if got, err := a.apolloGet("CUSA07820"); err != nil || string(got) != keyed {
			t.Fatalf("%q %v", got, err)
		}
	}
	if data, _ := os.ReadFile(kept("CUSA07820")); string(data) != keyed || strings.Join(c.asked, " ") != "CUSA07820" || c.listed != 1 {
		t.Fatalf("kept %d bytes, asked %v, listed %d times", len(data), c.asked, c.listed)
	}
	// the collection changes a file: the listing kept is a day old, so it is asked again, and the file fetched
	c.files["CUSA11260"] = changed
	index := filepath.Join(dir, "Cheats", "Apollo", "index.json")
	data, _ := os.ReadFile(index)
	var listing map[string]any
	json.Unmarshal(data, &listing)
	listing["at"] = 1
	data, _ = json.Marshal(listing)
	os.WriteFile(index, data, 0o644)
	if got, err := a.apolloGet("CUSA11260"); err != nil || string(got) != changed || c.listed != 2 {
		t.Fatalf("the changed file: %d bytes %v, listed %d times", len(got), err, c.listed)
	}
	if data, _ := os.ReadFile(kept("CUSA11260")); string(data) != changed {
		t.Fatal("the changed file was not kept")
	}
	// and when it goes back to the one that comes with MaxPack, the kept one goes
	c.files["CUSA11260"] = string(with)
	listing["at"] = 1
	data, _ = json.Marshal(listing)
	os.WriteFile(index, data, 0o644)
	if got, err := a.apolloGet("CUSA11260"); err != nil || string(got) != string(with) {
		t.Fatalf("%d bytes %v", len(got), err)
	}
	if _, err := os.Stat(kept("CUSA11260")); err == nil {
		t.Fatal("a copy of the file that comes with MaxPack was kept")
	}
}

// With no connection: the file that comes with MaxPack and the ones fetched before serve; any other gives the
// connection's error.
func TestCheatsApolloOffline(t *testing.T) {
	keyed := "; CUSA07820\n:USR-DATA\n[Decrypt (Required)]\nset range:0x10,EOF\nDECRYPT blowfish_ecb(\"made-up\")\n"
	with, _, _ := apollo.File("CUSA11260")
	_, server := apolloCollectionServe(t, map[string]string{"CUSA07820": keyed, "CUSA11260": string(with)})
	a, dir := apolloApp(t)
	if got, err := a.apolloGet("CUSA07820"); err != nil || string(got) != keyed {
		t.Fatalf("%q %v", got, err)
	}
	server.Close()
	// the listing kept is old, and there is no asking for another: it still serves
	index := filepath.Join(dir, "Cheats", "Apollo", "index.json")
	data, _ := os.ReadFile(index)
	var listing map[string]any
	json.Unmarshal(data, &listing)
	listing["at"] = 1
	data, _ = json.Marshal(listing)
	os.WriteFile(index, data, 0o644)
	if got, err := a.apolloGet("CUSA11260"); err != nil || string(got) != string(with) {
		t.Fatalf("the file that comes with MaxPack: %d bytes %v", len(got), err)
	}
	if got, err := a.apolloGet("CUSA07820"); err != nil || string(got) != keyed {
		t.Fatalf("the file fetched before: %q %v", got, err)
	}
	// a file the old listing does not name is none; with no listing at all, one MaxPack has not gives the
	// connection's error
	if got, err := a.apolloGet("CUSA99999"); err != nil || got != nil {
		t.Fatalf("a file the listing does not name: %q %v", got, err)
	}
	os.Remove(index)
	apolloForget()
	if got, err := a.apolloGet("CUSA99999"); err == nil || !strings.Contains(err.Error(), "cheat:apollo_net:") {
		t.Fatalf("a file MaxPack has not: %q %v", got, err)
	}
	if got, err := a.apolloGet("CUSA11260"); err != nil || string(got) != string(with) {
		t.Fatalf("the file that comes with MaxPack, with no listing: %d bytes %v", len(got), err)
	}
	// a PS4 game's cheats are added with no connection
	if title, err := a.SavesCheatApollo("CUSA11260"); err != nil || title != "CUSA11260" {
		t.Fatalf("%q %v", title, err)
	}
	if list, _ := a.SavesCheats("CUSA11260"); len(list) < 20 {
		t.Fatalf("%d cheats", len(list))
	}
}

// What comes from the collection is used and kept only when it is a cheats file, and kept only when it is the file
// the listing names: an error page, or a file other than the listed one, is never kept.
func TestCheatsApolloFetchedIsChecked(t *testing.T) {
	good := "; CUSA00002\n:*.dat\n[Gold]\n80010004 474F4C44\n28000004 0001869F\n"
	c, _ := apolloCollectionServe(t, map[string]string{"CUSA00002": good, "CUSA00003": "<html>Not what was asked for</html>"})
	a, dir := apolloApp(t)
	kept := func(id string) bool {
		_, err := os.Stat(filepath.Join(dir, "Cheats", "Apollo", id+".savepatch"))
		return err == nil
	}
	if got, err := a.apolloGet("CUSA00003"); err == nil || got != nil || !strings.Contains(err.Error(), "cheat:apollo_net:") || kept("CUSA00003") {
		t.Fatalf("an error page: %q %v, kept %v", got, err, kept("CUSA00003"))
	}
	// the collection now gives another file than the one its listing named: used, not kept
	if _, err := a.apolloGet("CUSA00002"); err != nil || !kept("CUSA00002") {
		t.Fatalf("%v, kept %v", err, kept("CUSA00002"))
	}
	os.Remove(filepath.Join(dir, "Cheats", "Apollo", "CUSA00002.savepatch"))
	c.files["CUSA00002"] = good + "[More]\nwrite at 0x10: 0xFF\n"
	if got, err := a.apolloGet("CUSA00002"); err != nil || !strings.Contains(string(got), "[More]") || kept("CUSA00002") {
		t.Fatalf("a file other than the listed one: %v, kept %v", err, kept("CUSA00002"))
	}
}

// When the collection cannot be reached it is asked once, not once for every PS4 version of the game: neither its
// listing (which GitHub answers a limited number of times) nor its files.
func TestCheatsApolloAsksOnceWhenDown(t *testing.T) {
	listed, files := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tree" {
			listed++
		} else {
			files++
		}
		http.Error(w, "rate limit", http.StatusForbidden)
	}))
	defer server.Close()
	oldURL, oldIndex := apolloPatchesURL, apolloIndexURL
	apolloPatchesURL, apolloIndexURL = server.URL, server.URL+"/tree"
	apolloForget()
	defer func() {
		apolloPatchesURL, apolloIndexURL = oldURL, oldIndex
		apolloForget()
	}()
	a, _ := apolloApp(t)
	for _, id := range []string{"CUSA90001", "CUSA90002", "CUSA90003", "CUSA90004"} {
		if got, err := a.apolloGet(id); err == nil || got != nil {
			t.Fatalf("%s: %q %v", id, got, err)
		}
	}
	// the file that comes with MaxPack still serves
	if got, err := a.apolloGet("CUSA11260"); err != nil || len(got) == 0 {
		t.Fatalf("%d bytes %v", len(got), err)
	}
	if listed != 1 || files != 1 {
		t.Fatalf("the listing was asked for %d times and a file %d times", listed, files)
	}
}
