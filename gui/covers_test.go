// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/settings"
)

var fakeJPEG = []byte("\xff\xd8\xff\xe0cover")

// fakeStore is the store's image address: it has the cover of PPSA01285 (a European title) only in the store of
// GB, and none of any other title.
type fakeStore struct {
	mu    sync.Mutex
	paths []string
}

func (f *fakeStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/GB/en/999/PPSA01285_00/image") {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(fakeJPEG)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/US/en/999/PPSA01288_00/image") {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("<html>not an image</html>"))
		return
	}
	w.WriteHeader(404)
}

func newCoversApp(t *testing.T, on bool) (*App, *fakeStore, string) {
	t.Helper()
	f := &fakeStore{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	saveSettings(t, func(s *settings.Settings) { s.StoreCovers = on })
	dir := t.TempDir()
	a := &App{}
	a.coversBase = srv.URL
	a.coversFolder = func() string { return dir }
	return a, f, dir
}

// TestSavesCover: with the setting on, the cover of a title comes from the store of its region first, as a data
// URL, and is kept in the covers folder, so the store is asked once.
func TestSavesCover(t *testing.T) {
	a, f, dir := newCoversApp(t, true)
	got := a.SavesCover("PPSA01285")
	if got != "data:image/jpeg;base64,/9j/4GNvdmVy" {
		t.Fatalf("cover %q", got)
	}
	if len(f.paths) != 1 || !strings.Contains(f.paths[0], "/GB/en/") {
		t.Fatalf("asked %v: a European title's own store first", f.paths)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "PPSA01285.jpg")); err != nil || string(data) != string(fakeJPEG) {
		t.Fatalf("kept %q, %v", data, err)
	}
	// again, and from another App (the next time MaxPack starts): from the folder, the store is not asked
	b := &App{coversBase: a.coversBase, coversFolder: a.coversFolder}
	if a.SavesCover("PPSA01285") != got || b.SavesCover("PPSA01285") != got || len(f.paths) != 1 {
		t.Fatalf("asked the store again: %v", f.paths)
	}
}

// TestSavesCoverNone: a title no store has, or an answer that is no image, gives no cover, keeps no file, and is
// not asked again while MaxPack runs.
func TestSavesCoverNone(t *testing.T) {
	a, f, dir := newCoversApp(t, true)
	if got := a.SavesCover("PPSA00000"); got != "" {
		t.Fatalf("no cover gave %q", got)
	}
	asked := len(f.paths)
	if asked < 2 {
		t.Fatalf("asked %d stores: the others are tried too", asked)
	}
	if got := a.SavesCover("PPSA00000"); got != "" || len(f.paths) != asked {
		t.Fatalf("asked again: %q, %v", got, f.paths)
	}
	if got := a.SavesCover("PPSA01288"); got != "" {
		t.Fatalf("what is no image gave %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files kept", len(entries))
	}
}

// TestSavesCoverOfTheSameGame: a title the store has no cover of takes the cover of another title id of the same
// game (the table's concept), and keeps it as its own.
func TestSavesCoverOfTheSameGame(t *testing.T) {
	a, _, dir := newCoversApp(t, true)
	if got := a.SavesCover("PPSA01286"); got != "data:image/jpeg;base64,/9j/4GNvdmVy" {
		t.Fatalf("cover %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "PPSA01286.jpg")); err != nil {
		t.Fatal(err)
	}
}

// TestSavesCoverOffline: a store that cannot be reached says nothing of a title: it is asked again later (and not
// store after store while there is no network).
func TestSavesCoverOffline(t *testing.T) {
	a, f, _ := newCoversApp(t, true)
	good := a.coversBase
	a.coversBase = "http://127.0.0.1:1"
	if got := a.SavesCover("PPSA01285"); got != "" {
		t.Fatalf("offline gave %q", got)
	}
	a.coversBase = good
	if got := a.SavesCover("PPSA01285"); got == "" || len(f.paths) != 1 {
		t.Fatalf("online again: %q, asked %v", got, f.paths)
	}
}

// TestSavesCoverOff: with the setting off (as it comes) MaxPack does not go to the store, and what is no title id
// is never asked.
func TestSavesCoverOff(t *testing.T) {
	a, f, _ := newCoversApp(t, false)
	if got := a.SavesCover("PPSA01285"); got != "" || len(f.paths) != 0 {
		t.Fatalf("off: %q, asked %v", got, f.paths)
	}
	b, g, _ := newCoversApp(t, true)
	for _, bad := range []string{"", "PPSA0128", "ppsa01285", "../PPSA01285", "PPSA01285_00"} {
		if got := b.SavesCover(bad); got != "" || len(g.paths) != 0 {
			t.Fatalf("%q: %q, asked %v", bad, got, g.paths)
		}
	}
}
