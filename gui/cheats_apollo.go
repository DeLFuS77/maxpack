// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/DeLFuS77/maxpack/gui/apollo"
	"github.com/DeLFuS77/maxpack/gui/titles"
)

// Apollo's cheats: the .savepatch of a game from the apollo-patches repository (https://github.com/bucanero/apollo-patches,
// GPL-3.0; THIRD_PARTY_NOTICES), added to the game's cheats as an import is when the person asks. The files with no
// keys come with MaxPack (gui/apollo), so they are there with no connection; with one, MaxPack asks the collection
// what it has now and fetches only a file that is new or changed (or that carries keys, which never come with
// MaxPack), and keeps it in the saves folder (Cheats/Apollo) for the next time.

// apolloPatchesURL is where a game's file is: <base>/PS4/<title id>.savepatch (PS5 games have none there; see
// apolloRecipes).
var apolloPatchesURL = apolloPatchesMain

var apolloClient = &http.Client{Timeout: 30 * time.Second}

// apolloRecipes names, for a PS5 game, the PS4 game whose file in Apollo's collection protects its saves the same
// way: that file's "(Required)" lines (decrypt, checksums, encrypt) are this game's too, its cheats are not (the
// save is laid out otherwise). A game goes here once a real save of it came back byte for byte through those lines
// (PPSA07642 did; the other three are the same game for other regions). Each copy is checked again before the lines
// are used on it (cheatsFit), so a wrong entry here changes no save.
var apolloRecipes = map[string]string{
	// The Last of Us Part I: the lines of The Last of Us Part II
	"PPSA03396": "CUSA07820", "PPSA07642": "CUSA07820", "PPSA07643": "CUSA07820", "PPSA07644": "CUSA07820",
}

// apolloSameGame names, for a PS5 game, its own PS4 version in Apollo's collection: the saves are laid out the same
// (packed otherwise, at most: savespacked.go), so that file's cheats are taken whole. A game goes here once real
// saves of it had, unpacked, the checksum that file's lines compute and the bytes its cheats search for (PPSA01970's
// did, 2026-12-12). The cheats were made for the PS4 game and say so in their names; before any is applied the
// checksum is computed again for the copy (cheatsSummed), and a cheat whose search finds nothing is not applied.
var apolloSameGame = map[string]string{
	// Death Stranding Director's Cut: Death Stranding
	"PPSA01970": "CUSA11260",
}

// apolloLeftOut names the cheats of its PS4 version a PS5 game does not take: their search finds its bytes, but what
// they would write over in real saves of the PS5 game is not the kind of data they write (PPSA01970: bytes with no
// pattern where the cheat puts small numbers, and a table of another shape), so the save is laid out otherwise there.
var apolloLeftOut = map[string][]string{
	"PPSA01970": {"Max Bandwidth", "Max Porter Grade", "Birth of a Legend/Growth of a Legend Trophy"},
}

// apolloForPS5 gives a PS4 game's .savepatch as the file of its PS5 version: under its title, each cheat named as
// of the PS4 game (the "(Required)" ones keep their names, which MaxPack reads), without the ones left out.
func apolloForPS5(data []byte, titleID, from string) []byte {
	return apolloForPS5As(data, titleID, from, "(PS4)")
}

// apolloForPS5As is apolloForPS5 with what each cheat's name says after it.
func apolloForPS5As(data []byte, titleID, from, mark string) []byte {
	out := []string{";" + titleID, ";From Apollo's file of " + from + ", the PS4 version of the game: its cheats were made for that one"}
	header, skip := true, false
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if header && (line == "" || strings.HasPrefix(line, ";")) {
			if line != "" && !savesTitlePattern.MatchString(strings.TrimSpace(line[1:])) {
				out = append(out, line)
			}
			continue
		}
		header = false
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(line[1 : len(line)-1])
			skip = false
			for _, left := range apolloLeftOut[titleID] {
				skip = skip || strings.EqualFold(name, left)
			}
			if skip {
				out = append(out, ";Left out, not for this version: "+name)
				continue
			}
			if !strings.HasSuffix(strings.ToLower(name), "(required)") && !strings.HasPrefix(strings.ToLower(name), "group:") {
				line = "[" + name + " " + mark + "]"
			}
		} else if strings.HasPrefix(line, ":") {
			skip = false
		}
		if !skip {
			out = append(out, line)
		}
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// SavesCheatApolloHas tells whether Apollo's collection may have something for a game: any PS4 game, and the PS5
// games whose saves a PS4 game's lines open.
func (a *App) SavesCheatApolloHas(titleID string) bool {
	return strings.HasPrefix(titleID, "CUSA") || apolloRecipes[titleID] != "" || len(apolloCandidates(titleID)) > 0 || len(communityFiles(titleID)) > 0
}

// apolloRequiredOnly keeps, of a .savepatch, the "(Required)" cheats with the file each is of, under the title given.
func apolloRequiredOnly(data []byte, titleID, from string) []byte {
	out := []string{";" + titleID, ";The lines that open and sign this game's saves, from Apollo's file of " + from}
	target, said, keep := "", "", false
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, ":"):
			target, keep = line, false
			continue
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			keep = strings.HasSuffix(strings.ToLower(strings.TrimSpace(line[1:len(line)-1])), "(required)")
			if keep {
				if target != said {
					out = append(out, "", target)
					said = target
				}
				out = append(out, "")
			}
		}
		if keep && line != "" && !strings.HasPrefix(line, ";") {
			out = append(out, line)
		}
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// SavesCheatApollo fetches Apollo's cheats of a PS4 game and adds them to its cheats; for a PS5 game, those of its
// PS4 version (apolloSameGame) or, when its saves are only protected as another PS4 game's, the lines that open and
// sign them (apolloRecipes); the title id it added them to.
func (a *App) SavesCheatApollo(titleID string) (string, error) {
	if !savesTitlePattern.MatchString(titleID) {
		return "", cheatError("no_title", titleID)
	}
	from := titleID
	if !strings.HasPrefix(titleID, "CUSA") {
		if from = apolloSameGame[titleID]; from == "" {
			from = apolloRecipes[titleID]
		}
		if from == "" {
			return "", cheatError("apollo_none", titleID)
		}
	}
	data, err := a.apolloGet(from)
	if err != nil {
		return "", err
	}
	if data == nil {
		return "", cheatError("apollo_none", titleID)
	}
	if apolloSameGame[titleID] != "" {
		data = apolloForPS5(data, titleID, from)
	} else if from != titleID {
		data = apolloRequiredOnly(data, titleID, from)
	}
	return a.cheatsImportData(data, titleID+".savepatch")
}

// apolloIndexURL is where the collection lists its files with the git blob id of each (GitHub's tree of the branch).
// Empty, it is GitHub's for the collection itself, and none when apolloPatchesURL is another place.
var apolloIndexURL = ""

const (
	apolloPatchesMain = "https://raw.githubusercontent.com/bucanero/apollo-patches/main"
	apolloIndexMain   = "https://api.github.com/repos/bucanero/apollo-patches/git/trees/main?recursive=1"
	// how long a listing is good for before the collection is asked again
	apolloIndexAge = 24 * time.Hour
)

// When the collection could not be reached, it is not asked again for a while: a search for a PS5 game's PS4
// versions would otherwise wait for each of them in turn. apolloListFailed is for the listing (GitHub answers it a
// limited number of times an hour), apolloDown for the files.
var (
	apolloMu         sync.Mutex
	apolloListFailed time.Time
	apolloDown       time.Time
	apolloDownErr    error
)

const apolloRetry = 5 * time.Minute

// apolloForget makes the collection be asked again at once (tests).
func apolloForget() {
	apolloMu.Lock()
	apolloListFailed, apolloDown, apolloDownErr = time.Time{}, time.Time{}, nil
	communityDown, communityDownErr = time.Time{}, nil
	apolloMu.Unlock()
}

// apolloFolder is where the files fetched and the listing are kept: Cheats/Apollo in the saves folder.
func (a *App) apolloFolder() string {
	return filepath.Join(a.SavesFolder(), "Cheats", "Apollo")
}

// apolloIndex gives the collection's PS4 files as it has them now, each title id with its file's blob id: the
// listing kept when it is a day old at most, else a new one (kept for the next time), else the old one; nil when
// there is none to be had.
func (a *App) apolloIndex() map[string]string {
	url := apolloIndexURL
	if url == "" && apolloPatchesURL == apolloPatchesMain {
		url = apolloIndexMain
	}
	if url == "" {
		return nil
	}
	file := filepath.Join(a.apolloFolder(), "index.json")
	var kept struct {
		At    int64             `json:"at"`
		From  string            `json:"from"`
		Files map[string]string `json:"files"`
	}
	if data, err := os.ReadFile(file); err == nil {
		if json.Unmarshal(data, &kept) != nil || kept.From != url {
			kept.Files = nil
		}
	}
	if kept.Files != nil && time.Since(time.Unix(kept.At, 0)) < apolloIndexAge && time.Unix(kept.At, 0).Before(time.Now().Add(time.Minute)) {
		return kept.Files
	}
	apolloMu.Lock()
	failed := time.Since(apolloListFailed) < apolloRetry
	apolloMu.Unlock()
	if failed {
		return kept.Files
	}
	fresh := func() map[string]string {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "MaxPack")
		resp, err := apolloClient.Do(req)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil
		}
		var tree struct {
			Truncated bool `json:"truncated"`
			Tree      []struct {
				Path string `json:"path"`
				Type string `json:"type"`
				SHA  string `json:"sha"`
			} `json:"tree"`
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil || json.Unmarshal(data, &tree) != nil || tree.Truncated {
			return nil
		}
		out := map[string]string{}
		for _, e := range tree.Tree {
			id := strings.TrimSuffix(strings.TrimPrefix(e.Path, "PS4/"), ".savepatch")
			if e.Type == "blob" && e.Path == "PS4/"+id+".savepatch" && savesTitlePattern.MatchString(id) && len(e.SHA) == 40 {
				out[id] = e.SHA
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}()
	if fresh == nil {
		apolloMu.Lock()
		apolloListFailed = time.Now()
		apolloMu.Unlock()
		return kept.Files
	}
	kept.At, kept.From, kept.Files = time.Now().Unix(), url, fresh
	if data, err := json.Marshal(kept); err == nil && os.MkdirAll(a.apolloFolder(), 0o755) == nil {
		os.WriteFile(file, data, 0o644)
	}
	return fresh
}

// apolloGet gives Apollo's file of a PS4 game, nil when the collection has none: the one MaxPack has (fetched
// before, or come with it) when the collection's listing names that very file; else it is fetched, and kept. With no
// connection the one MaxPack has serves; with none of it either, the error is the connection's.
func (a *App) apolloGet(id string) ([]byte, error) {
	if !savesTitlePattern.MatchString(id) {
		return nil, nil
	}
	file := filepath.Join(a.apolloFolder(), id+".savepatch")
	local, blob := []byte(nil), ""
	if data, err := os.ReadFile(file); err == nil && len(data) > 0 && len(data) <= 4<<20 {
		local, blob = data, apollo.Blob(data)
	} else if text, b, ok := apollo.File(id); ok {
		local, blob = text, b
	}
	want := ""
	if index := a.apolloIndex(); index != nil {
		var ok bool
		if want, ok = index[id]; !ok {
			return nil, nil
		}
		if local != nil && blob == want {
			return local, nil
		}
	}
	apolloMu.Lock()
	down, err := time.Since(apolloDown) < apolloRetry, apolloDownErr
	apolloMu.Unlock()
	var data []byte
	if !down {
		if data, err = apolloFetch(id); err != nil {
			apolloMu.Lock()
			apolloDown, apolloDownErr = time.Now(), err
			apolloMu.Unlock()
		}
	}
	if err != nil {
		if local != nil {
			return local, nil
		}
		return nil, err
	}
	if data == nil {
		return nil, nil
	}
	// what came must be a cheats file to be used at all; and to be kept for the next time it must be the very
	// file the listing names, when there is a listing (it is not kept when it is the one that comes with MaxPack)
	if p, err := parseSavePatch(string(data)); err != nil || len(p.Cheats) == 0 || bytes.IndexByte(data, 0) >= 0 {
		if local != nil {
			return local, nil
		}
		return nil, cheatError("apollo_net", "what came is not a cheats file")
	}
	got := apollo.Blob(data)
	if _, b, ok := apollo.File(id); ok && b == got {
		os.Remove(file)
	} else if want == "" || want == got {
		if !bytes.Equal(data, local) && os.MkdirAll(a.apolloFolder(), 0o755) == nil {
			os.WriteFile(file, data, 0o644)
		}
	}
	return data, nil
}

// apolloFetch gives Apollo's file of a PS4 game from the collection; nil when it has none.
func apolloFetch(id string) ([]byte, error) {
	resp, err := apolloClient.Get(apolloPatchesURL + "/PS4/" + id + ".savepatch")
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
	if err != nil {
		return nil, cheatError("apollo_net", err.Error())
	}
	if len(data) > 4<<20 {
		return nil, cheatError("apollo_net", "the file is too large")
	}
	return data, nil
}

// apolloSiblings gives the other title ids of the same game, from the table of titles.
var apolloSiblings = titles.Siblings

// apolloMaxTries is how many PS4 title ids of a PS5 game are asked for in Apollo's collection, at most.
const apolloMaxTries = 40

// apolloCandidates are the PS4 title ids whose file in Apollo's collection may serve a PS5 game: the one known to
// (apolloSameGame), then the PS4 versions of the same game in the table of titles that comes with MaxPack (the same
// concept: the game's other regions and editions). None for a PS4 game, which has its own file (apolloRegions gives
// the ones of its other regions).
func apolloCandidates(titleID string) []string {
	if strings.HasPrefix(titleID, "CUSA") {
		return nil
	}
	return apolloOthers(titleID)
}

// apolloRegions are the other PS4 title ids of a PS4 game (its other regions and editions): Apollo's collection has
// a game under one or two of its ids, and the file of one serves the others when it fits their save.
func apolloRegions(titleID string) []string {
	if !strings.HasPrefix(titleID, "CUSA") {
		return nil
	}
	return apolloOthers(titleID)
}

// apolloOthers are the PS4 title ids of the same game as a title id, itself aside.
func apolloOthers(titleID string) []string {
	var out []string
	if known := apolloSameGame[titleID]; known != "" {
		out = append(out, known)
	}
	for _, sib := range apolloSiblings(titleID) {
		if strings.HasPrefix(sib, "CUSA") && sib != titleID && sib != apolloSameGame[titleID] && len(out) < apolloMaxTries {
			out = append(out, sib)
		}
	}
	return out
}

// What a PS4 game's file is for a copy of the PS5 game's save.
const (
	apolloFits   = "fits"   // lines of it decrypt the save and bring it back, or compute the checksum it came with
	apolloUnfit  = "unfit"  // they do not, or it names no file of the save: the save is laid out otherwise
	apolloUnsure = "unsure" // it has no such lines: nothing tells whether its cheats are for this save
	// it has lines every cheat of it needs that MaxPack does not run: none of its cheats can be applied
	apolloBlocked = "blocked"
)

// apolloVerdict tells which of them a file read is for a copy: every file of the copy its cheats name must have
// lines that open it or sum it, and take them.
func (a *App) apolloVerdict(c *savesEditCopy, p *SavePatch) string {
	id := savesEditRegister(c)
	defer a.SavesEditClose(id)
	named := map[string]bool{}
	for i := range p.Cheats {
		for _, f := range cheatFiles(c, p.Cheats[i].Target) {
			named[f] = !c.files[f].readOnly
		}
	}
	files, unverified := 0, 0
	for _, file := range c.order {
		if !named[file] {
			continue
		}
		files++
		if _, _, ok := cheatsRequired(c, p, file); !ok {
			return apolloBlocked
		}
		_, decrypts, fits := a.cheatsFit(id, c, p, file)
		if decrypts {
			if !fits {
				return apolloUnfit
			}
			continue
		}
		summed, fits := a.cheatsSummed(id, c, p, file)
		if !fits {
			return apolloUnfit
		}
		if !summed {
			unverified++
		}
	}
	switch {
	case files == 0:
		return apolloUnfit
	case unverified == 0:
		return apolloFits
	}
	// a file of the save with nothing to check it by: the cheats for it are not known to be for this save, though
	// another file's lines fit
	return apolloUnsure
}

// apolloFound gives, of a PS4 game's file that has nothing to check a copy by, the file with only the cheats that
// find their own place in the copy: each begins with a search, and applied alone to the copy it finds its bytes and
// writes inside the file. Their names say they are of PS4 and unchecked: the bytes found say the save has that
// stretch, not that what follows it is laid out as in the PS4 game. nil when no cheat is such.
func (a *App) apolloFound(c *savesEditCopy, raw []byte, titleID, from string) []byte {
	mark := "(PS4, unchecked)"
	if strings.HasPrefix(titleID, "CUSA") {
		mark = "(another region, unchecked)"
	}
	return a.cheatsFoundIn(c, apolloForPS5As(raw, titleID, from, mark))
}

// cheatsFoundIn gives a cheats file with only its cheats that find their own place in a copy (and its "(Required)"
// ones): each begins with a search and, applied alone to the copy, finds its bytes and writes inside the file. nil
// when no cheat is such.
func (a *App) cheatsFoundIn(c *savesEditCopy, data []byte) []byte {
	p, err := parseSavePatch(string(data))
	if err != nil {
		return nil
	}
	id := savesEditRegister(c)
	defer a.SavesEditClose(id)
	keep, any := make([]bool, len(p.Cheats)), false
	for i := range p.Cheats {
		ch := &p.Cheats[i]
		if ch.Required {
			keep[i] = true
			continue
		}
		searches := false
		if len(ch.sw) > 0 {
			searches = ch.sw[0].kind == '8'
		} else if len(ch.ops) > 0 {
			searches = ch.ops[0].search != nil
		}
		files := cheatFiles(c, ch.Target)
		if ch.Why != "" || ch.Info || !searches || len(files) == 0 {
			continue
		}
		keep[i] = true
		for _, file := range files {
			if c.files[file].readOnly {
				keep[i] = false
			} else if _, err := a.cheatRun(id, c, ch, file, nil); err != nil {
				keep[i] = false
			}
		}
		any = any || keep[i]
	}
	if !any {
		return nil
	}
	// the file's lines again, without those of the cheats not kept; a cheat begins at its "[name]" line, as
	// parseSavePatch reads it
	var out []string
	n, on := -1, true
	for _, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !strings.HasPrefix(strings.ToLower(t[1:]), "group:"):
			n++
			on = n < len(keep) && keep[n]
		case strings.HasPrefix(t, ":"):
			out = append(out, line)
			continue
		}
		if on {
			out = append(out, line)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

// SavesCheatApolloFor is SavesCheatApollo for a copy of the game's save. For a PS5 game it looks in Apollo's
// collection for the game's PS4 versions and takes the first file that fits the copy (apolloVerdict), its cheats
// named as of PS4 and not confirmed. When none fits, a file with nothing to check by gives the cheats that find
// their own place in the copy (apolloFound), named as unchecked. Otherwise it adds nothing and says whether the files
// found are for a save laid out otherwise (cheat:apollo_unfit) or cannot be checked (cheat:apollo_unsure).
func (a *App) SavesCheatApolloFor(titleID, copyPath string) (string, error) {
	if !savesTitlePattern.MatchString(titleID) {
		return "", cheatError("no_title", titleID)
	}
	c, err := savesOpenCopy(copyPath)
	if err != nil {
		return "", err
	}
	if title, _ := c.manifest["title_id"].(string); title != titleID {
		return "", cheatError("no_title", titleID)
	}
	title, other, err := a.apolloFor(c, titleID)
	if err == nil {
		return title, nil
	}
	// Apollo gave nothing new for this copy: the community's quick codes of the game, if there are any and they
	// find their place in it (cheats_community.go). Not when Apollo's file says this save is laid out otherwise,
	// or is protected in a way MaxPack does not run: its checksum or its cipher would be left wrong. What Apollo
	// said stays the answer when they give nothing
	if !other {
		if got, cerr := a.communityFor(c, titleID); cerr == nil && got != "" {
			return got, nil
		}
	}
	return "", err
}

// apolloFor is the part of SavesCheatApolloFor that asks Apollo's collection. other tells that a file of the
// game's PS4 version says the copy is not one its lines fit (laid out otherwise), or needs lines MaxPack does not
// run.
func (a *App) apolloFor(c *savesEditCopy, titleID string) (title string, other bool, err error) {
	candidates := apolloCandidates(titleID)
	ps4 := strings.HasPrefix(titleID, "CUSA")
	if ps4 {
		// a PS4 game's own file is taken whole, as Apollo does; with none under its id, the files of its other
		// regions are tried against the copy, as a PS5 game's PS4 versions are
		title, err = a.SavesCheatApollo(titleID)
		if err == nil || !strings.Contains(err.Error(), "cheat:apollo_none:") {
			// (with the collection out of reach it is not known what its file says of the save: other)
			return title, err != nil && strings.Contains(err.Error(), "cheat:apollo_net:"), err
		}
		candidates = apolloRegions(titleID)
	}
	if len(candidates) == 0 {
		if ps4 {
			return "", false, err
		}
		title, err = a.SavesCheatApollo(titleID)
		return title, false, err
	}
	worst := ""
	var unreached error
	var found []byte
	for _, from := range candidates {
		raw, err := a.apolloGet(from)
		if err != nil {
			// with no connection the files MaxPack has are still tried
			unreached = err
			continue
		}
		if raw == nil {
			continue
		}
		mark := "(PS4, not confirmed)"
		if apolloSameGame[titleID] == from {
			mark = "(PS4)"
		} else if ps4 {
			mark = "(another region, not confirmed)"
		}
		data := apolloForPS5As(raw, titleID, from, mark)
		p, err := parseSavePatch(string(data))
		if err != nil || len(p.Cheats) == 0 {
			continue
		}
		switch a.apolloVerdict(c, &p) {
		case apolloFits:
			title, err = a.cheatsImportData(data, titleID+".savepatch")
			return title, false, err
		case apolloUnsure:
			worst = apolloUnsure
			if found == nil {
				found = a.apolloFound(c, raw, titleID, from)
			}
		case apolloBlocked:
			worst, other = apolloUnsure, true
		default:
			other = true
			if worst == "" {
				worst = apolloUnfit
			}
		}
	}
	if found != nil {
		title, err = a.cheatsImportData(found, titleID+".savepatch")
		return title, other, err
	}
	switch worst {
	case apolloUnsure:
		return "", other, cheatError("apollo_unsure", titleID)
	case apolloUnfit:
		return "", other, cheatError("apollo_unfit", titleID)
	}
	// nothing of its own in the collection: the lines of another game that protect its saves the same way, if any
	if apolloRecipes[titleID] != "" {
		title, err = a.SavesCheatApollo(titleID)
		return title, false, err
	}
	if unreached != nil {
		// a file of the game that could not be read may be the one that says how its saves are protected
		return "", true, unreached
	}
	return "", false, cheatError("apollo_none", titleID)
}
