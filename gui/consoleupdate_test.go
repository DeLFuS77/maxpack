// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/minisign/minisigntest"
	"github.com/DeLFuS77/maxpack/gui/internal/update"
)

// a made-up GitHub with the latest release of MaxPack for the console, signed by a key made for the test
func consoleGitHub(t *testing.T, tag, comment string) (*httptest.Server, update.Config, map[string][]byte) {
	t.Helper()
	private := ed25519.NewKeyFromSeed([]byte("console update test key, not one"))
	id := [8]byte{'c', 'o', 'n', 's', 'o', 'l', 'e', '1'}
	elf := []byte("\x7fELF the console payload " + tag)
	sum := sha256.Sum256(elf)
	files := map[string][]byte{"maxpack.elf": elf, "SHA256SUMS": []byte(hex.EncodeToString(sum[:]) + "  maxpack.elf\n")}
	files["SHA256SUMS.minisig"] = minisigntest.Sign(private, id, files["SHA256SUMS"], true, comment)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/DeLFuS77/maxpack-ps5/releases/latest" {
			assets := []map[string]any{}
			for name, data := range files {
				assets = append(assets, map[string]any{"name": name, "size": len(data)})
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
			return
		}
		if name, ok := strings.CutPrefix(r.URL.Path, "/DeLFuS77/maxpack-ps5/releases/download/"+tag+"/"); ok && files[name] != nil {
			w.Write(files[name])
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	c := update.Defaults()
	c.Current, c.PublicKey, c.Client = "1.7.0", minisigntest.PublicKey(private.Public().(ed25519.PublicKey), id), server.Client()
	c.API, c.Downloads, c.Hosts = server.URL, server.URL, []string{strings.TrimPrefix(server.URL, "https://")}
	return server, c, files
}

// a made-up MaxPack for the console: its version in /api/state, and what PUT /api/self_update/file was given
type pushConsole struct {
	mutex   sync.Mutex
	version string
	status  int    // the answer to the push; 0 for 200
	answer  string // its body
	query   string
	body    []byte
	origin  string
	// old: a console from before Settings › Updates: its state has no update_previous, and a PUT of more than
	// 16 KiB is refused (413) before any route, as its read_request does
	old bool
	// lost: the answer to the push never comes (the console started the new version first): the connection is
	// closed once the body is read, and the state says the new version from then on
	lost bool
}

func (f *pushConsole) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/state":
		state := map[string]any{"version": f.version, "games": []any{}, "update_previous": false}
		if f.old {
			delete(state, "update_previous")
		}
		json.NewEncoder(w).Encode(state)
	case r.Method == http.MethodPut && f.old: // every push is over 16 KiB; the test files are not
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
	case r.Method == http.MethodPut && r.URL.Path == "/api/self_update/file":
		f.query, f.origin = r.URL.RawQuery, r.Header.Get("Origin")
		f.body, _ = io.ReadAll(r.Body)
		if f.lost {
			f.version = "1.7.0"
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
			io.WriteString(w, f.answer)
			return
		}
		io.WriteString(w, `{"version":"v1.7.0"}`)
	default:
		http.NotFound(w, r)
	}
}

func consoleAt(t *testing.T, f *pushConsole) string {
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return strings.TrimPrefix(server.URL, "http://")
}

// The latest signed release goes to a console that runs an older one: the three files one after the other, their
// first two lengths in the query, as the console splits them.
func TestUpdateConsole(t *testing.T) {
	_, c, files := consoleGitHub(t, "v1.7.0", "MaxPack for the console 1.7.0")
	for _, running := range []string{"1.6.0", "1.7.0-beta.1"} {
		f := &pushConsole{version: running}
		v := updateConsole(context.Background(), c, consoleAt(t, f), http.DefaultClient)
		if v.Error != "" || v.Version != "1.7.0" || v.Running != running {
			t.Fatalf("%s: %+v", running, v)
		}
		sums, sig := files["SHA256SUMS"], files["SHA256SUMS.minisig"]
		if f.query != "sums="+strconv.Itoa(len(sums))+"&sig="+strconv.Itoa(len(sig)) {
			t.Errorf("query %q", f.query)
		}
		if string(f.body) != string(sums)+string(sig)+string(files["maxpack.elf"]) {
			t.Error("not the three files one after the other")
		}
		if f.origin != "" {
			t.Errorf("an Origin: %q", f.origin)
		}
	}
}

// The console starts the new version before its answer leaves it: what the console then says it runs tells.
func TestUpdateConsoleAnswerLost(t *testing.T) {
	_, c, _ := consoleGitHub(t, "v1.7.0", "MaxPack for the console 1.7.0")
	f := &pushConsole{version: "1.6.0", lost: true}
	if v := updateConsole(context.Background(), c, consoleAt(t, f), http.DefaultClient); v.Error != "" || v.Version != "1.7.0" {
		t.Errorf("answer lost: %+v", v)
	}
}

// What does not go: a console that has it already, one that is not there or too old to take it, a release that
// is not signed for the console, and what the console refuses, with its code.
func TestUpdateConsoleRefuses(t *testing.T) {
	_, c, _ := consoleGitHub(t, "v1.7.0", "MaxPack for the console 1.7.0")
	for what, x := range map[string]struct {
		console *pushConsole
		want    string
	}{
		"up to date":             {&pushConsole{version: "1.7.0"}, "up_to_date"},
		"newer than the release": {&pushConsole{version: "1.8.0"}, "up_to_date"},
		"too old to take a push": {&pushConsole{version: "1.6.0", old: true}, "console_too_old"},
		"refused signature": {&pushConsole{version: "1.6.0", status: http.StatusBadGateway,
			answer: `{"code":"signature","detail":"not signed"}`}, "console_signature"},
		"a game running": {&pushConsole{version: "1.6.0", status: http.StatusConflict,
			answer: `{"code":"game_running","detail":"a game is running"}`}, "console_game_running"},
		"no JSON": {&pushConsole{version: "1.6.0", status: http.StatusBadRequest, answer: "bad"}, "console_failed"},
	} {
		v := updateConsole(context.Background(), c, consoleAt(t, x.console), http.DefaultClient)
		if v.Error != x.want {
			t.Errorf("%s: %+v, not %s", what, v, x.want)
		}
		if (x.console.status == 0 || x.console.old) && x.console.body != nil {
			t.Errorf("%s: something was pushed", what)
		}
	}
	// no console at that address
	if v := updateConsole(context.Background(), c, "127.0.0.1:1", http.DefaultClient); v.Error != "unreachable" {
		t.Errorf("no console: %+v", v)
	}
	// a release signed for the PC, not the console: nothing is pushed
	_, pc, _ := consoleGitHub(t, "v1.7.0", "MaxPack 1.7.0")
	f := &pushConsole{version: "1.6.0"}
	if v := updateConsole(context.Background(), pc, consoleAt(t, f), http.DefaultClient); v.Error != "bad_signature" || f.body != nil {
		t.Errorf("a PC release: %+v, pushed %v", v, f.body != nil)
	}
	// a pre-release only: nothing to give
	_, beta, _ := consoleGitHub(t, "v1.7.0-beta.1", "MaxPack for the console 1.7.0-beta.1")
	if v := updateConsole(context.Background(), beta, consoleAt(t, &pushConsole{version: "1.6.0"}), http.DefaultClient); v.Error != "none" {
		t.Errorf("a pre-release: %+v", v)
	}
}
