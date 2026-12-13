// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DeLFuS77/maxpack/gui/titles"
)

// The community's quick codes: Save Wizard codes for PS4 games that people of several Discord servers wrote and
// that https://github.com/sterben-Dev10/SaveWizard-Resources gathers as text files, one or two a game (GPL-3.0 on
// the repository; THIRD_PARTY_NOTICES). Nothing of them comes with MaxPack: a game's file is fetched when the person
// asks for the game's cheats and Apollo's collection gave nothing new, and kept in Cheats/Community in the saves
// folder for when there is no connection.
//
// The files are written for people, not for a program (a line with the cheat's name, then its codes; notes, lists
// of ids and templates with X for a digit between them), and say neither the game's version nor which file of the
// save they are for. So no code is taken on trust: of what is read, only the cheats that begin with a search and
// find their bytes in the copy are added (cheatsFoundIn), for every file of the save, and their names say they are
// the community's and unchecked.

// When the community's files could not be reached they are not asked for again for a while (as apolloDown).
var (
	communityDown    time.Time
	communityDownErr error
)

// communityURL is where the files are: <base>/<file name>.
var communityURL = "https://raw.githubusercontent.com/sterben-Dev10/SaveWizard-Resources/main/SaveWizard-Codes"

// communityList names the files with codes MaxPack can use, each with one title id of its game: every title of the
// same concept in the table of titles (the game's other regions, its PS4 and PS5 versions) takes it.
var communityList = []struct {
	file, title string
}{
	{"7D2D [SaveWizard].txt", "CUSA03446"},
	{"AC - Valhalla Codes [SaveWizard].txt", "CUSA18522"},
	{"Atelier Ayesha DX The Alchemist of Dusk [SaveWizard].txt", "CUSA16897"},
	{"Atelier Firis DX The Alchemist and the Mysterious Journey [SaveWizard].txt", "CUSA26644"},
	{"Atelier Lulua The Scion of Arland [SaveWizard].txt", "CUSA14540"},
	{"Atelier Lydie & Suelle The Alchemists and the Mysterious Paintings DX [SaveWizard].txt", "CUSA26646"},
	{"Atelier Rorona DX The Alchemist of Arland [SaveWizard].txt", "CUSA14011"},
	{"Atelier Ryza 2 Lost Legends & the Secret Fairy [SaveWizard].txt", "CUSA20379"},
	{"Atelier Ryza Ever Darkness & the Secret Hideout [SaveWizard].txt", "CUSA16458"},
	{"Atelier Shallie DX The Alchemists of the Dusk Sea [SaveWizard].txt", "CUSA16895"},
	{"Atelier Sophie 2 The Alchemist of the Mysterious Dream [SaveWizard].txt", "CUSA28451"},
	{"Atelier Sophie Alchemist of Mysterious Book DX [SaveWizard].txt", "CUSA26642"},
	{"Blue Reflection - Second Light [SaveWizard].txt", "CUSA25335"},
	{"Crystar [SaveWizard].txt", "CUSA09268"},
	{"Days Gone [SaveWizard].txt", "CUSA08966"},
	{"Death Stranding Codes [SaveWizard].txt", "CUSA11260"},
	{"Doom Eternal [SaveWizard].txt", "CUSA13275"},
	{"Dying Light 2 [SaveWizard].txt", "CUSA12555"},
	{"Elden Ring [SaveWizard].txt", "CUSA18581"},
	{"Elden Ring [SaveWizard] (Outdated).txt", "CUSA18581"},
	{"Fallout 4 [SaveWizard].txt", "CUSA02557"},
	{"GOW Ragnarok [SaveWizard].txt", "CUSA25468"},
	{"Ghost of Tsushima Codes [SaveWizard].txt", "CUSA11456"},
	{"Ghost of Tsushima Codes Alt (Google Docs) [SaveWizard].txt", "CUSA11456"},
	{"Hades [SaveWizard].txt", "CUSA27387"},
	{"Horizon Forbidden West [SaveWizard].txt", "CUSA24705"},
	{"Horizon Zero Dawn [SaveWizard].txt", "CUSA01021"},
	{"Immortals Fenyx Rising [SaveWizard].txt", "CUSA16257"},
	{"Tales Of Arise [SaveWizard].txt", "CUSA17087"},
	{"They Are Billions [SaveWizard].txt", "CUSA13330"},
	{"Trials Of Mana Codes [SaveWizard].txt", "CUSA16924"},
	{"Valkyrie Elysium [SaveWizard].txt", "CUSA32053"},
}

// communitySame tells whether two title ids are of the same game: the same id, or the same concept in the table.
var communitySame = func(a, b string) bool {
	if a == b {
		return true
	}
	ta, oka := titles.Lookup(a)
	tb, okb := titles.Lookup(b)
	return oka && okb && ta.Concept != "" && ta.Concept == tb.Concept
}

// communityFiles are the files of the list that are of a game.
func communityFiles(titleID string) []string {
	var out []string
	for _, e := range communityList {
		if communitySame(titleID, e.title) {
			out = append(out, e.file)
		}
	}
	return out
}

var (
	communityCode = regexp.MustCompile(`^[0-9A-Fa-f]{8}$`)
	// a code with letters for the digits to fill in (X, Y, Z, N, L...): hexadecimal digits and those capitals
	communityTemplate = regexp.MustCompile(`^[0-9A-Fa-f?G-Z]{8} [0-9A-Fa-f?G-Z]{8}(?:\s|$)`)
	communityAuthor   = regexp.MustCompile(`^\[([^\]]+)\]$`)
	communityNote     = regexp.MustCompile(`(?i)^(#|https?:|notes?\b|example|discord|spreadsheet|refer to|for more|instructions|use with|edit 80|new value)`)
	// a line that only marks where codes begin or end ("-- Start --"), or that has no letter
	communityMark = regexp.MustCompile(`(?i)^[^\p{L}\p{N}]*(start|end|xx|becomes|or)?[^\p{L}\p{N}]*$`)
)

// communityLeftOut names, for a PS5 game, cheats of its PS4 version known not to be for it (as apolloLeftOut does for
// Apollo's file): a cheat whose name has one of these words is not taken.
var communityLeftOut = map[string][]string{
	"PPSA01970": {"bandwidth", "porter grade", "growth of a legend"},
}

// communityPatch reads one of the community's text files and gives it as a .savepatch of a game: each run of code
// lines is a cheat, named by the line before it, for every file of the save. A run with a line that is not all
// digits (a template: X for a digit to fill in) is no cheat, nor is one with no name. What follows a code on its
// line (a note) is dropped. Who wrote a cheat ("[name]" alone on a line, before theirs) goes after its name. A name
// is a line that reads as a title: it begins with a capital, a digit or a bracket (the files also have sentences
// before codes shown as examples: those are no cheats). A cheat that needs Save Wizard's own choice of a character
// slot is not one MaxPack can apply. A cheat whose codes are among
// have (the codes of the cheats the game already has, as communityCodes gives them) is not given again.
func communityPatch(text []byte, titleID, file string, have map[string]bool) []byte {
	return communityPatchFor(text, titleID, file, "*", have)
}

// communityPatchFor is communityPatch with the file of the save the cheats are written for (as a .savepatch names
// it; "*" for every file).
func communityPatchFor(text []byte, titleID, file, target string, have map[string]bool) []byte {
	out := []string{";" + titleID,
		";Quick codes of the community, from " + file + " of https://github.com/sterben-Dev10/SaveWizard-Resources",
		";They say neither the game's version nor the save's file: only the ones that find their place in a copy are kept",
		"", ":" + target}
	name, author := "", ""
	var codes []string
	whole := true
	// the names given so far (a name is given once), and the codes (the files repeat cheats)
	seen, given := map[string]bool{}, map[string]bool{}
	flush := func() {
		left := strings.Contains(strings.ToLower(name), "built-in character slot")
		for _, word := range communityLeftOut[titleID] {
			left = left || strings.Contains(strings.ToLower(name), word)
		}
		key := strings.Join(codes, "\n")
		if len(codes) > 0 && whole && name != "" && !left && !have[key] && !given[key] {
			given[key] = true
			title := name
			if author != "" {
				title += " - " + author
			}
			// a name is one line of text between brackets, with no colon (a colon would make its start a flag)
			title = strings.NewReplacer("[", "(", "]", ")", ":", " -", "\t", " ").Replace(title)
			if r := []rune(title); len(r) > 120 {
				title = string(r[:120])
			}
			for n := 2; seen[title]; n++ {
				title = strings.TrimSuffix(title, fmt.Sprintf(" (%d)", n-1)) + fmt.Sprintf(" (%d)", n)
			}
			seen[title] = true
			out = append(out, "", "["+title+" (community, unchecked)]")
			out = append(out, codes...)
		}
		codes, whole = nil, true
	}
	text = bytes.TrimPrefix(text, []byte("\xEF\xBB\xBF"))
	for _, raw := range strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") {
		// the words of the line, however they are spaced (tabs, two spaces)
		words := strings.Fields(raw)
		line := strings.Join(words, " ")
		// a line of codes: one pair of eight digits, or several, with a note after them or none
		pairs := 0
		for pairs+1 < len(words) && communityCode.MatchString(words[pairs]) && communityCode.MatchString(words[pairs+1]) {
			codes = append(codes, strings.ToUpper(words[pairs]+" "+words[pairs+1]))
			pairs += 2
		}
		if pairs > 0 {
			continue
		}
		if communityTemplate.MatchString(line) {
			codes, whole = append(codes, ""), false
			continue
		}
		if len(codes) > 0 {
			flush()
			if !communityMark.MatchString(line) {
				name = ""
			}
		}
		first, _ := utf8.DecodeRuneInString(line)
		switch {
		case line == "", communityMark.MatchString(line):
			// a mark between a name and its codes leaves the name as it is
		case communityAuthor.MatchString(line):
			author = communityAuthor.FindStringSubmatch(line)[1]
		case communityNote.MatchString(line):
			// a note: what follows it is not the cheat named before it
			name = ""
		case !unicode.IsUpper(first) && !unicode.IsDigit(first) && !strings.ContainsRune("[(+", first):
			// a sentence, not a title: what follows it is an example
			name = ""
		default:
			name = strings.TrimSpace(strings.TrimRight(line, ":"))
		}
	}
	flush()
	if len(seen) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// communityGet gives one of the community's files: fetched, and kept for when there is no connection; the one kept
// when it cannot be fetched. What comes must be text with cheats in it to be used or kept.
func (a *App) communityGet(file string) ([]byte, error) {
	kept := filepath.Join(a.SavesFolder(), "Cheats", "Community", file)
	local, _ := os.ReadFile(kept)
	fetch := func() ([]byte, error) {
		resp, err := apolloClient.Get(communityURL + "/" + url.PathEscape(file))
		if err != nil {
			return nil, cheatError("apollo_net", err.Error())
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, cheatError("apollo_net", fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
		if err != nil || len(data) > 4<<20 {
			return nil, cheatError("apollo_net", "the file could not be read whole")
		}
		return data, nil
	}
	// (its own pause after a failure: the community's files and Apollo's collection are other places)
	apolloMu.Lock()
	down, err := time.Since(communityDown) < apolloRetry, communityDownErr
	apolloMu.Unlock()
	var data []byte
	if !down {
		if data, err = fetch(); err != nil {
			apolloMu.Lock()
			communityDown, communityDownErr = time.Now(), err
			apolloMu.Unlock()
		}
	}
	if err != nil || data == nil || bytes.IndexByte(data, 0) >= 0 || communityPatch(data, "CUSA00000", file, nil) == nil {
		if len(local) > 0 {
			return local, nil
		}
		return nil, err
	}
	if !bytes.Equal(data, local) && os.MkdirAll(filepath.Dir(kept), 0o755) == nil {
		os.WriteFile(kept, data, 0o644)
	}
	return data, nil
}

// communityCodes gives the codes of the Save Wizard cheats a game already has, each cheat's lines joined, so the
// same cheat is not added twice (Apollo's file and the community's often have the same ones).
func (a *App) communityCodes(titleID string) map[string]bool {
	have := map[string]bool{}
	p, err := a.cheatsRead(titleID)
	if err != nil {
		return have
	}
	for _, ch := range p.Cheats {
		if len(ch.swLines) > 0 {
			lines := make([]string, len(ch.swLines))
			for i, l := range ch.swLines {
				lines[i] = strings.ToUpper(strings.TrimSpace(l))
			}
			have[strings.Join(lines, "\n")] = true
		}
	}
	return have
}

// communityFor adds to a game's cheats the community's quick codes that find their place in a copy of its save,
// and gives the title id they were added to; "" when the game has none that do.
func (a *App) communityFor(c *savesEditCopy, titleID string) (string, error) {
	have := a.communityCodes(titleID)
	var found [][]byte
	for _, file := range communityFiles(titleID) {
		text, err := a.communityGet(file)
		if err != nil || text == nil {
			continue
		}
		// the codes do not say which file of the save they are for: each file of the game's own is tried, and a
		// cheat is kept for the file it finds its place in
		for _, name := range c.order {
			if c.files[name].readOnly {
				continue
			}
			if data := communityPatchFor(text, titleID, file, cheatTargetName(name), have); data != nil {
				if kept := a.cheatsFoundIn(c, data); kept != nil {
					found = append(found, kept)
				}
			}
		}
	}
	if len(found) == 0 {
		return "", nil
	}
	return a.cheatsImportData(bytes.Join(found, []byte("\n")), titleID+".savepatch")
}
