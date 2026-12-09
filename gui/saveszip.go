// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// A game's backups as one file: the backups of the console come down into a zip in the saves folder of this PC
// (SavesDownloadZip), and a zip gives them back to that folder (SavesUnzip), from where each one is uploaded as any
// other. Like the rest of the Saves section it never deletes or writes over a file of the user's.

// savesZipName is a group's zip: <title id>_<user>_<date>-<time>.zip.
var savesZipName = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}_[0-9a-f]{8}_[0-9]{8}-[0-9]{6}\.zip$`)

// savesZipMost is the most a backup of a zip may hold once out: far over any save, and a bound all the same.
const savesZipMost = 8 << 30

// SavesZipItem is a backup of the console to put in a zip: as the console's list gives it.
type SavesZipItem struct {
	Drive string `json:"drive"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
}

// SavesDownloadZip copies backups of the console into one zip in the saves folder of this PC: never over a file
// there (Error "exists", with its Path). They come down to a folder of their own first, which is removed; when one
// fails nothing is left.
func (a *App) SavesDownloadZip(zipName string, items []SavesZipItem) SavesResult {
	if !savesZipName.MatchString(zipName) || len(items) == 0 {
		return SavesResult{Error: "bad_name"}
	}
	seen := map[string]bool{}
	for _, it := range items {
		if !savesValidName(it.Name) || filepath.Base(it.Name) != it.Name || seen[it.Name] {
			return SavesResult{Error: "bad_name"}
		}
		seen[it.Name] = true
	}
	folder := a.SavesFolder()
	to := filepath.Join(folder, zipName)
	if _, err := os.Lstat(to); err == nil {
		return SavesResult{Error: "exists", Path: to}
	}
	ctx, done, ok := a.savesBegin()
	if !ok {
		return SavesResult{Error: "busy"}
	}
	defer done()
	work, err := os.MkdirTemp("", "maxpack-saves-")
	if err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	defer os.RemoveAll(work)
	for _, it := range items {
		if r := a.savesFetch(ctx, work, it.Drive, it.Name, it.Size); r.Error != "" {
			r.Path = ""
			return r
		}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	part := to + ".part"
	if err := savesWriteZip(part, work, items); err != nil {
		os.Remove(part)
		return SavesResult{Error: "io", Message: err.Error()}
	}
	// as a download: a link never replaces a file that came meanwhile
	if err := os.Link(part, to); err != nil {
		if _, serr := os.Lstat(to); serr == nil {
			os.Remove(part)
			return SavesResult{Error: "exists", Path: to}
		}
		if err := os.Rename(part, to); err != nil {
			os.Remove(part)
			return SavesResult{Error: "io", Message: err.Error()}
		}
	} else {
		os.Remove(part)
	}
	return SavesResult{Path: to}
}

// savesWriteZip writes the zip at path with the items' files of folder, stored as they are (a backup is packed already).
func savesWriteZip(path, folder string, items []SavesZipItem) (err error) {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	w := zip.NewWriter(out)
	for _, it := range items {
		in, err := os.Open(filepath.Join(folder, it.Name))
		if err != nil {
			return err
		}
		info, err := in.Stat()
		if err != nil {
			in.Close()
			return err
		}
		head, err := zip.FileInfoHeader(info)
		if err != nil {
			in.Close()
			return err
		}
		head.Name, head.Method = it.Name, zip.Store
		f, err := w.CreateHeader(head)
		if err == nil {
			_, err = io.Copy(f, in)
		}
		in.Close()
		if err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return out.Sync()
}

// SavesUnzip gives the backups of a group's zip back to the saves folder of this PC: only the files named as backups,
// by their bare name (never a path), and never over one that is there. Names are the zip's backups, there now.
func (a *App) SavesUnzip(path string) SavesResult {
	if !savesZipName.MatchString(filepath.Base(path)) {
		return SavesResult{Error: "bad_name"}
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SavesResult{Error: "io", Message: err.Error()}
		}
		return SavesResult{Error: "bad_backup", Message: err.Error()}
	}
	defer r.Close()
	folder := a.SavesFolder()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	names := []string{}
	seen := map[string]bool{}
	for _, f := range r.File {
		name := f.Name
		if f.FileInfo().IsDir() || !savesValidName(name) || filepath.Base(name) != name || seen[name] || f.UncompressedSize64 > savesZipMost {
			continue
		}
		seen[name] = true
		to := filepath.Join(folder, name)
		if _, err := os.Lstat(to); err == nil {
			names = append(names, name)
			continue
		}
		if err := savesUnzipOne(f, to); err != nil {
			return SavesResult{Error: "io", Message: err.Error(), Names: names}
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return SavesResult{Error: "bad_backup"}
	}
	return SavesResult{Names: names}
}

// savesZipNames is the backups a group's zip holds, by name (as SavesUnzip would take them): at most 64, none for a
// file that is no zip.
func savesZipNames(path string) []string {
	// the list is asked every two seconds: a zip is opened once, until it changes
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := savesZipKey{path, info.Size(), info.ModTime().UnixNano()}
	savesZipSeen.Lock()
	kept, ok := savesZipSeen.names[key]
	savesZipSeen.Unlock()
	if ok {
		return kept
	}
	names := savesZipRead(path)
	savesZipSeen.Lock()
	if savesZipSeen.names == nil || len(savesZipSeen.names) > 512 {
		savesZipSeen.names = map[savesZipKey][]string{}
	}
	savesZipSeen.names[key] = names
	savesZipSeen.Unlock()
	return names
}

type savesZipKey struct {
	path  string
	size  int64
	mtime int64
}

var savesZipSeen struct {
	sync.Mutex
	names map[savesZipKey][]string
}

func savesZipRead(path string) []string {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer r.Close()
	var names []string
	seen := map[string]bool{}
	for _, f := range r.File {
		name := f.Name
		if f.FileInfo().IsDir() || !savesValidName(name) || filepath.Base(name) != name || seen[name] {
			continue
		}
		seen[name] = true
		if names = append(names, name); len(names) == 64 {
			break
		}
	}
	return names
}

// savesUnzipOne writes one file of a zip to its place, which must be free: to "<name>.part" first.
func savesUnzipOne(f *zip.File, to string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	part := to + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
	if err == nil && uint64(n) != f.UncompressedSize64 {
		err = errors.New("the zip's file is not the size it says")
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if lerr := os.Link(part, to); lerr != nil {
			if _, serr := os.Lstat(to); serr != nil {
				err = os.Rename(part, to)
			}
		}
	}
	os.Remove(part)
	return err
}
