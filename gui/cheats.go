// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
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
// of code that needs no Python: `write at`, `search` (with `:N` for the Nth match) and `write next`, and most Save
// Wizard codes (cheats_sw.go). A cheat with anything else (Python, other codes or commands, both kinds at once) is
// listed but not applied, never half; a "(Required)" cheat goes with every cheat of its file, and when it cannot be
// applied none of them is.
//
// The errors a page shows are "cheat:<code>:<detail>" (cheatError), so the page says them in its language.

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
	Name     string
	Default  bool
	Info     bool
	Required bool
	Target   string // the file it applies to, as the file names it ("memory.dat", "SAVE\\memory.dat", "*.DAT")
	Why      string // the code of why MaxPack does not apply it ("python", "savewizard", …); "" when it does
	Detail   string // what Why is about (a command, a value), as the file has it
	ops      []cheatOp
	sw       []swCode        // its Save Wizard codes, when it is of them
	swLines  []string        // their lines, as read
	big      bool            // [BE:]: its Save Wizard values are big-endian
	vars     map[string]bool // the variables its "set" lines made so far (while it is read)
}

// a write: at At, or At bytes after the Nth (Nth from 1) place where Search is found (Search not nil)
type cheatOp struct {
	search []byte
	nth    int
	at     int64
	value  []byte
	// the checksum lines of a BSD cheat: "set" a variable to expr, "range" (expr to expr2), "writevar" (the
	// variable name written at at)
	kind, name, expr, expr2 string
}

var (
	cheatSet      = regexp.MustCompile(`(?i)^set\s+\[(\w+)\]\s*:\s*(.+)$`)
	cheatSetRange = regexp.MustCompile(`(?i)^set\s+range\s*:\s*(.+?)\s*,\s*(.+)$`)
	cheatRead     = regexp.MustCompile(`(?i)^read\(\s*(\S+?)\s*,\s*(\S+?)\s*\)$`)
	cheatArith    = regexp.MustCompile(`^\[(\w+)\]\s*(?:([+-])\s*(\S+))?$`)
	cheatVarRef   = regexp.MustCompile(`^\[(\w+)\]$`)
)

// cheatExprOK tells whether MaxPack computes a "set [var]:" expression, with the variables set so far.
func cheatExprOK(expr string, vars map[string]bool) bool {
	e := strings.TrimSpace(expr)
	switch strings.ToLower(e) {
	case "endian_swap", "md5", "sha1", "sha256":
		return true
	}
	if m := cheatRead.FindStringSubmatch(e); m != nil {
		_, e1 := cheatNumber(m[1])
		n, e2 := cheatNumber(m[2])
		return e1 == nil && e2 == nil && n > 0 && n <= 64
	}
	if m := cheatArith.FindStringSubmatch(e); m != nil {
		if !vars[strings.ToLower(m[1])] {
			return false
		}
		_, err := cheatNumber(m[3])
		return m[2] == "" || err == nil
	}
	_, err := cheatNumber(e)
	return err == nil && (strings.HasPrefix(strings.ToLower(e), "0x") || strings.HasPrefix(e, "("))
}

// cheatBoundOK tells whether a range end is a number, a variable set so far, or EOF.
func cheatBoundOK(b string, vars map[string]bool) bool {
	b = strings.TrimSpace(b)
	if strings.EqualFold(b, "eof") {
		return true
	}
	if m := cheatVarRef.FindStringSubmatch(b); m != nil {
		return vars[strings.ToLower(m[1])]
	}
	_, err := cheatNumber(b)
	return err == nil
}

// Cheat is a cheat as the page lists it: by its place in the file (Index), as names may repeat.
type Cheat struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Default    bool   `json:"default"`
	Required   bool   `json:"required"`
	Applicable bool   `json:"applicable"`
	Why        string `json:"why"`
	Detail     string `json:"detail"`
}

var (
	cheatSaveWizard = regexp.MustCompile(`^[0-9A-Fa-f]{8} [0-9A-Za-z{}]+$`)
	cheatWriteAt    = regexp.MustCompile(`(?i)^write\s+(at|next)\s+(\S+?)\s*:\s*(.+)$`)
	cheatSearch     = regexp.MustCompile(`(?i)^search\s+(.+?)(?::(\d+))?$`)
)

// cheatError is an error the page says by its code.
func cheatError(code string, detail any) error {
	return fmt.Errorf("cheat:%s:%v", code, detail)
}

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
func cheatValue(s string) ([]byte, bool) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) && len(s) > 2 {
		return []byte(s[1 : len(s)-1]), true
	}
	if strings.HasPrefix(strings.ToLower(s), "0x") {
		if b, err := hex.DecodeString(s[2:]); err == nil && len(b) > 0 {
			return b, true
		}
	}
	return nil, false
}

// parseSavePatch reads the text of a .savepatch file.
func parseSavePatch(text string) (SavePatch, error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	p := SavePatch{}
	target := ""
	var cur *SaveCheat
	inHeader := true
	off := func(why, detail string) {
		if cur.Why == "" {
			cur.Why, cur.Detail = why, detail
		}
	}
	finish := func() {
		if cur == nil {
			return
		}
		for _, op := range cur.ops {
			if op.search != nil && op.value == nil {
				off("search_alone", "")
			}
		}
		if len(cur.swLines) > 0 && cur.Why == "" {
			codes, kind := parseSaveWizard(cur.swLines)
			if codes == nil {
				off("savewizard", kind)
			}
			cur.sw = codes
		}
		empty := len(cur.ops) == 0 && len(cur.swLines) == 0
		if cur.Info && empty {
			off("note", "")
		}
		if empty {
			off("no_code", "")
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
			cur = &c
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
					off("python", "")
				case "BE":
					c.big = true
				case "LE":
					c.big = false
				case "SW", "BSD":
				default:
					flag = ""
				}
				if flag == "" {
					break
				}
				name = name[i+1:]
			}
			c.Name = strings.TrimSpace(name)
			c.Required = strings.HasSuffix(strings.ToLower(c.Name), "(required)")
			if c.Target == "" {
				off("no_file", "")
			}
		case cur == nil:
			// a code with no cheat before it
		case cur.Why != "":
		case cheatSaveWizard.MatchString(line):
			if len(cur.ops) > 0 {
				off("mixed", "")
			} else {
				cur.swLines = append(cur.swLines, line)
			}
		case len(cur.swLines) > 0:
			// a line of another kind after Save Wizard codes
			off("mixed", "")
		default:
			if m := cheatWriteAt.FindStringSubmatch(line); m != nil {
				at, err := cheatNumber(m[2])
				value, ok := cheatValue(m[3])
				n := len(cur.ops)
				v := cheatVarRef.FindStringSubmatch(strings.TrimSpace(m[3]))
				switch {
				case err != nil || at < 0:
					off("position", m[2])
				case v != nil && strings.EqualFold(m[1], "at") && cur.vars[strings.ToLower(v[1])]:
					cur.ops = append(cur.ops, cheatOp{kind: "writevar", at: at, name: strings.ToLower(v[1])})
				case !ok:
					off("value", m[3])
				case strings.EqualFold(m[1], "next"):
					if n == 0 || cur.ops[n-1].search == nil {
						off("next_alone", "")
					} else if cur.ops[n-1].value == nil {
						cur.ops[n-1].at, cur.ops[n-1].value = at, value
					} else {
						// another write after the same search
						cur.ops = append(cur.ops, cheatOp{search: cur.ops[n-1].search, nth: cur.ops[n-1].nth, at: at, value: value})
					}
				default:
					cur.ops = append(cur.ops, cheatOp{at: at, value: value})
				}
			} else if m := cheatSearch.FindStringSubmatch(line); m != nil {
				pattern, ok := cheatValue(m[1])
				nth := 1
				if m[2] != "" {
					nth, _ = strconv.Atoi(m[2])
				}
				if !ok || nth < 1 || nth > 1000000 {
					off("value", m[1])
				} else {
					cur.ops = append(cur.ops, cheatOp{search: pattern, nth: nth})
				}
			} else if m := cheatSetRange.FindStringSubmatch(line); m != nil {
				if cheatBoundOK(m[1], cur.vars) && cheatBoundOK(m[2], cur.vars) {
					cur.ops = append(cur.ops, cheatOp{kind: "range", expr: m[1], expr2: m[2]})
				} else {
					off("value", m[1]+","+m[2])
				}
			} else if m := cheatSet.FindStringSubmatch(line); m != nil {
				name := strings.ToLower(m[1])
				if (strings.EqualFold(strings.TrimSpace(m[2]), "endian_swap") && !cur.vars[name]) || !cheatExprOK(m[2], cur.vars) {
					off("command", "set "+strings.TrimSpace(m[2]))
				} else {
					cur.ops = append(cur.ops, cheatOp{kind: "set", name: name, expr: strings.TrimSpace(m[2])})
					if cur.vars == nil {
						cur.vars = map[string]bool{}
					}
					cur.vars[name] = true
				}
			} else {
				off("command", strings.Fields(line)[0])
			}
		}
	}
	finish()
	return p, nil
}

// String is the file's text: the lines read, and what was added.
func (p SavePatch) String() string {
	return strings.Join(p.lines, "\n")
}

// cheatsFile is the .savepatch of a game in the saves folder.
func (a *App) cheatsFile(titleID string) (string, error) {
	if !savesTitlePattern.MatchString(titleID) {
		return "", cheatError("no_title", titleID)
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

// cheatsWriteFile writes a game's .savepatch whole, through a .part beside it.
func cheatsWriteFile(file, text string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".part"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// SavesCheats lists the cheats of a game.
func (a *App) SavesCheats(titleID string) ([]Cheat, error) {
	p, err := a.cheatsRead(titleID)
	if err != nil {
		return nil, err
	}
	out := []Cheat{}
	for i, c := range p.Cheats {
		out = append(out, Cheat{Index: i, Name: c.Name, Default: c.Default, Required: c.Required, Applicable: c.Why == "", Why: c.Why, Detail: c.Detail})
	}
	return out, nil
}

// cheatTargetName is how a .savepatch names a file of the copy: its path under files/, with "\".
func cheatTargetName(file string) string {
	return strings.ReplaceAll(strings.TrimPrefix(file, "files/"), "/", "\\")
}

// SavesCheatAdd keeps the changes made in the editor as a cheat of that game, at the end of its .savepatch: one
// `write at` per run of bytes side by side. A cheat is of one file: changes in more than one are refused.
func (a *App) SavesCheatAdd(editID, name string, patches []SavesPatch) error {
	c, err := a.savesEditGet(editID)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "[]\r\n:;") || len(name) > 120 {
		return cheatError("name", name)
	}
	all, err := c.changes(patches, "")
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return cheatError("no_changes", "")
	}
	if len(all) > 1 {
		return cheatError("files", len(all))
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
			return cheatError("dup", existing.Name)
		}
	}
	lines := p.lines
	if len(p.Cheats) == 0 && strings.TrimSpace(strings.Join(lines, "")) == "" {
		game := title
		if row, ok := c.manifest["db_row"].(map[string]any); ok {
			if t, _ := row["main_title"].(string); strings.TrimSpace(t) != "" && !strings.ContainsAny(t, "\r\n") {
				game = strings.TrimSpace(t)
			}
		}
		lines = []string{";" + title, ";" + game, ";by MaxPack"}
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	for f, changes := range all {
		lines = append(lines, "", ":"+cheatTargetName(f), "["+name+"]")
		byOffset := map[int64]byte{}
		for _, ch := range changes {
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
	return cheatsWriteFile(file, strings.Join(lines, "\r\n"))
}

// cheatFiles gives the files of the copy a cheat's target names. ":<folder>\<file>" names the save's folder too (the
// copy's dir_name), and is of no file when it is another; * and ? match; a bare file name matches it in any folder.
func cheatFiles(c *savesEditCopy, target string) []string {
	want := strings.ToLower(strings.ReplaceAll(target, "\\", "/"))
	if i := strings.Index(want, "/"); i >= 0 {
		dir, _ := c.manifest["dir_name"].(string)
		if ok, _ := path.Match(want[:i], strings.ToLower(dir)); ok {
			return cheatMatch(c, want[i+1:])
		}
	}
	// a bare name, or a path inside the save (a folder that is not the save's matches nothing else)
	return cheatMatch(c, want)
}

func cheatMatch(c *savesEditCopy, want string) []string {
	out := []string{}
	for _, name := range c.order {
		if !strings.HasPrefix(name, "files/") {
			continue
		}
		rel := strings.ToLower(strings.TrimPrefix(name, "files/"))
		ok, _ := path.Match(want, rel)
		if !ok && !strings.Contains(want, "/") {
			ok, _ = path.Match(want, path.Base(rel))
		}
		if ok {
			out = append(out, name)
		}
	}
	return out
}

// SavesCheatApply writes a copy for another user with the cheats chosen (by their place in the list) applied, as a
// new copy beside it (as the editor's Save does); the copy given stays as it was. The "(Required)" cheats of the files
// they touch go first. Nothing is written when any of them cannot be applied whole.
func (a *App) SavesCheatApply(copyPath string, chosen []int) (string, error) {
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
	if len(chosen) == 0 {
		return "", cheatError("none", "")
	}
	// the cheats chosen, each with its files; then the required ones of those files, first
	type job struct {
		cheat *SaveCheat
		files []string
	}
	var jobs []job
	touched := map[string]bool{}
	for _, i := range chosen {
		if i < 0 || i >= len(p.Cheats) {
			return "", cheatError("none", i)
		}
		ch := &p.Cheats[i]
		if ch.Why != "" {
			return "", cheatError("off", ch.Name)
		}
		files := cheatFiles(c, ch.Target)
		if len(files) == 0 {
			return "", cheatError("no_target", ch.Name+": "+ch.Target)
		}
		for _, f := range files {
			if c.files[f].readOnly {
				return "", cheatError("read_only", ch.Name)
			}
			touched[f] = true
		}
		jobs = append(jobs, job{ch, files})
	}
	var required []job
	for i := range p.Cheats {
		ch := &p.Cheats[i]
		if !ch.Required {
			continue
		}
		var files []string
		for _, f := range cheatFiles(c, ch.Target) {
			if touched[f] {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			continue
		}
		if ch.Why != "" {
			return "", cheatError("required", ch.Name)
		}
		required = append(required, job{ch, files})
	}
	// a required cheat ticked too goes with the required ones, after the others
	others := jobs[:0]
	for _, j := range jobs {
		if !j.cheat.Required {
			others = append(others, j)
		}
	}
	jobs = others
	var patches []SavesPatch
	// a "(Required)" cheat is most often the save's checksum: it goes after the changes
	for _, j := range append(jobs, required...) {
		for _, file := range j.files {
			if len(j.cheat.sw) > 0 {
				if patches, err = a.saveWizardRun(view.ID, c, file, j.cheat, patches); err != nil {
					return "", err
				}
				continue
			}
			size := c.files[file].size
			vars := map[string][]byte{}
			lo, hi := int64(0), size-1
			for _, op := range j.cheat.ops {
				switch op.kind {
				case "set":
					v, err := cheatEval(c, file, op.expr, vars[op.name], vars, lo, hi, patches)
					if err != nil {
						return "", cheatError("outside", j.cheat.Name+": "+err.Error())
					}
					vars[op.name] = v
					continue
				case "range":
					l, e1 := cheatBound(op.expr, vars, size)
					h, e2 := cheatBound(op.expr2, vars, size)
					if e1 != nil || e2 != nil || l < 0 || h < l || h >= size {
						return "", cheatError("outside", j.cheat.Name)
					}
					lo, hi = l, h
					continue
				case "writevar":
					v := vars[op.name]
					if op.at < 0 || op.at > size || int64(len(v)) > size-op.at {
						return "", cheatError("outside", j.cheat.Name)
					}
					patches = append(patches, SavesPatch{File: file, Offset: op.at, Bytes: base64.StdEncoding.EncodeToString(v)})
					continue
				}
				at := op.at
				if op.search != nil {
					found := int64(-1)
					for n, from := 0, int64(0); n < op.nth; n++ {
						found, err = a.SavesEditFind(view.ID, file, hex.EncodeToString(op.search), true, from, patches)
						if err != nil {
							return "", err
						}
						if found < 0 {
							break
						}
						from = found + 1
					}
					if found < 0 {
						return "", cheatError("not_found", j.cheat.Name)
					}
					if op.at > size-found {
						return "", cheatError("outside", j.cheat.Name)
					}
					at = found + op.at
				}
				if at < 0 || at > size || int64(len(op.value)) > size-at {
					return "", cheatError("outside", j.cheat.Name)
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
	return a.cheatsImportData(data, file)
}

// cheatsImportData adds the cheats of a .savepatch's bytes (file names it, for its game when its first line does not)
// to that game's file.
func (a *App) cheatsImportData(data []byte, file string) (string, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if bytes.IndexByte(data, 0) >= 0 {
		return "", cheatError("empty", filepath.Base(file))
	}
	p, err := parseSavePatch(string(data))
	if err != nil {
		return "", err
	}
	if len(p.Cheats) == 0 {
		return "", cheatError("empty", filepath.Base(file))
	}
	title := p.Title
	if stem := strings.ToUpper(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))); title == "" && savesTitlePattern.MatchString(stem) {
		title = stem
	}
	if title == "" {
		return "", cheatError("no_title", filepath.Base(file))
	}
	to, err := a.cheatsFile(title)
	if err != nil {
		return "", err
	}
	text := strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n ")
	if old, err := os.ReadFile(to); err == nil {
		oldText := strings.ReplaceAll(string(old), "\r\n", "\n")
		if strings.Contains(oldText, text) {
			return "", cheatError("already", filepath.Base(file))
		}
		// a ":" with no file before it: a cheat of the file imported with no target of its own takes none of the last
		text = strings.TrimRight(oldText, "\n ") + "\n\n:\n" + text
	}
	return title, cheatsWriteFile(to, strings.ReplaceAll(text, "\n", "\r\n")+"\r\n")
}

// SavesOpenCheats opens the folder of the cheats in the file manager (made first when it is not there).
func (a *App) SavesOpenCheats() error {
	folder := filepath.Join(a.SavesFolder(), "Cheats")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return system.OpenFile(folder)
}

// cheatNumberOf is a variable's bytes as a big-endian number (Apollo's scripts swap a little-endian value first).
func cheatNumberOf(b []byte) uint64 {
	var n uint64
	for _, x := range b[max(0, len(b)-8):] {
		n = n<<8 | uint64(x)
	}
	return n
}

// cheatBytesOf is n as width big-endian bytes.
func cheatBytesOf(n uint64, width int) []byte {
	out := make([]byte, width)
	for i := width - 1; i >= 0; i-- {
		out[i] = byte(n)
		n >>= 8
	}
	return out
}

// cheatBound is a range end: a number, a variable's value, or EOF (the last byte).
func cheatBound(b string, vars map[string][]byte, size int64) (int64, error) {
	b = strings.TrimSpace(b)
	if strings.EqualFold(b, "eof") {
		return size - 1, nil
	}
	if m := cheatVarRef.FindStringSubmatch(b); m != nil {
		v, ok := vars[strings.ToLower(m[1])]
		if !ok {
			return 0, errors.New("no such variable")
		}
		n := cheatNumberOf(v)
		if n > 1<<62 {
			return 0, errors.New("too large")
		}
		return int64(n), nil
	}
	return cheatNumber(b)
}

// cheatEval computes a "set [var]:" expression on the file with the changes so far: read(at, n), endian_swap (of the
// variable itself), [var] + or - a number, a number, or the md5, sha1 or sha256 of the range lo..hi.
func cheatEval(c *savesEditCopy, file, expr string, self []byte, vars map[string][]byte, lo, hi int64, patches []SavesPatch) ([]byte, error) {
	switch strings.ToLower(expr) {
	case "endian_swap":
		out := make([]byte, len(self))
		for i := range self {
			out[i] = self[len(self)-1-i]
		}
		return out, nil
	case "md5", "sha1", "sha256":
		var h hash.Hash
		switch strings.ToLower(expr) {
		case "md5":
			h = md5.New()
		case "sha1":
			h = sha1.New()
		default:
			h = sha256.New()
		}
		for at := lo; at <= hi; at += savesEditChunk {
			b, err := c.readPatched(file, at, min(savesEditChunk, hi-at+1), patches)
			if err != nil {
				return nil, err
			}
			h.Write(b)
		}
		return h.Sum(nil), nil
	}
	if m := cheatRead.FindStringSubmatch(expr); m != nil {
		at, _ := cheatNumber(m[1])
		n, _ := cheatNumber(m[2])
		return c.readPatched(file, at, n, patches)
	}
	if m := cheatArith.FindStringSubmatch(expr); m != nil {
		v := vars[strings.ToLower(m[1])]
		if m[2] == "" {
			return append([]byte(nil), v...), nil
		}
		d, _ := cheatNumber(m[3])
		n := cheatNumberOf(v)
		if m[2] == "+" {
			n += uint64(d)
		} else {
			n -= uint64(d)
		}
		return cheatBytesOf(n, max(len(v), 1)), nil
	}
	n, err := cheatNumber(expr)
	if err != nil {
		return nil, err
	}
	return cheatBytesOf(uint64(n), 4), nil
}
