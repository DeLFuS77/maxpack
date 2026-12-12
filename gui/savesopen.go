// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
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
	if !savesValidName(name) || filepath.Base(name) != name || !strings.HasSuffix(name, "_x.mpsave") {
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
	// the copy goes to the console (one already there is the same copy: its name says its save and its time)
	if r := a.SavesUpload(filepath.Join(a.SavesFolder(), name)); r.Error != "" && !(r.Error == "console" && r.Code == "exists") {
		return r
	}
	if _, r := a.savesAsk("POST", "/api/saves/open", map[string]any{"drive": "internal", "name": name}); r.Error != "" {
		return r
	}
	deadline := time.Now().Add(savesOpenWait)
	for {
		st, r := a.savesJobState()
		if r.Error != "" {
			return r
		}
		busy := len(st.Job) > 0 && string(st.Job) != "null"
		if !busy && st.Last != nil && st.Last.Seq != seq {
			switch st.Last.End {
			case "done":
				if !savesValidName(st.Last.Name) || !strings.HasSuffix(st.Last.Name, "_o.mpsave") {
					return SavesResult{Error: "open_failed", Message: "the console named no open copy"}
				}
				return a.SavesDownload("internal", st.Last.Name, st.Last.Size)
			case "cancelled":
				return SavesResult{Error: "cancelled"}
			default:
				return SavesResult{Error: "open_failed", Message: st.Last.Detail}
			}
		}
		if time.Now().After(deadline) {
			return SavesResult{Error: "open_failed", Message: "the console did not finish in time"}
		}
		time.Sleep(savesOpenPoll)
	}
}
