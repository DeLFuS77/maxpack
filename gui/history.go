// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/DeLFuS77/maxpack/gui/internal/export"
	"github.com/DeLFuS77/maxpack/gui/internal/history"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
)

// The history of the work: the page gives each queue as it ends, and shows the list kept, in the folder of the
// settings with a text file of it (see internal/history). With no such folder nothing is kept.

// errNoHistoryFolder says there is no folder to keep the history in.
var errNoHistoryFolder = errors.New("no settings folder")

// historyFolder is the folder of the history, "" when there is none.
func historyFolder() string {
	file := inSettings(history.ListName)
	if file == "" {
		return ""
	}
	return filepath.Dir(file)
}

// History gives the works kept, the oldest first.
func (a *App) History() []history.Work {
	a.historyMutex.Lock()
	defer a.historyMutex.Unlock()
	folder := historyFolder()
	if folder == "" {
		return []history.Work{}
	}
	return history.Read(folder)
}

// AddToHistory keeps a queue that ended, with keep works at most (no limit when 0), and gives the works kept.
func (a *App) AddToHistory(work history.Work, keep int) ([]history.Work, error) {
	a.historyMutex.Lock()
	defer a.historyMutex.Unlock()
	folder := historyFolder()
	if folder == "" {
		return nil, errNoHistoryFolder
	}
	return history.Add(folder, work, keep)
}

// KeepHistory leaves out the oldest works past keep, as its setting goes down, and gives the works kept.
func (a *App) KeepHistory(keep int) ([]history.Work, error) {
	a.historyMutex.Lock()
	defer a.historyMutex.Unlock()
	folder := historyFolder()
	if folder == "" {
		return nil, errNoHistoryFolder
	}
	return history.Keep(folder, keep)
}

// ClearHistory removes the history, both its files.
func (a *App) ClearHistory() error {
	a.historyMutex.Lock()
	defer a.historyMutex.Unlock()
	folder := historyFolder()
	if folder == "" {
		return errNoHistoryFolder
	}
	return history.Clear(folder)
}

// HistoryFile gives where the text file of the history is, whether or not there is one yet; "" with no folder.
func (a *App) HistoryFile() string {
	folder := historyFolder()
	if folder == "" {
		return ""
	}
	return filepath.Join(folder, history.TextName)
}

// OpenHistoryFile opens the text file of the history in the editor of the system.
func (a *App) OpenHistoryFile() error {
	path := a.HistoryFile()
	if path == "" {
		return errNoHistoryFolder
	}
	if _, err := os.Stat(path); err != nil {
		return errors.New("the history is empty")
	}
	return system.OpenFile(path)
}

// ExportTexts are the words the page gives an export, in its language: the name of the sheet, the name proposed
// for the file and the header.
type ExportTexts struct {
	Sheet, File string
	Header      []string
}

// ExportHistory asks where to save the rows the page shows, as the format says ("xlsx", else CSV), and writes
// them; the path, or "" when the dialog was cancelled.
func (a *App) ExportHistory(format string, texts ExportTexts, rows [][]any) (string, error) {
	path, err := a.exportPath(texts.File, format)
	if err != nil || path == "" {
		return "", err
	}
	return path, export.Write(path, export.Table{Sheet: texts.Sheet, Header: texts.Header, Rows: rows})
}

// SaveList asks where to save a list of lines as a text file, with the name proposed (the card of Details: the files a
// copy lacks), and writes it in UTF-8, one line each; the path, or "" when the dialog was cancelled.
func (a *App) SaveList(name string, lines []string) (string, error) {
	path, err := a.exportPath(name, "txt")
	if err != nil || path == "" {
		return "", err
	}
	var text strings.Builder
	for _, line := range lines {
		text.WriteString(line)
		text.WriteString("\n")
	}
	return path, os.WriteFile(path, []byte(text.String()), 0o644)
}

// exportPath asks where to save a file of the format ("xlsx", "txt", else CSV), with the name proposed.
func (a *App) exportPath(name, format string) (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	extension, filter := ".csv", wailsruntime.FileFilter{DisplayName: "CSV (*.csv)", Pattern: "*.csv"}
	switch format {
	case "xlsx":
		extension, filter = ".xlsx", wailsruntime.FileFilter{DisplayName: "Excel (*.xlsx)", Pattern: "*.xlsx"}
	case "txt":
		extension, filter = ".txt", wailsruntime.FileFilter{DisplayName: "Text (*.txt)", Pattern: "*.txt"}
	}
	save := wailsruntime.SaveFileDialog
	if a.saveFile != nil {
		save = a.saveFile
	}
	path, err := save(a.ctx, wailsruntime.SaveDialogOptions{
		DefaultFilename: safeFileName(name) + extension, Filters: []wailsruntime.FileFilter{filter}, CanCreateDirectories: true,
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), extension) {
		path += extension
	}
	return path, nil
}

// safeFileName is a name a file can have on every system.
func safeFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, name)
	if name = strings.TrimSpace(name); name == "" {
		return "MaxPack"
	}
	return name
}
