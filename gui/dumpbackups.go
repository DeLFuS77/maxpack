// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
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

// DroppedBackups is what Remove from the file… did (#9): how many dump backups left the list of the .p5z, and what became
// of the repair data that were its own before: they are of the file as it was and can no longer check or repair it (it
// grew), so they are deleted (RepairRemoved: Verify's Add repair data makes them again), or could not be (RepairStale).
type DroppedBackups struct {
	Removed       uint64
	RepairRemoved bool
	RepairStale   bool
}

// DropDumpBackups is Remove from the file… (#9): the engine takes the dump backups out of the dump tool's list the .p5z at
// path keeps (maxpack drop-backups), by appending the new list to it; the game does not change, and with none to take
// out nothing is written. It is not verified again (the engine checks what it copies and writes one small record, and
// the game's data are not touched), so it takes seconds. Then what was removed from Details of the file of key is moot and goes. It takes the one place
// a tool has, so no queue starts meanwhile, and an estimate reading the file gives way first: errBusy while a queue or
// another tool runs. A refusal of the engine is its code ("busy": another program holds the .p5z), or what it said.
func (a *App) DropDumpBackups(path, key string) (DroppedBackups, error) {
	engine, err := a.engine()
	if err != nil {
		return DroppedBackups{}, err
	}
	if err := a.engineIdle(); err != nil {
		return DroppedBackups{}, err
	}
	ctx, done, err := a.startTool()
	if err != nil {
		return DroppedBackups{}, err
	}
	defer done()
	before := par2.Inspect(path)
	var said bytes.Buffer
	result, _, err := core.RunWith(ctx, engine, []string{"drop-backups", path}, core.RunOptions{Stderr: &said}, nil)
	if err != nil {
		return DroppedBackups{}, err
	}
	if ok, _ := result.Raw["ok"].(bool); !ok {
		code, _ := result.Raw["error"].(string)
		if code != "" && code != "io" {
			return DroppedBackups{}, errors.New(code)
		}
		if words := lastError(said.String()); words != "" {
			return DroppedBackups{}, errors.New(words)
		}
		return DroppedBackups{}, errors.New("drop-backups failed")
	}
	removed, _ := result.Raw["removed"].(float64)
	out := DroppedBackups{Removed: uint64(removed)}
	if out.Removed == 0 {
		return out, nil
	}
	a.log("Dump backups removed from the file: " + strconv.FormatUint(out.Removed, 10) + ", " + path)
	if before.State == par2.StateMatch {
		out.RepairRemoved = true
		for _, file := range par2.Files(path) {
			if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
				out.RepairRemoved, out.RepairStale = false, true
			}
		}
		if out.RepairRemoved {
			a.log("Repair data of the .p5z as it was deleted: " + path)
		}
	}
	if key != "" {
		a.ShowDumpBackups(key) // nothing is left to hide
	}
	return out, nil
}

// lastError is the last "error: " line the engine wrote on stderr, without it.
func lastError(stderr string) string {
	said := ""
	for _, line := range strings.FieldsFunc(stderr, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if rest, ok := strings.CutPrefix(line, "error: "); ok {
			said = strings.TrimSpace(rest)
		}
	}
	return said
}

// compactCarrier is what a queue of Compact tells of each .p5z (jobs.Runner.OnCompact): the copy of a .p5z has a new
// archive_id, so what the user removed from Details of the .p5z goes over to the copy's key once it is in its place.
// Compacted in its place, the .p5z as it was is gone, and so is its entry; to another folder, the .p5z stays and keeps
// its own. The key of the .p5z is read before it is compacted, and only when something was removed of a file at all.
func compactCarrier(engine string) func(i int, p jobs.Plan) func(to string) {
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
			if key == "" || key == old {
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
			hidden[key] = hidden[old]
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
