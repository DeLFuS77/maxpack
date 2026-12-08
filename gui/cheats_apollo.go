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

// apolloPatchesURL is where a game's file is: <base>/PS4/<title id>.savepatch (PS5 games have none there).
var apolloPatchesURL = "https://raw.githubusercontent.com/bucanero/apollo-patches/main"

var apolloClient = &http.Client{Timeout: 30 * time.Second}

// SavesCheatApollo fetches Apollo's cheats of a PS4 game and adds them to its cheats; the title id it added them to.
func (a *App) SavesCheatApollo(titleID string) (string, error) {
	if !savesTitlePattern.MatchString(titleID) {
		return "", cheatError("no_title", titleID)
	}
	if !strings.HasPrefix(titleID, "CUSA") {
		return "", cheatError("apollo_none", titleID)
	}
	resp, err := apolloClient.Get(apolloPatchesURL + "/PS4/" + titleID + ".savepatch")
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
	return a.cheatsImportData(data, titleID+".savepatch")
}
