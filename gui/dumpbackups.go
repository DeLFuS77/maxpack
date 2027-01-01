// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// Remove from Details (#8): the dump backups a game's Details lists against the dump tool's list (Completeness.DumpBackups,
// #7) can be folded away for that file, by the user, once they saw the list. Nothing of the file changes: neither the
// game nor its ampr_emu.index (the dump must still unpack bit for bit). The window remembers it in its settings
// (settings.HiddenDumpBackups), by the file's key and the fingerprint of the list of backups it had then: when the
// engine says another list of them for that file, the row is shown again. It folds that one row of Details only: the
// verdict, the other facts, the report, History and Verify say what they said.

// archiveID is the id of a .p5z as info --json says it: 32 hex digits.
var archiveID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// backupsKey is what the hide of a file's dump backups is remembered by, "" for a file that cannot have one.
//
// The decision: a .p5z by its archive_id, which its index records and which stays when the file is moved, renamed or
// copied (a copy is the same archive, with the same backups), so the hide goes with it. A .p5z whose index does not
// give one, and any other file (an image), by its path, size and date: another file there, or that one changed, is
// another key, and its row is shown. A folder by its path only: its date changes with anything written into it, and a
// walk through every file of a dump to sign it is not worth it here, as the fingerprint of the backups already tells a
// list that changed. A path is cleaned, and on Windows compared without case, as its file system does.
func backupsKey(path string, info map[string]any) string {
	// an id of zeros is no file's own (an image without packs has one): it goes by its path
	if id, _ := info["archive_id"].(string); archiveID.MatchString(id) && strings.Trim(id, "0") != "" {
		return "p5z:" + id
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	abs = filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	stat, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if stat.IsDir() {
		return "folder:" + abs
	}
	return "file:" + strconv.FormatInt(stat.Size(), 10) + ":" + strconv.FormatInt(stat.ModTime().UnixNano(), 10) + ":" + abs
}

// backupsPrint is the fingerprint of the dump backups the engine says of a game: how many, and a hash of their paths
// sorted (each ended by a zero byte, which no path has); "" when it says none, or not against the dump tool's list.
func backupsPrint(c *jobs.Completeness) string {
	if !c.DumpTool() || c.DumpBackups == 0 {
		return ""
	}
	paths := append([]string{}, c.BackupPaths...)
	sort.Strings(paths)
	hash := sha256.New()
	for _, p := range paths {
		hash.Write([]byte(p))
		hash.Write([]byte{0})
	}
	return strconv.FormatUint(c.DumpBackups, 10) + ":" + hex.EncodeToString(hash.Sum(nil)[:16])
}

// dumpBackupsView fills in what the card of Details needs of a game's dump backups: their key and fingerprint, and
// whether the user removed them from Details. Nothing for a game with none.
func dumpBackupsView(details *GameDetails, info map[string]any) {
	fp := backupsPrint(details.Completeness)
	if fp == "" {
		return
	}
	key := backupsKey(details.Path, info)
	if key == "" {
		return
	}
	saved, _ := settings.Load()
	details.BackupsKey, details.BackupsPrint, details.BackupsHidden = key, fp, saved.DumpBackupsHidden(key, fp)
}

// HideDumpBackups removes from Details the dump backups of the file of key, as the list of them with fingerprint
// fp (Remove from Details): it is kept in the settings, and the file is not changed.
func (a *App) HideDumpBackups(key, fp string) error {
	if key == "" || fp == "" {
		return nil
	}
	// a settings file that cannot be read is not saved over with the defaults
	saved, err := settings.Load()
	if err != nil {
		return err
	}
	hidden := map[string]string{}
	for k, v := range saved.HiddenDumpBackups {
		hidden[k] = v
	}
	hidden[key] = fp
	saved.HiddenDumpBackups = hidden
	return settings.Save(saved)
}

// ShowDumpBackups shows again in Details the dump backups of the file of key (Show the dump backups again).
func (a *App) ShowDumpBackups(key string) error {
	saved, err := settings.Load()
	if err != nil {
		return err
	}
	if _, ok := saved.HiddenDumpBackups[key]; !ok {
		return nil
	}
	hidden := map[string]string{}
	for k, v := range saved.HiddenDumpBackups {
		if k != key {
			hidden[k] = v
		}
	}
	saved.HiddenDumpBackups = hidden
	return settings.Save(saved)
}

// compactCarrier is what a queue of Compact tells of each .p5z (jobs.Runner.OnCompact): the copy of a .p5z has a new
// archive_id, so what the user removed from Details of the .p5z goes over to the copy's key once it is in its place.
// Compacted in its place, the .p5z as it was is gone, and so is its entry; to another folder, the .p5z stays and keeps
// its own. The key of the .p5z is read before it is compacted, and only when something was removed of a file at all.
// With drop (Remove from the file…, #9) the copy has no dump backups: nothing goes over to it, and the entry of the
// .p5z goes once the copy is in its place.
func compactCarrier(engine string, drop bool) func(i int, p jobs.Plan) func(to string) {
	return func(_ int, p jobs.Plan) func(to string) {
		saved, err := settings.Load()
		if err != nil || len(saved.HiddenDumpBackups) == 0 {
			return nil
		}
		info, err := core.Info(engine, p.Item.Path)
		if err != nil {
			return nil
		}
		old := backupsKey(p.Item.Path, info)
		if saved.HiddenDumpBackups[old] == "" {
			return nil
		}
		return func(to string) {
			info, err := core.Info(engine, to)
			if err != nil {
				return
			}
			key := backupsKey(to, info)
			if !drop && (key == "" || key == old) {
				return
			}
			// a settings file that cannot be read is not saved over with the defaults
			saved, err := settings.Load()
			if err != nil || saved.HiddenDumpBackups[old] == "" {
				return
			}
			hidden := map[string]string{}
			for k, v := range saved.HiddenDumpBackups {
				hidden[k] = v
			}
			if drop {
				if !samePath(p.Item.Path, to) {
					return
				}
			} else {
				hidden[key] = hidden[old]
			}
			if samePath(p.Item.Path, to) {
				delete(hidden, old)
			}
			saved.HiddenDumpBackups = hidden
			settings.Save(saved)
		}
	}
}

// samePath tells whether a and b are the same path, without case on Windows as its file system does.
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
