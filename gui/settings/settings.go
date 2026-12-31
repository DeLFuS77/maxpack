// SPDX-License-Identifier: GPL-3.0-or-later

// Package settings keeps what the user chose between runs: language, theme, mode, level, the
// runtime of ampr-emu-ng, the last destination, what becomes of the originals, the priority of the
// engine, the names of the files, the threads it compresses with, the repair data of a .p5z and the
// passcode of PS5 packages, the console a .p5z is sent to, the folder watched, how the end of a queue
// is told, whether MaxPack looks for new versions and how many queues History keeps.
package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/atomicfile"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/portable"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// Languages are the languages of the window, by their code, the same as the page of MaxPack on the
// console has (the order is the one of Settings).
var Languages = []string{"en", "ru", "zh", "de", "es", "fr", "ja", "pt", "it", "ko", "ar"}

// ValidLang tells whether code is one of the languages of the window.
func ValidLang(code string) bool {
	for _, l := range Languages {
		if l == code {
			return true
		}
	}
	return false
}

// SystemLang is the language of the system when the window has it, by the base of its tag
// (pt-BR and pt_BR.UTF-8 are pt, zh-Hant-TW is zh), else English.
func SystemLang() string { return baseLang(system.Language()) }

// baseLang is the language of a tag of the system ("es-ES", "pt_BR.UTF-8", "zh-Hant-TW"), when the
// window has it, else English.
func baseLang(tag string) string {
	tag = strings.ToLower(tag)
	if i := strings.IndexAny(tag, "-_.@"); i >= 0 {
		tag = tag[:i]
	}
	if ValidLang(tag) {
		return tag
	}
	return "en"
}

// Settings is what is remembered.
type Settings struct {
	Lang     string // one of Languages, or "" when none was chosen: the language of the system
	Theme    string // "system", "light" or "dark"
	Runtime  string
	LastDest string
	// Mode is what Convert all to starts with and what the watched folder packs to: an .exfat, a .p5z or a folder
	// (validMode); Convert all to an original dump is never saved
	Mode jobs.Mode
	// ExfatMigrated marks a file of MaxPack 1.3.0 on: a Mode of "p5z" from before was moved to
	// "exfat" once (Load, in memory only); Save always writes true
	ExfatMigrated bool
	Level         int
	// DeleteOriginals is what Compress starts with: each original goes once its new one is made,
	// verified and in its place; to the recycle bin, or for good with DeletePermanently
	DeleteOriginals   bool
	DeletePermanently bool
	// LowPriority runs the engine below the other programs, so the PC stays usable
	LowPriority bool
	// NameTemplate names a .p5z and an unpacked original (jobs.NameOf)
	NameTemplate string
	// Threads are the threads Compress gives the engine, from Measure this PC; 0 is all the CPU's
	Threads int
	// RepairData gives each .p5z Compress makes repair data (a PAR2 set next to it), of
	// RepairPercent of it: 1, 5 or 10, kept also while it is off
	RepairData    bool
	RepairPercent int
	// Passcode is the one the engine opens a PS5 debug package (.pkg) with when it was not made
	// with the default (32 zeros): 32 printable characters, or "" for the default
	Passcode string
	// KeepLeftovers keeps in what Compress makes what dump tools leave behind (a decrypted/ folder,
	// *.auth_info); off by default, so it is left out when the game's own list of the original
	// package's files proves it is not the game's (jobs.Options.KeepLeftovers)
	KeepLeftovers bool
	// KeepPacks keeps the packs of a game packed already with zstd packs when Compress compresses it
	// (jobs.Options.KeepPacks): faster; off by default, so it is compressed again, which is smaller
	KeepPacks bool
	// ConsoleIP is the address of MaxPack for the console a .p5z is sent to (an IPv4 address, with
	// ":port" when it is not 8095) and ConsoleCode the pairing code it shows (6 digits); "" for none.
	// The code goes only to the engine, in its environment: never into a log or a report
	ConsoleIP   string
	ConsoleCode string
	// SavesFolder is where the Saves section keeps backups on this PC; "" for Documents\MaxPack\Saves.
	SavesFolder string
	// WatchOn watches WatchFolder while the window is open: what arrives in it is compressed with the
	// settings of Compress, and with WatchSend each .p5z made goes to the console too. Off by default
	WatchOn     bool
	WatchFolder string
	WatchSend   bool
	// LibraryFolder is the folder whose .p5z the Console tab lists, first level only; "" for none.
	// Normalized: trimmed, and "" unless it is an absolute path
	LibraryFolder string
	// QuietEnd tells the end of a queue with neither a sound nor a notice of the system; off by default,
	// so both come when a queue ends while the window is not in front
	QuietEnd bool
	// UpdateCheck looks for a new version of MaxPack once each time it starts (see update.go); off by
	// default, and until it is on MaxPack does not go on the internet
	UpdateCheck bool
	// StoreCovers takes the covers of the games of the Saves section that have none (a game the console no longer
	// has installed) from the PlayStation Store, which then learns their title ids; off by default
	StoreCovers bool
	// HistoryKeep is how many queues History keeps, the newest: 100, 500, 1000, or 0 for all of them
	HistoryKeep int
	// HiddenDumpBackups (#8) are the files whose dump backups the user removed from Details: for each file, by its
	// key (see backupsKey in the window), the fingerprint of the list of backups it had then (BackupsPrint). The
	// file itself is never changed. Only the window writes it (HideDumpBackups, ShowDumpBackups): SetSettings keeps
	// the one saved, whatever the page sends. A file of before has none: nothing is hidden
	HiddenDumpBackups map[string]string `json:",omitempty"`
}

const fileName = "settings.json"

// defaultHistoryKeep is how many queues History keeps when none was chosen.
const defaultHistoryKeep = 500

// Dir is where the settings live: the portable folder next to the program when there is one,
// else MaxPack in the folder of the settings of the user (a variable so the tests can move it).
var Dir = portable.DataFolder

// Defaults are the settings of a first run: no language chosen (the system's), the system theme,
// an .exfat image per game, level 19, the originals kept, the normal priority, the names of before, and
// no repair data (5 % when it is turned on).
func Defaults() Settings {
	return Settings{Theme: "system", Mode: jobs.ModeExfat, ExfatMigrated: true, Level: 19, NameTemplate: jobs.DefaultTemplate, RepairPercent: par2.DefaultPercent, HistoryKeep: defaultHistoryKeep}
}

// EffectiveLang is the language the window speaks: the one chosen, else the one of the system,
// else English.
func (s Settings) EffectiveLang() string {
	if ValidLang(s.Lang) {
		return s.Lang
	}
	return SystemLang()
}

// validMode tells whether a saved Mode is one Settings keeps: only what packs a game (exfat, p5z, ffpkg, ffpfs, ffpfsc,
// pkg, folder). Any other (original, console or verify, which windows before Convert saved) reads as the default, exfat,
// in memory: the file is not written for it.
func validMode(m jobs.Mode) bool {
	switch m {
	case jobs.ModeExfat, jobs.ModeP5z, jobs.ModeFfpkg, jobs.ModeFfpfs, jobs.ModeFfpfsc, jobs.ModePkg, jobs.ModeFolder:
		return true
	}
	return false
}

// Normalize puts the defaults in place of every field that is not valid.
func (s Settings) Normalize() Settings {
	d := Defaults()
	if !ValidLang(s.Lang) {
		s.Lang = d.Lang
	}
	if s.Theme != "system" && s.Theme != "light" && s.Theme != "dark" {
		s.Theme = d.Theme
	}
	if !validMode(s.Mode) {
		s.Mode = d.Mode
	}
	if s.Level < 1 || s.Level > 22 {
		s.Level = d.Level
	}
	if jobs.ValidTemplate(s.NameTemplate) != nil {
		s.NameTemplate = d.NameTemplate
	}
	if s.Threads < 0 || s.Threads > 1024 {
		s.Threads = d.Threads
	}
	if !par2.ValidPercent(s.RepairPercent) {
		s.RepairPercent = d.RepairPercent
	}
	if s.Passcode != "" && !core.ValidPasscode(s.Passcode) {
		s.Passcode = d.Passcode
	}
	if s.HistoryKeep < 0 {
		s.HistoryKeep = d.HistoryKeep
	}
	s.ConsoleIP = strings.TrimSpace(s.ConsoleIP)
	if !ValidConsoleIP(s.ConsoleIP) {
		s.ConsoleIP = ""
	}
	if !ValidConsoleCode(s.ConsoleCode) {
		s.ConsoleCode = ""
	}
	if s.WatchFolder = strings.TrimSpace(s.WatchFolder); s.WatchFolder == "" {
		s.WatchOn = false
	}
	if s.LibraryFolder = strings.TrimSpace(s.LibraryFolder); !filepath.IsAbs(s.LibraryFolder) {
		s.LibraryFolder = ""
	}
	s.HiddenDumpBackups = normalHidden(s.HiddenDumpBackups)
	return s
}

// maxHiddenField is the longest key or fingerprint of HiddenDumpBackups kept: anything longer is not one.
const maxHiddenField = 4096

// normalHidden is a HiddenDumpBackups with only what can be one: a key and a fingerprint, neither empty nor too long;
// nil when none is left. It is a copy: the map given is not changed.
func normalHidden(hidden map[string]string) map[string]string {
	var out map[string]string
	for key, print := range hidden {
		if key == "" || print == "" || len(key) > maxHiddenField || len(print) > maxHiddenField {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[key] = print
	}
	return out
}

// DumpBackupsHidden tells whether the dump backups of the file of key are removed from Details (#8): only while the
// engine says the same list of them the user saw when they were (print, its fingerprint). A key or a fingerprint
// that is empty is never hidden: a file with no key, or no backups.
func (s Settings) DumpBackupsHidden(key, print string) bool {
	return key != "" && print != "" && s.HiddenDumpBackups[key] == print
}

// ValidConsoleIP tells whether ip is an address the engine sends to: four numbers of 0 to 255 with dots,
// and maybe ":port" (1 to 65535), none with a leading zero (the engine refuses them). "" is valid: no console.
func ValidConsoleIP(ip string) bool {
	if ip == "" {
		return true
	}
	host, port, hasPort := strings.Cut(ip, ":")
	if hasPort {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strings.TrimLeft(port, "0123456789") != "" || port[0] == '0' {
			return false
		}
	}
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || part == "" || len(part) > 3 || n < 0 || n > 255 || strings.TrimLeft(part, "0123456789") != "" ||
			(len(part) > 1 && part[0] == '0') {
			return false
		}
	}
	return true
}

// ValidConsoleCode tells whether code is a pairing code: 6 digits. "" is valid: none given.
func ValidConsoleCode(code string) bool {
	if code == "" {
		return true
	}
	if len(code) != 6 {
		return false
	}
	return strings.Trim(code, "0123456789") == ""
}

func path() (string, error) {
	folder, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(folder, fileName), nil
}

// Load reads the settings. Without a file, or with a broken one, the fields not there or not
// valid are the defaults: it fails only if the file cannot be read for some other reason.
func Load() (Settings, error) {
	file, err := path()
	if err != nil {
		return Defaults(), err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), err
	}
	// field by field, so one bad field does not take the others with it
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return Defaults(), nil
	}
	s := Settings{}
	read := func(name string, into any) {
		if raw, ok := fields[name]; ok {
			json.Unmarshal(raw, into)
		}
	}
	read("Lang", &s.Lang)
	read("Theme", &s.Theme)
	read("Runtime", &s.Runtime)
	read("LastDest", &s.LastDest)
	read("Mode", &s.Mode)
	read("ExfatMigrated", &s.ExfatMigrated)
	read("Level", &s.Level)
	read("DeleteOriginals", &s.DeleteOriginals)
	read("DeletePermanently", &s.DeletePermanently)
	read("LowPriority", &s.LowPriority)
	read("NameTemplate", &s.NameTemplate)
	read("Threads", &s.Threads)
	read("RepairData", &s.RepairData)
	read("RepairPercent", &s.RepairPercent)
	read("Passcode", &s.Passcode)
	read("KeepLeftovers", &s.KeepLeftovers)
	read("KeepPacks", &s.KeepPacks)
	read("ConsoleIP", &s.ConsoleIP)
	read("ConsoleCode", &s.ConsoleCode)
	read("SavesFolder", &s.SavesFolder)
	read("WatchOn", &s.WatchOn)
	read("WatchFolder", &s.WatchFolder)
	read("WatchSend", &s.WatchSend)
	read("LibraryFolder", &s.LibraryFolder)
	read("QuietEnd", &s.QuietEnd)
	read("UpdateCheck", &s.UpdateCheck)
	read("StoreCovers", &s.StoreCovers)
	// a file from before History has none, and 0 means all of them: it gets the default
	s.HistoryKeep = defaultHistoryKeep
	read("HistoryKeep", &s.HistoryKeep)
	read("HiddenDumpBackups", &s.HiddenDumpBackups)
	// a file of before 1.3.0 made .p5z the default: it reads .exfat once, in memory; the next save
	// writes the marker, so a .p5z chosen from then on stays
	if !s.ExfatMigrated {
		if s.Mode == jobs.ModeP5z {
			s.Mode = jobs.ModeExfat
		}
		s.ExfatMigrated = true
	}
	return s.Normalize(), nil
}

// Save writes the settings whole or not at all: a temporary file, then renamed over the old one. A Mode that is not
// kept (validMode) does not replace the one saved.
func Save(s Settings) error {
	file, err := path()
	if err != nil {
		return err
	}
	s.ExfatMigrated = true
	// a Mode Settings does not keep (Convert all to an original dump) is never saved as another: the one saved stays
	if !validMode(s.Mode) {
		saved, _ := Load()
		s.Mode = saved.Mode
	}
	data, err := json.MarshalIndent(s.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(file, data, 0o600)
}
