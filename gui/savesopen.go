// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"path/filepath"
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
	// the copy goes to the console, unless it is there already (its name says its save and its time)
	there := false
	for _, b := range before.Backups {
		there = there || (b.Drive == "internal" && b.Name == name)
	}
	if !there {
		if r := a.SavesUpload(filepath.Join(a.SavesFolder(), name)); r.Error != "" && !(r.Error == "console" && r.Code == "exists") {
			return r
		}
	}
	made, size, r := a.savesOpenWait(name, seq)
	if r.Error != "" {
		return r
	}
	return a.SavesDownload("internal", made, size)
}

// savesOpenWait asks the console to open the copy and waits for that job to end: the name and size of the open copy
// it made. SavesStop ends the wait, and the console is told to cancel.
func (a *App) savesOpenWait(name string, seq int64) (string, int64, SavesResult) {
	ctx, done, ok := a.savesBegin()
	if !ok {
		return "", 0, SavesResult{Error: "busy"}
	}
	defer done()
	if _, r := a.savesAsk("POST", "/api/saves/open", map[string]any{"drive": "internal", "name": name}); r.Error != "" {
		return "", 0, r
	}
	// the open copy is of the same save: <title>_<save>_<user>_ and then its own time
	prefix := name[:len(name)-len("20120116-220000_x.mpsave")]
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
				// (another job that ended meanwhile is not this one's copy)
				if !savesValidName(st.Last.Name) || !strings.HasSuffix(st.Last.Name, "_o.mpsave") || !strings.HasPrefix(st.Last.Name, prefix) {
					return "", 0, SavesResult{Error: "open_failed", Message: "the console named no open copy of this save"}
				}
				return st.Last.Name, st.Last.Size, SavesResult{}
			case "cancelled":
				return "", 0, SavesResult{Error: "cancelled"}
			default:
				return "", 0, SavesResult{Error: "open_failed", Message: st.Last.Detail}
			}
		}
		if time.Now().After(deadline) {
			return "", 0, SavesResult{Error: "open_failed", Message: "the console did not finish in time"}
		}
		select {
		case <-ctx.Done():
			a.savesAskWith(context.Background(), savesAskClient, "POST", "/api/saves/cancel", nil)
			return "", 0, SavesResult{Error: "cancelled"}
		case <-time.After(savesOpenPoll):
		}
	}
}
