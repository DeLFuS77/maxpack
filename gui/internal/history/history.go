// SPDX-License-Identifier: GPL-3.0-or-later

// Package history keeps the queues that ended: every queue with its games, in a list the window
// reads back and in a text file any editor opens, both in the folder of the settings. Past the most
// works kept, the oldest are left out.
package history

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// the names of the two files in the folder of the settings
const (
	ListName = "history.json"
	TextName = "history.txt"
)

// Row is a game of a work, as the window shows it: the name shown, its title ID, the result (ok, error,
// skipped, cancelled) with its note in the language of the window, the file it came from, the file it made
// and the sizes the window knew (0 when it did not).
type Row struct {
	Name    string `json:"name"`
	TitleID string `json:"titleId,omitempty"`
	State   string `json:"state"`
	Note    string `json:"note,omitempty"`
	Source  string `json:"source,omitempty"`
	Output  string `json:"output,omitempty"`
	Before  int64  `json:"before,omitempty"`
	After   int64  `json:"after,omitempty"`
}

// Work is a queue that ended: when it started, the section and what it did, whether the watched folder
// brought it, whether it was cancelled, how long it took, the counts, what it saved and what came of each
// game. Text is how it reads in the text file, written by the window in its language.
type Work struct {
	When           int64  `json:"when"`
	Section        string `json:"section"`
	Mode           string `json:"mode"`
	Watched        bool   `json:"watched,omitempty"`
	Cancelled      bool   `json:"cancelled,omitempty"`
	Seconds        int    `json:"seconds"`
	Done           int    `json:"done"`
	Failed         int    `json:"failed"`
	Skipped        int    `json:"skipped"`
	CancelledGames int    `json:"cancelledGames"`
	Saved          int64  `json:"saved,omitempty"`
	Rows           []Row  `json:"rows"`
	Text           string `json:"text"`
}

// Read gives the works kept, the oldest first; none when there is no history, or it cannot be read: a file
// spoilt by hand must not stop the window.
func Read(folder string) []Work {
	works := []Work{}
	data, err := os.ReadFile(filepath.Join(folder, ListName))
	if err != nil || json.Unmarshal(data, &works) != nil || works == nil {
		return []Work{}
	}
	return works
}

// Add puts a work at the end of the history, and leaves out the oldest past keep (no limit when keep is 0
// or less). It gives the works kept.
func Add(folder string, work Work, keep int) ([]Work, error) {
	works := Trim(append(Read(folder), work), keep)
	return works, Write(folder, works)
}

// Trim leaves out the oldest works past keep; keep 0 or less keeps them all.
func Trim(works []Work, keep int) []Work {
	if keep > 0 && len(works) > keep {
		return append([]Work{}, works[len(works)-keep:]...)
	}
	return works
}

// Write puts the works in the two files, in place of what they held; each is written whole or not at all.
// No works removes both.
func Write(folder string, works []Work) error {
	if len(works) == 0 {
		return Clear(folder)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	list, err := json.Marshal(works)
	if err != nil {
		return err
	}
	var text bytes.Buffer
	for i, work := range works {
		if i > 0 {
			text.WriteString("\n")
		}
		text.WriteString(strings.TrimRight(work.Text, "\r\n"))
		text.WriteString("\n")
	}
	if err := writeFile(folder, TextName, text.Bytes()); err != nil {
		return err
	}
	return writeFile(folder, ListName, list)
}

// Clear removes the history: both files.
func Clear(folder string) error {
	var failed error
	for _, name := range []string{ListName, TextName} {
		if err := os.Remove(filepath.Join(folder, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = err
		}
	}
	return failed
}

// writeFile writes a file of the history through a temporary file in the same folder, then renames it over
// the old one, as the settings are saved.
func writeFile(folder, name string, data []byte) error {
	temp, err := os.CreateTemp(folder, name+".*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), filepath.Join(folder, name))
	}
	if err != nil {
		os.Remove(temp.Name())
	}
	return err
}
