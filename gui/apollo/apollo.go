// SPDX-License-Identifier: GPL-3.0-or-later

// Package apollo is the cheats of PS4 games' saves that come with MaxPack: the .savepatch files of the apollo-patches
// collection (https://github.com/bucanero/apollo-patches, GPL-3.0; apollo-patches/SOURCE), each as it was at the
// commit recorded there. The files with lines that decrypt, encrypt or sign a save are not among them (Protects):
// they carry a game's keys, and MaxPack reads those from Apollo's own file when a person asks for it.
package apollo

import (
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The files, one after another: a line "@@ <title id> <git blob id of the file as published>", then the file's
// lines (ended by a line feed each).
//
//go:embed apollo-patches/ps4.txt
var bundle string

var (
	once  sync.Once
	files map[string][2]string // title id -> its text, its blob id
)

func load() {
	once.Do(func() {
		files = map[string][2]string{}
		id, blob := "", ""
		var text strings.Builder
		keep := func() {
			if id != "" {
				files[id] = [2]string{text.String(), blob}
			}
			text.Reset()
		}
		for _, line := range strings.SplitAfter(strings.ReplaceAll(bundle, "\r\n", "\n"), "\n") {
			if strings.HasPrefix(line, "@@ ") {
				keep()
				f := strings.Fields(line)
				id, blob = "", ""
				if len(f) == 3 {
					id, blob = f[1], f[2]
				}
				continue
			}
			text.WriteString(line)
		}
		keep()
	})
}

// File is the .savepatch of a PS4 game ("CUSA11260") that comes with MaxPack, with line feeds, and the git blob id
// of the file as the collection published it; ok false when MaxPack has none for it.
func File(id string) (text []byte, blob string, ok bool) {
	load()
	f, ok := files[id]
	return []byte(f[0]), f[1], ok
}

// IDs are the title ids of the files that come with MaxPack, sorted.
func IDs() []string {
	load()
	out := make([]string, 0, len(files))
	for id := range files {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

var protects = regexp.MustCompile(`(?i)crypt|hmac|rijndael|pbkdf2|password|secret|hashlib|rc4|xor|\baes|blowfish|camellia|\w*(?:key|iv|salt)\w*\s*[:=]`)

// Protects tells whether a .savepatch has a line that decrypts, encrypts or signs a save, in Apollo's own commands
// or in a script: one that may carry a key. It errs on the side of yes (any mention of a cipher, a key, a salt, a
// secret or an exclusive-or counts). Comment lines, the names of the cheats ("[...]") and the lists of options
// ("{...}") do not count: they are text for the person, and run nothing.
func Protects(text []byte) bool {
	for _, line := range strings.Split(string(text), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, ";") || strings.HasPrefix(t, "[") || strings.HasPrefix(t, "{") {
			continue
		}
		if protects.MatchString(t) {
			return true
		}
	}
	return false
}

// Blob is the id git gives a file of these bytes (what a listing of the collection names each file by).
func Blob(data []byte) string {
	h := sha1.New()
	h.Write([]byte("blob " + strconv.Itoa(len(data)) + "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
