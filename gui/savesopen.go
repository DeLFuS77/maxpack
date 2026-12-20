// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A backup copy of another console (one Bring from another console made) is the save sealed as that console keeps
// it: the editor and the cheats cannot read it. The console MaxPack runs on can: it mounts the image and writes an
// open copy of its files (POST /api/saves/open). SavesOpenBrought does the round trip: the copy goes up, the console
// opens it, and the open copy comes down to the saves folder.

// how often the console is asked whether it finished, and for how long at most
var (
	savesOpenPoll = time.Second
	savesOpenWait = 15 * time.Minute
)

// what the console says of its saves' job: the one at work, and the last that ended
type savesJobState struct {
	Backups []struct {
		Drive string `json:"drive"`
		Name  string `json:"name"`
	} `json:"backups"`
	Job  json.RawMessage `json:"job"`
	Last *struct {
		End    string `json:"end"`
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		Seq    int64  `json:"seq"`
		Detail string `json:"detail"`
	} `json:"last"`
}

func (a *App) savesJobState() (savesJobState, SavesResult) {
	var st savesJobState
	data, r := a.savesAsk("GET", "/api/saves", nil)
	if r.Error != "" {
		return st, r
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, SavesResult{Error: "unreachable", Message: err.Error()}
	}
	return st, SavesResult{}
}

// SavesOpenBrought makes an open copy (for the editor and the cheats) of the backup copy `name` of the saves folder,
// on the console: Path is the open copy, in the saves folder. Error "open_failed" when the console could not open
// the save (Message says what it said: a console may not be able to open what another one sealed).
func (a *App) SavesOpenBrought(name string) SavesResult {
	if !savesValidName(name) || filepath.Base(name) != name || !strings.HasSuffix(name, "_x.mpsave") || len(name) <= len("20120116-220000_x.mpsave") {
		return SavesResult{Error: "bad_name"}
	}
	before, r := a.savesJobState()
	if r.Error != "" {
		return r
	}
	var seq int64 = -1
	if before.Last != nil {
		seq = before.Last.Seq
	}
	if r := a.savesOnConsole(before, name); r.Error != "" {
		return r
	}
	made, size, r := a.savesConsoleJob("/api/saves/open", map[string]any{"drive": "internal", "name": name}, name, "_o.mpsave", "open_failed", seq)
	if r.Error != "" {
		return r
	}
	return a.savesRetime(a.SavesDownload("internal", made, size))
}

// savesRetime gives a copy just brought down from the console a name with this PC's time in place of the console's
// (a console's clock may be years off): the copy is then the newest of its save here, where it is looked for, and
// what is sent to another console. The copy on the console keeps its name.
func (a *App) savesRetime(r SavesResult) SavesResult {
	if r.Error != "" || r.Path == "" {
		return r
	}
	name := filepath.Base(r.Path)
	kind := name[len(name)-len("_x.mpsave"):]
	now := time.Now().UTC()
	for i := 0; i < 1000; i++ {
		to := filepath.Join(filepath.Dir(r.Path), savesNamePrefix(name)+now.Add(time.Duration(i)*time.Second).Format("20060102-150405")+kind)
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		if !savesValidName(filepath.Base(to)) || os.Rename(r.Path, to) != nil {
			return r
		}
		r.Path = to
		return r
	}
	return r
}

// SavesBrought lists the backup copies of the saves folder that were brought from another console (their manifest
// says so): the ones Open for cheats and Prepare to send back are for.
func (a *App) SavesBrought() []string {
	out := []string{}
	matches, _ := filepath.Glob(filepath.Join(a.SavesFolder(), "*_x.mpsave"))
	for _, p := range matches {
		if savesValidName(filepath.Base(p)) && savesManifestSource(p) == "data-transfer" {
			out = append(out, filepath.Base(p))
		}
	}
	return out
}

// savesOnConsole sends a backup of the saves folder to the console, unless the console lists it already (its name
// says its save and its time).
func (a *App) savesOnConsole(st savesJobState, name string) SavesResult {
	for _, b := range st.Backups {
		if b.Drive == "internal" && b.Name == name {
			return SavesResult{}
		}
	}
	if r := a.SavesUpload(filepath.Join(a.SavesFolder(), name)); r.Error != "" && !(r.Error == "console" && r.Code == "exists") {
		return r
	}
	return SavesResult{}
}

// savesConsoleJob asks the console for a job on backups (route, body) and waits for it to end: the name and size of
// the backup it made, which must be of the same save as `of` and end in `suffix`. A job that fails gives the error
// `failed` with what the console said. SavesStop ends the wait, and the console is told to cancel.
func (a *App) savesConsoleJob(route string, body map[string]any, of, suffix, failed string, seq int64) (string, int64, SavesResult) {
	ctx, done, ok := a.savesBegin()
	if !ok {
		return "", 0, SavesResult{Error: "busy"}
	}
	defer done()
	if _, r := a.savesAsk("POST", route, body); r.Error != "" {
		return "", 0, r
	}
	// the backup made is of the same save: <title>_<save>_<user>_ and then its own time
	prefix := savesNamePrefix(of)
	deadline := time.Now().Add(savesOpenWait)
	for {
		st, r := a.savesJobState()
		if r.Error != "" {
			return "", 0, r
		}
		busy := len(st.Job) > 0 && string(st.Job) != "null"
		if !busy && st.Last != nil && st.Last.Seq != seq {
			switch st.Last.End {
			case "done":
				// (another job that ended meanwhile is not this one's)
				if !savesValidName(st.Last.Name) || !strings.HasSuffix(st.Last.Name, suffix) || !strings.HasPrefix(st.Last.Name, prefix) {
					return "", 0, SavesResult{Error: failed, Message: "the console named no copy of this save"}
				}
				return st.Last.Name, st.Last.Size, SavesResult{}
			case "cancelled":
				return "", 0, SavesResult{Error: "cancelled"}
			default:
				return "", 0, SavesResult{Error: failed, Message: st.Last.Detail}
			}
		}
		if time.Now().After(deadline) {
			return "", 0, SavesResult{Error: failed, Message: "the console did not finish in time"}
		}
		select {
		case <-ctx.Done():
			a.savesAskWith(context.Background(), savesAskClient, "POST", "/api/saves/cancel", nil)
			return "", 0, SavesResult{Error: "cancelled"}
		case <-time.After(savesOpenPoll):
		}
	}
}

// savesNamePrefix is what the names of the backups of one save of one user begin with: "<title>_<save>_<user>_".
func savesNamePrefix(name string) string {
	return name[:len(name)-len("20120116-220000_x.mpsave")]
}

// savesBroughtBase finds, in the saves folder, the backup copy a save was brought from another console as (its
// manifest says so), the newest of the same save and user as `name`; "" when there is none.
func (a *App) savesBroughtBase(name string) string {
	matches, _ := filepath.Glob(filepath.Join(a.SavesFolder(), savesNamePrefix(name)+"*_x.mpsave"))
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	for _, p := range matches {
		if savesNamePrefix(filepath.Base(p)) == savesNamePrefix(name) && savesManifestSource(p) == "data-transfer" {
			return filepath.Base(p)
		}
	}
	return ""
}

// the "source" of a backup's manifest: "data-transfer" for one brought from another console
func savesManifestSource(mpsavePath string) string {
	z, err := zip.OpenReader(mpsavePath)
	if err != nil {
		return ""
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		raw, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		var m struct {
			Source string `json:"source"`
		}
		json.Unmarshal(raw, &m)
		return m.Source
	}
	return ""
}

// SavesSealBack is the way back of SavesOpenBrought: the copy for another user `name` (one opened from a save
// brought from another console, and changed with the editor or a cheat) is put back into that save, on the
// console: Path is a new backup copy in the saves folder, which Send to another console takes. Error "no_base"
// when the saves folder has no backup copy brought from another console of that save; "seal_failed" when the
// console could not do it.
func (a *App) SavesSealBack(name string) SavesResult {
	if !savesValidName(name) || filepath.Base(name) != name || !strings.HasSuffix(name, "_o.mpsave") || len(name) <= len("20120116-220000_o.mpsave") {
		return SavesResult{Error: "bad_name"}
	}
	base := a.savesBroughtBase(name)
	if base == "" {
		return SavesResult{Error: "no_base"}
	}
	before, r := a.savesJobState()
	if r.Error != "" {
		return r
	}
	var seq int64 = -1
	if before.Last != nil {
		seq = before.Last.Seq
	}
	for _, n := range []string{base, name} {
		if r := a.savesOnConsole(before, n); r.Error != "" {
			return r
		}
	}
	made, size, r := a.savesConsoleJob("/api/saves/seal", map[string]any{"drive": "internal", "name": base, "with": name}, base, "_x.mpsave", "seal_failed", seq)
	if r.Error != "" {
		return r
	}
	return a.savesRetime(a.SavesDownload("internal", made, size))
}
