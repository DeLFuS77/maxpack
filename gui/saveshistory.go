// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/portable"
)

// What was done with the saves (saveshistory.go): one record for each game of each action the Saves section ran,
// kept on this PC in MaxPack's data folder as "saves-history.json", the newest first. Nothing of a save is in it:
// when, which game, what was asked and how it ended.

// SavesHistoryEntry is one record: At (Unix seconds), Action ("backup", "download", "restore", "region" or
// "console"), the game by TitleID and Name (as the list named it then), Result ("ok", "fail" or "skip") and, for
// what did not go, Detail (why, in the words the page said it).
type SavesHistoryEntry struct {
	At      int64  `json:"at"`
	Action  string `json:"action"`
	TitleID string `json:"titleId"`
	Name    string `json:"name"`
	Result  string `json:"result"`
	Detail  string `json:"detail"`
}

// savesHistoryMost is the most records kept: the oldest go.
const savesHistoryMost = 500

var (
	savesHistoryLock    sync.Mutex
	savesHistoryActions = map[string]bool{"backup": true, "download": true, "restore": true, "region": true, "console": true}
	savesHistoryResults = map[string]bool{"ok": true, "fail": true, "skip": true}
	// where the history is kept ("" for nowhere); a test stands in
	savesHistoryPath = func() string {
		folder, err := portable.DataFolder()
		if err != nil {
			return ""
		}
		return filepath.Join(folder, "saves-history.json")
	}
)

// a text cut to at most n bytes, never in the middle of a letter
func savesHistoryCut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xc0 == 0x80 {
		n--
	}
	return s[:n]
}

func savesHistoryRead(path string) []SavesHistoryEntry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var kept []SavesHistoryEntry
	if json.Unmarshal(data, &kept) != nil {
		return nil
	}
	return kept
}

// SavesHistory is what was done with the saves, the newest first.
func (a *App) SavesHistory() []SavesHistoryEntry {
	savesHistoryLock.Lock()
	defer savesHistoryLock.Unlock()
	kept := savesHistoryRead(savesHistoryPath())
	if kept == nil {
		kept = []SavesHistoryEntry{}
	}
	return kept
}

// SavesHistoryAdd keeps the records of an action, in the order given (the first is the oldest of them). One that is
// no record of the section is left out.
func (a *App) SavesHistoryAdd(entries []SavesHistoryEntry) error {
	savesHistoryLock.Lock()
	defer savesHistoryLock.Unlock()
	path := savesHistoryPath()
	if path == "" {
		return nil
	}
	kept := savesHistoryRead(path)
	for _, e := range entries {
		if !savesHistoryActions[e.Action] || !savesHistoryResults[e.Result] || !savesTitleID.MatchString(e.TitleID) {
			continue
		}
		if e.At <= 0 {
			e.At = time.Now().Unix()
		}
		e.Name, e.Detail = savesHistoryCut(e.Name, 200), savesHistoryCut(e.Detail, 300)
		kept = append([]SavesHistoryEntry{e}, kept...)
	}
	if len(kept) > savesHistoryMost {
		kept = kept[:savesHistoryMost]
	}
	data, err := json.MarshalIndent(kept, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	part := path + ".part"
	if err := os.WriteFile(part, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(part, path); err != nil {
		os.Remove(part)
		return err
	}
	return nil
}
