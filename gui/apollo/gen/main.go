// SPDX-License-Identifier: GPL-3.0-or-later

// gen makes gui/apollo/apollo-patches/ps4.txt from the PS4 folder of a checkout of
// https://github.com/bucanero/apollo-patches:
//
//	go run ./apollo/gen <the checkout's PS4 folder> apollo/apollo-patches/ps4.txt
//
// Every <title id>.savepatch with no line that decrypts, encrypts or signs a save (apollo.Protects), sorted by title
// id, each after a line "@@ <title id> <git blob id of the file>". Record the checkout's commit in SOURCE.
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/DeLFuS77/maxpack/gui/apollo"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gen <PS4 folder of apollo-patches> <ps4.txt>")
		os.Exit(2)
	}
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	entries, err := os.ReadDir(os.Args[1])
	if err != nil {
		fail(err)
	}
	name := regexp.MustCompile(`^([A-Z]{4}[0-9]{5})\.savepatch$`)
	var ids []string
	for _, e := range entries {
		if m := name.FindStringSubmatch(e.Name()); m != nil && !e.IsDir() {
			ids = append(ids, m[1])
		}
	}
	sort.Strings(ids)
	var out bytes.Buffer
	kept, left := 0, 0
	for _, id := range ids {
		data, err := os.ReadFile(filepath.Join(os.Args[1], id+".savepatch"))
		if err != nil {
			fail(err)
		}
		text := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		// a file that is not text, or that has a line this list is cut by, is not one to carry
		if apollo.Protects(text) || bytes.IndexByte(text, 0) >= 0 || bytes.HasPrefix(text, []byte("@@ ")) || bytes.Contains(text, []byte("\n@@ ")) {
			left++
			continue
		}
		kept++
		fmt.Fprintf(&out, "@@ %s %s\n", id, apollo.Blob(data))
		out.Write(text)
		if len(text) > 0 && text[len(text)-1] != '\n' {
			out.WriteByte('\n')
		}
	}
	if err := os.WriteFile(os.Args[2], out.Bytes(), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("files: %d (left out: %d)\n", kept, left)
}
