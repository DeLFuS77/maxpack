// SPDX-License-Identifier: GPL-3.0-or-later

package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/portable"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

func useFolder(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "datos")
	old := Dir
	Dir = func() (string, error) { return folder, nil }
	t.Cleanup(func() { Dir = old })
	return folder
}

func TestSettingsRoundtrip(t *testing.T) {
	useFolder(t)
	want := Settings{Lang: "en", Theme: "dark", Runtime: `C:\emu\runtime.elf`, LastDest: `D:\Juegos`, Mode: "folder", Level: 7, NameTemplate: "{title} [{id}]", ExfatMigrated: true,
		RepairData: true, RepairPercent: 10, KeepLeftovers: true, KeepPacks: true}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; expected %+v", got, err, want)
	}
}

func TestSettingsDefaults(t *testing.T) {
	useFolder(t)
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// no language chosen: the window speaks the one of the system (English when it has none)
	if got.Mode != "exfat" || !got.ExfatMigrated || got.Level != 19 || got.Lang != "" || got.Theme != "system" || got.KeepLeftovers || got.KeepPacks {
		t.Fatalf("default: %+v", got)
	}
	if lang := got.EffectiveLang(); lang != SystemLang() || !ValidLang(lang) {
		t.Fatalf("language of a first run: %q", lang)
	}
}

func TestSettingsCorruptFallsBack(t *testing.T) {
	folder := useFolder(t)
	os.MkdirAll(folder, 0o755)
	file := filepath.Join(folder, "settings.json")
	// partial and with bad values: the good ones stay, the bad ones go to the defaults
	os.WriteFile(file, []byte(`{"Theme":"dark","Level":99,"Mode":"nada","Lang":"xx","LastDest":"E:\\x"}`), 0o644)
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" || got.LastDest != `E:\x` || got.Level != 19 || got.Mode != "exfat" || got.Lang != "" {
		t.Fatalf("partial: %+v", got)
	}
	os.WriteFile(file, []byte(`{ esto no es json`), 0o644)
	got, err = Load()
	if err != nil || got.Level != 19 || got.Theme != "system" {
		t.Fatalf("broken: %+v, %v", got, err)
	}
	os.WriteFile(file, []byte(`{"Level":"diez","Theme":5}`), 0o644)
	got, err = Load()
	if err != nil || got.Level != 19 || got.Theme != "system" {
		t.Fatalf("tipos malos: %+v, %v", got, err)
	}
}

// The threads a measure found are kept; 0 is all the CPU's (the default), and a count the engine
// does not take goes back to it.
func TestSettingsThreads(t *testing.T) {
	folder := useFolder(t)
	if got, _ := Load(); got.Threads != 0 {
		t.Fatalf("default: %+v", got)
	}
	s := Defaults()
	s.Threads = 24
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(); got.Threads != 24 {
		t.Fatalf("kept: %+v", got)
	}
	for _, bad := range []string{`{"Threads":-3}`, `{"Threads":5000}`, `{"Threads":"many"}`} {
		os.WriteFile(filepath.Join(folder, "settings.json"), []byte(bad), 0o644)
		if got, _ := Load(); got.Threads != 0 {
			t.Errorf("%s: %+v", bad, got)
		}
	}
}

func TestSettingsAtomicSave(t *testing.T) {
	folder := useFolder(t)
	if err := Save(Defaults()); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(folder)
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Fatalf("leftovers remain: %v", entries)
	}
}

func TestPortable(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(filepath.Dir(executable), "settings")
	if _, err := os.Stat(folder); err == nil {
		t.Skip("there is already a settings folder next to the test executable")
	}
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Skip("cannot create the folder next to the executable:", err)
	}
	defer os.RemoveAll(folder)
	if portable.Folder() == "" {
		t.Fatal("portable does not see the settings folder")
	}
	if err := Save(Settings{Lang: "es", Theme: "light", Mode: "p5z", Level: 12}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "settings.json")); err != nil {
		t.Fatalf("not saved in the portable folder: %v", err)
	}
	if got, _ := Load(); got.Level != 12 || got.Theme != "light" {
		t.Fatalf("%+v", got)
	}
}

// The language of the system by its base: the tag of Windows (pt-BR), of the others (es_ES.UTF-8,
// C) and of the languages the window does not have.
func TestBaseLang(t *testing.T) {
	for tag, want := range map[string]string{
		"es-ES": "es", "pt-BR": "pt", "pt_BR.UTF-8": "pt", "zh-Hans-CN": "zh", "zh_TW": "zh", "ar-EG": "ar",
		"ja-JP": "ja", "ko-KR": "ko", "ru-RU": "ru", "de_DE@euro": "de", "FR-fr": "fr", "it": "it", "en-US": "en",
		"": "en", "C": "en", "POSIX": "en", "C.UTF-8": "en", "fil-PH": "en", "xx": "en",
	} {
		if got := baseLang(tag); got != want {
			t.Errorf("%q: %q, expected %q", tag, got, want)
		}
	}
	if len(Languages) != 11 {
		t.Errorf("%d languages", len(Languages))
	}
	for _, code := range Languages {
		if !ValidLang(code) {
			t.Errorf("%s is not valid", code)
		}
		if got := (Settings{Lang: code}).Normalize().Lang; got != code {
			t.Errorf("the choice of %s is lost: %q", code, got)
		}
	}
	// a choice that is not a language of the window is not a choice
	if (Settings{Lang: "xx"}).Normalize().Lang != "" || ValidLang("") {
		t.Error("an unknown language was kept")
	}
	if got := (Settings{Lang: "ja"}).EffectiveLang(); got != "ja" {
		t.Errorf("the choice is not the language: %q", got)
	}
}

// The choices of 1.0.2 are kept, and off by default: deleting the originals once checked (to the
// recycle bin unless for good), low priority, and the names of the files, today's by default.
func TestSettingsOfTheQueue(t *testing.T) {
	useFolder(t)
	got, err := Load()
	if err != nil || got.DeleteOriginals || got.DeletePermanently || got.LowPriority || got.NameTemplate != "{title} [{id}]" {
		t.Fatalf("defaults: %+v, %v", got, err)
	}
	want := Defaults()
	want.DeleteOriginals, want.DeletePermanently, want.LowPriority = true, true, true
	want.NameTemplate = "{title} [{id}] [{region}] [v{version}]"
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; expected %+v", got, err, want)
	}
	// a template that is not one goes back to the default
	for _, bad := range []string{"", "   ", "{name}", "game", "{title}/{id}"} {
		want.NameTemplate = bad
		if got := want.Normalize(); got.NameTemplate != "{title} [{id}]" {
			t.Errorf("%q: %q", bad, got.NameTemplate)
		}
	}
}

// The repair data of 1.0.4 is off by default, and 5 % is what it proposes; the percentage chosen is
// kept apart from whether it is on, and one the window does not offer goes back to 5 %.
func TestSettingsRepairData(t *testing.T) {
	folder := useFolder(t)
	got, err := Load()
	if err != nil || got.RepairData || got.RepairPercent != 5 {
		t.Fatalf("defaults: %+v, %v", got, err)
	}
	want := Defaults()
	want.RepairData, want.RepairPercent = true, 1
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; expected %+v", got, err, want)
	}
	for _, bad := range []int{0, 2, -5, 100} {
		want.RepairPercent = bad
		if got := want.Normalize(); got.RepairPercent != 5 {
			t.Errorf("%d: %d", bad, got.RepairPercent)
		}
	}
	// the settings of 1.0.3 have none: off, 5 %
	os.WriteFile(filepath.Join(folder, "settings.json"), []byte(`{"Theme":"dark","Level":12}`), 0o644)
	if got, _ := Load(); got.RepairData || got.RepairPercent != 5 || got.Level != 12 {
		t.Errorf("1.0.3: %+v", got)
	}
}

// The console a .p5z is sent to: its IP address (with a port, for a console that is not on 8095) and its
// pairing code of 6 digits, both empty by default; what is not one goes back to empty.
func TestSettingsConsole(t *testing.T) {
	useFolder(t)
	if got, _ := Load(); got.ConsoleIP != "" || got.ConsoleCode != "" {
		t.Fatalf("defaults: %+v", got)
	}
	want := Defaults()
	want.ConsoleIP, want.ConsoleCode = "192.168.1.20", "004213"
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; expected %+v", got, err, want)
	}
	for ip, ok := range map[string]bool{"192.168.1.20": true, "10.0.0.5:8095": true, " 192.168.1.20 ": true, "": true, "192.168.1": false,
		"256.1.1.1": false, "console.local": false, "192.168.1.20:0": false, "192.168.1.20:99999": false, "1.2.3.4/24": false,
		"010.0.0.5": false, "192.168.01.20": false, "10.0.0.5:08095": false, "10.0.0.0": true} {
		s := Defaults()
		s.ConsoleIP = ip
		if got := s.Normalize().ConsoleIP; (got != "") != (ok && ip != "") || (ok && got != strings.TrimSpace(ip)) {
			t.Errorf("%q: %q", ip, got)
		}
	}
	for code, ok := range map[string]bool{"482913": true, "000000": true, "12345": false, "1234567": false, "12a456": false, "": true} {
		s := Defaults()
		s.ConsoleCode = code
		if got := s.Normalize().ConsoleCode; (got == code) != ok {
			t.Errorf("%q: %q", code, got)
		}
	}
}

// The watched folder is off by default, with no folder; on, it keeps its folder and whether what it
// makes goes to the console too.
func TestSettingsWatch(t *testing.T) {
	useFolder(t)
	if got, _ := Load(); got.WatchOn || got.WatchFolder != "" || got.WatchSend {
		t.Fatalf("defaults: %+v", got)
	}
	want := Defaults()
	want.WatchOn, want.WatchFolder, want.WatchSend = true, `D:\Dumps`, true
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; expected %+v", got, err, want)
	}
	// on with no folder is off
	want.WatchFolder = "  "
	if got := want.Normalize(); got.WatchOn || got.WatchFolder != "" {
		t.Errorf("no folder: %+v", got)
	}
}

// The end of a queue makes a sound and a notice by default (QuietEnd off), and MaxPack looks for new versions
// only once it is turned on (UpdateCheck off by default); both are kept.
func TestSettingsEndAndUpdates(t *testing.T) {
	useFolder(t)
	if got, _ := Load(); got.QuietEnd || got.UpdateCheck {
		t.Fatalf("defaults: %+v", got)
	}
	want := Defaults()
	want.QuietEnd, want.UpdateCheck = true, true
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; expected %+v", got, err, want)
	}
}

// The library folder of the Console tab is trimmed and must be an absolute path: any other is none.
func TestLibraryFolderNormalized(t *testing.T) {
	abs, err := filepath.Abs(filepath.Join(string(filepath.Separator), "games"))
	if err != nil {
		t.Fatal(err)
	}
	s := Defaults()
	s.LibraryFolder = "  " + abs + "  "
	if got := s.Normalize(); got.LibraryFolder != abs {
		t.Errorf("padded: %q, expected %q", got.LibraryFolder, abs)
	}
	s.LibraryFolder = "games"
	if got := s.Normalize(); got.LibraryFolder != "" {
		t.Errorf("relative: %q", got.LibraryFolder)
	}
	s.LibraryFolder = abs
	useFolder(t)
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || got.LibraryFolder != abs {
		t.Errorf("kept: %q, %v", got.LibraryFolder, err)
	}
}

func writeSettings(t *testing.T, folder, text string) string {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, fileName)
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestSettingsMigratesP5zOnce(t *testing.T) {
	folder := useFolder(t)
	const text = `{"Mode":"p5z","Level":7}`
	file := writeSettings(t, folder, text)
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := Load()
		if err != nil || got.Mode != "exfat" || got.Level != 7 || !got.ExfatMigrated {
			t.Fatalf("load %d: %+v, %v", i, got, err)
		}
		data, _ := os.ReadFile(file)
		after, _ := os.Stat(file)
		if string(data) != text || !after.ModTime().Equal(before.ModTime()) {
			t.Fatalf("load %d wrote the file: %q", i, data)
		}
	}
	got, _ := Load()
	got.Mode = "p5z"
	if err := Save(got); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"ExfatMigrated": true`) {
		t.Fatalf("the save did not mark it: %s", data)
	}
	for i := 0; i < 2; i++ {
		if got, err := Load(); err != nil || got.Mode != "p5z" {
			t.Fatalf("after the save, load %d: %+v, %v", i, got, err)
		}
	}
}

func TestSettingsMigrationKeepsTheRest(t *testing.T) {
	for text, want := range map[string]string{
		`{"Mode":"folder"}`:                   "folder",
		`{"Mode":"original"}`:                 "exfat",
		`{"Mode":"p5z","ExfatMigrated":true}`: "p5z",
	} {
		folder := useFolder(t)
		writeSettings(t, folder, text)
		if got, err := Load(); err != nil || string(got.Mode) != want {
			t.Fatalf("%s: %+v, %v; expected %s", text, got, err, want)
		}
	}
}

func TestSettingsSaveMarks(t *testing.T) {
	useFolder(t)
	if err := Save(Settings{Mode: "p5z"}); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || got.Mode != "p5z" || !got.ExfatMigrated {
		t.Fatalf("%+v, %v", got, err)
	}
}

// Made for (Convert all to, saved) keeps only what packs a game: .exfat, .p5z or a folder. A file of a window that
// saved its original dump, a folder unpacked for the console or Verify reads .exfat, and is not written.
func TestSettingsModeIsAPackDestination(t *testing.T) {
	for mode, want := range map[string]string{"original": "exfat", "console": "exfat", "verify": "exfat", "zzz": "exfat",
		"p5z": "p5z", "folder": "folder", "exfat": "exfat"} {
		folder := useFolder(t)
		text := `{"Mode":"` + mode + `","ExfatMigrated":true,"Level":7}`
		file := writeSettings(t, folder, text)
		before, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if err != nil || string(got.Mode) != want || got.Level != 7 {
			t.Errorf("%s: %+v, %v", mode, got, err)
		}
		data, _ := os.ReadFile(file)
		after, _ := os.Stat(file)
		if string(data) != text || !after.ModTime().Equal(before.ModTime()) {
			t.Errorf("%s: the file was written: %q", mode, data)
		}
	}
}

// A Mode Settings does not keep (Convert all to an original dump, which the page never saves) is never saved as
// another: the Mode saved before stays.
func TestSettingsSaveKeepsTheSavedMode(t *testing.T) {
	useFolder(t)
	if err := Save(Settings{Mode: "p5z", Level: 7}); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"original", "console", "per_row", ""} {
		got, _ := Load()
		got.Mode, got.Level = jobs.Mode(mode), 9
		if err := Save(got); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(); err != nil || got.Mode != "p5z" || got.Level != 9 {
			t.Errorf("%q: %+v %v", mode, got, err)
		}
	}
	// with nothing saved before, the default
	useFolder(t)
	if err := Save(Settings{Mode: "original"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(); got.Mode != "exfat" {
		t.Errorf("nothing saved before: %q", got.Mode)
	}
}

// Made for (Convert all to, saved) can be an .ffpkg: it loads as it is, and is not written again.
func TestSettingsModeFfpkg(t *testing.T) {
	folder := useFolder(t)
	file := writeSettings(t, folder, `{"Mode":"ffpkg","ExfatMigrated":true,"Level":7}`)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got.Mode != "ffpkg" || got.Level != 7 {
		t.Fatalf("%+v, %v", got, err)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("Load wrote the file:\n%s", after)
	}
}

// Made for (Convert all to, saved) can be an .ffpfs or an .ffpfsc: each loads as it is, and is not written again.
func TestSettingsModePfs(t *testing.T) {
	for _, mode := range []string{"ffpfs", "ffpfsc"} {
		folder := useFolder(t)
		file := writeSettings(t, folder, `{"Mode":"`+mode+`","ExfatMigrated":true,"Level":7}`)
		before, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if err != nil || string(got.Mode) != mode || got.Level != 7 {
			t.Fatalf("%s: %+v, %v", mode, got, err)
		}
		if after, _ := os.ReadFile(file); string(after) != string(before) {
			t.Errorf("%s: Load wrote the file:\n%s", mode, after)
		}
	}
}

// How many queues History keeps is 500 by default, also for a file that does not have it yet; 0 (all) and the
// other choices are kept, and a negative number is the default again.
func TestSettingsHistoryKeepDefault(t *testing.T) {
	useFolder(t)
	if got, _ := Load(); got.HistoryKeep != 500 || Defaults().HistoryKeep != 500 {
		t.Fatalf("no file: %+v", got)
	}
	file, _ := path()
	os.MkdirAll(filepath.Dir(file), 0o755)
	if err := os.WriteFile(file, []byte(`{"Level": 12}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(); got.HistoryKeep != 500 || got.Level != 12 {
		t.Fatalf("a file from before: %+v", got)
	}
	for _, keep := range []int{0, 100, 1000} {
		want := Defaults()
		want.HistoryKeep = keep
		if err := Save(want); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("keep %d: %+v, %v", keep, got, err)
		}
	}
	if got := (Settings{HistoryKeep: -3}).Normalize(); got.HistoryKeep != 500 {
		t.Errorf("negative: %d", got.HistoryKeep)
	}
}

// Made for (Convert all to, saved) can be a .pkg: it loads as it is, and is not written again.
func TestSettingsPkgMode(t *testing.T) {
	folder := useFolder(t)
	file := writeSettings(t, folder, `{"Mode":"pkg","ExfatMigrated":true,"Level":7}`)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got.Mode != jobs.ModePkg || got.Level != 7 {
		t.Fatalf("%+v, %v", got, err)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("Load wrote the file:\n%s", after)
	}
}

// HiddenDumpBackups (#8): kept and read back; a file of before has none and hides nothing; only the same fingerprint
// hides; what is not a key and a fingerprint goes.
func TestSettingsHiddenDumpBackups(t *testing.T) {
	folder := useFolder(t)
	s := Defaults()
	s.HiddenDumpBackups = map[string]string{"p5z:00112233445566778899aabbccddeeff": "2:aa", "": "1:bb", "folder:d:\\x": ""}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || len(got.HiddenDumpBackups) != 1 || got.HiddenDumpBackups["p5z:00112233445566778899aabbccddeeff"] != "2:aa" {
		t.Fatalf("%+v, %v", got.HiddenDumpBackups, err)
	}
	if !got.DumpBackupsHidden("p5z:00112233445566778899aabbccddeeff", "2:aa") {
		t.Error("the same list is not hidden")
	}
	for _, c := range [][2]string{{"p5z:00112233445566778899aabbccddeeff", "3:aa"}, {"p5z:00112233445566778899aabbccddeeff", ""}, {"", "2:aa"}, {"folder:other", "2:aa"}} {
		if got.DumpBackupsHidden(c[0], c[1]) {
			t.Errorf("hidden: %q", c)
		}
	}
	// a file of before: none, and nothing is hidden
	os.WriteFile(filepath.Join(folder, "settings.json"), []byte(`{"Theme":"dark"}`), 0o644)
	if got, err := Load(); err != nil || got.HiddenDumpBackups != nil || got.DumpBackupsHidden("p5z:00112233445566778899aabbccddeeff", "2:aa") {
		t.Fatalf("old file: %+v, %v", got.HiddenDumpBackups, err)
	}
	// one of another kind is not taken
	os.WriteFile(filepath.Join(folder, "settings.json"), []byte(`{"Theme":"dark","HiddenDumpBackups":["a"]}`), 0o644)
	if got, err := Load(); err != nil || got.Theme != "dark" || got.HiddenDumpBackups != nil {
		t.Fatalf("bad field: %+v, %v", got, err)
	}
	// none is not written
	if err := Save(Defaults()); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(folder, "settings.json")); strings.Contains(string(data), "HiddenDumpBackups") {
		t.Errorf("written with none: %s", data)
	}
}
