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

	"github.com/DeLFuS77/maxpack/gui/internal/atomicfile"
)

// the names of the two files in the folder of the settings
const (
	ListName = "history.json"
	TextName = "history.txt"
)

// Row is a game of a work, as the window shows it: the name shown, its title ID, the result (ok, error,
// skipped, cancelled) with its note in the language of the window, the file it came from, the file it made,
// the sizes the window knew (0 when it did not) and, in a queue of Convert, the mode it ran with (its To).
type Row struct {
	Name    string `json:"name"`
	TitleID string `json:"titleId,omitempty"`
	State   string `json:"state"`
	Note    string `json:"note,omitempty"`
	Source  string `json:"source,omitempty"`
	Output  string `json:"output,omitempty"`
	Before  int64  `json:"before,omitempty"`
	After   int64  `json:"after,omitempty"`
	To      string `json:"to,omitempty"`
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

// readFile reads a file; the tests put a failing one in its place.
var readFile = os.ReadFile

// Read gives the works kept, the oldest first; none when there is no history, or it cannot be read: a file
// spoilt by hand must not stop the window.
func Read(folder string) []Work {
	works, _, err := load(folder)
	if err != nil {
		return []Work{}
	}
	return works
}

// load gives the works kept, for a rewrite: none when there is no history, and spoilt when its file is not a
// list (it is then set aside before the new one is written); an error when the file cannot be read, so that
// what it holds is never written over.
func load(folder string) (works []Work, spoilt bool, err error) {
	data, err := readFile(filepath.Join(folder, ListName))
	if errors.Is(err, os.ErrNotExist) {
		return []Work{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if json.Unmarshal(data, &works) != nil {
		return []Work{}, true, nil
	}
	if works == nil {
		works = []Work{}
	}
	return works, false, nil
}

// setAside keeps a spoilt list as history.json.bad, in place of one set aside before.
func setAside(folder string) error {
	list := filepath.Join(folder, ListName)
	return os.Rename(list, list+".bad")
}

// Add puts a work at the end of the history, and leaves out the oldest past keep (no limit when keep is 0
// or less). It gives the works kept. A history that cannot be read is left as it is, and the error given.
func Add(folder string, work Work, keep int) ([]Work, error) {
	works, spoilt, err := load(folder)
	if err != nil {
		return nil, err
	}
	if spoilt {
		if err := setAside(folder); err != nil {
			return nil, err
		}
	}
	works = Trim(append(works, work), keep)
	return works, Write(folder, works)
}

// Keep leaves out the oldest works past keep, as its setting goes down, and gives the works kept; when none
// goes nothing is written. A history that cannot be read is left as it is, and the error given.
func Keep(folder string, keep int) ([]Work, error) {
	works, spoilt, err := load(folder)
	if err != nil {
		return nil, err
	}
	kept := Trim(works, keep)
	if len(kept) == len(works) {
		return works, nil
	}
	if spoilt {
		if err := setAside(folder); err != nil {
			return nil, err
		}
	}
	return kept, Write(folder, kept)
}

// Trim leaves out the oldest works past keep; keep 0 or less keeps them all.
func Trim(works []Work, keep int) []Work {
	if keep > 0 && len(works) > keep {
		return append([]Work{}, works[len(works)-keep:]...)
	}
	return works
}

// Write puts the works in the two files, in place of what they held, the list first; each is written whole
// or not at all. No works removes both.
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
	// the list first: it is what the window reads back
	if err := atomicfile.Write(filepath.Join(folder, ListName), list, 0o644); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(folder, TextName), text.Bytes(), 0o644)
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
