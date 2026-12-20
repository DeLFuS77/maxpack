// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeSavesConsole is MaxPack for the console as the Saves section sees it: the code 123456, one backup to download,
// and an upload kept in memory.
type fakeSavesConsole struct {
	mu       sync.Mutex
	codes    []string // the X-MaxPack-Code of each request
	upload   bytes.Buffer
	offsets  []int64
	finished map[string]any
	restore  map[string]any
	convert  map[string]any
	old      bool // a console from before the region change: no /api/saves/convert
	off      bool // "Receive from the PC" is off
}

const fakeBackupName = "PPSA00001_SAVEDATA00_10000001_20261207-101500_o.mpsave"

var fakeBackupData = bytes.Repeat([]byte("mpsave"), 1000)

func (f *fakeSavesConsole) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes = append(f.codes, r.Header.Get("X-MaxPack-Code"))
	if f.off {
		w.WriteHeader(403)
		io.WriteString(w, `{"error":"off","detail":"receiving is off"}`)
		return
	}
	if r.Header.Get("X-MaxPack-Code") != "123456" {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":"bad_code","detail":"wrong pairing code"}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == "GET" && r.URL.Path == "/api/saves":
		io.WriteString(w, `{"users":[{"uid":"10000001","saves":[]}],"backups":[{"drive":"internal","name":"`+fakeBackupName+`","size":6000}],"drives":["internal"],"errors":[],"job":null,"last":null}`)
	case r.Method == "GET" && r.URL.Path == "/api/saves/file":
		if r.URL.Query().Get("name") != fakeBackupName || r.URL.Query().Get("drive") != "internal" {
			w.WriteHeader(404)
			io.WriteString(w, `{"ok":false,"code":"not_found","detail":"no such backup"}`)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(fakeBackupData)))
		w.Write(fakeBackupData)
	case r.Method == "GET" && r.URL.Path == "/api/saves/icon":
		q := r.URL.Query()
		if q.Get("uid") != "10000001" || q.Get("title_id") != "PPSA00001" || q.Get("dir") != "SAVEDATA00" {
			w.WriteHeader(404)
			io.WriteString(w, `{"ok":false,"code":"not_found","detail":"no icon for this save"}`)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(fakeIcon)
	case r.Method == "PUT" && r.URL.Path == "/api/saves/upload":
		off, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
		if off != int64(f.upload.Len()) && off != 0 {
			w.WriteHeader(409)
			io.WriteString(w, `{"ok":false,"code":"bad_offset","detail":"x"}`)
			return
		}
		if off == 0 {
			f.upload.Reset()
		}
		f.offsets = append(f.offsets, off)
		f.upload.Write(body)
		io.WriteString(w, `{"ok":true,"have":`+strconv.Itoa(f.upload.Len())+`}`)
	case r.Method == "POST" && r.URL.Path == "/api/saves/upload/finish":
		json.Unmarshal(body, &f.finished)
		io.WriteString(w, `{"ok":true}`)
	case r.Method == "POST" && r.URL.Path == "/api/saves/convert" && !f.old:
		json.Unmarshal(body, &f.convert)
		io.WriteString(w, `{"ok":true}`)
	case r.Method == "POST" && r.URL.Path == "/api/saves/restore":
		json.Unmarshal(body, &f.restore)
		io.WriteString(w, `{"ok":false,"code":"game_running","detail":"close the game first (PPSA00001)"}`)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"ok":false,"code":"not_found","detail":"no such route"}`)
	}
}

var fakeIcon = []byte("\x89PNG\r\n\x1a\nicon")

// TestSavesIcon: a save's own icon comes as a PNG data URL; none, or what is no PNG, as "".
func TestSavesIcon(t *testing.T) {
	a, _ := newSavesApp(t, &fakeSavesConsole{})
	if got, want := a.SavesIcon("10000001", "PPSA00001", "SAVEDATA00"), "data:image/png;base64,iVBORw0KGgppY29u"; got != want {
		t.Fatalf("icon %q, want %q", got, want)
	}
	if got := a.SavesIcon("10000001", "PPSA00001", "OTHER"); got != "" {
		t.Fatalf("no icon gave %q", got)
	}
	// what cannot be a user, a game or a save is not asked
	for _, bad := range [][3]string{{"1000000", "PPSA00001", "SAVEDATA00"}, {"10000001", "PPSA0001", "SAVEDATA00"}, {"10000001", "PPSA00001", "../x"}, {"10000001", "PPSA00001", ""}} {
		if got := a.SavesIcon(bad[0], bad[1], bad[2]); got != "" {
			t.Fatalf("%v gave %q", bad, got)
		}
	}
	// a save's name may have a dot inside (GriffinSave.6): it is asked; one that begins with a dot or has two is not
	f := &fakeSavesConsole{}
	c, _ := newSavesApp(t, f)
	c.SavesIcon("10000001", "PPSA00001", "GriffinSave.6")
	if len(f.codes) != 1 {
		t.Fatalf("a save with a dot in its name was asked %d times", len(f.codes))
	}
	for _, dir := range []string{".hidden", "a..b", "."} {
		if c.SavesIcon("10000001", "PPSA00001", dir); len(f.codes) != 1 {
			t.Fatalf("%q was asked", dir)
		}
	}
	// the list (which is no PNG) never comes back as an icon
	old := &fakeSavesConsole{old: true}
	b, _ := newSavesApp(t, old)
	if got := b.SavesIcon("10000001", "PPSA00001", "NONE"); got != "" {
		t.Fatalf("an older console gave %q", got)
	}
}

// TestSavesTitles: the games of title ids, from the table that comes with MaxPack: only the ones it has, and never
// more than what was asked.
func TestSavesTitles(t *testing.T) {
	a := &App{}
	got := a.SavesTitles([]string{"PPSA01285", "PPSA01284", "PPSA00000", "nope", "PPSA01285"})
	if len(got) != 2 || got["PPSA01285"].Name != "Returnal" || got["PPSA01285"].Region != "EU" || got["PPSA01284"].Region != "US" ||
		got["PPSA01285"].Concept == "" || got["PPSA01285"].Concept != got["PPSA01284"].Concept {
		t.Fatalf("titles %+v", got)
	}
	if got := a.SavesTitles(nil); len(got) != 0 {
		t.Fatalf("no ids gave %+v", got)
	}
}

func newSavesApp(t *testing.T, f *fakeSavesConsole) (*App, string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	a := &App{}
	a.savesTarget = func() (string, string) { return strings.TrimPrefix(srv.URL, "http://"), "123456" }
	a.savesFolder = func() string { return dir }
	return a, dir
}

func TestSavesListSendsTheCode(t *testing.T) {
	f := &fakeSavesConsole{}
	a, _ := newSavesApp(t, f)
	v := a.SavesList()
	if v.Error != "" {
		t.Fatalf("error %q %q", v.Error, v.Message)
	}
	var data struct {
		Backups []struct{ Name string } `json:"backups"`
	}
	if err := json.Unmarshal(v.Data, &data); err != nil || len(data.Backups) != 1 || data.Backups[0].Name != fakeBackupName {
		t.Fatalf("data %s (%v)", v.Data, err)
	}
	if f.codes[0] != "123456" {
		t.Fatalf("code %q", f.codes[0])
	}
}

func TestSavesErrors(t *testing.T) {
	f := &fakeSavesConsole{}
	a, _ := newSavesApp(t, f)
	addr, _ := a.savesTarget()
	a.savesTarget = func() (string, string) { return addr, "000000" }
	if v := a.SavesList(); v.Error != "bad_code" {
		t.Fatalf("wrong code gives %q", v.Error)
	}
	f.off = true
	if v := a.SavesList(); v.Error != "receive_off" {
		t.Fatalf("receive off gives %q", v.Error)
	}
	a.savesTarget = func() (string, string) { return "127.0.0.1:1", "123456" }
	if v := a.SavesList(); v.Error != "unreachable" {
		t.Fatalf("no console gives %q", v.Error)
	}
	a.savesTarget = func() (string, string) { return "", "" }
	if v := a.SavesList(); v.Error != "no_console" {
		t.Fatalf("no address gives %q", v.Error)
	}
}

func TestSavesDownloadNeverOverwrites(t *testing.T) {
	f := &fakeSavesConsole{}
	a, dir := newSavesApp(t, f)
	r := a.SavesDownload("internal", fakeBackupName, int64(len(fakeBackupData)))
	if r.Error != "" || r.Path != filepath.Join(dir, fakeBackupName) {
		t.Fatalf("first download %+v", r)
	}
	if got, _ := os.ReadFile(r.Path); !bytes.Equal(got, fakeBackupData) {
		t.Fatalf("file has %d bytes", len(got))
	}
	// the same name again (the name carries the date): the copy there is kept, never written over
	os.WriteFile(r.Path, []byte("mine"), 0o644)
	r2 := a.SavesDownload("internal", fakeBackupName, int64(len(fakeBackupData)))
	if r2.Error != "exists" || r2.Path != r.Path {
		t.Fatalf("second download %+v", r2)
	}
	if got, _ := os.ReadFile(r.Path); string(got) != "mine" {
		t.Fatalf("the file there was written over")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("%d files in the folder (a .part left?)", len(entries))
	}
}

func TestSavesDownloadTakesOnlyTheSizeListed(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	if r := a.SavesDownload("internal", fakeBackupName, 10); r.Error != "io" {
		t.Fatalf("a console that sends another size gives %+v", r)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files left", len(entries))
	}
}

func TestSavesOldConsole(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(404)
		io.WriteString(w, "not found")
	}))
	defer srv.Close()
	a := &App{}
	a.savesTarget = func() (string, string) { return strings.TrimPrefix(srv.URL, "http://"), "123456" }
	a.savesFolder = func() string { return t.TempDir() }
	if v := a.SavesList(); v.Error != "old_console" {
		t.Fatalf("a console without saves gives %q %q", v.Error, v.Code)
	}
}

func TestSavesDownloadRefusesBadNames(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	for _, bad := range []string{"../x.mpsave", `..\x.mpsave`, "a/b.mpsave", "x.zip", ""} {
		if r := a.SavesDownload("internal", bad, 1); r.Error != "bad_name" {
			t.Errorf("%q gives %+v", bad, r)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files written", len(entries))
	}
}

func TestSavesUploadInPieces(t *testing.T) {
	f := &fakeSavesConsole{}
	a, dir := newSavesApp(t, f)
	a.savesPiece = 1000
	src := filepath.Join(dir, fakeBackupName)
	os.WriteFile(src, fakeBackupData, 0o644)
	if r := a.SavesUpload(src); r.Error != "" {
		t.Fatalf("upload %+v", r)
	}
	if !bytes.Equal(f.upload.Bytes(), fakeBackupData) {
		t.Fatalf("console got %d bytes", f.upload.Len())
	}
	if len(f.offsets) != 6 || f.offsets[0] != 0 || f.offsets[5] != 5000 {
		t.Fatalf("offsets %v", f.offsets)
	}
	if f.finished["name"] != fakeBackupName || f.finished["size"] != float64(len(fakeBackupData)) {
		t.Fatalf("finish %v", f.finished)
	}
}

func TestSavesUploadNeedsABackupName(t *testing.T) {
	f := &fakeSavesConsole{}
	a, dir := newSavesApp(t, f)
	src := filepath.Join(dir, "my save.zip")
	os.WriteFile(src, fakeBackupData, 0o644)
	if r := a.SavesUpload(src); r.Error != "bad_name" {
		t.Fatalf("upload %+v", r)
	}
	if len(f.offsets) != 0 {
		t.Fatalf("pieces sent: %v", f.offsets)
	}
}

func TestSavesRestoreSendsTheTargetAndGivesTheConsolesCode(t *testing.T) {
	f := &fakeSavesConsole{}
	a, _ := newSavesApp(t, f)
	r := a.SavesRestore("internal", fakeBackupName, "10000002", "PPSA00001", "SAVEDATA01", false)
	if r.Error != "console" || r.Code != "game_running" {
		t.Fatalf("restore %+v", r)
	}
	if f.restore["uid"] != "10000002" || f.restore["dir"] != "SAVEDATA01" || f.restore["name"] != fakeBackupName {
		t.Fatalf("sent %v", f.restore)
	}
	// a restore into the same game never says "other_game"
	if _, said := f.restore["other_game"]; said {
		t.Fatalf("a plain restore sent other_game: %v", f.restore)
	}
}

func TestSavesRestoreIntoAnotherGameSaysSo(t *testing.T) {
	f := &fakeSavesConsole{}
	a, _ := newSavesApp(t, f)
	a.SavesRestore("internal", fakeBackupName, "10000001", "PPSA00002", "SAVEDATA00", true)
	if f.restore["other_game"] != true || f.restore["title_id"] != "PPSA00002" {
		t.Fatalf("sent %v", f.restore)
	}
}

func TestSavesConvertAsksForAnotherTitle(t *testing.T) {
	f := &fakeSavesConsole{}
	a, _ := newSavesApp(t, f)
	// a lower-case id with spaces is the same id
	if r := a.SavesConvert("10000001", "PPSA07642", "SAVEFILE0P", " ppsa03396 ", "internal"); r.Error != "" {
		t.Fatalf("convert %+v", r)
	}
	want := map[string]any{"uid": "10000001", "title_id": "PPSA07642", "dir": "SAVEFILE0P", "new_title_id": "PPSA03396", "drive": "internal"}
	if len(f.convert) != len(want) {
		t.Fatalf("sent %v", f.convert)
	}
	for k, v := range want {
		if f.convert[k] != v {
			t.Fatalf("sent %v, want %s=%v", f.convert, k, v)
		}
	}
}

func TestSavesConvertRefusesWhatCannotBe(t *testing.T) {
	f := &fakeSavesConsole{}
	a, _ := newSavesApp(t, f)
	for _, c := range []struct{ from, to, want string }{
		{"PPSA07642", "PPSA0339", "bad_title"}, {"PPSA07642", "", "bad_title"}, {"PPSA07642", "PPSA03396/..", "bad_title"},
		{"PPSA07642", "PPSA07642", "same_game"}, {"PPSA07642", "CUSA03396", "other_platform"}, {"CUSA00001", "CUSA00002", "ps4_convert"},
		{"PPSA07642", "NPXS20001", "other_platform"}, {"PLAS12345", "PPSA07642", "other_platform"},
	} {
		if r := a.SavesConvert("10000001", c.from, "SAVEFILE0P", c.to, "internal"); r.Error != c.want {
			t.Errorf("%s to %q: %+v, want %s", c.from, c.to, r, c.want)
		}
	}
	if f.convert != nil {
		t.Fatalf("the console was asked: %v", f.convert)
	}
}

func TestSavesConvertOnAnOlderConsole(t *testing.T) {
	f := &fakeSavesConsole{old: true}
	a, _ := newSavesApp(t, f)
	if r := a.SavesConvert("10000001", "PPSA07642", "SAVEFILE0P", "PPSA03396", "internal"); r.Error != "old_console" {
		t.Fatalf("convert on an older console: %+v", r)
	}
}
