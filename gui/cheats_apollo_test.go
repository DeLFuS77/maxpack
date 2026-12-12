// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheatsApolloFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/PS4/CUSA00001.savepatch" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, ";CUSA00001\n;A game\n\n:*.dat\n[Money]\nwrite at 0x10: 0x01\n")
	}))
	defer srv.Close()
	was := apolloPatchesURL
	apolloPatchesURL = srv.URL
	apolloForget()
	defer func() { apolloPatchesURL = was }()
	dir := t.TempDir()
	a := &App{}
	a.savesFolder = func() string { return dir }
	if title, err := a.SavesCheatApollo("CUSA00001"); err != nil || title != "CUSA00001" {
		t.Fatalf("fetch %q %v", title, err)
	}
	cheats, _ := a.SavesCheats("CUSA00001")
	if len(cheats) != 1 || cheats[0].Name != "Money" {
		t.Fatalf("cheats %+v", cheats)
	}
	if _, err := a.SavesCheatApollo("CUSA00002"); err == nil || !strings.Contains(err.Error(), "apollo_none") {
		t.Fatalf("a game with no file gives %v", err)
	}
	if _, err := a.SavesCheatApollo("PPSA00001"); err == nil || !strings.Contains(err.Error(), "apollo_none") {
		t.Fatalf("a PS5 game gives %v", err)
	}
	if _, err := a.SavesCheatApollo("CUSA00001"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("a second fetch gives %v", err)
	}
}
