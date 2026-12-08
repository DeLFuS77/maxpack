// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/internal/system"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Cheats of the Saves section: one Apollo .savepatch file per game (Cheats/<title id>.savepatch in the saves folder),
// in its text form (https://bucanero.github.io/apollo-lib/savepatch.html). MaxPack writes and applies the "BSD" kind
// of code that needs no Python: `write at`, `search` and `write next`. A cheat with anything else (Python, Save
// Wizard codes, other commands) is listed but not applied, never half.

// SavePatch is a .savepatch file read.
type SavePatch struct {
	Title  string // the title id of its first comment line, "" when none
	Header []string
	Cheats []SaveCheat
	// the lines as they were, so a file is written back as it came with the cheats added at its end
	lines []string
}

// SaveCheat is one cheat of a file.
type SaveCheat struct {
	Name        string
	Default     bool
	Info        bool
	Target      string // the file it applies to, as the file names it (":memory.dat")
	Unsupported string // why MaxPack does not apply it; "" when it does
	ops         []cheatOp
}

// a write: at At, or At bytes after where Search is found (Search not nil)
type cheatOp struct {
	search []byte
	at     int64
	value  []byte
}

// Cheat is a cheat as the page lists it.
type Cheat struct {
	Name       string `json:"name"`
	Default    bool   `json:"default"`
	Applicable bool   `json:"applicable"`
	Why        string `json:"why"` // why it is not applicable
}

var (
	cheatSaveWizard = regexp.MustCompile(`^[0-9A-Fa-f]{8} [0-9A-Za-z{}]+$`)
	cheatWriteAt    = regexp.MustCompile(`(?i)^write\s+(at|next)\s+(\S+?)\s*:\s*(.+)$`)
	cheatSearch     = regexp.MustCompile(`(?i)^search\s+(.+)$`)
)

// cheatNumber reads a position: 0x… hexadecimal, (…) decimal, or plain hexadecimal as Apollo's BSD takes it.
func cheatNumber(s string) (int64, error) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")"):
		return strconv.ParseInt(strings.TrimSpace(s[1:len(s)-1]), 10, 64)
	case strings.HasPrefix(strings.ToLower(s), "0x"):
		return strconv.ParseInt(s[2:], 16, 64)
	default:
		return strconv.ParseInt(s, 16, 64)
	}
}

// cheatValue reads a value: "text" or 0x… hexadecimal bytes.
func cheatValue(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		return []byte(s[1 : len(s)-1]), nil
	}
	if strings.HasPrefix(strings.ToLower(s), "0x") {
		b, err := hex.DecodeString(s[2:])
		if err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%q is not a value MaxPack writes", s)
}

// parseSavePatch reads the text of a .savepatch file.
func parseSavePatch(text string) (SavePatch, error) {
	p := SavePatch{}
	target := ""
	var cur *SaveCheat
	inHeader := true
	finish := func() {
		if cur == nil {
			return
		}
		if cur.Unsupported == "" && cur.Info && len(cur.ops) == 0 {
			cur.Unsupported = "a note, with nothing to apply"
		}
		if cur.Unsupported == "" && len(cur.ops) == 0 {
			cur.Unsupported = "it has no code"
		}
		p.Cheats = append(p.Cheats, *cur)
		cur = nil
	}
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		p.lines = append(p.lines, raw)
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, ";"):
			if inHeader && cur == nil {
				p.Header = append(p.Header, strings.TrimSpace(line[1:]))
				if p.Title == "" && len(p.Header) == 1 {
					if id := strings.TrimSpace(line[1:]); savesTitlePattern.MatchString(id) {
						p.Title = id
					}
				}
			}
			continue
		}
		inHeader = false
		switch {
		case strings.HasPrefix(line, ":"):
			finish()
			target = strings.TrimSpace(line[1:])
		case strings.HasPrefix(line, "{"):
			// an option list ({NAME}…{/NAME}): the codes that use it are not applied
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			finish()
			name := line[1 : len(line)-1]
			if strings.HasPrefix(strings.ToLower(name), "group:") {
				continue
			}
			c := SaveCheat{Target: target}
			for {
				i := strings.Index(name, ":")
				if i < 0 {
					break
				}
				flag := strings.ToUpper(strings.TrimSpace(name[:i]))
				switch flag {
				case "DEFAULT":
					c.Default = true
				case "INFO":
					c.Info = true
				case "PYTHON":
					c.Unsupported = "it needs Python"
				case "SW", "BSD", "LE", "BE":
				default:
					flag = ""
				}
				if flag == "" {
					break
				}
				name = name[i+1:]
			}
			c.Name = strings.TrimSpace(name)
			if c.Target == "" && c.Unsupported == "" {
				c.Unsupported = "it names no file"
			}
			cur = &c
		case cur == nil:
			// a code with no cheat before it
		case cur.Unsupported != "":
		default:
			if m := cheatWriteAt.FindStringSubmatch(line); m != nil {
				at, err := cheatNumber(m[2])
				value, verr := cheatValue(m[3])
				switch {
				case err != nil || at < 0:
					cur.Unsupported = fmt.Sprintf("%q is not a position", m[2])
				case verr != nil:
					cur.Unsupported = verr.Error()
				case strings.EqualFold(m[1], "next"):
					if n := len(cur.ops); n == 0 || cur.ops[n-1].search == nil || cur.ops[n-1].value != nil {
						cur.Unsupported = "write next with no search before it"
					} else {
						cur.ops[n-1].at, cur.ops[n-1].value = at, value
					}
				default:
					cur.ops = append(cur.ops, cheatOp{at: at, value: value})
				}
			} else if m := cheatSearch.FindStringSubmatch(line); m != nil {
				pattern, err := cheatValue(m[1])
				if err != nil {
					cur.Unsupported = err.Error()
				} else {
					cur.ops = append(cur.ops, cheatOp{search: pattern})
				}
			} else if cheatSaveWizard.MatchString(line) {
				cur.Unsupported = "Save Wizard codes"
			} else {
				cur.Unsupported = fmt.Sprintf("%q", strings.Fields(line)[0]) + " is a command MaxPack does not apply"
			}
		}
	}
	finish()
	for i := range p.Cheats {
		for _, op := range p.Cheats[i].ops {
			if op.search != nil && op.value == nil && p.Cheats[i].Unsupported == "" {
				p.Cheats[i].Unsupported = "a search with no write after it"
			}
		}
	}
	return p, nil
}

// String is the file's text: the lines read, and what was added.
func (p SavePatch) String() string {
	return strings.Join(p.lines, "\n")
}

// cheatsFile is the .savepatch of a game in the saves folder.
func (a *App) cheatsFile(titleID string) (string, error) {
	if !savesTitlePattern.MatchString(titleID) {
		return "", errors.New("not a title id")
	}
	return filepath.Join(a.SavesFolder(), "Cheats", titleID+".savepatch"), nil
}

func (a *App) cheatsRead(titleID string) (SavePatch, error) {
	file, err := a.cheatsFile(titleID)
	if err != nil {
		return SavePatch{}, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return SavePatch{}, nil
	}
	if err != nil {
		return SavePatch{}, err
	}
	return parseSavePatch(string(data))
}

// SavesCheats lists the cheats of a game.
func (a *App) SavesCheats(titleID string) ([]Cheat, error) {
	p, err := a.cheatsRead(titleID)
	if err != nil {
		return nil, err
	}
	out := []Cheat{}
	for _, c := range p.Cheats {
		out = append(out, Cheat{Name: c.Name, Default: c.Default, Applicable: c.Unsupported == "", Why: c.Unsupported})
	}
	return out, nil
}

// cheatTargetName is how a .savepatch names a file of the copy: its path under files/, with "\".
func cheatTargetName(file string) string {
	return strings.ReplaceAll(strings.TrimPrefix(file, "files/"), "/", "\\")
}

// SavesCheatAdd keeps the changes made in the editor as a cheat of that game, at the end of its .savepatch: one
// `write at` per run of bytes side by side.
func (a *App) SavesCheatAdd(editID, name string, patches []SavesPatch) error {
	c, err := a.savesEditGet(editID)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "[]\r\n:") || len(name) > 120 {
		return errors.New("a cheat's name has no [ ] : or line breaks")
	}
	all, err := c.changes(patches, "")
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return errors.New("there are no changes to keep")
	}
	title, _ := c.manifest["title_id"].(string)
	file, err := a.cheatsFile(title)
	if err != nil {
		return err
	}
	p, err := a.cheatsRead(title)
	if err != nil {
		return err
	}
	for _, existing := range p.Cheats {
		if strings.EqualFold(existing.Name, name) {
			return fmt.Errorf("there is a cheat called %s already", existing.Name)
		}
	}
	lines := p.lines
	if len(p.Cheats) == 0 && len(lines) <= 1 {
		lines = []string{";" + title, ";" + title, ";by MaxPack", ""}
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	files := make([]string, 0, len(all))
	for f := range all {
		files = append(files, f)
	}
	sort.Strings(files)
	for i, f := range files {
		lines = append(lines, "", ":"+cheatTargetName(f))
		if i == 0 {
			lines = append(lines, "["+name+"]")
		} else {
			lines = append(lines, "["+name+" ("+path.Base(f)+")]")
		}
		// the bytes changed, in order, as runs of bytes side by side
		byOffset := map[int64]byte{}
		for _, ch := range all[f] {
			for i, b := range ch.data {
				byOffset[ch.offset+int64(i)] = b
			}
		}
		offsets := make([]int64, 0, len(byOffset))
		for o := range byOffset {
			offsets = append(offsets, o)
		}
		sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
		for i := 0; i < len(offsets); {
			j := i
			run := []byte{byOffset[offsets[i]]}
			for j+1 < len(offsets) && offsets[j+1] == offsets[j]+1 {
				j++
				run = append(run, byOffset[offsets[j]])
			}
			lines = append(lines, fmt.Sprintf("write at 0x%X: 0x%s", offsets[i], strings.ToUpper(hex.EncodeToString(run))))
			i = j + 1
		}
	}
	lines = append(lines, "")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".part"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\r\n")), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// cheatFiles gives the files of the copy a cheat's target names (its folder part is left out; * and ? match).
func cheatFiles(c *savesEditCopy, target string) []string {
	want := strings.ToLower(strings.ReplaceAll(target, "\\", "/"))
	out := []string{}
	for _, name := range c.order {
		rel := strings.ToLower(strings.TrimPrefix(name, "files/"))
		if ok, _ := path.Match(want, rel); ok || rel == want {
			out = append(out, name)
		} else if i := strings.Index(want, "/"); i >= 0 {
			// ":<folder>\<file>": the folder is the save's, not a folder in it
			if ok, _ := path.Match(want[i+1:], rel); ok {
				out = append(out, name)
			}
		}
	}
	return out
}

// SavesCheatApply writes a copy for another user with the cheats named applied, as a new copy beside it (as the
// editor's Save does); the copy given stays as it was. Nothing is written when any of them cannot be applied whole.
func (a *App) SavesCheatApply(copyPath string, names []string) (string, error) {
	view, err := a.SavesEditOpen(copyPath)
	if err != nil {
		return "", err
	}
	defer a.SavesEditClose(view.ID)
	c, _ := a.savesEditGet(view.ID)
	title, _ := c.manifest["title_id"].(string)
	p, err := a.cheatsRead(title)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("no cheat chosen")
	}
	var patches []SavesPatch
	for _, name := range names {
		var cheat *SaveCheat
		for i := range p.Cheats {
			if p.Cheats[i].Name == name {
				cheat = &p.Cheats[i]
				break
			}
		}
		if cheat == nil {
			return "", fmt.Errorf("there is no cheat %s", name)
		}
		if cheat.Unsupported != "" {
			return "", fmt.Errorf("%s cannot be applied: %s", name, cheat.Unsupported)
		}
		files := cheatFiles(c, cheat.Target)
		if len(files) == 0 {
			return "", fmt.Errorf("%s: the copy has no %s", name, cheat.Target)
		}
		for _, file := range files {
			if c.files[file].readOnly {
				return "", fmt.Errorf("%s: %s cannot be changed (the console keeps the save's own)", name, file)
			}
			for _, op := range cheat.ops {
				at := op.at
				if op.search != nil {
					found, err := a.SavesEditFind(view.ID, file, hex.EncodeToString(op.search), true, 0, patches)
					if err != nil {
						return "", fmt.Errorf("%s: %v", name, err)
					}
					if found < 0 {
						return "", fmt.Errorf("%s: what it searches is not in %s", name, path.Base(file))
					}
					at = found + op.at
				}
				if at < 0 || at+int64(len(op.value)) > c.files[file].size {
					return "", fmt.Errorf("%s: it writes outside %s", name, path.Base(file))
				}
				patches = append(patches, SavesPatch{File: file, Offset: at, Bytes: base64.StdEncoding.EncodeToString(op.value)})
			}
		}
	}
	return a.SavesEditSave(view.ID, patches)
}

// SavesCheatImport asks for a .savepatch file and adds its cheats to the game its first line names (or its file name).
func (a *App) SavesCheatImport() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	file, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Filters: []wailsruntime.FileFilter{{DisplayName: "*.savepatch", Pattern: "*.savepatch"}},
	})
	if err != nil || file == "" {
		return "", err
	}
	return a.cheatsImport(file)
}

func (a *App) cheatsImport(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	p, err := parseSavePatch(string(data))
	if err != nil {
		return "", err
	}
	title := p.Title
	if stem := strings.ToUpper(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))); title == "" && savesTitlePattern.MatchString(stem) {
		title = stem
	}
	if title == "" {
		return "", errors.New("the file does not say its game: its first line must be ;<title id>")
	}
	to, err := a.cheatsFile(title)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	text := string(data)
	if old, err := os.ReadFile(to); err == nil {
		text = strings.TrimRight(string(old), "\r\n ") + "\r\n\r\n" + text
	}
	tmp := to + ".part"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return "", err
	}
	return title, os.Rename(tmp, to)
}

// SavesOpenCheats opens the folder of the cheats in the file manager (made first when it is not there).
func (a *App) SavesOpenCheats() error {
	folder := filepath.Join(a.SavesFolder(), "Cheats")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return system.OpenFile(folder)
}
