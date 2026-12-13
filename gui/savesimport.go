// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/DeLFuS77/maxpack/gui/internal/system"
)

// Saves somebody else made (savesimport.go). A save comes from another person as a zip, and what is inside depends
// on the tool that made it. Three things are told apart by what they are, never by the folders around them:
//
//   - a copy MaxPack made (a .mpsave, at any depth, in a zip of any name): it goes to the saves folder as it is;
//   - a save's own files, in the open (a folder with sce_sys/param.sfo, as Apollo Save Tool and the save dumpers
//     leave it): it becomes a copy for another user (an open .mpsave), which the console restores into any save of
//     that game, of any user, also of another region's game;
//   - a save still sealed (sdimg_<dir>, or a PS4 save's <dir> with its key <dir>.bin beside it, as a console's own
//     USB export and Save Wizard have it): only a console opens it, so it is told and left.
//
// Nothing of the zip is ever written out as it is named there: its files are read into the new copy one by one.

// SavesImportSkip is something in the zip that was not taken: Name is where it is there, Why "encrypted" (a sealed
// save), "unknown_game" (its param.sfo and its folders name no game or no save), "bad_files" (a file name no copy
// can have, or one twice), "too_big" or "bad_backup" (a .mpsave that is not a copy MaxPack made).
type SavesImportSkip struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// SavesImportResult is the end of SavesImport: the copies now in the saves folder (Names; Made of them are new, the
// others were there already) and what was left out. Error "" when the file could be read: "bad_backup" for one that
// is no zip, "nothing" for a zip with no save in it, "io".
type SavesImportResult struct {
	Error   string            `json:"error"`
	Message string            `json:"message"`
	Names   []string          `json:"names"`
	Made    int               `json:"made"`
	Skipped []SavesImportSkip `json:"skipped"`
}

const (
	savesImportMaxEntries = 100000
	savesImportMaxFiles   = 20000   // the files of one save
	savesImportMaxSize    = 8 << 30 // the bytes of one save
	savesImportMaxSFO     = 1 << 20
	savesImportMaxSkipped = 64
)

var (
	// a save's directory name as the console takes it (maxpack_logic::saves::valid_dir)
	savesImportDir = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,31}$`)
	// a copy's name: <title id>_<dir>_<user>_<date>-<time>_<x|o>.mpsave
	savesImportCopyName = regexp.MustCompile(`^([A-Z]{4}[0-9]{5})_(.+)_([0-9a-f]{8})_[0-9]{8}-[0-9]{6}_([xo])\.mpsave$`)
	// Apollo Save Tool's folder for a save it copied out: <user>_<title id>_<dir>
	savesImportApollo = regexp.MustCompile(`^([0-9a-fA-F]{8})_([A-Z]{4}[0-9]{5})_(.+)$`)
	savesImportTitle  = regexp.MustCompile(`[A-Z]{4}[0-9]{5}`)
)

func savesImportValidDir(dir string) bool {
	return savesImportDir.MatchString(dir) && !strings.Contains(dir, "..")
}

// what a desktop leaves in a zip that is no file of a save
func savesImportJunk(name string) bool {
	base := path.Base(name)
	return strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, "/__MACOSX/") || base == ".DS_Store" || base == "Thumbs.db" ||
		base == "desktop.ini" || strings.HasPrefix(base, "._")
}

// savesSFO is the fields of a param.sfo ("\0PSF") by key: a text as a string, anything else as its bytes. nil when it
// is not one (maxpack_logic::saves::sfo_fields).
func savesSFO(b []byte) map[string]any {
	if len(b) < 20 || string(b[:4]) != "\x00PSF" {
		return nil
	}
	keys, data, count := int(binary.LittleEndian.Uint32(b[8:])), int(binary.LittleEndian.Uint32(b[12:])), int(binary.LittleEndian.Uint32(b[16:]))
	if count > 256 || keys < 0 || data < 0 {
		return nil
	}
	out := map[string]any{}
	for i := 0; i < count; i++ {
		e := 20 + i*16
		if e+16 > len(b) {
			return nil
		}
		koff, format := int(binary.LittleEndian.Uint16(b[e:])), binary.LittleEndian.Uint16(b[e+2:])
		length, doff := int(binary.LittleEndian.Uint32(b[e+4:])), int(binary.LittleEndian.Uint32(b[e+12:]))
		kstart, vstart := keys+koff, data+doff
		if length < 0 || doff < 0 || kstart >= len(b) || vstart > len(b) || length > len(b)-vstart {
			return nil
		}
		kend := bytes.IndexByte(b[kstart:], 0)
		if kend < 0 {
			return nil
		}
		value := b[vstart : vstart+length]
		if format == 0x0204 {
			if end := bytes.IndexByte(value, 0); end >= 0 {
				value = value[:end]
			}
			out[string(b[kstart:kstart+kend])] = string(value)
		} else {
			out[string(b[kstart:kstart+kend])] = append([]byte(nil), value...)
		}
	}
	return out
}

// savesImportSlot is the save a folder of files is, as its param.sfo says: the game (TITLE_ID), the save's directory
// (SAVEDATA_DIRECTORY), the user who made it (PARAMS, at 4) and their account (ACCOUNT_ID). What the param.sfo does
// not say comes from the folders it is in (root, "/"-ended or ""): Apollo's <user>_<title id>_<dir>, or a title id
// and the folder's own name. ok false when no game or no save can be told.
func savesImportSlot(sfo map[string]any, root string) (title, dir, uid, account string, ok bool) {
	title, _ = sfo["TITLE_ID"].(string)
	dir, _ = sfo["SAVEDATA_DIRECTORY"].(string)
	uid = "00000000"
	if params, _ := sfo["PARAMS"].([]byte); len(params) >= 8 {
		if n := binary.LittleEndian.Uint32(params[4:]); n != 0 {
			uid = fmt.Sprintf("%08x", n)
		}
	}
	if id, _ := sfo["ACCOUNT_ID"].([]byte); len(id) == 8 {
		account = fmt.Sprintf("%016X", binary.LittleEndian.Uint64(id))
	}
	parts := strings.Split(strings.TrimSuffix(root, "/"), "/")
	last := parts[len(parts)-1]
	if m := savesImportApollo.FindStringSubmatch(last); m != nil {
		if !savesTitlePattern.MatchString(title) {
			title = m[2]
		}
		if !savesImportValidDir(dir) {
			dir = m[3]
		}
		if uid == "00000000" {
			uid = strings.ToLower(m[1])
		}
	}
	if !savesTitlePattern.MatchString(title) {
		for i := len(parts) - 1; i >= 0 && !savesTitlePattern.MatchString(title); i-- {
			title = savesImportTitle.FindString(parts[i])
		}
	}
	if !savesImportValidDir(dir) {
		dir = last
	}
	return title, dir, uid, account, savesTitlePattern.MatchString(title) && savesImportValidDir(dir) && !strings.HasPrefix(dir, "sce_bu_")
}

type savesImportEntry struct {
	name string // as the zip says it, with "/" between its parts
	file *zip.File
}

// SavesChooseImport asks for a save somebody else made: a zip, or a copy; "" when none was chosen.
func (a *App) SavesChooseImport() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		DefaultDirectory: system.Existing(a.SavesFolder()),
		Filters:          []wailsruntime.FileFilter{{DisplayName: "*.zip, *.mpsave", Pattern: "*.zip;*.mpsave"}},
	})
}

// SavesImport takes the saves of a file somebody else made into the saves folder of this PC, as copies the Saves
// section lists under their game: see the top of this file for what it takes and what it leaves.
func (a *App) SavesImport(p string) SavesImportResult {
	res := SavesImportResult{Names: []string{}, Skipped: []SavesImportSkip{}}
	folder := a.SavesFolder()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		res.Error, res.Message = "io", err.Error()
		return res
	}
	skip := func(name, why string) {
		if len(res.Skipped) < savesImportMaxSkipped {
			res.Skipped = append(res.Skipped, SavesImportSkip{Name: name, Why: why})
		}
	}
	took := func(name string, made bool) {
		for _, have := range res.Names {
			if have == name {
				return
			}
		}
		res.Names = append(res.Names, name)
		if made {
			res.Made++
		}
	}
	// a copy on its own, whatever it is called now: it takes the name its manifest gives it
	if strings.HasSuffix(strings.ToLower(p), ".mpsave") {
		in, err := os.Open(p)
		if err != nil {
			res.Error, res.Message = "io", err.Error()
			return res
		}
		defer in.Close()
		info, err := in.Stat()
		if err != nil {
			res.Error, res.Message = "io", err.Error()
			return res
		}
		name, made, err := savesImportCopy(folder, filepath.Base(p), in, info.Size())
		if err != nil {
			res.Error, res.Message = "bad_backup", err.Error()
			return res
		}
		took(name, made)
		return res
	}
	z, err := zip.OpenReader(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			res.Error, res.Message = "io", err.Error()
		} else {
			res.Error, res.Message = "bad_backup", err.Error()
		}
		return res
	}
	defer z.Close()
	if len(z.File) > savesImportMaxEntries {
		res.Error, res.Message = "bad_backup", "too many files in the zip"
		return res
	}
	var entries []savesImportEntry
	for _, f := range z.File {
		// a zip made by a tool that writes "\" between folders is read as any other
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		name = strings.TrimLeft(name, "/")
		if name == "" || strings.HasSuffix(name, "/") || f.FileInfo().IsDir() || savesImportJunk(name) {
			continue
		}
		entries = append(entries, savesImportEntry{name: name, file: f})
	}
	// the folders that are a save's own files: those with sce_sys/param.sfo, the outermost of each
	var roots []string
	for _, e := range entries {
		if e.name == "sce_sys/param.sfo" || strings.HasSuffix(e.name, "/sce_sys/param.sfo") {
			roots = append(roots, strings.TrimSuffix(e.name, "sce_sys/param.sfo"))
		}
	}
	sort.Slice(roots, func(i, j int) bool {
		return len(roots[i]) < len(roots[j]) || (len(roots[i]) == len(roots[j]) && roots[i] < roots[j])
	})
	var outer []string
	for _, root := range roots {
		inside := false
		for _, o := range outer {
			inside = inside || strings.HasPrefix(root, o)
		}
		if !inside {
			outer = append(outer, root)
		}
	}
	within := func(name string) bool {
		for _, o := range outer {
			if strings.HasPrefix(name, o) {
				return true
			}
		}
		return false
	}
	stamp := time.Now().UTC()
	// the copies MaxPack made
	for _, e := range entries {
		if within(e.name) || !strings.HasSuffix(strings.ToLower(e.name), ".mpsave") {
			continue
		}
		if e.file.UncompressedSize64 > savesImportMaxSize {
			skip(e.name, "too_big")
			continue
		}
		in, err := e.file.Open()
		if err != nil {
			skip(e.name, "bad_backup")
			continue
		}
		name, made, err := savesImportCopy(folder, path.Base(e.name), in, int64(e.file.UncompressedSize64))
		in.Close()
		if err != nil {
			skip(e.name, "bad_backup")
			continue
		}
		took(name, made)
	}
	// the saves in the open
	for _, root := range outer {
		var files []savesImportEntry
		for _, e := range entries {
			if strings.HasPrefix(e.name, root) {
				files = append(files, e)
			}
		}
		shown := strings.TrimSuffix(root, "/")
		if shown == "" {
			shown = filepath.Base(p)
		}
		name, made, why, err := savesImportFolder(folder, filepath.Base(p), root, files, stamp)
		if err != nil {
			res.Error, res.Message = "io", err.Error()
			return res
		}
		if why != "" {
			skip(shown, why)
			continue
		}
		took(name, made)
	}
	// the saves still sealed: an image by its name, or a file with its 96-byte key beside it
	byName := map[string]*zip.File{}
	for _, e := range entries {
		byName[e.name] = e.file
	}
	for _, e := range entries {
		if within(e.name) {
			continue
		}
		base := path.Base(e.name)
		key := byName[e.name+".bin"]
		if strings.HasPrefix(base, "sdimg_") || (key != nil && key.UncompressedSize64 == 96) {
			skip(e.name, "encrypted")
		}
	}
	if len(res.Names) == 0 && len(res.Skipped) == 0 {
		res.Error = "nothing"
	}
	return res
}

// savesImportCopy puts a copy MaxPack made (in, of size bytes, called was) in folder under the name its manifest
// gives it: the one it has when that is a copy's name of the same save, else one made of the manifest and its date.
// made false when a file of that name is there already (it is never written over).
func savesImportCopy(folder, was string, in io.Reader, size int64) (name string, made bool, err error) {
	tmp, err := os.CreateTemp(folder, ".import-*.part")
	if err != nil {
		return "", false, err
	}
	part := tmp.Name()
	defer os.Remove(part)
	n, err := io.Copy(tmp, io.LimitReader(in, size+1))
	if err == nil && n != size {
		err = errors.New("the file is not the size the zip says")
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", false, err
	}
	m, err := savesImportManifest(part)
	if err != nil {
		return "", false, err
	}
	letter := "o"
	if m.kind == "encrypted" {
		letter = "x"
	}
	name = was
	if got := savesImportCopyName.FindStringSubmatch(was); !savesValidName(was) || got == nil || got[1] != m.title || got[2] != m.dir || got[3] != m.uid || got[4] != letter {
		when, perr := time.Parse(time.RFC3339, m.created)
		if perr != nil {
			when = time.Now().UTC()
		}
		name = fmt.Sprintf("%s_%s_%s_%s_%s.mpsave", m.title, m.dir, m.uid, when.UTC().Format("20060102-150405"), letter)
	}
	if !savesValidName(name) {
		return "", false, errors.New("the copy's manifest gives no name MaxPack takes")
	}
	made, err = savesImportPlace(part, filepath.Join(folder, name))
	return name, made, err
}

// savesImportPlace gives part the name to, unless a file is there: made false then.
func savesImportPlace(part, to string) (made bool, err error) {
	if _, err := os.Lstat(to); err == nil {
		return false, nil
	}
	if err := os.Link(part, to); err != nil {
		if _, serr := os.Lstat(to); serr == nil {
			return false, nil
		}
		if err := os.Rename(part, to); err != nil {
			return false, err
		}
	}
	return true, nil
}

type savesImportedManifest struct {
	kind, title, dir, uid, created, digest string
}

// savesImportManifest reads what a copy says it is: a zip of stored entries with a manifest.json of format 1 that
// names a save, and every file it lists there, of its size.
func savesImportManifest(p string) (savesImportedManifest, error) {
	var m savesImportedManifest
	z, err := zip.OpenReader(p)
	if err != nil {
		return m, err
	}
	defer z.Close()
	sizes := map[string]uint64{}
	var mf *zip.File
	for _, f := range z.File {
		if f.Method != zip.Store {
			return m, fmt.Errorf("%s is compressed: not a copy MaxPack made", f.Name)
		}
		sizes[f.Name] = f.UncompressedSize64
		if f.Name == "manifest.json" {
			mf = f
		}
	}
	if mf == nil || mf.UncompressedSize64 > 16<<20 {
		return m, errors.New("no manifest.json: not a copy MaxPack made")
	}
	r, err := mf.Open()
	if err != nil {
		return m, err
	}
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		return m, err
	}
	var manifest struct {
		Format  json.Number `json:"format"`
		Kind    string      `json:"kind"`
		TitleID string      `json:"title_id"`
		DirName string      `json:"dir_name"`
		UID     string      `json:"uid"`
		Created string      `json:"created"`
		Digest  string      `json:"imported_digest"`
		Files   []struct {
			Path string      `json:"path"`
			Size json.Number `json:"size"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return m, fmt.Errorf("manifest.json: %v", err)
	}
	if manifest.Format.String() != "1" || (manifest.Kind != "encrypted" && manifest.Kind != "decrypted") {
		return m, errors.New("manifest.json is not of format 1")
	}
	if !savesTitlePattern.MatchString(manifest.TitleID) || !savesImportValidDir(manifest.DirName) || !savesUIDPattern.MatchString(manifest.UID) {
		return m, errors.New("manifest.json names no save MaxPack takes")
	}
	if len(manifest.Files) == 0 {
		return m, errors.New("manifest.json lists no file")
	}
	for _, f := range manifest.Files {
		size, err := f.Size.Int64()
		if have, ok := sizes[f.Path]; err != nil || !ok || have != uint64(size) {
			return m, fmt.Errorf("%q is missing from the copy or of another size", f.Path)
		}
	}
	return savesImportedManifest{kind: manifest.Kind, title: manifest.TitleID, dir: manifest.DirName, uid: manifest.UID, created: manifest.Created, digest: manifest.Digest}, nil
}

// savesImportFolder makes a copy for another user of a save's own files (files: the zip's entries under root, a
// folder with sce_sys/param.sfo), named by stamp. why says why it was not taken ("" when it was); err only for the
// saves folder failing. The same save taken twice gives the copy made the first time (made false).
func savesImportFolder(folder, from, root string, files []savesImportEntry, stamp time.Time) (name string, made bool, why string, err error) {
	if len(files) > savesImportMaxFiles {
		return "", false, "too_big", nil
	}
	var total uint64
	var sfoFile *zip.File
	seen := map[string]bool{}
	for _, e := range files {
		rel := e.name[len(root):]
		if !savesCleanPath("files/"+rel) || len(rel) > 1000 || seen[rel] {
			return "", false, "bad_files", nil
		}
		for _, part := range strings.Split(rel, "/") {
			if len(part) > 255 {
				return "", false, "bad_files", nil
			}
		}
		seen[rel] = true
		if total += e.file.UncompressedSize64; total > savesImportMaxSize {
			return "", false, "too_big", nil
		}
		if rel == "sce_sys/param.sfo" {
			sfoFile = e.file
		}
	}
	if sfoFile == nil || sfoFile.UncompressedSize64 > savesImportMaxSFO {
		return "", false, "unknown_game", nil
	}
	r, oerr := sfoFile.Open()
	if oerr != nil {
		return "", false, "bad_files", nil
	}
	raw, rerr := io.ReadAll(io.LimitReader(r, savesImportMaxSFO))
	r.Close()
	if rerr != nil {
		return "", false, "bad_files", nil
	}
	title, dir, uid, account, ok := savesImportSlot(savesSFO(raw), root)
	if !ok {
		return "", false, "unknown_game", nil
	}
	// a save with nothing but its sce_sys has no file of the game's: the console would refuse it
	game := false
	for rel := range seen {
		game = game || !strings.HasPrefix(rel, "sce_sys/")
	}
	if !game {
		return "", false, "bad_files", nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	tmp, err := os.CreateTemp(folder, ".import-*.part")
	if err != nil {
		return "", false, "", err
	}
	part := tmp.Name()
	defer os.Remove(part)
	defer tmp.Close()
	w := zip.NewWriter(tmp)
	type listed struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		Mode   int    `json:"mode"`
		UID    int    `json:"uid"`
		GID    int    `json:"gid"`
		SHA256 string `json:"sha256"`
	}
	var list []listed
	digest := sha256.New()
	for _, e := range files {
		entry := "files/" + e.name[len(root):]
		h := &zip.FileHeader{Name: entry, Method: zip.Store, Modified: stamp}
		h.SetMode(0o644)
		zw, err := w.CreateHeader(h)
		if err != nil {
			return "", false, "", err
		}
		in, err := e.file.Open()
		if err != nil {
			return "", false, "bad_files", nil
		}
		sum := sha256.New()
		size := int64(e.file.UncompressedSize64)
		n, err := io.Copy(io.MultiWriter(zw, sum), io.LimitReader(in, size+1))
		in.Close()
		if err != nil || n != size {
			// the zip's own file does not read (damaged, or not the size it says): the save is not whole
			if err != nil && !savesImportReadError(err) {
				return "", false, "", err
			}
			return "", false, "bad_files", nil
		}
		hexSum := hex.EncodeToString(sum.Sum(nil))
		list = append(list, listed{Path: entry, Size: size, Mode: 0o777, SHA256: hexSum})
		fmt.Fprintf(digest, "%s %d %s\n", entry, size, hexSum)
	}
	sumAll := hex.EncodeToString(digest.Sum(nil))
	// the same save taken before: that copy, not another
	if have := savesImportSame(folder, title, dir, uid, sumAll); have != "" {
		return have, false, "", nil
	}
	var accountID any
	if account != "" {
		accountID = account
	}
	manifest := map[string]any{
		"format": 1, "kind": "decrypted", "title_id": title, "dir_name": dir, "uid": uid, "account_id": accountID,
		"db_row": nil, "fw": "", "console": "", "created": stamp.Format(time.RFC3339), "maxpack": "pc",
		"files": list, "skipped": []string{}, "converted_from": nil,
		"imported": true, "imported_from": from, "imported_digest": sumAll,
	}
	data, _ := json.MarshalIndent(manifest, "", " ")
	h := &zip.FileHeader{Name: "manifest.json", Method: zip.Store, Modified: stamp}
	h.SetMode(0o644)
	zw, err := w.CreateHeader(h)
	if err != nil {
		return "", false, "", err
	}
	if _, err := zw.Write(data); err != nil {
		return "", false, "", err
	}
	if err := w.Close(); err != nil {
		return "", false, "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", false, "", err
	}
	if err := tmp.Close(); err != nil {
		return "", false, "", err
	}
	// the copy written must read as any copy does before it takes its name
	if _, err := savesImportManifest(part); err != nil {
		return "", false, "", fmt.Errorf("the new copy reads back wrong: %v", err)
	}
	for i := 0; i < 100; i++ {
		name = fmt.Sprintf("%s_%s_%s_%s_o.mpsave", title, dir, uid, stamp.Add(time.Duration(i)*time.Second).Format("20060102-150405"))
		if !savesValidName(name) {
			return "", false, "unknown_game", nil
		}
		made, err := savesImportPlace(part, filepath.Join(folder, name))
		if err != nil {
			return "", false, "", err
		}
		if made {
			return name, true, "", nil
		}
	}
	return "", false, "", errors.New("no free name for the new copy")
}

// an error of reading the zip that came (its data, not this PC's disk)
func savesImportReadError(err error) bool {
	return errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) || errors.Is(err, io.ErrUnexpectedEOF) ||
		strings.Contains(err.Error(), "flate") || strings.Contains(err.Error(), "zip:")
}

// savesImportSame is the copy in folder, of the same save, that SavesImport made of the same files; "" for none.
func savesImportSame(folder, title, dir, uid, digest string) string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return ""
	}
	head := title + "_" + dir + "_" + uid + "_"
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, head) || !strings.HasSuffix(name, "_o.mpsave") || !savesValidName(name) {
			continue
		}
		if m, err := savesImportManifest(filepath.Join(folder, name)); err == nil && m.digest == digest && m.title == title && m.dir == dir && m.uid == uid {
			return name
		}
	}
	return ""
}
