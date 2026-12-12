// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"path/filepath"
	"strings"
	"sync"
)

// A save's checksum found by MaxPack. Many games keep a hash or a checksum of the save inside it and refuse a save
// whose bytes do not give it. When a game's cheats file has no lines that compute it, MaxPack looks for it in the
// copy itself before it changes a file: a field near the start or the end of the file that holds the MD5, the
// SHA-1, the SHA-256, the CRC-32, the CRC-32C or the MurmurHash3 of a stretch of the file. What it finds it writes
// as "(Required)" lines in the game's cheats file, as Apollo's files have them, so every later change keeps the
// checksum right.
//
// Nothing is taken on a guess. A candidate is only a hint: the lines written for it are run by the cheats engine
// itself on the copy as it came, and must give the very bytes the copy has (cheatsSummed). A hash of 128 bits or
// more that does so is no chance. One of 32 bits could be, among the thousands of fields and stretches tried, so it
// is taken only when the same lines also hold for another copy of the same save, whose data is other.

// sumBudget is the bytes hashed in all for one file, at most: about a second of work.
var sumBudget int64 = 512 << 20

const (
	// files longer than this are not looked into (they are held in memory, and hashed many times)
	sumMaxFile = 32 << 20
	// how far from the start and from the end of a file a field is looked for
	sumHead, sumTail = 0x1000, 0x100
	// for a checksum of 32 bits, nearer: there are more of them to try
	sumHead32, sumTail32 = 0x400, 0x40
)

// sumAlgo is a hash MaxPack looks for: its name in the lines, the length of its field, and how it is computed.
type sumAlgo struct {
	expr  string
	n     int
	sum   func([]byte) []byte
	setup string // lines before "set [h]:" (the parameters of a CRC)
}

func sum32(v uint32) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }

var sumAlgos = []sumAlgo{
	{"md5", 16, func(b []byte) []byte { s := md5.Sum(b); return s[:] }, ""},
	{"sha1", 20, func(b []byte) []byte { s := sha1.Sum(b); return s[:] }, ""},
	{"sha256", 32, func(b []byte) []byte { s := sha256.Sum256(b); return s[:] }, ""},
	{"crc32", 4, func(b []byte) []byte { return sum32(crc32.ChecksumIEEE(b)) }, ""},
	{"crc", 4, func(b []byte) []byte { return sum32(crc32.Checksum(b, crc32.MakeTable(crc32.Castagnoli))) },
		"set crc_bandwidth:32\nset crc_polynomial:0x1EDC6F41\nset crc_initial_value:0xFFFFFFFF\nset crc_output_xor:0xFFFFFFFF\nset crc_reflection_input:1\nset crc_reflection_output:1\n"},
	{"murmur3_32", 4, func(b []byte) []byte { return sum32(murmur3(b, 0)) }, ""},
	{"murmur3_32:0xFFFFFFFF", 4, func(b []byte) []byte { return sum32(murmur3(b, 0xFFFFFFFF)) }, ""},
}

// sumName is the name of the "(Required)" cheat MaxPack writes for a checksum it found.
const sumName = "Checksum found by MaxPack (Required)"

// sumRange is a stretch a field may be the hash of: from lo to hi (both inside), and the lines that set it.
type sumRange struct {
	lo, hi int64
	lines  string
}

// sumRanges gives the stretches tried for a field of n bytes at p in a file: bounded by a length kept beside the
// field, from after the field to the end of the file, and (for a field near the end) from the start up to it.
func sumRanges(data []byte, p, n int64) []sumRange {
	size := int64(len(data))
	var out []sumRange
	seen := map[[2]int64]bool{}
	add := func(lo, hi int64, lines string) {
		if lo >= 0 && hi >= lo+15 && hi < size && (hi < p || lo >= p+n) && !seen[[2]int64{lo, hi}] {
			seen[[2]int64{lo, hi}] = true
			out = append(out, sumRange{lo, hi, lines})
		}
	}
	// a length of 32 bits right after the field, or right before it: of what follows the two
	for _, at := range []int64{p + n, p - 4} {
		if at < 0 || at+4 > size {
			continue
		}
		length := int64(binary.LittleEndian.Uint32(data[at:]))
		lo := max(at+4, p+n)
		if length >= 16 && length <= size {
			add(lo, lo+length-1, fmt.Sprintf("set [n]:read(0x%X, 4)\nset [n]:endian_swap\nset [n]:[n]+0x%X\nset range:0x%X,[n]\n", at, lo-1, lo))
		}
	}
	// from after the field, or from the next round place after it, to the end of the file
	starts := []int64{p + n}
	for _, round := range []int64{0x10, 0x20, 0x40, 0x100, 0x200} {
		starts = append(starts, (p+n+round-1)/round*round)
	}
	for _, lo := range starts {
		add(lo, size-1, fmt.Sprintf("set range:0x%X,EOF\n", lo))
	}
	// a field near the end: of what is before it, from the start or from a round place
	if p >= size-sumTail {
		for _, lo := range []int64{0, 4, 8, 0x10, 0x20, 0x40, 0x80, 0x100, 0x200} {
			add(lo, p-1, fmt.Sprintf("set range:0x%X,EOF-0x%X\n", lo, size-p))
		}
	}
	return out
}

// sumRecipe gives the "(Required)" lines for a field of algo at p whose stretch r sets; swapped when the field
// holds a 32-bit checksum low byte first. A field near the end is written by its place from the end. The lines are
// for the file of the save folder dir.
func sumRecipe(dir, file string, algo sumAlgo, p, size int64, r sumRange, swapped bool) string {
	// for the file of this save folder alone: a game keeps other saves (its settings, its profile) in files of
	// the same name that have no such checksum
	text := ":" + dir + "\\" + cheatTargetName(file) + "\n[" + sumName + "]\n" + r.lines + algo.setup + "set [h]:" + algo.expr + "\n"
	if swapped {
		text += "set [h]:endian_swap\n"
	}
	if p >= size-sumTail {
		return text + fmt.Sprintf("set pointer:EOF-0x%X\nwrite next (0):[h]\n", size-p-1)
	}
	return text + fmt.Sprintf("write at 0x%X:[h]\n", p)
}

// sumHolds tells whether lines are a file's own in a copy: run by the cheats engine on the file as it came, they
// compute a checksum, write it, and change nothing.
func (a *App) sumHolds(c *savesEditCopy, title, file, lines string) bool {
	p, err := parseSavePatch(";" + title + "\n" + lines)
	if err != nil || len(p.Cheats) != 1 || p.Cheats[0].Why != "" {
		return false
	}
	id := savesEditRegister(c)
	defer a.SavesEditClose(id)
	summed, fits := a.cheatsSummed(id, c, &p, file)
	return summed && fits
}

// cheatsFindSum looks for the checksum of a file of a copy and gives the "(Required)" lines that compute it; ""
// when it finds none it can stand by. others are other copies of the same save (the same game, the same save
// folder): a checksum of 32 bits is taken only when it holds for one of them too.
func (a *App) cheatsFindSum(c *savesEditCopy, file string, others []*savesEditCopy) string {
	size := c.files[file].size
	if size < 64 || size > sumMaxFile || c.files[file].readOnly {
		return ""
	}
	data, err := c.readAt(file, 0, size)
	if err != nil {
		return ""
	}
	title, _ := c.manifest["title_id"].(string)
	dir, _ := c.manifest["dir_name"].(string)
	// the same file of the other copies, to tell the fields that change from save to save
	var twins [][]byte
	var twinCopies []*savesEditCopy
	for _, o := range others {
		if e, ok := o.files[file]; ok && e.size >= 64 && e.size <= sumMaxFile {
			if d, err := o.readAt(file, 0, e.size); err == nil && !bytes.Equal(d, data) {
				twins, twinCopies = append(twins, d), append(twinCopies, o)
			}
		}
	}
	// where a field is tried, the likeliest first: the last bytes of the file, then near its start, then the rest
	// of its end
	places := func(head, n int64) []int64 {
		out := []int64{size - n}
		for p := int64(0); p < min(head, size-n); p += 4 {
			out = append(out, p)
		}
		for p := max(min(head, size-n), size-sumTail) &^ 3; p+n < size; p += 4 {
			out = append(out, p)
		}
		return out
	}
	for _, algo := range sumAlgos {
		n := int64(algo.n)
		wide := n >= 16
		if !wide && len(twins) == 0 {
			continue
		}
		head := int64(sumHead)
		if !wide {
			head = sumHead32
		}
		// each hash has its share of the work: one that finds nothing does not take the others' turn
		budget := sumBudget / int64(len(sumAlgos))
		// a stretch bounded by a length kept beside the field is tried first, at every place: it says the most,
		// and in a long file the stretches that run to its end would take the whole share before the field's
		// place came (a save of 12 MiB whose MD5 is at 0x1EC)
		for _, bounded := range []bool{true, false} {
			if lines := a.sumTry(c, title, dir, file, data, algo, places(head, n), head, bounded, &budget, twins, twinCopies); lines != "" {
				return lines
			}
		}
	}
	return ""
}

// sumTry looks at each place for a field of algo that is the hash of one of its stretches: those bounded by a
// length beside the field, or the others. It gives the lines of the first that holds, and takes what it hashed
// from budget.
func (a *App) sumTry(c *savesEditCopy, title, dir, file string, data []byte, algo sumAlgo, places []int64, head int64, bounded bool, budget *int64,
	twins [][]byte, twinCopies []*savesEditCopy) string {
	size, n := int64(len(data)), int64(algo.n)
	wide := n >= 16
	{
		for _, p := range places {
			if !wide && p >= head && p < size-sumTail32 {
				continue
			}
			field := data[p : p+n]
			// the other copies' field at the same place (from the same end of the file)
			var theirs []*savesEditCopy
			if wide {
				// a hash has no pattern: most of its bytes are of other values
				distinct := map[byte]bool{}
				for _, b := range field {
					distinct[b] = true
				}
				if int64(len(distinct))*8 < n*5 {
					continue
				}
			} else {
				// a checksum changes with the save: a copy with other data has another one at the same place, and
				// only such a copy can vouch for the lines
				for k, t := range twins {
					q := p
					if p >= size-sumTail {
						q = int64(len(t)) - (size - p)
					}
					if q >= 0 && q+n <= int64(len(t)) && !bytes.Equal(t[q:q+n], field) {
						theirs = append(theirs, twinCopies[k])
					}
				}
				if len(theirs) == 0 {
					continue
				}
			}
			for _, r := range sumRanges(data, p, n) {
				if strings.HasPrefix(r.lines, "set [n]:read") != bounded {
					continue
				}
				if *budget -= r.hi - r.lo + 1; *budget < 0 {
					return ""
				}
				got := algo.sum(data[r.lo : r.hi+1])
				swapped := false
				if !bytes.Equal(got, field) {
					if wide || !bytes.Equal(got, []byte{field[3], field[2], field[1], field[0]}) {
						continue
					}
					swapped = true
				}
				lines := sumRecipe(dir, file, algo, p, size, r, swapped)
				if !a.sumHolds(c, title, file, lines) {
					continue
				}
				if wide {
					return lines
				}
				for _, o := range theirs {
					if a.sumHolds(o, title, file, lines) {
						return lines
					}
				}
			}
		}
	}
	return ""
}

// cheatsOthersCount is how many copies for another user of the same save are beside a copy, itself among them.
func cheatsOthersCount(c *savesEditCopy) int {
	title, _ := c.manifest["title_id"].(string)
	dir, _ := c.manifest["dir_name"].(string)
	names, _ := filepath.Glob(filepath.Join(filepath.Dir(c.path), title+"_"+dir+"_*_o.mpsave"))
	return len(names)
}

// cheatsOthers opens the other copies for another user of the same save that are beside a copy (the same game and
// save folder in their names), three at most.
func cheatsOthers(c *savesEditCopy) []*savesEditCopy {
	title, _ := c.manifest["title_id"].(string)
	dir, _ := c.manifest["dir_name"].(string)
	names, _ := filepath.Glob(filepath.Join(filepath.Dir(c.path), title+"_"+dir+"_*_o.mpsave"))
	var out []*savesEditCopy
	for _, name := range names {
		if len(out) == 3 {
			break
		}
		if filepath.Base(name) == c.name || !strings.HasPrefix(filepath.Base(name), title+"_"+dir+"_") {
			continue
		}
		if o, err := savesOpenCopy(name); err == nil {
			if t, _ := o.manifest["title_id"].(string); t == title {
				out = append(out, o)
			}
		}
	}
	return out
}

// sumLooked remembers the files MaxPack looked into and found no checksum in, by the copy and the file, so the
// same copy is not searched at every Save.
var sumLooked = struct {
	sync.Mutex
	none map[string]bool
}{none: map[string]bool{}}

// cheatsSumChanged looks for the checksum of the files the changes touch that have no lines for it, and marks the
// ones whose lines (found now, or there already) compute the checksum the copy came with, so Save computes it again.
// The changes of a cheat applied bring their own "(Required)" lines: those files have lines already and are left.
func (a *App) cheatsSumChanged(id string, c *savesEditCopy, patches []SavesPatch) {
	var files []string
	seen := map[string]bool{}
	for _, p := range patches {
		if !seen[p.File] && len(c.layer[p.File]) == 0 && !c.summed[p.File] {
			seen[p.File] = true
			files = append(files, p.File)
		}
	}
	if len(files) == 0 {
		return
	}
	if files = a.cheatsEnsureSum(c, files); len(files) == 0 {
		return
	}
	title, _ := c.manifest["title_id"].(string)
	p, err := a.cheatsRead(title)
	if err != nil {
		return
	}
	for _, file := range files {
		if summed, fits := a.cheatsSummed(id, c, &p, file); summed && fits {
			if c.summed == nil {
				c.summed = map[string]bool{}
			}
			c.summed[file] = true
		}
	}
}

// cheatsEnsureSum makes sure the files about to be changed have their checksum's lines when MaxPack can find them:
// for each file with no "(Required)" lines in the game's cheats file, it looks for the checksum and adds the lines
// found to that file. It gives the files it added lines for.
func (a *App) cheatsEnsureSum(c *savesEditCopy, files []string) []string {
	title, _ := c.manifest["title_id"].(string)
	p, err := a.cheatsRead(title)
	if err != nil {
		return nil
	}
	var others []*savesEditCopy
	var added []string
	opened := false
	for _, file := range files {
		if e, ok := c.files[file]; !ok || e.readOnly {
			continue
		}
		opening, closing, ok := cheatsRequired(c, &p, file)
		if !ok || len(opening) > 0 || len(closing) > 0 {
			continue
		}
		// (another copy of the save beside this one may vouch for a checksum one copy alone could not)
		key := fmt.Sprintf("%s\x00%s\x00%d", c.path, file, cheatsOthersCount(c))
		sumLooked.Lock()
		none := sumLooked.none[key]
		sumLooked.Unlock()
		if none {
			continue
		}
		if !opened {
			others, opened = cheatsOthers(c), true
		}
		lines := a.cheatsFindSum(c, file, others)
		if lines == "" {
			sumLooked.Lock()
			sumLooked.none[key] = true
			sumLooked.Unlock()
		}
		if lines != "" {
			if _, err := a.cheatsImportData([]byte(";"+title+"\n;The checksum of this save, found by MaxPack in a copy of it\n"+lines), title+".savepatch"); err == nil {
				added = append(added, file)
			}
		}
	}
	return added
}
