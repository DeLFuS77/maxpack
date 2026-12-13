// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/aes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"math/bits"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/internal/system"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/crypto/blowfish"
)

// Cheats of the Saves section: one Apollo .savepatch file per game (Cheats/<title id>.savepatch in the saves folder),
// in its text form (https://bucanero.github.io/apollo-lib/savepatch.html). MaxPack writes and applies the "BSD" kind
// of code that needs no Python: `write at`, `search` (with `:N` for the Nth match) and `write next`, the lines a
// save's own protection needs (`set pointer`, `set range`, the hashes, a CRC-32 with `set crc_*` parameters,
// `hmac_sha1("key")`, `murmur3_32:seed`, and `DECRYPT`/`ENCRYPT blowfish_ecb("key")` or `aes_ecb("key")` of the range), and most Save Wizard codes
// (cheats_sw.go). A cheat with anything else (Python, other codes or commands, both kinds at once) is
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
	// variable name written at at), "writenext" (the same, at bytes after the pointer), "pointer" (set to expr),
	// "crcparam" (name to the number expr), "crypt" (name "decrypt" or "encrypt" the range, key expr, with the cipher
	// expr2: "blowfish_ecb" or "aes_ecb")
	kind, name, expr, expr2 string
}

var (
	cheatSet      = regexp.MustCompile(`(?i)^set\s+\[(\w+)\]\s*:\s*(.+)$`)
	cheatSetRange = regexp.MustCompile(`(?i)^set\s+range\s*:\s*(.+?)\s*,\s*(.+)$`)
	cheatRead     = regexp.MustCompile(`(?i)^read\(\s*(\S+?)\s*,\s*(\S+?)\s*\)$`)
	cheatArith    = regexp.MustCompile(`^\[(\w+)\]\s*(?:([+-])\s*(\S+))?$`)
	cheatVarRef   = regexp.MustCompile(`^\[(\w+)\]$`)
	cheatPointer  = regexp.MustCompile(`(?i)^set\s+pointer\s*:\s*(.+)$`)
	cheatCRCSet   = regexp.MustCompile(`(?i)^set\s+(crc_\w+)\s*:\s*(\S+)$`)
	cheatHMAC     = regexp.MustCompile(`(?i)^hmac_sha1\("(.+)"\)$`)
	cheatMurmur   = regexp.MustCompile(`(?i)^murmur3_32(?:\s*:\s*((?:0x)?[0-9a-f]+))?$`)
	cheatCrypt    = regexp.MustCompile(`(?i)^(decrypt|encrypt)\s+(\w+)\s*\((.*)\)$`)
	cheatTerm     = regexp.MustCompile(`(?i)^\s*([+-]?)\s*(eof|lastbyte|pointer|\[\w+\]|\(\d+\)|(?:0x)?[0-9a-f]+)`)
)

// cheatCRCParams are the parameters of a custom CRC a cheat may set (Apollo's names) and the base each is written
// in, as Apollo reads them: the width and the two reflections in decimal, the rest in hexadecimal.
var cheatCRCParams = map[string]int{"crc_bandwidth": 10, "crc_polynomial": 16, "crc_initial_value": 16,
	"crc_output_xor": 16, "crc_reflection_input": 10, "crc_reflection_output": 10}

// cheatCRCParam reads the value of one of them.
func cheatCRCParam(name, value string) (uint64, bool) {
	base := cheatCRCParams[strings.ToLower(name)]
	if base == 0 {
		return 0, false
	}
	if base == 16 {
		value = strings.TrimPrefix(strings.ToLower(value), "0x")
	}
	n, err := strconv.ParseUint(value, base, 64)
	return n, err == nil
}

// cheatTerms splits a position ("0x10", "[end]+0x0F", "EOF-3", "pointer") into its signed terms; nil when it is not one.
func cheatTerms(expr string) [][2]string {
	var out [][2]string
	rest := expr
	for strings.TrimSpace(rest) != "" {
		m := cheatTerm.FindStringSubmatch(rest)
		if m == nil || (len(out) > 0 && m[1] == "") {
			return nil
		}
		out = append(out, [2]string{m[1], strings.ToLower(m[2])})
		rest = rest[len(m[0]):]
	}
	return out
}

// cheatExprOK tells whether MaxPack computes a "set [var]:" expression, with the variables set so far.
func cheatExprOK(expr string, vars map[string]bool) bool {
	e := strings.TrimSpace(expr)
	switch strings.ToLower(e) {
	case "endian_swap", "md5", "sha1", "sha256", "crc", "crc32":
		return true
	}
	if cheatHMAC.MatchString(e) {
		return true
	}
	if m := cheatMurmur.FindStringSubmatch(e); m != nil {
		// a seed is 32 bits
		seed, err := cheatNumber(m[1])
		return m[1] == "" || (err == nil && seed >= 0 && seed <= 0xFFFFFFFF)
	}
	if m := cheatRead.FindStringSubmatch(e); m != nil {
		n, e2 := cheatNumber(m[2])
		return cheatBoundOK(m[1], vars) && e2 == nil && n > 0 && n <= 64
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

// cheatBoundOK tells whether a position is one MaxPack computes: numbers, variables set so far, EOF (or lastbyte)
// and the pointer, added or subtracted.
func cheatBoundOK(b string, vars map[string]bool) bool {
	terms := cheatTerms(b)
	for _, term := range terms {
		if strings.HasPrefix(term[1], "[") && !vars[term[1][1:len(term[1])-1]] {
			return false
		}
	}
	return len(terms) > 0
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
				case v != nil && cur.vars[strings.ToLower(v[1])] && (n == 0 || cur.ops[n-1].search == nil):
					// "write next": after the pointer, which a "set pointer" line moved
					cur.ops = append(cur.ops, cheatOp{kind: "writenext", at: at, name: strings.ToLower(v[1])})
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
			} else if m := cheatCrypt.FindStringSubmatch(line); m != nil {
				key, algo := strings.TrimSpace(m[3]), strings.ToLower(m[2])
				quoted := len(key) >= 2 && key[0] == '"' && key[len(key)-1] == '"'
				switch n := len(key) - 2; {
				case algo == "blowfish_ecb" && quoted && n >= 4 && n <= 56, algo == "aes_ecb" && quoted && (n == 16 || n == 24 || n == 32):
					cur.ops = append(cur.ops, cheatOp{kind: "crypt", name: strings.ToLower(m[1]), expr: key[1 : len(key)-1], expr2: algo})
				default:
					off("command", m[1]+" "+m[2])
				}
			} else if m := cheatPointer.FindStringSubmatch(line); m != nil {
				if cheatBoundOK(m[1], cur.vars) {
					cur.ops = append(cur.ops, cheatOp{kind: "pointer", expr: strings.TrimSpace(m[1])})
				} else {
					off("command", "set pointer:"+strings.TrimSpace(m[1]))
				}
			} else if m := cheatCRCSet.FindStringSubmatch(line); m != nil {
				if _, ok := cheatCRCParam(m[1], m[2]); !ok {
					off("command", "set "+m[1])
				} else {
					cur.ops = append(cur.ops, cheatOp{kind: "crcparam", name: strings.ToLower(m[1]), expr: m[2]})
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
		// a pattern (":*", "*.dat") names the game's own files: not the ones the console keeps of the save
		// (sce_sys), which no cheat may change. A file named whole is still found, to say it cannot be changed
		if ok && c.files[name].readOnly && strings.ContainsAny(want, "*?[") {
			ok = false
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
	// the copy as it is: the cheats file's own lines decrypt it
	c, err := savesOpenCopy(copyPath)
	if err != nil {
		return "", err
	}
	view := SavesEditView{ID: savesEditRegister(c)}
	defer a.SavesEditClose(view.ID)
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
	// lines that decrypt a file must be that file's, or the copy written would be a broken save signed well
	for _, f := range c.order {
		if !touched[f] {
			continue
		}
		if _, decrypts, fits := a.cheatsFit(view.ID, c, &p, f); decrypts && !fits {
			return "", cheatError("required", cheatTargetName(f))
		}
		// a PS5 game's lines may be those of its PS4 version (cheats_apollo.go): a checksum they compute must be the
		// one the save came with, or the save is laid out otherwise and the cheats are not for it
		// (and so must a checksum MaxPack found itself, for any game: its lines are of one save, and another
		// version of the game may keep it otherwise)
		if _, fits := a.cheatsSummed(view.ID, c, &p, f); !fits && (strings.HasPrefix(title, "PPSA") || cheatsHasFound(c, &p, f)) {
			return "", cheatError("required", cheatTargetName(f))
		}
	}
	// a required cheat that decrypts opens the file for the others: those go first, the rest (checksums, encrypting
	// again) after the changes, each group in the file's order
	var opening, required []job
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
		if ch.decrypts() {
			opening = append(opening, job{ch, files})
		} else {
			required = append(required, job{ch, files})
		}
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
	for _, j := range append(append(opening, jobs...), required...) {
		for _, file := range j.files {
			if patches, err = a.cheatRun(view.ID, c, j.cheat, file, patches); err != nil {
				return "", err
			}
		}
	}
	return a.SavesEditSave(view.ID, patches)
}

// cheatRun applies a cheat's lines to a file of the copy and gives the changes so far with its own after them.
func (a *App) cheatRun(id string, c *savesEditCopy, ch *SaveCheat, file string, patches []SavesPatch) ([]SavesPatch, error) {
	return a.cheatRunTraced(id, c, ch, file, patches, nil)
}

// cheatTrace is what a cheat's lines took of a file while they ran: the stretches they decrypted or encrypted, and
// the stretches they computed a hash or a checksum of (both ends inside).
type cheatTrace struct {
	crypts, sums [][2]int64
}

// meets tells whether a stretch of one list shares a byte with one of the other.
func cheatMeets(a, b [][2]int64) bool {
	for _, x := range a {
		for _, y := range b {
			if x[0] <= y[1] && y[0] <= x[1] {
				return true
			}
		}
	}
	return false
}

// cheatRunTraced is cheatRun, and notes in trace (when not nil) what the lines took of the file.
func (a *App) cheatRunTraced(id string, c *savesEditCopy, ch *SaveCheat, file string, patches []SavesPatch, trace *cheatTrace) ([]SavesPatch, error) {
	var err error
	if len(ch.sw) > 0 {
		return a.saveWizardRun(id, c, file, ch, patches)
	}
	size := c.files[file].size
	st := &cheatState{vars: map[string][]byte{}, size: size, lo: 0, hi: size - 1, crc: map[string]uint64{}}
	vars := st.vars
	for _, op := range ch.ops {
		switch op.kind {
		case "set":
			v, err := cheatEval(c, file, op.expr, vars[op.name], st, patches)
			if err != nil {
				return nil, cheatError("outside", ch.Name+": "+err.Error())
			}
			vars[op.name] = v
			if trace != nil && cheatIsSum(op.expr) {
				trace.sums = append(trace.sums, [2]int64{st.lo, st.hi})
			}
			continue
		case "range":
			l, e1 := st.pos(op.expr, false)
			h, e2 := st.pos(op.expr2, true)
			// Apollo's files also write the end of the file as one past its last byte (EOF+1)
			if e2 == nil && h == size {
				h = size - 1
			}
			if e1 != nil || e2 != nil || l < 0 || h < l || h >= size {
				return nil, cheatError("outside", ch.Name)
			}
			st.lo, st.hi = l, h
			continue
		case "pointer":
			at, err := st.pos(op.expr, false)
			if err != nil || at < 0 || at > size {
				return nil, cheatError("outside", ch.Name)
			}
			st.pointer = at
			if terms := cheatTerms(op.expr); terms[0][1] == "eof" || terms[0][1] == "lastbyte" {
				st.fromEnd = true
			}
			continue
		case "crcparam":
			st.crc[op.name], _ = cheatCRCParam(op.name, op.expr)
			continue
		case "crypt":
			// whole blocks of the range (8 bytes for Blowfish, 16 for AES), as Apollo does; what is left of it stays
			// as it is. The key is the text between the quotes, as its bytes.
			var cipher interface {
				BlockSize() int
				Encrypt(dst, src []byte)
				Decrypt(dst, src []byte)
			}
			var err error
			if op.expr2 == "aes_ecb" {
				cipher, err = aes.NewCipher([]byte(op.expr))
			} else {
				cipher, err = blowfish.NewCipher([]byte(op.expr))
			}
			if err != nil {
				return nil, cheatError("off", ch.Name)
			}
			block := int64(cipher.BlockSize())
			n := (st.hi - st.lo + 1) / block * block
			if n > cheatCryptMax {
				return nil, cheatError("outside", ch.Name)
			}
			buf, err := c.readPatched(file, st.lo, n, patches)
			if err != nil {
				return nil, cheatError("outside", ch.Name+": "+err.Error())
			}
			for i := 0; i+int(block) <= len(buf); i += int(block) {
				if op.name == "decrypt" {
					cipher.Decrypt(buf[i:], buf[i:])
				} else {
					cipher.Encrypt(buf[i:], buf[i:])
				}
			}
			patches = append(patches, SavesPatch{File: file, Offset: st.lo, Bytes: base64.StdEncoding.EncodeToString(buf)})
			if trace != nil && len(buf) > 0 {
				trace.crypts = append(trace.crypts, [2]int64{st.lo, st.lo + int64(len(buf)) - 1})
			}
			continue
		case "writevar", "writenext":
			v, at := vars[op.name], op.at
			if op.kind == "writenext" {
				at += st.pointer
			}
			if at < 0 || at > size || int64(len(v)) > size-at {
				return nil, cheatError("outside", ch.Name)
			}
			patches = append(patches, SavesPatch{File: file, Offset: at, Bytes: base64.StdEncoding.EncodeToString(v)})
			continue
		}
		at := op.at
		if op.search != nil {
			found := int64(-1)
			for n, from := 0, int64(0); n < op.nth; n++ {
				found, err = a.SavesEditFind(id, file, hex.EncodeToString(op.search), true, from, patches)
				if err != nil {
					return nil, err
				}
				if found < 0 {
					break
				}
				from = found + 1
			}
			if found < 0 {
				return nil, cheatError("not_found", ch.Name)
			}
			if op.at > size-found {
				return nil, cheatError("outside", ch.Name)
			}
			at = found + op.at
		}
		if at < 0 || at > size || int64(len(op.value)) > size-at {
			return nil, cheatError("outside", ch.Name)
		}
		patches = append(patches, SavesPatch{File: file, Offset: at, Bytes: base64.StdEncoding.EncodeToString(op.value)})
	}
	return patches, nil
}

// cheatsRequired gives the "(Required)" cheats of a game's file that apply to a file of the copy: the ones that
// decrypt it, and the rest (checksums, encrypting again), each in the file's order. ok is false when one of them
// is not applied by MaxPack.
func cheatsRequired(c *savesEditCopy, p *SavePatch, file string) (opening, closing []*SaveCheat, ok bool) {
	for i := range p.Cheats {
		ch := &p.Cheats[i]
		if !ch.Required {
			continue
		}
		mine := false
		for _, f := range cheatFiles(c, ch.Target) {
			mine = mine || f == file
		}
		if !mine {
			continue
		}
		if ch.Why != "" {
			return nil, nil, false
		}
		if ch.decrypts() {
			opening = append(opening, ch)
		} else {
			closing = append(closing, ch)
		}
	}
	return opening, closing, true
}

// cheatIsSum tells whether a "set [var]:" expression computes a hash or a checksum of the range.
func cheatIsSum(expr string) bool {
	switch e := strings.ToLower(expr); {
	case e == "md5", e == "sha1", e == "sha256", e == "crc", e == "crc32", cheatHMAC.MatchString(expr), cheatMurmur.MatchString(expr):
		return true
	}
	return false
}

// checks tells whether a cheat computes a hash or a checksum of the save.
func (c *SaveCheat) checks() bool {
	for _, op := range c.ops {
		if op.kind == "set" && cheatIsSum(op.expr) {
			return true
		}
	}
	return false
}

// cheatsFit tells whether the required lines of a game's file are this file's: decrypted by them, then signed and
// encrypted again, it must come back byte for byte, and one of them must compute a checksum of bytes they decrypted,
// while those are plain (a cipher alone undoes
// itself with any key, so it would prove nothing). decrypts is whether the file has lines that decrypt at all; plain
// is what decrypts it. The copy must be read as it is (no layer yet).
func (a *App) cheatsFit(id string, c *savesEditCopy, p *SavePatch, file string) (plain []SavesPatch, decrypts, fits bool) {
	opening, closing, ok := cheatsRequired(c, p, file)
	if len(opening) == 0 && ok {
		return nil, false, true
	}
	if !ok {
		return nil, true, false
	}
	var patches []SavesPatch
	var err error
	var opened cheatTrace
	for _, ch := range opening {
		if patches, err = a.cheatRunTraced(id, c, ch, file, patches, &opened); err != nil {
			return nil, true, false
		}
	}
	plain = patches[:len(patches):len(patches)]
	// the checksum that makes the lines this save's must be of bytes they decrypted, computed while those are plain
	// (one computed after the lines that encrypt the save again is of the cipher text, and one of another stretch
	// never saw the cipher: both are right with any key), and it must be written into the save
	checked, plainStill := false, true
	for _, ch := range closing {
		plainStill = plainStill && !ch.encrypts()
		var took cheatTrace
		before := len(patches)
		if patches, err = a.cheatRunTraced(id, c, ch, file, patches, &took); err != nil {
			return nil, true, false
		}
		if plainStill && len(patches) > before && cheatMeets(took.sums, opened.crypts) {
			checked = true
		}
	}
	if !checked {
		return nil, true, false
	}
	size := c.files[file].size
	for at := int64(0); at < size; at += savesEditChunk {
		back, e1 := c.readPatched(file, at, min(savesEditChunk, size-at), patches)
		raw, e2 := c.readRaw(file, at, int64(len(back)))
		if e1 != nil || e2 != nil || !bytes.Equal(back, raw) {
			return nil, true, false
		}
	}
	return plain, true, true
}

// cheatsSummed tells, of a file no line decrypts, whether the required lines of the game's file compute a checksum
// of it (summed) and whether, run on the file as it came, they change nothing (fits): the checksum it has is the one
// they compute, so they are this file's. With no checksum line there is nothing to tell by, and it fits.
func (a *App) cheatsSummed(id string, c *savesEditCopy, p *SavePatch, file string) (summed, fits bool) {
	opening, closing, ok := cheatsRequired(c, p, file)
	if !ok {
		return false, false
	}
	if len(opening) > 0 {
		return false, true
	}
	var patches []SavesPatch
	var err error
	for _, ch := range closing {
		if !ch.checks() {
			continue
		}
		before := len(patches)
		if patches, err = a.cheatRun(id, c, ch, file, patches); err != nil {
			return true, false
		}
		// a checksum computed and written nowhere tells nothing
		summed = summed || len(patches) > before
	}
	for _, patch := range patches {
		want, _ := base64.StdEncoding.DecodeString(patch.Bytes)
		got, err := c.readAt(patch.File, patch.Offset, int64(len(want)))
		if err != nil || !bytes.Equal(got, want) {
			return true, false
		}
	}
	return summed, true
}

// cheatsHasFound tells whether a file of the copy has, among the game's "(Required)" lines, the ones MaxPack wrote
// for a checksum it found (savessum.go).
func cheatsHasFound(c *savesEditCopy, p *SavePatch, file string) bool {
	_, closing, _ := cheatsRequired(c, p, file)
	for _, ch := range closing {
		if ch.Name == sumName {
			return true
		}
	}
	return false
}

// cheatsDecode lays the plain bytes of each file the game's cheats file decrypts over the copy opened, so it reads
// plain from then on. A file is taken only when those lines are this file's (cheatsFit); any other stays as it is.
func (a *App) cheatsDecode(id string, c *savesEditCopy) {
	title, _ := c.manifest["title_id"].(string)
	p, err := a.cheatsRead(title)
	if err != nil || len(p.Cheats) == 0 {
		return
	}
	layer := map[string][]savesChange{}
	for _, file := range c.order {
		if c.files[file].readOnly {
			continue
		}
		plain, decrypts, fits := a.cheatsFit(id, c, &p, file)
		if !decrypts {
			// a checksum the lines compute right for the file as it came is computed again when it is saved
			if summed, fits := a.cheatsSummed(id, c, &p, file); summed && fits {
				if c.summed == nil {
					c.summed = map[string]bool{}
				}
				c.summed[file] = true
			}
			continue
		}
		if !fits {
			continue
		}
		if changes, err := c.changes(plain, file); err == nil {
			layer[file] = changes[file]
		}
	}
	if len(layer) > 0 {
		c.layer = layer
	}
}

// cheatsSeal adds to the changes what signs and encrypts again each file the copy shows plain.
func (a *App) cheatsSeal(id string, c *savesEditCopy, patches []SavesPatch) ([]SavesPatch, error) {
	if len(c.layer) == 0 && len(c.summed) == 0 {
		return patches, nil
	}
	title, _ := c.manifest["title_id"].(string)
	p, err := a.cheatsRead(title)
	if err != nil {
		return nil, err
	}
	for _, file := range c.order {
		if len(c.layer[file]) == 0 && !c.summed[file] {
			continue
		}
		// with nothing to close it (the cheats file changed meanwhile) the save would be written plain
		_, closing, ok := cheatsRequired(c, &p, file)
		if !ok || len(closing) == 0 {
			return nil, cheatError("required", file)
		}
		for _, ch := range closing {
			if patches, err = a.cheatRun(id, c, ch, file, patches); err != nil {
				return nil, err
			}
		}
	}
	return patches, nil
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

// cheatCryptMax is the most a cheat decrypts or encrypts at once (it is held in memory).
const cheatCryptMax = 256 << 20

// cheatState is what the lines of one cheat share while it is applied to one file: its variables, the range the
// hashes and the cipher take (lo..hi, both inside), the pointer, and the custom CRC's parameters.
type cheatState struct {
	vars    map[string][]byte
	size    int64
	lo, hi  int64
	pointer int64
	// the pointer was set from the end of the file: as the end of a range it then counts one less, as Apollo does
	// (so "set pointer:EOF-0x1F" and "set range:0x10,pointer" stop right before the pointer)
	fromEnd bool
	crc     map[string]uint64
}

// encrypts tells whether a cheat has an ENCRYPT line.
func (c *SaveCheat) encrypts() bool {
	for _, op := range c.ops {
		if op.kind == "crypt" && op.name == "encrypt" {
			return true
		}
	}
	return false
}

// decrypts tells whether a cheat has a DECRYPT line.
func (c *SaveCheat) decrypts() bool {
	for _, op := range c.ops {
		if op.kind == "crypt" && op.name == "decrypt" {
			return true
		}
	}
	return false
}

// pos computes a position: numbers, variables, EOF or lastbyte (the last byte) and the pointer, added or subtracted.
func (s *cheatState) pos(expr string, rangeEnd bool) (int64, error) {
	terms := cheatTerms(expr)
	if terms == nil {
		return 0, errors.New("not a position")
	}
	var total int64
	for _, term := range terms {
		var n int64
		switch {
		case term[1] == "eof" || term[1] == "lastbyte":
			n = s.size - 1
		case term[1] == "pointer":
			n = s.pointer
			if rangeEnd && s.fromEnd {
				n--
			}
		case strings.HasPrefix(term[1], "["):
			v, ok := s.vars[term[1][1:len(term[1])-1]]
			if !ok {
				return 0, errors.New("no such variable")
			}
			u := cheatNumberOf(v)
			if u > 1<<62 {
				return 0, errors.New("too large")
			}
			n = int64(u)
		default:
			var err error
			if n, err = cheatNumber(term[1]); err != nil {
				return 0, err
			}
		}
		if term[0] == "-" {
			n = -n
		}
		total += n
	}
	return total, nil
}

// cheatCRC is the CRC-32 of data with a cheat's parameters (Apollo's crc_* names; one not set is 0, as in Apollo, but
// the width, 32); with no parameters at all, the common CRC-32.
func cheatCRC(data func(func([]byte)) error, p map[string]uint64) (uint32, error) {
	get := func(name string, def uint64) uint64 {
		if p == nil {
			return def
		}
		if v, ok := p[name]; ok {
			return v
		}
		if name == "crc_bandwidth" {
			return 32
		}
		return 0
	}
	if get("crc_bandwidth", 32) != 32 {
		return 0, errors.New("only a 32-bit CRC is computed")
	}
	poly, refIn, refOut := uint32(get("crc_polynomial", 0x04C11DB7)), get("crc_reflection_input", 1) != 0, get("crc_reflection_output", 1) != 0
	crc := uint32(get("crc_initial_value", 0xFFFFFFFF))
	var table *crc32.Table
	if refIn {
		table = crc32.MakeTable(bits.Reverse32(poly))
		crc = bits.Reverse32(crc)
	}
	err := data(func(b []byte) {
		if refIn {
			// hash/crc32 works on the complement of the register
			crc = ^crc32.Update(^crc, table, b)
			return
		}
		for _, x := range b {
			crc ^= uint32(x) << 24
			for i := 0; i < 8; i++ {
				if crc&0x80000000 != 0 {
					crc = crc<<1 ^ poly
				} else {
					crc <<= 1
				}
			}
		}
	})
	if err != nil {
		return 0, err
	}
	if refIn != refOut {
		crc = bits.Reverse32(crc)
	}
	return crc ^ uint32(get("crc_output_xor", 0xFFFFFFFF)), nil
}

// murmur3 is MurmurHash3_x86_32 of data from a seed.
func murmur3(data []byte, seed uint32) uint32 {
	const c1, c2 = 0xcc9e2d51, 0x1b873593
	h := seed
	n := len(data) / 4 * 4
	for i := 0; i < n; i += 4 {
		k := uint32(data[i]) | uint32(data[i+1])<<8 | uint32(data[i+2])<<16 | uint32(data[i+3])<<24
		k *= c1
		k = bits.RotateLeft32(k, 15)
		k *= c2
		h ^= k
		h = bits.RotateLeft32(h, 13)
		h = h*5 + 0xe6546b64
	}
	var k uint32
	switch tail := data[n:]; len(tail) {
	case 3:
		k ^= uint32(tail[2]) << 16
		fallthrough
	case 2:
		k ^= uint32(tail[1]) << 8
		fallthrough
	case 1:
		k ^= uint32(tail[0])
		k *= c1
		k = bits.RotateLeft32(k, 15)
		k *= c2
		h ^= k
	}
	h ^= uint32(len(data))
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return h
}

// cheatEval computes a "set [var]:" expression on the file with the changes so far: read(at, n), endian_swap (of the
// variable itself), [var] + or - a number, a number, or of the range: its md5, sha1 or sha256, its HMAC-SHA1 with a
// key, its CRC-32 ("crc32") or the CRC the cheat's crc_* lines describe ("crc"), as 4 bytes, the high one first.
func cheatEval(c *savesEditCopy, file, expr string, self []byte, st *cheatState, patches []SavesPatch) ([]byte, error) {
	vars, lo, hi := st.vars, st.lo, st.hi
	over := func(write func([]byte)) error {
		for at := lo; at <= hi; at += savesEditChunk {
			b, err := c.readPatched(file, at, min(savesEditChunk, hi-at+1), patches)
			if err != nil {
				return err
			}
			write(b)
		}
		return nil
	}
	if m := cheatHMAC.FindStringSubmatch(expr); m != nil {
		h := hmac.New(sha1.New, []byte(m[1]))
		if err := over(func(b []byte) { h.Write(b) }); err != nil {
			return nil, err
		}
		return h.Sum(nil), nil
	}
	if m := cheatMurmur.FindStringSubmatch(expr); m != nil {
		// MurmurHash3 (x86, 32 bits) of the range, from the seed after the colon (0 with none)
		seed := int64(0)
		if m[1] != "" {
			seed, _ = cheatNumber(m[1])
		}
		if hi-lo+1 > cheatCryptMax {
			return nil, errors.New("the range is too long")
		}
		var data []byte
		if err := over(func(b []byte) { data = append(data, b...) }); err != nil {
			return nil, err
		}
		return cheatBytesOf(uint64(murmur3(data, uint32(seed))), 4), nil
	}
	switch strings.ToLower(expr) {
	case "crc", "crc32":
		params := st.crc
		if strings.EqualFold(expr, "crc32") {
			params = nil
		}
		n, err := cheatCRC(over, params)
		if err != nil {
			return nil, err
		}
		return cheatBytesOf(uint64(n), 4), nil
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
		at, err := st.pos(m[1], false)
		if err != nil {
			return nil, err
		}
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
