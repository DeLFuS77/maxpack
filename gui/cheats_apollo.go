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

// SavesCheatApolloHas tells whether Apollo's collection may have something for a game: any PS4 game, and the PS5
// games whose saves a PS4 game's lines open.
func (a *App) SavesCheatApolloHas(titleID string) bool {
	return strings.HasPrefix(titleID, "CUSA") || apolloRecipes[titleID] != ""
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

// SavesCheatApollo fetches Apollo's cheats of a PS4 game and adds them to its cheats, or, for a PS5 game whose saves
// a PS4 game's lines open, those lines only; the title id it added them to.
func (a *App) SavesCheatApollo(titleID string) (string, error) {
	if !savesTitlePattern.MatchString(titleID) {
		return "", cheatError("no_title", titleID)
	}
	from := titleID
	if !strings.HasPrefix(titleID, "CUSA") {
		if from = apolloRecipes[titleID]; from == "" {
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
	if from != titleID {
		data = apolloRequiredOnly(data, titleID, from)
	}
	return a.cheatsImportData(data, titleID+".savepatch")
}
