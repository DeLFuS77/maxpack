// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// openConsole stands for the console: it takes the upload, opens the copy asked for (after a job that is seen at
// work once) and serves the open copy, or ends the way `end` says.
type openConsole struct {
	mu       sync.Mutex
	uploaded bytes.Buffer
	finished string
	exists   bool   // the copy is already on the console
	end      string // "done", "failed" or "cancelled"
	asked    map[string]string
	polls    int
	seq      int
	open     []byte
	noRoute  bool // a console that does not have /api/saves/open
	made     string
	hangs    bool // the job never ends
	stopped  bool // the console was told to cancel
}

const openMade = "PPSA08329_SAVE0_1a2b3c4d_20261212-190000_o.mpsave"

func (c *openConsole) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == "GET" && r.URL.Path == "/api/saves":
		backups := "[]"
		if c.exists {
			backups = `[{"drive":"internal","name":"PPSA08329_SAVE0_1a2b3c4d_20261212-180000_x.mpsave","size":3000}]`
		}
		st := `{"users":[],"backups":` + backups + `,"drives":["internal"],"errors":[],"job":null,"last":{"end":"done","name":"old_o.mpsave","size":1,"seq":4}}`
		if c.asked != nil {
			c.polls++
			if c.polls == 1 || c.hangs {
				st = `{"job":{"kind":"decrypted","stage":"mount"},"last":{"end":"done","name":"old_o.mpsave","size":1,"seq":4}}`
			} else {
				last := map[string]any{"end": c.end, "seq": 5}
				if c.end == "done" {
					last["name"], last["size"] = c.made, len(c.open)
				} else if c.end == "failed" {
					last["detail"] = "this console cannot open the other console's save (mount 0x8002001c)"
				}
				b, _ := json.Marshal(map[string]any{"job": nil, "last": last})
				st = string(b)
			}
		}
		io.WriteString(w, st)
	case r.Method == "PUT" && r.URL.Path == "/api/saves/upload":
		c.uploaded.Write(body)
		io.WriteString(w, `{"ok":true}`)
	case r.Method == "POST" && r.URL.Path == "/api/saves/upload/finish":
		var req struct{ Name string }
		json.Unmarshal(body, &req)
		c.finished = req.Name
		io.WriteString(w, `{"ok":true}`)
	case r.Method == "POST" && r.URL.Path == "/api/saves/cancel":
		c.stopped = true
		io.WriteString(w, `{"ok":true}`)
	case r.Method == "POST" && r.URL.Path == "/api/saves/open" && !c.noRoute:
		json.Unmarshal(body, &c.asked)
		io.WriteString(w, `{"ok":true}`)
	case r.Method == "GET" && r.URL.Path == "/api/saves/file" && r.URL.Query().Get("name") == openMade:
		w.Header().Set("Content-Length", strconv.Itoa(len(c.open)))
		w.Write(c.open)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"ok":false,"code":"not_found","detail":"no such route"}`)
	}
}

func openSetup(t *testing.T, c *openConsole) (*App, string, string) {
	t.Helper()
	if c.made == "" {
		c.made = openMade
	}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	name := "PPSA08329_SAVE0_1a2b3c4d_20261212-180000_x.mpsave"
	if err := os.WriteFile(filepath.Join(dir, name), bytes.Repeat([]byte("sealed"), 500), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	a.savesFolder = func() string { return dir }
	a.savesTarget = func() (string, string) { return strings.TrimPrefix(srv.URL, "http://"), "123456" }
	was := savesOpenPoll
	savesOpenPoll = 10 * time.Millisecond
	t.Cleanup(func() { savesOpenPoll = was })
	return a, dir, name
}

// A backup copy goes up, the console opens it, and the open copy comes down to the saves folder.
func TestSavesOpenBrought(t *testing.T) {
	c := &openConsole{end: "done", open: bytes.Repeat([]byte("open copy "), 300)}
	a, dir, name := openSetup(t, c)
	r := a.SavesOpenBrought(name)
	if r.Error != "" || r.Path != filepath.Join(dir, openMade) {
		t.Fatalf("%+v", r)
	}
	if got, _ := os.ReadFile(r.Path); !bytes.Equal(got, c.open) {
		t.Error("the open copy is not the one the console made")
	}
	if c.finished != name || c.uploaded.Len() != 3000 || c.asked["drive"] != "internal" || c.asked["name"] != name || c.polls < 2 {
		t.Errorf("the console got: finished %q, %d bytes, asked %v, %d polls", c.finished, c.uploaded.Len(), c.asked, c.polls)
	}
	// a copy already on the console is not sent again, and is opened all the same
	c = &openConsole{end: "done", open: []byte("open"), exists: true}
	a, _, name = openSetup(t, c)
	if r := a.SavesOpenBrought(name); r.Error != "" || c.uploaded.Len() != 0 || c.asked["name"] != name {
		t.Errorf("already there: %+v, %d bytes sent, asked %v", r, c.uploaded.Len(), c.asked)
	}
}

// What the console may answer: it cannot open the save (said with what it said), the job was cancelled, an older
// console has no such thing; and only a backup copy is asked for.
func TestSavesOpenBroughtRefused(t *testing.T) {
	c := &openConsole{end: "failed"}
	a, dir, name := openSetup(t, c)
	if r := a.SavesOpenBrought(name); r.Error != "open_failed" || !strings.Contains(r.Message, "mount 0x8002001c") {
		t.Errorf("a save the console cannot open: %+v", r)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*_o.mpsave")); len(left) != 0 {
		t.Errorf("an open copy was left: %v", left)
	}
	c = &openConsole{end: "cancelled"}
	a, _, name = openSetup(t, c)
	if r := a.SavesOpenBrought(name); r.Error != "cancelled" {
		t.Errorf("cancelled: %+v", r)
	}
	c = &openConsole{noRoute: true}
	a, _, name = openSetup(t, c)
	if r := a.SavesOpenBrought(name); r.Error == "" {
		t.Errorf("an older console: %+v", r)
	}
	// another job ended meanwhile, with a copy of another save: it is not taken for this one's
	c = &openConsole{end: "done", open: []byte("other"), made: "PPSA08329_SAVE9_1a2b3c4d_20261212-190000_o.mpsave"}
	a, dir, name = openSetup(t, c)
	if r := a.SavesOpenBrought(name); r.Error != "open_failed" {
		t.Errorf("a copy of another save: %+v", r)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*_o.mpsave")); len(left) != 0 {
		t.Errorf("another save's copy was brought: %v", left)
	}
	// stopped while the console works: the wait ends and the console is told to cancel
	c = &openConsole{hangs: true}
	a, _, name = openSetup(t, c)
	time.AfterFunc(150*time.Millisecond, a.SavesStop)
	start := time.Now()
	if r := a.SavesOpenBrought(name); r.Error != "cancelled" || !c.stopped || time.Since(start) > 5*time.Second {
		t.Errorf("stopped: %+v, console told %v, after %v", r, c.stopped, time.Since(start))
	}
	for _, bad := range []string{"PPSA08329_SAVE0_1a2b3c4d_20261212-180000_o.mpsave", "../x_x.mpsave", ""} {
		if r := a.SavesOpenBrought(bad); r.Error != "bad_name" {
			t.Errorf("%q: %+v", bad, r)
		}
	}
}
