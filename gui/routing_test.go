// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func routed(t *testing.T) (dir string, games, p5z []string) {
	t.Helper()
	dir = t.TempDir()
	folder := filepath.Join(dir, "Juego")
	os.Mkdir(folder, 0o755)
	for _, name := range []string{"a.p5z", "b.exfat", "notas.txt", "C.P5Z"} {
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644)
	}
	return dir, []string{filepath.Join(dir, "b.exfat"), folder}, []string{filepath.Join(dir, "a.p5z"), filepath.Join(dir, "C.P5Z")}
}

// The space a path goes to: the one asked for (by the menu of the Explorer, or Details for a double
// click) when it takes the path; else Convert, which takes a folder, an image (.exfat, .ffpkg, .ffpfs,
// .ffpfsc) and a .p5z; nothing for any other file. Compress, asked by a menu an older MaxPack wrote, is Convert.
func TestSpaceOf(t *testing.T) {
	for _, c := range []struct {
		name   string
		folder bool
		asked  string
		want   string
	}{
		{"Game", true, "", "convert"},
		{"image.exfat", false, "", "convert"},
		{"IMAGE.EXFAT", false, "", "convert"},
		{"game.p5z", false, "", "convert"},
		{"GAME.P5Z", false, "", "convert"},
		{"notes.txt", false, "", ""},
		{"game.p5z.maxpack-tmp", false, "", ""},
		// a folder named like a file is a folder
		{"Odd.p5z", true, "", "convert"},
		{"game.p5z", false, "verify", "verify"},
		{"Game", true, "verify", "verify"},
		{"image.exfat", false, "verify", "verify"},
		{"game.p5z", false, "details", "details"},
		{"Game", true, "details", "details"},
		{"image.exfat", false, "details", "details"},
		{"Game", true, "convert", "convert"},
		{"image.exfat", false, "convert", "convert"},
		{"game.p5z", false, "convert", "convert"},
		{"Game", true, "compress", "convert"},
		{"image.exfat", false, "compress", "convert"},
		{"game.p5z", false, "compress", "convert"},
		{"notes.txt", false, "details", ""},
		{"game.p5z", false, "nowhere", "convert"},
		// the images of ShadowMountPlus go as an .exfat does
		{"image.ffpkg", false, "", "convert"},
		{"image.ffpfs", false, "", "convert"},
		{"image.ffpfsc", false, "", "convert"},
		{"IMAGE.FFPFSC", false, "", "convert"},
		{"image.ffpfsc", false, "compress", "convert"},
		{"image.ffpkg", false, "details", "details"},
		{"image.ffpfs", false, "details", "details"},
		{"image.ffpfsc", false, "verify", "verify"},
		{"image.pkg", false, "verify", "convert"},
		{"image.ffpfsc.maxpack-tmp", false, "", ""},
		{"image.ffp", false, "", ""},
	} {
		if got := spaceOf(c.name, c.folder, c.asked); got != c.want {
			t.Errorf("%s (folder %v, asked %q): %q, want %q", c.name, c.folder, c.asked, got, c.want)
		}
	}
}

func TestRouteFiles(t *testing.T) {
	dir, wantC, wantD := routed(t)
	paths := []string{
		filepath.Join(dir, "a.p5z"), filepath.Join(dir, "b.exfat"), filepath.Join(dir, "Juego"),
		filepath.Join(dir, "notas.txt"), filepath.Join(dir, "no-existe.exfat"), filepath.Join(dir, "C.P5Z"),
	}
	got := routeFiles(launch{files: paths})
	if want := (FilesAdd{Convert: []string{wantD[0], wantC[0], wantC[1], wantD[1]}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, want %+v", got, want)
	}
	got = routeFiles(launch{files: paths, section: "verify"})
	// Verify takes an .exfat too (the page tells one MaxPack did not make)
	if want := (FilesAdd{Verify: []string{paths[0], wantC[0], wantC[1], wantD[1]}, Show: "verify"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("verify: %+v, want %+v", got, want)
	}
	// the space asked for shows only when it took something
	os.WriteFile(filepath.Join(dir, "x.ffpkg"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "y.pkg"), []byte("x"), 0o644)
	if got := routeFiles(launch{files: []string{filepath.Join(dir, "y.pkg")}, section: "verify"}); got.Show != "" || len(got.Convert) != 1 {
		t.Fatalf("an image for Verify: %+v", got)
	}
	if got := routeFiles(launch{files: []string{filepath.Join(dir, "x.ffpkg")}, section: "verify"}); got.Show != "verify" || len(got.Verify) != 1 {
		t.Fatalf("an .ffpkg for Verify: %+v", got)
	}
	if got := routeFiles(launch{files: []string{filepath.Join(dir, "gone.p5z")}, section: "details"}); !got.empty() {
		t.Fatalf("nothing there: %+v", got)
	}
}

func TestFilesNotLostWithoutPage(t *testing.T) {
	dir, wantC, wantD := routed(t)
	var sent []any
	a := &App{emit: func(event string, data any) { sent = append(sent, data) }}
	// no page yet: kept, nothing emitted; the space of the last launch that asked for one shows
	a.receive(launch{files: []string{filepath.Join(dir, "a.p5z"), filepath.Join(dir, "Juego")}})
	a.receive(launch{files: []string{filepath.Join(dir, "C.P5Z")}, section: "verify"})
	if len(sent) != 0 {
		t.Fatalf("emitted without a page: %v", sent)
	}
	// the page asks on load: gets them once
	got := a.PendingFiles()
	want := FilesAdd{Convert: []string{wantD[0], wantC[1]}, Verify: wantD[1:], Details: []string{}, Show: "verify"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pendientes: %+v, want %+v", got, want)
	}
	if again := a.PendingFiles(); !again.empty() || again.Show != "" || again.Convert == nil || again.Verify == nil || again.Details == nil {
		t.Fatalf("they were not emptied, or are null for the page: %+v", again)
	}
	// with the page ready, they are emitted and not kept
	a.receive(launch{files: []string{filepath.Join(dir, "b.exfat")}})
	if len(sent) != 1 {
		t.Fatalf("eventos: %v", sent)
	}
	if p := sent[0].(FilesAdd); !reflect.DeepEqual(p.Convert, wantC[:1]) {
		t.Fatalf("evento: %+v", p)
	}
	if left := a.PendingFiles(); !left.empty() {
		t.Fatalf("what was emitted was left pending: %+v", left)
	}
}

func TestStartupFilesPending(t *testing.T) {
	dir, _, _ := routed(t)
	a := &App{start: launch{files: []string{filepath.Join(dir, "a.p5z")}, section: "details"}}
	a.startup(nil)
	if got := a.PendingFiles(); len(got.Details) != 1 || got.Show != "details" {
		t.Fatalf("%+v", got)
	}
}

// The images of ShadowMountPlus given to MaxPack (its menu in the Explorer, Send to, files dropped
// on its icon) go to Convert, as an .exfat does, and to Details when the Explorer asks for it.
func TestRouteImages(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"a.ffpkg", "b.ffpfs", "c.ffpfsc", "D.FFPFSC", "e.exfat"} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte("x"), 0o644)
		paths = append(paths, path)
	}
	if got := routeFiles(launch{files: paths}); !reflect.DeepEqual(got, FilesAdd{Convert: paths}) {
		t.Errorf("%+v", got)
	}
	if got := routeFiles(launch{files: paths, section: "convert"}); !reflect.DeepEqual(got, FilesAdd{Convert: paths, Show: "convert"}) {
		t.Errorf("convert: %+v", got)
	}
	if got := routeFiles(launch{files: paths, section: "details"}); !reflect.DeepEqual(got, FilesAdd{Details: paths, Show: "details"}) {
		t.Errorf("details: %+v", got)
	}
	// Verify takes them all: each is an image MaxPack makes (the page tells one it did not make)
	if got := routeFiles(launch{files: paths, section: "verify"}); !reflect.DeepEqual(got, FilesAdd{Verify: paths, Show: "verify"}) {
		t.Errorf("verify: %+v", got)
	}
}

// An .exfat opened or dropped goes to Convert; Verify and Details take it when they are asked for, as
// they take a .p5z. Any other image goes to Convert when Verify is asked for.
func TestSpaceOfExfat(t *testing.T) {
	for asked, want := range map[string]string{"verify": "verify", "details": "details", "": "convert", "compress": "convert", "nowhere": "convert"} {
		if got := spaceOf("x.EXFAT", false, asked); got != want {
			t.Errorf("asked %q: %q, want %q", asked, got, want)
		}
	}
	if got := spaceOf("x.pkg", false, "verify"); got != "convert" {
		t.Errorf("another image asked for Verify: %q", got)
	}
}

// An .ffpkg opened or dropped goes to Convert; Verify and Details keep it when they are asked for.
func TestRouteFilesFfpkg(t *testing.T) {
	for asked, want := range map[string]string{"verify": "verify", "details": "details", "convert": "convert", "": "convert", "nowhere": "convert"} {
		if got := spaceOf("x.FFPKG", false, asked); got != want {
			t.Errorf("asked %q: %q, want %q", asked, got, want)
		}
	}
	path := filepath.Join(t.TempDir(), "x.ffpkg")
	os.WriteFile(path, []byte("x"), 0o644)
	if got := routeFiles(launch{files: []string{path}}); !reflect.DeepEqual(got, FilesAdd{Convert: []string{path}}) {
		t.Errorf("no section: %+v", got)
	}
	if got := routeFiles(launch{files: []string{path}, section: "details"}); !reflect.DeepEqual(got, FilesAdd{Details: []string{path}, Show: "details"}) {
		t.Errorf("details: %+v", got)
	}
}

// Files given with no section go to Convert, a .p5z too; Verify keeps a .p5z and an .exfat it is asked for, and
// Details (a double click) a .p5z. A menu an older MaxPack wrote (Compress) opens Convert with them.
func TestRouteFilesConvert(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "Copper Vale")
	os.Mkdir(folder, 0o755)
	var paths []string
	for _, name := range []string{"a.ffpkg", "b.exfat", "c.p5z"} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte("x"), 0o644)
		paths = append(paths, path)
	}
	all := append([]string{folder}, paths...)
	if got := routeFiles(launch{files: all}); !reflect.DeepEqual(got, FilesAdd{Convert: all}) {
		t.Errorf("none asked: %+v", got)
	}
	if got := routeFiles(launch{files: paths[1:], section: "verify"}); !reflect.DeepEqual(got, FilesAdd{Verify: paths[1:], Show: "verify"}) {
		t.Errorf("verify: %+v", got)
	}
	if got := routeFiles(launch{files: paths[2:], section: "details"}); !reflect.DeepEqual(got, FilesAdd{Details: paths[2:], Show: "details"}) {
		t.Errorf("a double click: %+v", got)
	}
	if got := routeFiles(launch{files: all, section: "compress"}); !reflect.DeepEqual(got, FilesAdd{Convert: all, Show: "convert"}) {
		t.Errorf("an old menu: %+v", got)
	}
}

// An .ffpfs or an .ffpfsc opened or dropped goes to Convert; Verify and Details keep it when they are asked for.
func TestRouteFilesPfs(t *testing.T) {
	for _, name := range []string{"x.ffpfs", "X.FFPFSC"} {
		for asked, want := range map[string]string{"verify": "verify", "details": "details", "convert": "convert", "": "convert", "nowhere": "convert"} {
			if got := spaceOf(name, false, asked); got != want {
				t.Errorf("%s asked %q: %q, want %q", name, asked, got, want)
			}
		}
		path := filepath.Join(t.TempDir(), name)
		os.WriteFile(path, []byte("x"), 0o644)
		if got := routeFiles(launch{files: []string{path}}); !reflect.DeepEqual(got, FilesAdd{Convert: []string{path}}) {
			t.Errorf("%s, no section: %+v", name, got)
		}
		if got := routeFiles(launch{files: []string{path}, section: "verify"}); !reflect.DeepEqual(got, FilesAdd{Verify: []string{path}, Show: "verify"}) {
			t.Errorf("%s, verify: %+v", name, got)
		}
		if got := routeFiles(launch{files: []string{path}, section: "details"}); !reflect.DeepEqual(got, FilesAdd{Details: []string{path}, Show: "details"}) {
			t.Errorf("%s, details: %+v", name, got)
		}
	}
}
