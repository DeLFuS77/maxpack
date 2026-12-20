// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Console › Update MaxPack for the console: for a console with no internet, the window gets the latest release of
// MaxPack for the console, checks its author's signature and its ELF (update.LatestConsole), and sends the three
// files to the console (PUT /api/self_update/file), which checks them again before it saves and runs the new
// version. Only when asked: nothing goes to GitHub unless the button is pressed.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/update"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// consoleUpdateTimeout is how long the whole update may take: GitHub's three files (about 5 MB) and the push,
// which the console answers once it has checked them and handed the ELF to its loader.
const consoleUpdateTimeout = 5 * time.Minute

// ConsoleUpdateView is what Update MaxPack for the console did: the version it sent (or the latest one) and the one
// the console ran, or why nothing was sent. Error: "no_console", "busy", "unreachable" (the console did not answer),
// "none" (no release to give), "up_to_date", "console_too_old" (its state has no update_previous: it takes no pushed update; update it once from its
// own page), a code of update.Error ("network", "unsigned", "bad_signature", "not_listed", "bad_download"),
// "no_key", or "console_" and the console's own code ("console_signature", "console_game_running"...; Detail is
// its English words), "console_failed" for an answer it does not explain.
type ConsoleUpdateView struct {
	Version string `json:"version"`
	Running string `json:"running"`
	Error   string `json:"error"`
	Detail  string `json:"detail"`
}

// UpdateConsole updates MaxPack for the console of Settings from the PC, one at a time.
func (a *App) UpdateConsole() ConsoleUpdateView {
	saved, _ := settings.Load()
	if saved.ConsoleIP == "" {
		return ConsoleUpdateView{Error: "no_console"}
	}
	a.mutex.Lock()
	if a.consoleUpdating {
		a.mutex.Unlock()
		return ConsoleUpdateView{Error: "busy"}
	}
	a.consoleUpdating = true
	a.mutex.Unlock()
	defer func() {
		a.mutex.Lock()
		a.consoleUpdating = false
		a.mutex.Unlock()
	}()
	c := a.updateConfig()
	ctx, cancel := context.WithTimeout(context.Background(), consoleUpdateTimeout)
	defer cancel()
	return updateConsole(ctx, c, saved.ConsoleIP, consoleHTTPClient(consoleUpdateTimeout))
}

// updateConsole is UpdateConsole with GitHub (c), the console's address and the client that reaches it given.
func updateConsole(ctx context.Context, c update.Config, address string, console *http.Client) ConsoleUpdateView {
	// what the console runs: it is asked first, so a console that is not there, or one too old to take a pushed
	// update, costs GitHub nothing
	running, pushable, ok := consoleVersion(ctx, console, address)
	if !ok {
		return ConsoleUpdateView{Error: "unreachable"}
	}
	if !pushable {
		return ConsoleUpdateView{Running: running, Error: "console_too_old"}
	}
	release, err := update.LatestConsole(ctx, c)
	var failed *update.Error
	switch {
	case errors.Is(err, update.ErrNoKey):
		return ConsoleUpdateView{Running: running, Error: "no_key"}
	case errors.As(err, &failed):
		return ConsoleUpdateView{Running: running, Error: failed.Code, Detail: failed.Err.Error()}
	case err != nil:
		return ConsoleUpdateView{Running: running, Error: "network", Detail: err.Error()}
	case release.Version == "":
		return ConsoleUpdateView{Running: running, Error: "none"}
	case !update.IsNewer(release.Version, running):
		return ConsoleUpdateView{Version: release.Version, Running: running, Error: "up_to_date"}
	}
	view := ConsoleUpdateView{Version: release.Version, Running: running}
	body := bytes.NewReader(append(append(append([]byte{}, release.Sums...), release.Signature...), release.ELF...))
	path := "/api/self_update/file?sums=" + strconv.Itoa(len(release.Sums)) + "&sig=" + strconv.Itoa(len(release.Signature))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, consoleURL(address, path), body)
	if err != nil {
		view.Error, view.Detail = "console_failed", err.Error()
		return view
	}
	// never sent twice by the client on its own: a second push while the first installs is no use
	req.GetBody = nil
	resp, err := console.Do(req)
	if err != nil {
		// the console starts the new version as soon as it has checked it, and its answer may not leave it: what
		// it then says it runs tells whether the update went
		if consoleRuns(ctx, console, address, release.Version) {
			return view
		}
		view.Error = "unreachable"
		return view
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusOK {
		return view
	}
	var refused struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(answer, &refused) != nil || refused.Code == "" {
		view.Error, view.Detail = "console_failed", resp.Status+": "+string(answer)
		return view
	}
	view.Error, view.Detail = "console_"+refused.Code, refused.Detail
	return view
}

// consoleRunsWait is how long the window waits for a console to come back with the new version, and
// consoleRunsEvery how often it asks; consoleRunsWait is a variable for the tests.
var consoleRunsWait = time.Minute

const consoleRunsEvery = 2 * time.Second

// consoleRuns asks the console, for up to consoleRunsWait, until it says it runs version.
func consoleRuns(ctx context.Context, client *http.Client, address, version string) bool {
	deadline := time.Now().Add(consoleRunsWait)
	for {
		if running, _, ok := consoleVersion(ctx, client, address); ok && running == version {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(consoleRunsEvery):
		}
	}
}

// consoleVersion is the version MaxPack for the console at address says it runs (its /api/state), and whether it
// takes a pushed update: one that does says update_previous (Settings › Updates), an older one has no such key.
func consoleVersion(ctx context.Context, client *http.Client, address string) (string, bool, bool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, consoleURL(address, "/api/state"), nil)
	if err != nil {
		return "", false, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false, false
	}
	defer resp.Body.Close()
	var s struct {
		Version  string          `json:"version"`
		Previous json.RawMessage `json:"update_previous"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, consoleMaxBody)).Decode(&s) != nil || s.Version == "" {
		return "", false, false
	}
	return s.Version, len(s.Previous) > 0, true
}
