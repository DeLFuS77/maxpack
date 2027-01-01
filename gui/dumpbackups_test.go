// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/par2/par2test"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// The fingerprint of the dump backups: the same list in any order is the same; another list, or another count, is
// another; none, or a list of the original package's, has none.
func TestDumpBackupsPrint(t *testing.T) {
	list := func(n uint64, paths ...string) *jobs.Completeness {
		return &jobs.Completeness{Checkable: true, Source: "dump_index", DumpBackups: n, BackupPaths: paths}
	}
	a := backupsPrint(list(2, "a.bak", "b/c.bak_20261212_101500"))
	if a == "" || !strings.HasPrefix(a, "2:") {
		t.Fatalf("print: %q", a)
	}
	if b := backupsPrint(list(2, "b/c.bak_20261212_101500", "a.bak")); b != a {
		t.Errorf("the order changed it: %q, %q", a, b)
	}
	for _, other := range []*jobs.Completeness{list(2, "a.bak", "b/d.bak"), list(3, "a.bak", "b/c.bak_20261212_101500"), list(1, "a.bak"),
		list(2, "a.bakb/c.bak_20261212_101500", "")} {
		if p := backupsPrint(other); p == a {
			t.Errorf("another list, the same print: %+v", other)
		}
	}
	for _, none := range []*jobs.Completeness{nil, list(0), {Checkable: true, Source: "playgo", DumpBackups: 2, BackupPaths: []string{"a.bak"}}} {
		if p := backupsPrint(none); p != "" {
			t.Errorf("%+v has a print: %q", none, p)
		}
	}
}

// The key of a file: a .p5z by its archive_id wherever it is; else a file by its path, size and date, and a folder by
// its path; nothing for what is not there.
func TestDumpBackupsKey(t *testing.T) {
	dir := t.TempDir()
	id := map[string]any{"archive_id": "00112233445566778899aabbccddeeff"}
	if k := backupsKey(filepath.Join(dir, "a.p5z"), id); k != "p5z:00112233445566778899aabbccddeeff" {
		t.Errorf("by its id: %q", k)
	}
	if k := backupsKey(filepath.Join(dir, "elsewhere", "b.p5z"), id); k != "p5z:00112233445566778899aabbccddeeff" {
		t.Errorf("moved: %q", k)
	}
	if k := backupsKey(filepath.Join(dir, "zeros.p5z"), map[string]any{"archive_id": "00000000000000000000000000000000"}); strings.HasPrefix(k, "p5z:") {
		t.Errorf("an id of zeros: %q", k)
	}
	image := filepath.Join(dir, "game.exfat")
	os.WriteFile(image, []byte("1234"), 0o644)
	first := backupsKey(image, map[string]any{"archive_id": "not one"})
	if !strings.HasPrefix(first, "file:4:") {
		t.Fatalf("a file: %q", first)
	}
	os.WriteFile(image, []byte("123456"), 0o644)
	os.Chtimes(image, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	if again := backupsKey(image, nil); again == first {
		t.Errorf("a file changed, the same key: %q", again)
	}
	folder := filepath.Join(dir, "Iron Harbor")
	os.Mkdir(folder, 0o755)
	k := backupsKey(folder, nil)
	if !strings.HasPrefix(k, "folder:") {
		t.Fatalf("a folder: %q", k)
	}
	os.WriteFile(filepath.Join(folder, "new.bin"), []byte("x"), 0o644)
	if again := backupsKey(folder, nil); again != k {
		t.Errorf("a file written into the folder changed its key: %q, %q", k, again)
	}
	if k := backupsKey(filepath.Join(dir, "gone"), nil); k != "" {
		t.Errorf("what is not there: %q", k)
	}
}

// Remove from Details (#8): Details says the key and the print of a game's dump backups, and whether they are hidden.
// Hiding them is kept in the settings and holds while the engine says the same list; another list shows them again,
// and Show the dump backups again undoes it. The page's SetSettings, whole, never takes it away, and the file is not
// touched.
func TestDumpBackupsHide(t *testing.T) {
	useSettings(t, t.TempDir())
	games := t.TempDir()
	folder := filepath.Join(games, "Iron Harbor")
	os.Mkdir(folder, 0o755)
	index := filepath.Join(folder, "ampr_emu.index")
	os.WriteFile(index, []byte("the dump tool's list"), 0o644)
	infos := filepath.Join(t.TempDir(), "info.json")
	say := func(backups string) {
		os.WriteFile(infos, []byte(`{"Iron Harbor": {"kind": "folder", "title_id": "PPSA10002", "original_size": 100,
			"completeness": {"checkable": true, "source": "dump_index", "listed": 95, "present": 95, "missing": 0,
			"dump_backups": 2, "backup_paths": [`+backups+`]}}}`), 0o644)
	}
	say(`"eboot_decrypted.self.bak_20261212_101500", "Media/config.ini.bak"`)
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, infos)
	a := &App{core: os.Args[0]}
	details := func() GameDetails {
		t.Helper()
		d, err := a.Details(folder)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := details()
	if d.BackupsKey == "" || d.BackupsPrint == "" || d.BackupsHidden {
		t.Fatalf("before: %q %q %v", d.BackupsKey, d.BackupsPrint, d.BackupsHidden)
	}
	if err := a.HideDumpBackups(d.BackupsKey, d.BackupsPrint); err != nil {
		t.Fatal(err)
	}
	if d := details(); !d.BackupsHidden || d.Completeness.DumpBackups != 2 || len(d.Completeness.BackupPaths) != 2 {
		t.Fatalf("hidden: %v %+v", d.BackupsHidden, d.Completeness)
	}
	// the page saves its settings whole, with none of them (or old ones): the hide stays
	page := a.GetSettings()
	page.HiddenDumpBackups = nil
	page.Level = 7
	if err := a.SetSettings(page); err != nil {
		t.Fatal(err)
	}
	if got := a.GetSettings(); got.Level != 7 || got.HiddenDumpBackups[d.BackupsKey] != d.BackupsPrint {
		t.Fatalf("after the page saved: %+v", got)
	}
	if !details().BackupsHidden {
		t.Fatal("the page's save showed them again")
	}
	// the same list in another order is the same list
	say(`"Media/config.ini.bak", "eboot_decrypted.self.bak_20261212_101500"`)
	if !details().BackupsHidden {
		t.Error("another order showed them again")
	}
	// another list: shown again, as it is not the one the user saw
	say(`"Media/config.ini.bak", "sce_module/libc_decrypted.sprx.bak"`)
	if details().BackupsHidden {
		t.Error("another list stays hidden")
	}
	say(`"eboot_decrypted.self.bak_20261212_101500", "Media/config.ini.bak"`)
	if err := a.ShowDumpBackups(d.BackupsKey); err != nil {
		t.Fatal(err)
	}
	if details().BackupsHidden {
		t.Error("shown again: still hidden")
	}
	if got := a.GetSettings(); len(got.HiddenDumpBackups) != 0 {
		t.Errorf("shown again, still kept: %+v", got.HiddenDumpBackups)
	}
	// nothing of the game was written
	if data, _ := os.ReadFile(index); string(data) != "the dump tool's list" {
		t.Errorf("the dump tool's list changed: %q", data)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 1 {
		t.Errorf("the folder has %d entries", len(entries))
	}
}

// A settings file of before has no HiddenDumpBackups: nothing is hidden, and it loads as it was.
func TestDumpBackupsOldSettings(t *testing.T) {
	folder := t.TempDir()
	useSettings(t, folder)
	if err := os.WriteFile(filepath.Join(folder, "settings.json"), []byte(`{"Theme":"dark","Level":7}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := settings.Load()
	if err != nil || got.Theme != "dark" || got.Level != 7 || got.HiddenDumpBackups != nil {
		t.Fatalf("%+v, %v", got, err)
	}
	if got.DumpBackupsHidden("p5z:00112233445566778899aabbccddeeff", "2:abc") {
		t.Error("hidden with nothing kept")
	}
}

// Compact gives the copy of a .p5z a new archive_id: what was removed from Details goes over to it. In its place, the
// .p5z as it was is gone and so is its entry; to another folder, the .p5z stays and keeps its own. A .p5z with nothing
// removed, or a copy that keeps its key, saves nothing.
func TestDumpBackupsFollowCompact(t *testing.T) {
	folder, games, other := t.TempDir(), t.TempDir(), t.TempDir()
	useSettings(t, folder)
	p5z := filepath.Join(games, "Iron Harbor.p5z")
	os.WriteFile(p5z, []byte("a .p5z"), 0o644)
	infos := filepath.Join(t.TempDir(), "info.json")
	say := func(id string) {
		os.WriteFile(infos, []byte(`{"Iron Harbor.p5z": {"kind": "p5z", "title_id": "PPSA10002", "archive_id": "`+id+`"}}`), 0o644)
	}
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, infos)
	const old, made = "00112233445566778899aabbccddeeff", "ffeeddccbbaa99887766554433221100"
	hidden := func() map[string]string {
		t.Helper()
		s, err := settings.Load()
		if err != nil {
			t.Fatal(err)
		}
		return s.HiddenDumpBackups
	}
	plan := jobs.Plan{Item: jobs.Item{Path: p5z, Kind: "p5z"}, Out: p5z}
	carrier := compactCarrier(os.Args[0])

	// nothing removed: nothing to tell, nothing saved
	say(old)
	if carry := carrier(0, plan); carry != nil {
		t.Fatal("something to carry with nothing removed")
	}
	if _, err := os.Stat(filepath.Join(folder, "settings.json")); err == nil {
		t.Fatal("saved with nothing to carry")
	}

	// in its place
	a := &App{core: os.Args[0]}
	if err := a.HideDumpBackups("p5z:"+old, "2:abc"); err != nil {
		t.Fatal(err)
	}
	carry := carrier(0, plan)
	say(made)
	carry(p5z)
	if got := hidden(); len(got) != 1 || got["p5z:"+made] != "2:abc" {
		t.Fatalf("in its place: %v", got)
	}

	// to another folder: both
	copied := filepath.Join(other, "Iron Harbor.p5z")
	os.WriteFile(copied, []byte("its copy"), 0o644)
	carry = carrier(0, jobs.Plan{Item: jobs.Item{Path: p5z, Kind: "p5z"}, Out: copied})
	say(old)
	carry(copied)
	if got := hidden(); len(got) != 2 || got["p5z:"+made] != "2:abc" || got["p5z:"+old] != "2:abc" {
		t.Fatalf("to another folder: %v", got)
	}

	// a copy that keeps the key it had changes nothing
	carry = carrier(0, plan)
	carry(p5z)
	if got := hidden(); len(got) != 2 {
		t.Errorf("the same key: %v", got)
	}
}

// Remove from the file… (#9): the engine takes the dump backups out of the .p5z's list (drop-backups, nothing else on its
// line: no passcode), the window says how many, and what was removed from Details of that file goes, as its backups
// are gone. The repair data that were its own before are of the file as it was: they are deleted, and said. Refused while a queue or
// a tool runs, and the engine's refusals come back: a code as it is, else what the engine said.
func TestDropDumpBackups(t *testing.T) {
	folder, games := t.TempDir(), t.TempDir()
	useSettings(t, folder)
	t.Setenv(fakecore.Env, "drops")
	calls := filepath.Join(t.TempDir(), "calls.txt")
	t.Setenv(fakecore.CallsEnv, calls)
	p5z := filepath.Join(games, "Iron Harbor.p5z")
	os.WriteFile(p5z, []byte("a .p5z"), 0o644)
	a := &App{core: os.Args[0]}
	const key = "p5z:00112233445566778899aabbccddeeff"
	if err := a.HideDumpBackups(key, "2:abc"); err != nil {
		t.Fatal(err)
	}
	if err := a.HideDumpBackups("p5z:ffeeddccbbaa99887766554433221100", "1:def"); err != nil {
		t.Fatal(err)
	}
	got, err := a.DropDumpBackups(p5z, key)
	if err != nil || got.Removed != 2 || got.RepairRemoved || got.RepairStale {
		t.Fatalf("dropped: %+v %v", got, err)
	}
	if data, _ := os.ReadFile(p5z); string(data) != "a .p5z+dropped" {
		t.Errorf("the .p5z: %q", data)
	}
	if said, _ := os.ReadFile(calls); strings.TrimSpace(string(said)) != "drop-backups\t"+p5z+"\t--progress\tjson\t--control\tstdin" {
		t.Errorf("the engine was called with %q", said)
	}
	saved, err := settings.Load()
	if err != nil || len(saved.HiddenDumpBackups) != 1 || saved.HiddenDumpBackups[key] != "" {
		t.Errorf("what was removed from Details: %v %v", saved.HiddenDumpBackups, err)
	}

	// none to remove: nothing written, nothing said of the repair data
	none := filepath.Join(games, "none.p5z")
	os.WriteFile(none, []byte("clean"), 0o644)
	if got, err := a.DropDumpBackups(none, ""); err != nil || got.Removed != 0 {
		t.Errorf("none: %+v %v", got, err)
	}

	// repair data of its own before: of the file as it was, deleted
	protected := filepath.Join(games, "protected.p5z")
	os.WriteFile(protected, bytes.Repeat([]byte("p5z"), 5000), 0o644)
	if _, err := par2test.Write(protected, filepath.Base(protected), 4096, 5); err != nil {
		t.Fatal(err)
	}
	if got, err := a.DropDumpBackups(protected, ""); err != nil || got.Removed != 2 || !got.RepairRemoved || got.RepairStale {
		t.Errorf("with repair data: %+v %v", got, err)
	}
	if left := par2.Files(protected); len(left) != 0 {
		t.Errorf("repair data left: %v", left)
	}
	// repair data of another file there are never touched
	other := filepath.Join(games, "other.p5z")
	os.WriteFile(other, []byte("another .p5z"), 0o644)
	if _, err := par2test.Write(other, filepath.Base(other), 4096, 5); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(other, []byte("another .p5z, changed since"), 0o644)
	if got, err := a.DropDumpBackups(other, ""); err != nil || got.RepairRemoved || got.RepairStale || len(par2.Files(other)) == 0 {
		t.Errorf("with repair data of another file: %+v %v %v", got, err, par2.Files(other))
	}

	// the engine's refusals
	busy := filepath.Join(games, "busy.p5z")
	os.WriteFile(busy, []byte("held"), 0o644)
	if _, err := a.DropDumpBackups(busy, key); err == nil || err.Error() != "busy" {
		t.Errorf("busy: %v", err)
	}
	bad := filepath.Join(games, "bad.p5z")
	os.WriteFile(bad, []byte("odd list"), 0o644)
	if _, err := a.DropDumpBackups(bad, key); err == nil || !strings.Contains(err.Error(), "cannot be written again") {
		t.Errorf("refused: %v", err)
	}
	if data, _ := os.ReadFile(bad); string(data) != "odd list" {
		t.Errorf("a refused .p5z changed: %q", data)
	}

	// not while a queue or a tool runs
	a.queue = &queue{}
	if _, err := a.DropDumpBackups(p5z, key); !errors.Is(err, errBusy) {
		t.Errorf("with a queue: %v", err)
	}
	a.queue = nil
	_, done, err := a.startTool()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DropDumpBackups(p5z, key); !errors.Is(err, errBusy) {
		t.Errorf("with a tool: %v", err)
	}
	done()
	if data, _ := os.ReadFile(p5z); string(data) != "a .p5z+dropped" {
		t.Errorf("the .p5z changed while busy: %q", data)
	}
}
