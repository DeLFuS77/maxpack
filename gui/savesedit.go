// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The editor of the Saves section: a copy for another user (an open backup, the files inside a save) on this PC,
// read in pieces, searched, compared with another copy, and saved as a new copy beside it. The copy opened is never
// written; the page keeps the changes and gives them at Save.

// SavesEditFile is a file of the copy: its path in the copy ("files/..."), size, and whether it can be changed
// (sce_sys/ cannot: a restore keeps the target save's own param.sfo and keystone).
type SavesEditFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	ReadOnly bool   `json:"readOnly"`
}

// SavesEditView is a copy opened in the editor.
type SavesEditView struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Files []SavesEditFile `json:"files"`
}

// SavesPatch is a change: Bytes (base64) written at Offset of File.
type SavesPatch struct {
	File   string `json:"file"`
	Offset int64  `json:"offset"`
	Bytes  string `json:"bytes"`
}

// SavesRange is a stretch of bytes.
type SavesRange struct {
	Offset int64 `json:"offset"`
	Length int64 `json:"length"`
}

const (
	savesEditMaxRead   = 64 << 10
	savesEditMaxRanges = 10000
	savesEditChunk     = 1 << 20
	savesEditMaxFiles  = 100000
)

// a copy opened: where each listed file's bytes start in it
type savesEditCopy struct {
	path     string
	name     string
	manifest map[string]any
	order    []string // the files, in the manifest's order
	files    map[string]savesEditEntry
	// a file the game's cheats file decrypts (cheats.go cheatsDecode): its plain bytes, laid over what is read, so the
	// editor, the search and the comparison see the save as the game does; Save signs and encrypts it again
	layer map[string][]savesChange
	// a file kept packed (savespacked.go): its bytes unpacked, which is what is read and changed; its size in files
	// is theirs
	packed map[string]*savesPacked
	// a file whose checksum the game's cheats file computes, and computed right for it as it came (cheats.go
	// cheatsDecode): Save computes it again
	summed map[string]bool
}

type savesEditEntry struct {
	offset, size int64
	readOnly     bool
}

var (
	savesTitlePattern = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}$`)
	savesDirPattern   = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,31}$`) // a dot may be inside (the console's valid_dir)
	savesUIDPattern   = regexp.MustCompile(`^[0-9a-f]{8}$`)
)

var savesEdits = struct {
	sync.Mutex
	open map[string]*savesEditCopy
}{open: map[string]*savesEditCopy{}}

// savesCleanPath tells whether a path inside a copy is one MaxPack writes: relative, with no "..", "." or empty part
// and no backslash.
func savesCleanPath(p string) bool {
	if p == "" || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// savesOpenCopy reads and checks a copy for another user: a zip of stored entries, its manifest (format 1,
// "decrypted"), and every file it lists there, of its size and with its SHA-256.
func savesOpenCopy(p string) (*savesEditCopy, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	if len(z.File) > savesEditMaxFiles {
		return nil, errors.New("too many files in the copy")
	}
	entries := map[string]*zip.File{}
	for _, f := range z.File {
		if f.Method != zip.Store {
			return nil, fmt.Errorf("%s is compressed: not a copy MaxPack made", f.Name)
		}
		if !savesCleanPath(f.Name) {
			return nil, fmt.Errorf("%q is not a path of a copy", f.Name)
		}
		if entries[f.Name] != nil {
			return nil, fmt.Errorf("%s is twice in the copy", f.Name)
		}
		entries[f.Name] = f
	}
	mf := entries["manifest.json"]
	if mf == nil || mf.UncompressedSize64 > 16<<20 {
		return nil, errors.New("no manifest.json: not a copy MaxPack made")
	}
	r, err := mf.Open()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		return nil, err
	}
	// numbers as they are written (an account id does not fit a float64)
	var manifest map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("manifest.json: %v", err)
	}
	if format, _ := manifest["format"].(json.Number); format.String() != "1" {
		return nil, errors.New("manifest.json is not of format 1")
	}
	if kind, _ := manifest["kind"].(string); kind != "decrypted" {
		return nil, errors.New("only a copy for another user can be edited (a backup is encrypted)")
	}
	// the save it is of, as the console checks it: the new copy is named after them
	title, _ := manifest["title_id"].(string)
	dir, _ := manifest["dir_name"].(string)
	uid, _ := manifest["uid"].(string)
	if !savesTitlePattern.MatchString(title) || !savesDirPattern.MatchString(dir) || !savesUIDPattern.MatchString(uid) {
		return nil, errors.New("manifest.json names no save MaxPack takes")
	}
	listed, _ := manifest["files"].([]any)
	c := &savesEditCopy{path: p, name: filepath.Base(p), manifest: manifest, files: map[string]savesEditEntry{}}
	for _, item := range listed {
		m, _ := item.(map[string]any)
		name, _ := m["path"].(string)
		sizeNumber, _ := m["size"].(json.Number)
		size, serr := sizeNumber.Int64()
		sum, _ := m["sha256"].(string)
		f := entries[name]
		_, twice := c.files[name]
		if serr != nil || !savesCleanPath(name) || f == nil || int64(f.UncompressedSize64) != size || twice {
			return nil, fmt.Errorf("%q is missing from the copy or of another size", name)
		}
		offset, err := f.DataOffset()
		if err != nil {
			return nil, err
		}
		fr, err := f.Open()
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		_, err = io.Copy(h, fr)
		fr.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(sum) {
			return nil, fmt.Errorf("%s is damaged in the copy", name)
		}
		readOnly := !strings.HasPrefix(name, "files/") || strings.HasPrefix(name, "files/sce_sys/")
		c.files[name] = savesEditEntry{offset: offset, size: int64(f.UncompressedSize64), readOnly: readOnly}
		c.order = append(c.order, name)
	}
	if len(c.order) == 0 {
		return nil, errors.New("the copy lists no file")
	}
	// a file of a packing known is read unpacked from here on
	for _, name := range c.order {
		e := c.files[name]
		if e.readOnly || e.size > savesPackedMaxRaw {
			continue
		}
		// its first bytes tell whether it may be one, before the whole file is read
		start, err := c.readRaw(name, 0, 8)
		if err != nil {
			return nil, err
		}
		if !savesPackedStart(start) {
			continue
		}
		raw, err := c.readRaw(name, 0, e.size)
		if err != nil {
			return nil, err
		}
		if p := savesUnpack(raw); p != nil {
			if c.packed == nil {
				c.packed = map[string]*savesPacked{}
			}
			c.packed[name] = p
			p.stored = e.size
			e.size = int64(len(p.plain))
			c.files[name] = e
		}
	}
	return c, nil
}

func (a *App) savesEditGet(id string) (*savesEditCopy, error) {
	savesEdits.Lock()
	defer savesEdits.Unlock()
	c := savesEdits.open[id]
	if c == nil {
		return nil, errors.New("the copy is not open")
	}
	return c, nil
}

// savesEditRegister keeps a copy opened and gives the id the page names it by.
func savesEditRegister(c *savesEditCopy) string {
	var raw [8]byte
	rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	savesEdits.Lock()
	savesEdits.open[id] = c
	savesEdits.Unlock()
	return id
}

// SavesEditOpen opens a copy for another user in the editor. A file the game's cheats file decrypts is shown plain.
func (a *App) SavesEditOpen(p string) (SavesEditView, error) {
	c, err := savesOpenCopy(p)
	if err != nil {
		return SavesEditView{}, err
	}
	id := savesEditRegister(c)
	a.cheatsDecode(id, c)
	view := SavesEditView{ID: id, Name: c.name}
	for _, name := range c.order {
		e := c.files[name]
		view.Files = append(view.Files, SavesEditFile{Path: name, Size: e.size, ReadOnly: e.readOnly})
	}
	return view, nil
}

// SavesEditClose forgets a copy opened.
func (a *App) SavesEditClose(id string) {
	savesEdits.Lock()
	delete(savesEdits.open, id)
	savesEdits.Unlock()
}

// readAt reads length bytes of a file of the copy from offset (fewer at its end), plain when the file is decrypted.
func (c *savesEditCopy) readAt(name string, offset, length int64) ([]byte, error) {
	buf, err := c.readRaw(name, offset, length)
	if err == nil {
		apply(buf, offset, c.layer[name])
	}
	return buf, err
}

// readRaw reads them as they are in the copy.
func (c *savesEditCopy) readRaw(name string, offset, length int64) ([]byte, error) {
	e, ok := c.files[name]
	if !ok {
		return nil, fmt.Errorf("%s is not in the copy", name)
	}
	if offset < 0 || offset > e.size {
		return nil, errors.New("outside the file")
	}
	length = min(length, e.size-offset)
	if p := c.packed[name]; p != nil {
		return append([]byte(nil), p.plain[offset:offset+length]...), nil
	}
	f, err := os.Open(c.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, length)
	if _, err := f.ReadAt(buf, e.offset+offset); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf, nil
}

// SavesEditRead gives up to 64 KiB of a file of the copy, in base64.
func (a *App) SavesEditRead(id, file string, offset, length int64) (string, error) {
	c, err := a.savesEditGet(id)
	if err != nil {
		return "", err
	}
	data, err := c.readAt(file, offset, min(max(length, 0), savesEditMaxRead))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// decoded changes of one file, checked: each inside it, and the file one that can be changed
type savesChange struct {
	offset int64
	data   []byte
}

func (c *savesEditCopy) changes(patches []SavesPatch, only string) (map[string][]savesChange, error) {
	out := map[string][]savesChange{}
	for _, p := range patches {
		e, ok := c.files[p.File]
		if !ok {
			return nil, fmt.Errorf("%s is not in the copy", p.File)
		}
		if e.readOnly {
			return nil, fmt.Errorf("%s cannot be changed (the console keeps the save's own)", p.File)
		}
		data, err := base64.StdEncoding.DecodeString(p.Bytes)
		if err != nil {
			return nil, err
		}
		if p.Offset < 0 || p.Offset > e.size || int64(len(data)) > e.size-p.Offset {
			return nil, fmt.Errorf("a change at %d goes outside %s", p.Offset, p.File)
		}
		if only == "" || p.File == only {
			out[p.File] = append(out[p.File], savesChange{p.Offset, data})
		}
	}
	return out, nil
}

// apply writes the changes that fall in buf, which holds the file's bytes from at
func apply(buf []byte, at int64, changes []savesChange) {
	for _, ch := range changes {
		for i, b := range ch.data {
			if pos := ch.offset + int64(i) - at; pos >= 0 && pos < int64(len(buf)) {
				buf[pos] = b
			}
		}
	}
}

// readPatched reads length bytes of a file of the copy from offset, with the changes given applied: all of them, or
// an error when they go past its end.
func (c *savesEditCopy) readPatched(name string, offset, length int64, patches []SavesPatch) ([]byte, error) {
	all, err := c.changes(patches, name)
	if err != nil {
		return nil, err
	}
	buf, err := c.readAt(name, offset, length)
	if err != nil {
		return nil, err
	}
	if int64(len(buf)) != length {
		return nil, errors.New("outside the file")
	}
	apply(buf, offset, all[name])
	return buf, nil
}

// SavesEditFind gives where pattern is next in a file of the copy from `from`, with the changes not saved yet
// applied; -1 when it is not. With isHex the pattern is hexadecimal bytes ("FF 00 1A"), else text.
func (a *App) SavesEditFind(id, file, pattern string, isHex bool, from int64, patches []SavesPatch) (int64, error) {
	c, err := a.savesEditGet(id)
	if err != nil {
		return -1, err
	}
	want := []byte(pattern)
	if isHex {
		if want, err = hex.DecodeString(strings.Join(strings.Fields(pattern), "")); err != nil {
			return -1, errors.New("not hexadecimal bytes")
		}
	}
	if len(want) == 0 || len(want) > savesEditChunk {
		return -1, errors.New("nothing to find")
	}
	if _, ok := c.files[file]; !ok {
		return -1, fmt.Errorf("%s is not in the copy", file)
	}
	all, err := c.changes(patches, file)
	if err != nil {
		return -1, err
	}
	size := c.files[file].size
	for at := max(from, 0); at < size; at += savesEditChunk {
		// each piece also holds the start of the next, so a pattern across their edge is found
		buf, err := c.readAt(file, at, savesEditChunk+int64(len(want))-1)
		if err != nil {
			return -1, err
		}
		apply(buf, at, all[file])
		if i := bytes.Index(buf, want); i >= 0 {
			return at + int64(i), nil
		}
	}
	return -1, nil
}

// SavesEditDiff gives the stretches of a file that differ from the same file in another copy (at most 10,000); a
// file longer in one of them counts its bytes past the other's end. When the two differ in much of their length
// (or are of other lengths) and have data in common at other places, the stretches are the ones that differ once
// that data is matched up: what changed in place, and where data came, went or changed its length.
func (a *App) SavesEditDiff(id, file, otherPath string) ([]SavesRange, error) {
	c, err := a.savesEditGet(id)
	if err != nil {
		return nil, err
	}
	if _, ok := c.files[file]; !ok {
		return nil, fmt.Errorf("%s is not in the copy", file)
	}
	other, err := savesOpenCopy(otherPath)
	if err != nil {
		return nil, err
	}
	// the other copy is read as this one is: plain, when the game's cheats file decrypts it
	if len(c.layer[file]) > 0 {
		otherID := savesEditRegister(other)
		defer a.SavesEditClose(otherID)
		a.cheatsDecode(otherID, other)
		if len(other.layer[file]) == 0 {
			// plain bytes against cipher text would differ everywhere and say nothing
			return nil, errors.New("the other copy is not a save this game's lines open")
		}
	}
	oe, ok := other.files[file]
	if !ok {
		return nil, fmt.Errorf("the other copy has no %s", file)
	}
	size := c.files[file].size
	// two saves whose data moved about (a list grew, and what follows it is further on) differ nearly everywhere
	// place by place: they are compared as the same data moved (savesalign.go), and what is told is what really
	// changed, by its place in this copy
	if ranges, ok := savesDiffAligned(c, other, file); ok {
		return ranges, nil
	}
	common := min(size, oe.size)
	ranges := []SavesRange{}
	add := func(at int64) bool {
		if n := len(ranges); n > 0 && ranges[n-1].Offset+ranges[n-1].Length == at {
			ranges[n-1].Length++
			return true
		}
		ranges = append(ranges, SavesRange{Offset: at, Length: 1})
		return len(ranges) < savesEditMaxRanges
	}
	for at := int64(0); at < common; at += savesEditChunk {
		mine, err := c.readAt(file, at, min(savesEditChunk, common-at))
		if err != nil {
			return nil, err
		}
		theirs, err := other.readAt(file, at, int64(len(mine)))
		if err != nil {
			return nil, err
		}
		for i := range mine {
			if mine[i] != theirs[i] && !add(at+int64(i)) {
				return ranges, nil
			}
		}
	}
	if longer := max(size, oe.size); longer > common {
		if n := len(ranges); n > 0 && ranges[n-1].Offset+ranges[n-1].Length == common {
			ranges[n-1].Length += longer - common
		} else {
			ranges = append(ranges, SavesRange{Offset: common, Length: longer - common})
		}
	}
	return ranges, nil
}

// SavesEditSave writes the copy with the changes as a new copy beside it (named for now, as MaxPack names copies)
// and gives its path. The copy opened stays as it was.
func (a *App) SavesEditSave(id string, patches []SavesPatch) (string, error) {
	c, err := a.savesEditGet(id)
	if err != nil {
		return "", err
	}
	if _, err := c.changes(patches, ""); err != nil {
		return "", err
	}
	// a file about to be changed whose game has no lines for its checksum: MaxPack looks for the checksum in the
	// copy, and keeps it right from now on when it finds it (savessum.go)
	a.cheatsSumChanged(id, c, patches)
	// a file shown plain is signed and encrypted again, with the changes in it
	if patches, err = a.cheatsSeal(id, c, patches); err != nil {
		return "", err
	}
	all, err := c.changes(patches, "")
	if err != nil {
		return "", err
	}
	title, _ := c.manifest["title_id"].(string)
	dir, _ := c.manifest["dir_name"].(string)
	uid, _ := c.manifest["uid"].(string)
	folder := filepath.Dir(c.path)
	now := time.Now().UTC()
	var to string
	for i := 0; ; i++ {
		to = filepath.Join(folder, fmt.Sprintf("%s_%s_%s_%s_o.mpsave", title, dir, uid, now.Add(time.Duration(i)*time.Second).Format("20060102-150405")))
		if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
			break
		}
		if i > 100 {
			return "", errors.New("no free name for the new copy")
		}
	}
	if filepath.Dir(to) != folder || !savesValidName(filepath.Base(to)) {
		return "", errors.New("the copy's manifest gives no name MaxPack takes")
	}
	part := to + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	done := false
	defer func() {
		if !done {
			out.Close()
			os.Remove(part)
		}
	}()
	w := zip.NewWriter(out)
	sums, sizes := map[string]string{}, map[string]int64{}
	modified := now
	for _, name := range c.order {
		e := c.files[name]
		h := &zip.FileHeader{Name: name, Method: zip.Store, Modified: modified}
		h.SetMode(0o644)
		zw, err := w.CreateHeader(h)
		if err != nil {
			return "", err
		}
		sum := sha256.New()
		if p := c.packed[name]; p != nil && len(all[name]) == 0 {
			// nothing of it changed: it is written as it was kept, byte for byte (packing it again would give
			// other bytes for the same file)
			f, err := os.Open(c.path)
			if err != nil {
				return "", err
			}
			_, err = io.Copy(io.MultiWriter(sum, zw), io.NewSectionReader(f, e.offset, p.stored))
			f.Close()
			if err != nil {
				return "", err
			}
			sums[name] = hex.EncodeToString(sum.Sum(nil))
			continue
		}
		if p := c.packed[name]; p != nil {
			// the file whole, changed, and packed again: it must unpack to the same bytes before it is written
			plain, err := c.readAt(name, 0, e.size)
			if err != nil {
				return "", err
			}
			apply(plain, 0, all[name])
			stored, err := p.pack(plain)
			if err != nil {
				return "", err
			}
			if back := savesUnpack(stored); back == nil || !bytes.Equal(back.plain, plain) || len(stored) > savesPackedMaxRaw {
				return "", fmt.Errorf("%s does not pack again as it was", name)
			}
			sum.Write(stored)
			if _, err := zw.Write(stored); err != nil {
				return "", err
			}
			sums[name] = hex.EncodeToString(sum.Sum(nil))
			sizes[name] = int64(len(stored))
			continue
		}
		for at := int64(0); at < e.size; at += savesEditChunk {
			buf, err := c.readAt(name, at, savesEditChunk)
			if err != nil {
				return "", err
			}
			apply(buf, at, all[name])
			sum.Write(buf)
			if _, err := zw.Write(buf); err != nil {
				return "", err
			}
		}
		sums[name] = hex.EncodeToString(sum.Sum(nil))
	}
	manifest := map[string]any{}
	for k, v := range c.manifest {
		manifest[k] = v
	}
	var files []any
	for _, item := range c.manifest["files"].([]any) {
		m := map[string]any{}
		for k, v := range item.(map[string]any) {
			m[k] = v
		}
		m["sha256"] = sums[m["path"].(string)]
		if size, ok := sizes[m["path"].(string)]; ok {
			m["size"] = json.Number(strconv.FormatInt(size, 10))
		}
		files = append(files, m)
	}
	manifest["files"] = files
	manifest["created"] = now.Format(time.RFC3339)
	manifest["edited"] = true
	manifest["edited_from"] = c.name
	data, _ := json.MarshalIndent(manifest, "", " ")
	h := &zip.FileHeader{Name: "manifest.json", Method: zip.Store, Modified: modified}
	h.SetMode(0o644)
	zw, err := w.CreateHeader(h)
	if err != nil {
		return "", err
	}
	if _, err := zw.Write(data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	done = true
	// the copy written must open as any copy does before it takes its name
	if _, err := savesOpenCopy(part); err != nil {
		os.Remove(part)
		return "", fmt.Errorf("the new copy reads back wrong: %v", err)
	}
	if err := os.Link(part, to); err != nil {
		if _, serr := os.Lstat(to); serr == nil {
			os.Remove(part)
			return "", errors.New("a copy of that name came meanwhile")
		}
		if err := os.Rename(part, to); err != nil {
			os.Remove(part)
			return "", err
		}
	} else {
		os.Remove(part)
	}
	return to, nil
}
