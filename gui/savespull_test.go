// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/dt"
)

// pullSource is what the console that sends has: the saves of one game, two save images with the system's spare
// copy of each and a file that is no save image.
type pullSource struct {
	images map[string][]byte
}

const pullFolder = "/user/home/1a2b3c4d/savedata_prospero/PPSA08329/"

func (s pullSource) Metadata() ([]byte, error) {
	return dt.BuildMetadata(0x1a2b3c4d, 0x0123456789ABCDEF, []dt.Entry{{ID: 5, TitleID: "PPSA08329", Dir: "SAVE0", Files: []dt.File{{Path: "sdimg_SAVE0", Size: 100}}}})
}

func (s pullSource) Items() ([]dt.SaveItem, error) {
	var items []dt.SaveItem
	for _, name := range []string{"sdimg_SAVE0", "sdimg_sce_bu_SAVE0", "sdimg_SAVE1", "notes.bin"} {
		data := s.images[name]
		h, err := dt.Gfp5Header(5, uint64(len(data)), pullFolder+name)
		if err != nil {
			return nil, err
		}
		items = append(items, dt.SaveItem{Header: h, Size: uint64(len(data)), Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }})
	}
	return items, nil
}

func (pullSource) FinalFileID() uint32   { return 5 }
func (pullSource) LoginID(uint32) string { return "" }

// pullSetup runs MaxPack's own source role on this machine as the other console, and gives an App that reaches it.
func pullSetup(t *testing.T, withBackup bool) (*App, string, pullSource, *[]SavesProgress) {
	t.Helper()
	freePort := func() int {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	keys := make([]byte, 40)
	for i := range keys {
		keys[i] = byte(i + 1)
	}
	src := pullSource{images: map[string][]byte{"sdimg_SAVE0": bytes.Repeat([]byte("save zero "), 5000), "sdimg_sce_bu_SAVE0": bytes.Repeat([]byte("save zero "), 5000),
		"sdimg_SAVE1": bytes.Repeat([]byte{7, 8, 9}, 30000), "notes.bin": []byte("not a save image")}}
	cmdPort, dataPort, udpPort := freePort(), freePort(), freePort()
	srv, err := dt.NewServer(dt.Config{HostID: "020000000001", HostName: "MaxPack", SystemVersion: "13600007", CommandPort: cmdPort, DataPort: dataPort,
		DiscoveryPort: udpPort, AdvertiseIP: net.IPv4(127, 0, 0, 1)}, dt.StaticDeriver{Out: keys}, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go srv.Run(ctx)
	for i := 0; ; i++ {
		c, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", dataPort))
		if err == nil {
			c.Close()
			break
		}
		if i > 100 {
			t.Fatal("the stand-in console did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	dir := t.TempDir()
	if withBackup {
		// a backup made on the console MaxPack runs on: its account is the one asked for
		editFixture(t, dir, editName, "decrypted", map[string][]byte{"files/memory.dat": {1}}, []string{"files/memory.dat"})
	}
	a := &App{}
	a.savesFolder = func() string { return dir }
	a.savesTarget = func() (string, string) { return "127.0.0.1:1", "123456" }
	a.savesPullDeriver = dt.StaticDeriver{Out: keys}
	a.savesPullConsole = func(ip net.IP) dt.Console {
		return dt.Console{IP: ip, HostID: "A1B2C3D4E5F6", HostName: "PS5", SystemVersion: "14230000", RequestPort: 1004}
	}
	a.savesPullDial = func(ctx context.Context, port int) (net.Conn, error) {
		to := dataPort
		if port == 1004 {
			to = cmdPort
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", fmt.Sprintf("127.0.0.1:%d", to))
	}
	var mu sync.Mutex
	var said []SavesProgress
	a.emit = func(name string, data any) {
		if p, ok := data.(SavesProgress); ok && name == "saves:progress" {
			mu.Lock()
			said = append(said, p)
			mu.Unlock()
		}
	}
	return a, dir, src, &said
}

// The saves of a game of another console come to this PC: the list names the game, each save image becomes an exact
// backup that says where it is from, the spare copies and what is no save image are left out, and the transfer is
// over afterwards.
func TestSavesPull(t *testing.T) {
	a, dir, src, said := pullSetup(t, true)
	list := a.SavesPullOpen("127.0.0.1")
	if list.Error != "" || len(list.Games) != 1 || list.Games[0].TitleID != "PPSA08329" || list.Games[0].ID != 5 || list.Games[0].Size != 100 {
		t.Fatalf("%+v", list)
	}
	if !strings.Contains(list.Games[0].Name, "God of War") {
		t.Errorf("the game's name: %q", list.Games[0].Name)
	}
	var kinds []string
	for _, p := range *said {
		kinds = append(kinds, p.Name)
	}
	if strings.Join(kinds, ",") != "power,approved" {
		t.Errorf("what was said while asking: %v", kinds)
	}
	// while it is open no other job of Saves starts, and one that asks again is told so
	if again := a.SavesPullOpen("127.0.0.1"); again.Error != "busy" {
		t.Errorf("a second transfer: %+v", again)
	}
	r := a.SavesPullFetch([]uint32{5})
	if r.Error != "" || len(r.Names) != 2 {
		t.Fatalf("%+v", r)
	}
	for i, want := range []string{"SAVE0", "SAVE1"} {
		name := r.Names[i]
		if !strings.HasPrefix(name, "PPSA08329_"+want+"_1a2b3c4d_") || !strings.HasSuffix(name, "_x.mpsave") || !savesValidName(name) {
			t.Fatalf("the backup's name: %s", name)
		}
		p := filepath.Join(dir, name)
		if got := fileOf(t, p, "image/sdimg_"+want); !bytes.Equal(got, src.images["sdimg_"+want]) {
			t.Errorf("%s does not hold the image as it came", name)
		}
		var m map[string]any
		if err := json.Unmarshal(fileOf(t, p, "manifest.json"), &m); err != nil {
			t.Fatal(err)
		}
		if m["kind"] != "encrypted" || m["title_id"] != "PPSA08329" || m["dir_name"] != want || m["uid"] != "1a2b3c4d" || m["account_id"] != "0123456789ABCDEF" ||
			m["fw"] != "14.23" || m["source"] != "data-transfer" || len(m["console"].(string)) != 32 || strings.Contains(strings.ToUpper(fmt.Sprint(m)), "A1B2C3D4E5F6") {
			t.Errorf("the manifest of %s: %v", name, m)
		}
		// it can go back to the other console as it is: Send to another console takes it
		title, d, _, size, err := exactImage(p)
		if err != nil || title != "PPSA08329" || d != want || size != uint64(len(src.images["sdimg_"+want])) {
			t.Errorf("as a backup to send: %s %s %d %v", title, d, size, err)
		}
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".pull-*"))
	parts, _ := filepath.Glob(filepath.Join(dir, "*.part"))
	if len(left)+len(parts) != 0 {
		t.Errorf("left behind: %v %v", left, parts)
	}
	if r := a.SavesPullFetch([]uint32{5}); r.Error != "no_transfer" {
		t.Errorf("a fetch with no transfer open: %+v", r)
	}
	// the transfer is over: another may be opened, and closed with nothing brought
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "" {
		t.Fatalf("a transfer after the first: %+v", list)
	}
	a.SavesPullClose()
	if _, done, ok := a.savesBegin(); !ok {
		t.Error("the transfer closed left Saves busy")
	} else {
		done()
	}
	log, _ := os.ReadFile(filepath.Join(dir, "transfer.log"))
	if !strings.Contains(string(log), "0x94 sent") {
		t.Errorf("the console was not told the transfer is over:\n%s", log)
	}
}

// What stops a transfer before it starts or while it waits.
func TestSavesPullRefused(t *testing.T) {
	a, _, _, _ := pullSetup(t, false)
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "no_account" {
		t.Errorf("with no backup to take the account from: %+v", list)
	}
	a, _, _, _ = pullSetup(t, true)
	if list := a.SavesPullOpen("not an address"); list.Error != "bad_request" {
		t.Errorf("%+v", list)
	}
	a.savesPullConsole = func(ip net.IP) dt.Console { return dt.Console{IP: ip} }
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "not_found" {
		t.Errorf("a console that says nothing of itself: %+v", list)
	}
	a, _, _, _ = pullSetup(t, true)
	a.savesTarget = func() (string, string) { return "", "" }
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "no_console" {
		t.Errorf("%+v", list)
	}
	// stopped while the console waits for its button (the stand-in takes a second to "press" it)
	a, _, _, _ = pullSetup(t, true)
	time.AfterFunc(300*time.Millisecond, a.SavesStop)
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "stopped" {
		t.Errorf("stopped while it waits: %+v", list)
	}
	if _, done, ok := a.savesBegin(); !ok {
		t.Error("a transfer stopped left Saves busy")
	} else {
		done()
	}
	// nobody chose what to bring: the transfer is ended by itself, and the other console told
	a, dir, _, _ := pullSetup(t, true)
	a.savesPullIdle = 200 * time.Millisecond
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "" {
		t.Fatalf("%+v", list)
	}
	time.Sleep(time.Second)
	if r := a.SavesPullFetch([]uint32{5}); r.Error != "no_transfer" {
		t.Errorf("a fetch after the transfer was left too long: %+v", r)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "transfer.log")); !strings.Contains(string(log), "0x94 sent") {
		t.Errorf("left too long, the console was not told:\n%s", log)
	}
	// a game that is not in the list
	a, _, _, _ = pullSetup(t, true)
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "" {
		t.Fatalf("%+v", list)
	}
	if r := a.SavesPullFetch([]uint32{99}); r.Error != "bad_request" {
		t.Errorf("%+v", r)
	}
}

// A PS4 game's save comes with its key: the backup keeps both, as the console that opens it needs them.
func TestSavesPullPS4Key(t *testing.T) {
	freePort := func() int {
		l, _ := net.Listen("tcp4", "127.0.0.1:0")
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	keys := make([]byte, 40)
	folder := "/user/home/1a2b3c4d/savedata_prospero/CUSA34384/"
	files := map[string][]byte{"sdimg_SAVE": bytes.Repeat([]byte("ps4 "), 4000), "SAVE.bin": bytes.Repeat([]byte{0xEE}, 96), "sdimg_sce_bu_SAVE": {1}, "sce_bu_SAVE.bin": {2}}
	src := ps4Source{folder: folder, files: files}
	cmdPort, dataPort := freePort(), freePort()
	srv, err := dt.NewServer(dt.Config{HostID: "020000000001", HostName: "MaxPack", SystemVersion: "13600007", CommandPort: cmdPort, DataPort: dataPort,
		DiscoveryPort: freePort(), AdvertiseIP: net.IPv4(127, 0, 0, 1)}, dt.StaticDeriver{Out: keys}, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.Run(ctx)
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", dataPort)); err == nil {
			c.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	dir := t.TempDir()
	editFixture(t, dir, editName, "decrypted", map[string][]byte{"files/memory.dat": {1}}, []string{"files/memory.dat"})
	a := &App{}
	a.savesFolder = func() string { return dir }
	a.savesTarget = func() (string, string) { return "127.0.0.1:1", "123456" }
	a.savesPullDeriver = dt.StaticDeriver{Out: keys}
	a.savesPullConsole = func(ip net.IP) dt.Console {
		return dt.Console{IP: ip, HostID: "A1B2C3D4E5F6", SystemVersion: "14230000", RequestPort: 1004}
	}
	a.savesPullDial = func(ctx context.Context, port int) (net.Conn, error) {
		to := dataPort
		if port == 1004 {
			to = cmdPort
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", fmt.Sprintf("127.0.0.1:%d", to))
	}
	if list := a.SavesPullOpen("127.0.0.1"); list.Error != "" || len(list.Games) != 1 {
		t.Fatalf("%+v", list)
	}
	r := a.SavesPullFetch([]uint32{3})
	if r.Error != "" || len(r.Names) != 1 || !strings.HasPrefix(r.Names[0], "CUSA34384_SAVE_1a2b3c4d_") {
		t.Fatalf("%+v", r)
	}
	p := filepath.Join(dir, r.Names[0])
	if !bytes.Equal(fileOf(t, p, "image/sdimg_SAVE"), files["sdimg_SAVE"]) || !bytes.Equal(fileOf(t, p, "image/SAVE.bin"), files["SAVE.bin"]) {
		t.Fatal("the backup does not hold the image and its key as they came")
	}
	var m struct {
		Files []struct {
			Path string
			Size int64
		}
	}
	json.Unmarshal(fileOf(t, p, "manifest.json"), &m)
	if len(m.Files) != 2 || m.Files[1].Path != "image/SAVE.bin" || m.Files[1].Size != 96 {
		t.Errorf("the manifest's files: %+v", m.Files)
	}
}

type ps4Source struct {
	folder string
	files  map[string][]byte
}

func (s ps4Source) Metadata() ([]byte, error) {
	return dt.BuildMetadata(0x1a2b3c4d, 0x0123456789ABCDEF, []dt.Entry{{ID: 3, TitleID: "CUSA34384", Dir: "SAVE", Files: []dt.File{{Path: "sdimg_SAVE", Size: 16000}}}})
}

func (s ps4Source) Items() ([]dt.SaveItem, error) {
	var items []dt.SaveItem
	// the key before its image, as a console may list them
	for _, name := range []string{"SAVE.bin", "sce_bu_SAVE.bin", "sdimg_SAVE", "sdimg_sce_bu_SAVE"} {
		data := s.files[name]
		h, err := dt.Gfp5Header(3, uint64(len(data)), s.folder+name)
		if err != nil {
			return nil, err
		}
		items = append(items, dt.SaveItem{Header: h, Size: uint64(len(data)), Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }})
	}
	return items, nil
}

func (ps4Source) FinalFileID() uint32   { return 3 }
func (ps4Source) LoginID(uint32) string { return "" }
