// SPDX-License-Identifier: GPL-3.0-or-later

// gen makes gui/titles/playstation-titles/titles.tsv from PS5_Titles.tsv and PS4_Titles.tsv of
// https://github.com/andshrew/PlayStation-Titles (their columns begin titleId, conceptId, name, contentId, region):
//
//	go run ./titles/gen <folder with the two files> titles/playstation-titles/titles.tsv
//
// One line for each title, sorted by title id (titles.Line). Record the commit of the files in SOURCE.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/titles"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gen <folder with PS5_Titles.tsv and PS4_Titles.tsv> <titles.tsv>")
		os.Exit(2)
	}
	seen := map[string]bool{}
	var lines []string
	for _, name := range []string{"PS5_Titles.tsv", "PS4_Titles.tsv"} {
		f, err := os.Open(filepath.Join(os.Args[1], name))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for first := true; sc.Scan(); first = false {
			col := strings.Split(sc.Text(), "\t")
			if first || len(col) < 5 {
				continue
			}
			line, ok := titles.Line(col[0], col[1], col[2], col[4])
			id, _, _ := strings.Cut(line, "\t")
			if !ok || seen[id] {
				continue
			}
			seen[id] = true
			lines = append(lines, line)
		}
		if err := sc.Err(); err != nil {
			fmt.Fprintln(os.Stderr, name+":", err)
			os.Exit(1)
		}
		f.Close()
	}
	sort.Strings(lines)
	if err := os.WriteFile(os.Args[2], []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(len(lines), "titles")
}
