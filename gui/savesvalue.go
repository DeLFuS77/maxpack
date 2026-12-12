// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Find a value: the person plays a little, keeps another copy of the save, and says what a number was in each
// ("I had 100, now I have 250"). MaxPack looks for the places of the save that held the first number in the first
// copy and hold the second in the second, and a new number is written there in a new copy. A third copy with its
// number leaves fewer places.
//
// What is looked for: whole numbers of 1, 2, 4 and 8 bytes in both byte orders (a negative one as its two's
// complement), and the number as a float of 4 and of 8 bytes. Text ("250" in a JSON save) is not: the editor's
// search finds it. Files that cannot be changed (sce_sys) are left out, and so is a file too long to hold twice.

// SavesValueStep is a copy and what the number was in it.
type SavesValueStep struct {
	Path  string `json:"path"`
	Value string `json:"value"`
}

// SavesValueSite is a place that fits: Width bytes at Offset of File in the last copy, read in Order ("le", "be"),
// as a float when Float. Moved tells that the place is not the same in every copy (the data around it moved).
type SavesValueSite struct {
	File   string `json:"file"`
	Offset int64  `json:"offset"`
	Width  int    `json:"width"`
	Order  string `json:"order"`
	Float  bool   `json:"float"`
	Moved  bool   `json:"moved"`
}

// SavesValueFound is what a search gives: the first places (savesValueMaxSites at most) and how many there are.
type SavesValueFound struct {
	Sites []SavesValueSite `json:"sites"`
	Total int              `json:"total"`
}

// SavesValueSet is a place and the number to write there.
type SavesValueSet struct {
	Site  SavesValueSite `json:"site"`
	Value string         `json:"value"`
}

const (
	savesValueMaxSites = 200
	// places kept while searching: more than this many is no answer, and the person is told to add a copy
	savesValueMaxHits = 200000
)

var savesValuePattern = regexp.MustCompile(`^[+-]?[0-9]{1,19}([.,][0-9]{1,9})?$`)

// a number as the person wrote it: whole (and then its value) or with decimals
type savesNumber struct {
	whole bool
	neg   bool
	mag   uint64 // of a whole number, without its sign
	f     float64
}

func savesValueParse(text string) (savesNumber, error) {
	text = strings.TrimSpace(text)
	if !savesValuePattern.MatchString(text) {
		return savesNumber{}, cheatError("value_number", text)
	}
	text = strings.Replace(text, ",", ".", 1)
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return savesNumber{}, cheatError("value_number", text)
	}
	n := savesNumber{f: f}
	if !strings.Contains(text, ".") {
		digits := strings.TrimLeft(text, "+-")
		mag, err := strconv.ParseUint(digits, 10, 64)
		if err != nil {
			return savesNumber{}, cheatError("value_number", text)
		}
		n.whole, n.neg, n.mag = true, strings.HasPrefix(text, "-") && mag != 0, mag
	}
	return n, nil
}

// bytes gives the number as width bytes in order, as a float or whole; ok false when it does not fit.
func (n savesNumber) bytes(width int, order string, float bool) ([]byte, bool) {
	out := make([]byte, 8)
	if float {
		switch width {
		case 4:
			f := float32(n.f)
			if math.IsInf(float64(f), 0) {
				return nil, false
			}
			binary.LittleEndian.PutUint32(out, math.Float32bits(f))
		case 8:
			binary.LittleEndian.PutUint64(out, math.Float64bits(n.f))
		default:
			return nil, false
		}
	} else {
		if !n.whole {
			return nil, false
		}
		v := n.mag
		if n.neg {
			// two's complement: it fits when its magnitude is no more than half the width's range
			if width < 8 && n.mag > uint64(1)<<(8*width-1) || width == 8 && n.mag > uint64(1)<<63 {
				return nil, false
			}
			v = -n.mag
		} else if width < 8 && n.mag >= uint64(1)<<(8*width) {
			return nil, false
		}
		binary.LittleEndian.PutUint64(out, v)
	}
	out = out[:width]
	if order == "be" {
		for i, j := 0, width-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, true
}

// a stretch of the first file (n bytes at a) whose data may be delta further on in the second, between lo and hi
// of it
type savesValueRun struct {
	a, n, delta, lo, hi int64
}

// savesValueRuns gives where the data of a may be in b. Place by place, for a save whose data stays put. When the
// files differ in much, by the stretches they share (savesalign.go: a list grew, and what follows it is further
// on): as far on as each stretch is, for the stretch itself and for what lies between it and the stretches beside
// it, where a number that changed is. What lies between two stretches that are not equally far on is tried both
// ways; the bytes themselves say which, when a place is looked at. (Place by place is not tried for such files:
// over data that moved it finds numbers by chance.)
func savesValueRuns(a, b []byte) []savesValueRun {
	lenA, lenB := int64(len(a)), int64(len(b))
	whole := []savesValueRun{{0, min(lenA, lenB), 0, 0, lenB}}
	if len(a) == len(b) {
		differ := 0
		for i := range a {
			if a[i] != b[i] {
				differ++
			}
		}
		if differ*alignWorth < len(a) {
			return whole
		}
	}
	// the stretches, those equally far on taken together
	type group struct{ a, b, endA, endB int64 }
	var groups []group
	for _, s := range savesAlign(a, b) {
		if k := len(groups); k > 0 && groups[k-1].b-groups[k-1].a == s.b-s.a {
			groups[k-1].endA, groups[k-1].endB = s.a+s.n, s.b+s.n
			continue
		}
		groups = append(groups, group{s.a, s.b, s.a + s.n, s.b + s.n})
	}
	if len(groups) == 0 {
		return whole
	}
	var runs []savesValueRun
	for i, g := range groups {
		r := savesValueRun{a: 0, delta: g.b - g.a, lo: 0, hi: lenB}
		end := lenA
		if i > 0 {
			r.a, r.lo = groups[i-1].endA, groups[i-1].endB
		}
		if i+1 < len(groups) {
			end, r.hi = groups[i+1].a, groups[i+1].b
		}
		r.n = end - r.a
		runs = append(runs, r)
	}
	return runs
}

// where the n bytes at offset of the first file may be in the second
func savesValueMap(runs []savesValueRun, offset, n int64) []int64 {
	var out []int64
	// the runs begin and end one after another
	i := sort.Search(len(runs), func(i int) bool { return runs[i].a+runs[i].n >= offset+n })
	for ; i < len(runs) && runs[i].a <= offset; i++ {
		r := runs[i]
		if to := offset + r.delta; offset >= r.a && offset+n <= r.a+r.n && to >= r.lo && to+n <= r.hi {
			out = append(out, to)
		}
	}
	return out
}

// the ways a number is looked for, the widest first
var savesValueKinds = []struct {
	width int
	order string
	float bool
}{{8, "le", false}, {8, "be", false}, {8, "le", true}, {8, "be", true}, {4, "le", false}, {4, "be", false},
	{4, "le", true}, {4, "be", true}, {2, "le", false}, {2, "be", false}, {1, "le", false}}

// savesValueFirst gives the places of a file that hold `was` in a and `now` at the same place of b, each once: a
// place found inside a wider one (the low byte of a 4-byte number) is that wider one.
func savesValueFirst(file string, a, b []byte, runs []savesValueRun, was, now savesNumber) ([]SavesValueSite, error) {
	var hits []SavesValueSite
	for _, kind := range savesValueKinds {
		old, ok1 := was.bytes(kind.width, kind.order, kind.float)
		new, ok2 := now.bytes(kind.width, kind.order, kind.float)
		if !ok1 || !ok2 || bytes.Equal(old, new) {
			continue
		}
		for _, r := range runs {
			part := a[r.a : r.a+r.n]
			for at := 0; ; {
				i := bytes.Index(part[at:], old)
				if i < 0 {
					break
				}
				at += i
				to := r.a + int64(at) + r.delta
				if to >= r.lo && to+int64(kind.width) <= r.hi && bytes.Equal(b[to:to+int64(kind.width)], new) {
					if len(hits) >= savesValueMaxHits {
						return nil, cheatError("value_many", "")
					}
					hits = append(hits, SavesValueSite{File: file, Offset: to, Width: kind.width, Order: kind.order, Float: kind.float,
						Moved: r.delta != 0})
				}
				at++
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Offset != hits[j].Offset {
			return hits[i].Offset < hits[j].Offset
		}
		if hits[i].Width != hits[j].Width {
			return hits[i].Width > hits[j].Width
		}
		return !hits[i].Moved && hits[j].Moved
	})
	out := hits[:0]
	end := int64(-1)
	for _, h := range hits {
		if h.Offset+int64(h.Width) <= end {
			continue
		}
		out = append(out, h)
		end = h.Offset + int64(h.Width)
	}
	return out, nil
}

// savesValueNext keeps the places that hold `now` in the next copy b, where the data of the copy before (a) is in
// it; a place is told by where it is in b. A number that takes fewer bytes than the place had is still that place.
func savesValueNext(sites []SavesValueSite, file string, b []byte, runs []savesValueRun, now savesNumber) []SavesValueSite {
	out := sites[:0]
	for _, s := range sites {
		if s.File != file {
			out = append(out, s)
			continue
		}
		want, fits := now.bytes(s.Width, s.Order, s.Float)
		if !fits {
			continue
		}
		for _, to := range savesValueMap(runs, s.Offset, int64(s.Width)) {
			if bytes.Equal(b[to:to+int64(s.Width)], want) {
				s.Moved = s.Moved || to != s.Offset
				s.Offset = to
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// savesValueOpen opens a copy as the editor does: plain, when the game's cheats file decrypts it.
func (a *App) savesValueOpen(p string) (*savesEditCopy, func(), error) {
	c, err := savesOpenCopy(p)
	if err != nil {
		return nil, nil, err
	}
	id := savesEditRegister(c)
	a.cheatsDecode(id, c)
	return c, func() { a.SavesEditClose(id) }, nil
}

// the files of a copy a value is looked for in
func savesValueFiles(c *savesEditCopy) []string {
	var out []string
	for _, name := range c.order {
		if e := c.files[name]; !e.readOnly && e.size > 0 && e.size <= alignMax {
			out = append(out, name)
		}
	}
	return out
}

// SavesValueFind looks for a number that changed between copies of a save: steps are the copies in the order they
// were made, each with what the number was in it. The places are those of the last copy.
func (a *App) SavesValueFind(steps []SavesValueStep) (SavesValueFound, error) {
	none := SavesValueFound{Sites: []SavesValueSite{}}
	if len(steps) < 2 || len(steps) > 8 {
		return none, cheatError("value_copies", "")
	}
	values := make([]savesNumber, len(steps))
	for i, s := range steps {
		v, err := savesValueParse(s.Value)
		if err != nil {
			return none, err
		}
		values[i] = v
		for _, before := range steps[:i] {
			if before.Path == s.Path {
				return none, cheatError("value_copies", "")
			}
		}
	}
	if values[0] == values[1] {
		return none, cheatError("value_same", "")
	}
	prev, done, err := a.savesValueOpen(steps[0].Path)
	if err != nil {
		return none, err
	}
	defer func() { done() }()
	var sites []SavesValueSite
	for i := 1; i < len(steps); i++ {
		next, close, err := a.savesValueOpen(steps[i].Path)
		if err != nil {
			return none, err
		}
		var kept []SavesValueSite
		shared := 0
		for _, file := range savesValueFiles(prev) {
			if e, ok := next.files[file]; !ok || e.readOnly || e.size == 0 || e.size > alignMax {
				continue
			}
			// plain bytes against cipher text say nothing
			if (len(prev.layer[file]) > 0) != (len(next.layer[file]) > 0) {
				continue
			}
			shared++
			x, e1 := prev.readAt(file, 0, prev.files[file].size)
			y, e2 := next.readAt(file, 0, next.files[file].size)
			if e1 != nil || e2 != nil {
				close()
				return none, errors.Join(e1, e2)
			}
			runs := savesValueRuns(x, y)
			if i == 1 {
				found, err := savesValueFirst(file, x, y, runs, values[0], values[1])
				if err != nil {
					close()
					return none, err
				}
				kept = append(kept, found...)
				if len(kept) > savesValueMaxHits {
					close()
					return none, cheatError("value_many", "")
				}
			} else {
				kept = append(kept, savesValueNext(savesValueOf(sites, file), file, y, runs, values[i])...)
			}
		}
		if shared == 0 {
			close()
			return none, cheatError("value_other", "")
		}
		sites = kept
		done()
		prev, done = next, close
	}
	found := SavesValueFound{Sites: sites, Total: len(sites)}
	if len(found.Sites) > savesValueMaxSites {
		found.Sites = found.Sites[:savesValueMaxSites]
	}
	if found.Sites == nil {
		found.Sites = []SavesValueSite{}
	}
	return found, nil
}

// the places of one file
func savesValueOf(sites []SavesValueSite, file string) []SavesValueSite {
	var out []SavesValueSite
	for _, s := range sites {
		if s.File == file {
			out = append(out, s)
		}
	}
	return out
}

// savesValuePatches gives the changes that write each number at its place of the copy, which must still hold
// `value` there. As few bytes as hold the new number are written, and never more than the place has: a number
// that showed in four bytes may be two bytes of the game's with zeros after them.
func savesValuePatches(c *savesEditCopy, value string, sets []SavesValueSet) ([]SavesPatch, error) {
	was, err := savesValueParse(value)
	if err != nil {
		return nil, err
	}
	if len(sets) == 0 {
		return nil, cheatError("no_changes", "")
	}
	var patches []SavesPatch
	for _, set := range sets {
		s := set.Site
		e, ok := c.files[s.File]
		if !ok || e.readOnly || s.Offset < 0 || s.Offset+int64(s.Width) > e.size || (s.Order != "le" && s.Order != "be") {
			return nil, cheatError("value_gone", "")
		}
		old, fits := was.bytes(s.Width, s.Order, s.Float)
		have, err := c.readAt(s.File, s.Offset, int64(s.Width))
		if err != nil {
			return nil, err
		}
		if !fits || !bytes.Equal(have, old) {
			return nil, cheatError("value_gone", "")
		}
		n, err := savesValueParse(set.Value)
		if err != nil {
			return nil, err
		}
		width, at := s.Width, s.Offset
		data, fits := n.bytes(width, s.Order, s.Float)
		if !fits {
			return nil, cheatError("value_fit", savesValueMost(s))
		}
		if !s.Float && !n.neg && !was.neg {
			// the bytes that stay zero are not written
			for width > 1 {
				if _, fits := n.bytes(width/2, s.Order, false); !fits {
					break
				}
				width /= 2
			}
			if s.Order == "be" {
				at += int64(s.Width - width)
			}
			data, _ = n.bytes(width, s.Order, false)
		}
		patches = append(patches, SavesPatch{File: s.File, Offset: at, Bytes: base64.StdEncoding.EncodeToString(data)})
	}
	return patches, nil
}

// the most a place holds, to say when a number does not fit
func savesValueMost(s SavesValueSite) string {
	if s.Float || s.Width >= 8 {
		return ""
	}
	return strconv.FormatUint(uint64(1)<<(8*s.Width)-1, 10)
}

// SavesValueSave writes the numbers at their places of a copy, as a new copy: the editor's Save, with the game's
// checksum and cipher kept right as it keeps them.
func (a *App) SavesValueSave(copyPath, value string, sets []SavesValueSet) (string, error) {
	view, err := a.SavesEditOpen(copyPath)
	if err != nil {
		return "", err
	}
	defer a.SavesEditClose(view.ID)
	c, err := a.savesEditGet(view.ID)
	if err != nil {
		return "", err
	}
	patches, err := savesValuePatches(c, value, sets)
	if err != nil {
		return "", err
	}
	return a.SavesEditSave(view.ID, patches)
}

// SavesValueCheat keeps them as a cheat of the game. A cheat writes at fixed places, so it is not made of a place
// that is not the same in every copy.
func (a *App) SavesValueCheat(copyPath, value, name string, sets []SavesValueSet) error {
	for _, set := range sets {
		if set.Site.Moved {
			return cheatError("value_moved", "")
		}
	}
	view, err := a.SavesEditOpen(copyPath)
	if err != nil {
		return err
	}
	defer a.SavesEditClose(view.ID)
	c, err := a.savesEditGet(view.ID)
	if err != nil {
		return err
	}
	patches, err := savesValuePatches(c, value, sets)
	if err != nil {
		return err
	}
	return a.SavesCheatAdd(view.ID, name, patches)
}
