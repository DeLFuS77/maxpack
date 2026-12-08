// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

// Save Wizard codes in a cheat (https://bucanero.github.io/apollo-lib/savewizard.html): lines of two words of 8
// hexadecimal digits, "TBXXXXXX YYYYYYYY", T the type and B its sub-type (8: the address is from the pointer). MaxPack
// applies types 0, 1, 2 (write), 3 (add or subtract), 4 (multi-write), 5 (copy), 8 (search), 9 (pointer) and A (bulk
// write). A cheat with any other type, or a variant the page leaves unclear, is listed but not applied.
//
// Values are little-endian (the PS4's order) unless the cheat's title says [BE:]; search patterns and bulk data are
// bytes as written. The pointer starts at 0 for each cheat (and each file it applies to) and lasts through its lines.

// swCode is a Save Wizard code read, with its extra lines.
type swCode struct {
	kind  byte // its type digit, '0'…'9' or 'A'
	ptr   bool // its address is from the pointer
	width int  // the bytes it writes or adds to
	minus bool // type 3: subtract
	at    int64
	value uint64
	count int64  // type 4: writes; type 5: bytes; type 8: the match wanted (from 1)
	step  int64  // type 4: what the address grows by at each write
	inc   uint64 // type 4: what the value grows by at each write
	to    int64  // type 5: where to
	toPtr bool   // type 5: where to is from the pointer
	data  []byte // type 8: the pattern; type A: the bytes
	mode  byte   // type 9: its operation (0-5)
}

var swLine = regexp.MustCompile(`^[0-9A-F]{8} [0-9A-F]{8}$`)

func swHex(s string) int64 {
	n, _ := strconv.ParseInt(s, 16, 64)
	return n
}

// parseSaveWizard reads a cheat's Save Wizard lines. When one is not of a code MaxPack applies (or a code lacks its
// extra lines) it gives no codes and that code's type digit.
func parseSaveWizard(lines []string) ([]swCode, string) {
	var out []swCode
	for i := 0; i < len(lines); i++ {
		line := strings.ToUpper(lines[i])
		kind := line[:1]
		if !swLine.MatchString(line) {
			return nil, kind
		}
		// the line after this code's, when there is one of two words
		next := func() (string, bool) {
			if i+1 >= len(lines) || !swLine.MatchString(strings.ToUpper(lines[i+1])) {
				return "", false
			}
			i++
			return strings.ToUpper(lines[i]), true
		}
		sub := swHex(line[1:2])
		value, _ := strconv.ParseUint(line[9:], 16, 64)
		c := swCode{kind: line[0], ptr: sub&8 != 0, at: swHex(line[2:8]), value: value}
		switch line[0] {
		case '0', '1', '2':
			if sub&7 != 0 {
				return nil, kind
			}
			c.width = 1 << (line[0] - '0')
		case '3':
			c.width = 1 << (sub & 3)
			c.minus = sub&4 != 0
		case '4':
			// 0-2 (8-A from the pointer): 1, 2 or 4 bytes; the "incremental" 4-6 and C-E are not clear
			if sub&7 > 2 {
				return nil, kind
			}
			c.width = 1 << (sub & 3)
			second, ok := next()
			if !ok || second[0] != '4' {
				return nil, kind
			}
			c.count, c.step = swHex(second[1:4]), swHex(second[4:8])
			c.inc, _ = strconv.ParseUint(second[9:], 16, 64)
		case '5':
			second, ok := next()
			if sub&7 != 0 || !ok || second[0] != '5' || swHex(second[1:2])&7 != 0 || second[9:] != "00000000" {
				return nil, kind
			}
			c.count = int64(value)
			c.to, c.toPtr = swHex(second[2:8]), swHex(second[1:2])&8 != 0
		case '8':
			n := swHex(line[4:8])
			if sub&7 != 0 || n == 0 {
				return nil, kind
			}
			// 00 is taken as the first match, as 01
			c.count = max(swHex(line[2:4]), 1)
			pattern, _ := hex.DecodeString(line[9:])
			for int64(len(pattern)) < n {
				more, ok := next()
				if !ok {
					return nil, kind
				}
				b, _ := hex.DecodeString(more[:8] + more[9:])
				pattern = append(pattern, b...)
			}
			c.data = pattern[:n]
		case '9':
			if sub > 5 || line[2:8] != "000000" {
				return nil, kind
			}
			c.ptr, c.mode = false, byte(sub)
		case 'A':
			if sub&7 != 0 || value == 0 {
				return nil, kind
			}
			var data []byte
			for uint64(len(data)) < value {
				more, ok := next()
				if !ok {
					return nil, kind
				}
				b, _ := hex.DecodeString(more[:8] + more[9:])
				data = append(data, b...)
			}
			c.data = data[:value]
		default:
			return nil, kind
		}
		out = append(out, c)
	}
	return out, ""
}

// swBytes is a value as width bytes, in the cheat's order.
func swBytes(v uint64, width int, big bool) []byte {
	b := make([]byte, width)
	for i := range b {
		shift := 8 * i
		if big {
			shift = 8 * (width - 1 - i)
		}
		b[i] = byte(v >> shift)
	}
	return b
}

// swValue is the value of bytes in that order.
func swValue(b []byte, big bool) uint64 {
	var v uint64
	for i := range b {
		j := i
		if !big {
			j = len(b) - 1 - i
		}
		v = v<<8 | uint64(b[j])
	}
	return v
}

// saveWizardRun applies a cheat's Save Wizard codes to a file of the copy, in order, and gives the changes so far
// with its own after them. Its reads see those changes. Any read or write outside the file, or a search not found,
// is an error and the cheat adds nothing.
func (a *App) saveWizardRun(id string, c *savesEditCopy, file string, ch *SaveCheat, patches []SavesPatch) ([]SavesPatch, error) {
	size := c.files[file].size
	out := append([]SavesPatch(nil), patches...)
	pointer := int64(0)
	outside := cheatError("outside", ch.Name)
	inside := func(at, n int64) bool {
		return at >= 0 && n >= 0 && at <= size && n <= size-at
	}
	read := func(at, n int64) ([]byte, error) {
		if !inside(at, n) {
			return nil, outside
		}
		return c.readPatched(file, at, n, out)
	}
	write := func(at int64, b []byte) error {
		if !inside(at, int64(len(b))) {
			return outside
		}
		if len(b) > 0 {
			out = append(out, SavesPatch{File: file, Offset: at, Bytes: base64.StdEncoding.EncodeToString(b)})
		}
		return nil
	}
	for _, code := range ch.sw {
		at := code.at
		if code.ptr {
			at += pointer
		}
		var err error
		switch code.kind {
		case '0', '1', '2':
			err = write(at, swBytes(code.value, code.width, ch.big))
		case '3':
			var b []byte
			if b, err = read(at, int64(code.width)); err == nil {
				v := swValue(b, ch.big)
				if code.minus {
					v -= code.value
				} else {
					v += code.value
				}
				// past the width it wraps round, as the bytes keep only theirs
				err = write(at, swBytes(v, code.width, ch.big))
			}
		case '4':
			v := code.value
			for n := int64(0); n < code.count && err == nil; n++ {
				err = write(at+n*code.step, swBytes(v, code.width, ch.big))
				v += code.inc
			}
		case '5':
			to := code.to
			if code.toPtr {
				to += pointer
			}
			var b []byte
			if b, err = read(at, code.count); err == nil {
				err = write(to, b)
			}
		case '8':
			from := int64(0)
			if code.ptr {
				from = pointer
			}
			if from < 0 || from > size {
				return nil, outside
			}
			found := int64(-1)
			for n := int64(0); n < code.count; n++ {
				found, err = a.SavesEditFind(id, file, hex.EncodeToString(code.data), true, from, out)
				if err != nil {
					return nil, err
				}
				if found < 0 {
					return nil, cheatError("not_found", ch.Name)
				}
				from = found + 1
			}
			pointer = found
		case '9':
			switch code.mode {
			case 0, 1:
				var b []byte
				if b, err = read(int64(code.value), 4); err == nil {
					pointer = int64(swValue(b, code.mode == 0))
				}
			case 2:
				pointer += int64(code.value)
			case 3:
				pointer -= int64(code.value)
			case 4:
				pointer = size - int64(code.value)
			case 5:
				pointer = int64(code.value)
			}
		case 'A':
			err = write(at, code.data)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
