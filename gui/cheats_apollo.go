// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Apollo's cheats: the .savepatch of a game from the apollo-patches repository (https://github.com/bucanero/apollo-patches,
// GPL-3.0; THIRD_PARTY_NOTICES), fetched only when the person asks, and added to the game's cheats as an import is.

// apolloPatchesURL is where a game's file is: <base>/PS4/<title id>.savepatch (PS5 games have none there; see
// apolloRecipes).
var apolloPatchesURL = "https://raw.githubusercontent.com/bucanero/apollo-patches/main"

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
				line = "[" + name + " (PS4)]"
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
	return strings.HasPrefix(titleID, "CUSA") || apolloRecipes[titleID] != "" || apolloSameGame[titleID] != ""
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
	resp, err := apolloClient.Get(apolloPatchesURL + "/PS4/" + from + ".savepatch")
	if err != nil {
		return "", cheatError("apollo_net", err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", cheatError("apollo_none", titleID)
	}
	if resp.StatusCode != http.StatusOK {
		return "", cheatError("apollo_net", fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
	if err != nil {
		return "", cheatError("apollo_net", err.Error())
	}
	if len(data) > 4<<20 {
		return "", cheatError("apollo_net", "the file is too large")
	}
	if apolloSameGame[titleID] != "" {
		data = apolloForPS5(data, titleID, from)
	} else if from != titleID {
		data = apolloRequiredOnly(data, titleID, from)
	}
	return a.cheatsImportData(data, titleID+".savepatch")
}
