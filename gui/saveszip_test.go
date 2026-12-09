// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const fakeZipName = "PPSA00001_10000001_20261209-101500.zip"

func zipEntries(t *testing.T, path string) map[string][]byte {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got := map[string][]byte{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = data
	}
	return got
}

// TestSavesDownloadZip: the backups of a game come down as one zip with them inside, and nothing else is left in the
// saves folder; a zip there is never written over.
func TestSavesDownloadZip(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	items := []SavesZipItem{{Drive: "internal", Name: fakeBackupName, Size: int64(len(fakeBackupData))}}
	r := a.SavesDownloadZip(fakeZipName, items)
	if r.Error != "" || r.Path != filepath.Join(dir, fakeZipName) {
		t.Fatalf("zip %+v", r)
	}
	got := zipEntries(t, r.Path)
	if len(got) != 1 || !bytes.Equal(got[fakeBackupName], fakeBackupData) {
		t.Fatalf("the zip holds %d files", len(got))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("%d files in the folder (a loose backup or a .part left?)", len(entries))
	}
	// the zip is listed with the backups of this PC
	if files := savesFiles(dir); len(files) != 1 || files[0].Name != fakeZipName || len(files[0].Names) != 1 || files[0].Names[0] != fakeBackupName {
		t.Fatalf("listed %+v", files)
	}
	os.WriteFile(r.Path, []byte("mine"), 0o644)
	if r2 := a.SavesDownloadZip(fakeZipName, items); r2.Error != "exists" || r2.Path != r.Path {
		t.Fatalf("second zip %+v", r2)
	}
	if data, _ := os.ReadFile(r.Path); string(data) != "mine" {
		t.Fatal("the zip there was written over")
	}
}

// TestSavesDownloadZipRefuses: a name that is no group's, no backups, a backup's name that is none, or a backup the
// console does not have: no zip is left.
func TestSavesDownloadZipRefuses(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	good := []SavesZipItem{{Drive: "internal", Name: fakeBackupName, Size: int64(len(fakeBackupData))}}
	for _, name := range []string{"", "x.zip", "../" + fakeZipName, "PPSA00001_10000001_20261209-101500.mpsave", `a\` + fakeZipName} {
		if r := a.SavesDownloadZip(name, good); r.Error != "bad_name" {
			t.Errorf("zip name %q: %+v", name, r)
		}
	}
	if r := a.SavesDownloadZip(fakeZipName, nil); r.Error != "bad_name" {
		t.Errorf("no backups: %+v", r)
	}
	if r := a.SavesDownloadZip(fakeZipName, []SavesZipItem{{Drive: "internal", Name: "../evil.mpsave"}}); r.Error != "bad_name" {
		t.Errorf("bad backup name: %+v", r)
	}
	if r := a.SavesDownloadZip(fakeZipName, append(good, SavesZipItem{Drive: "internal", Name: "PPSA00001_GONE_10000001_20261207-101500_o.mpsave"})); r.Error != "console" {
		t.Errorf("a backup the console has not: %+v", r)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files left in the folder", len(entries))
	}
}

// TestSavesUnzip: a group's zip gives its backups back to the saves folder: only files named as backups, by their
// bare name, and never over one that is there.
func TestSavesUnzip(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	other := "PPSA00001_SAVEDATA01_10000001_20261207-101500_x.mpsave"
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range map[string]string{fakeBackupName: "new", other: "other", "../evil.mpsave": "evil", "sub/" + other: "nested", "notes.txt": "text"} {
		f, _ := w.Create(name)
		io.WriteString(f, data)
	}
	w.Close()
	path := filepath.Join(dir, fakeZipName)
	os.WriteFile(path, buf.Bytes(), 0o644)
	os.WriteFile(filepath.Join(dir, fakeBackupName), []byte("mine"), 0o644)
	r := a.SavesUnzip(path)
	if r.Error != "" {
		t.Fatalf("unzip %+v", r)
	}
	if len(r.Names) != 2 {
		t.Fatalf("names %v", r.Names)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, fakeBackupName)); string(data) != "mine" {
		t.Fatal("the backup there was written over")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, other)); string(data) != "other" {
		t.Fatalf("the other backup is %q", data)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Fatalf("%d files in the folder", len(entries))
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.mpsave")); err == nil {
		t.Fatal("a file was written outside the folder")
	}
	// a file that is no zip
	bad := filepath.Join(dir, "PPSA00001_10000001_20261209-101501.zip")
	os.WriteFile(bad, []byte("not a zip"), 0o644)
	if r := a.SavesUnzip(bad); r.Error != "bad_backup" {
		t.Fatalf("not a zip: %+v", r)
	}
}
