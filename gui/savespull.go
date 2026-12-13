// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/dt"
	"github.com/DeLFuS77/maxpack/gui/titles"
)

// "Traer de otra consola": the PC poses as the console that receives and brings the saves of a retail PS5 to this
// PC over its Data Transfer feature (internal/dt, client.go). The other console stays at its home screen; its owner
// confirms with a short press of its power button; nothing is written to it. The jailbroken console (Settings'
// console) only derives the session keys. Each save image that comes is kept as an exact backup (.mpsave, "x"): the
// image as the other console sealed it. Such a backup goes back to that console as it is (Send to another console);
// the console MaxPack runs on does not restore another console's exact backup.

// SavesPullConsole is a PS5 found on the network.
type SavesPullConsole struct {
	IP       string `json:"ip"`
	Name     string `json:"name"`
	Firmware string `json:"firmware"`
}

// SavesPullFound is what looking for consoles gives.
type SavesPullFound struct {
	Error    string             `json:"error"`
	Message  string             `json:"message"`
	Consoles []SavesPullConsole `json:"consoles"`
}

// SavesPullGame is the saves of one game of one user of the other console, which it gives as one.
type SavesPullGame struct {
	ID      uint32 `json:"id"`
	TitleID string `json:"title_id"`
	Name    string `json:"name"` // "" when the table of titles does not have the game
	User    string `json:"user"`
	Size    int64  `json:"size"`
}

// SavesPullList is what opening a transfer gives: the games whose saves can be brought.
type SavesPullList struct {
	Error   string          `json:"error"`
	Message string          `json:"message"`
	Games   []SavesPullGame `json:"games"`
}

// a transfer open: the list was read and the console waits for what to send
type savesPullSession struct {
	puller  *dt.Puller
	ctx     context.Context
	done    func()
	console dt.Console
	users   []dt.RemoteUser
	saves   []dt.RemoteSave
	account string // 16 hex digits
	log     *os.File
	idle    *time.Timer // ends the transfer when nothing was asked of it for too long
}

// savesPullIdle is how long an open transfer waits for the person to choose what to bring: the other console sits
// in its transfer mode meanwhile, and is told it is over when nobody comes back.
const savesPullIdle = 10 * time.Minute

// the address of the console MaxPack runs on, which is no source
func (a *App) savesPullOwn() net.IP {
	addr, _ := a.savesConsole()
	if h, _, err := net.SplitHostPort(addr); err == nil {
		addr = h
	}
	return net.ParseIP(strings.TrimSpace(addr))
}

// SavesPullFind looks for PS5 consoles on the network for a few seconds. The console of Settings is left out.
func (a *App) SavesPullFind() SavesPullFound {
	own := a.savesPullOwn()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	found, err := dt.Discover(ctx, 3*time.Second, nil, 0, func(ip net.IP) bool { return own != nil && ip.Equal(own) })
	if err != nil && len(found) == 0 {
		return SavesPullFound{Error: "no_network", Message: err.Error(), Consoles: []SavesPullConsole{}}
	}
	out := SavesPullFound{Consoles: []SavesPullConsole{}}
	for _, c := range found {
		out.Consoles = append(out.Consoles, SavesPullConsole{IP: c.IP.String(), Name: c.HostName, Firmware: c.Firmware()})
	}
	return out
}

// savesPullAccount gives the PlayStation account the transfer is asked for, as 16 hex digits: the one of the
// backups in the saves folder (the account of the console MaxPack runs on, which must be the other console's too),
// the one most of them have.
func (a *App) savesPullAccount() string {
	names, _ := filepath.Glob(filepath.Join(a.SavesFolder(), "*.mpsave"))
	count := map[string]int{}
	for i, name := range names {
		if i >= 400 {
			break
		}
		if acc := savesManifestAccount(name); acc != "" {
			count[acc]++
		}
	}
	best := ""
	for acc, n := range count {
		if n > count[best] || (n == count[best] && acc < best) {
			best = acc
		}
	}
	return best
}

// the account id of a backup's manifest, "" when it has none that is one
func savesManifestAccount(mpsavePath string) string {
	z, err := zip.OpenReader(mpsavePath)
	if err != nil {
		return ""
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		raw, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		var m struct {
			AccountID string `json:"account_id"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return ""
		}
		acc := strings.ToUpper(strings.TrimSpace(m.AccountID))
		if b, err := hex.DecodeString(acc); err != nil || len(b) != 8 || acc == "0000000000000000" {
			return ""
		}
		return acc
	}
	return ""
}

// SavesPullOpen asks the console at ip for a transfer and reads what it has. It answers when the owner pressed the
// console's power button and the list came ("saves:progress" events of Kind "pull" say where it is: Name "power"
// when the console waits for the button, "approved" once pressed), or with why not. The transfer stays open until
// SavesPullFetch or SavesPullClose; SavesStop cancels it.
func (a *App) SavesPullOpen(ip string) SavesPullList {
	fail := func(code, message string) SavesPullList {
		return SavesPullList{Error: code, Message: message, Games: []SavesPullGame{}}
	}
	target := net.ParseIP(strings.TrimSpace(ip)).To4()
	if target == nil {
		return fail("bad_request", "not an address")
	}
	addr, code := a.savesConsole()
	if addr == "" || code == "" {
		return fail("no_console", "")
	}
	account := a.savesPullAccount()
	if account == "" {
		return fail("no_account", "")
	}
	prefix, err := accountPrefix(account)
	if err != nil {
		return fail("no_account", err.Error())
	}
	ctx, done, ok := a.savesBegin()
	if !ok {
		return fail("busy", "")
	}
	var console dt.Console
	if a.savesPullConsole != nil {
		console = a.savesPullConsole(target)
	} else {
		console = dt.Launch(ctx, dt.Console{IP: target}, 0)
	}
	if console.HostID == "" || console.SystemVersion == "" {
		stopped := ctx.Err() != nil
		done()
		if stopped {
			return fail("stopped", "")
		}
		return fail("not_found", "")
	}
	var deriver dt.Deriver = dt.HTTPDeriver{BaseURL: consoleURL(addr, ""), Code: code, Client: savesTransferClient}
	if a.savesPullDeriver != nil {
		deriver = a.savesPullDeriver
	}
	logFile, _ := os.OpenFile(filepath.Join(a.SavesFolder(), "transfer.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	events := make(chan dt.Event, 256)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for e := range events {
			if logFile != nil {
				fmt.Fprintf(logFile, "%s %s: %s\n", time.Now().Format("15:04:05.000"), e.Kind, e.Detail)
			}
			if e.Kind == "power" || e.Kind == "approved" {
				a.savesProgress(SavesProgress{Kind: "pull", Name: e.Kind})
			}
		}
	}()
	note := func(text string) {
		if logFile != nil {
			fmt.Fprintf(logFile, "%s note: %s\n", time.Now().Format("15:04:05.000"), text)
		}
	}
	note(fmt.Sprintf("pull from a console on %s, host %s…", console.Firmware(), console.HostID[:4]))
	giveUp := func(puller *dt.Puller, code, message string) SavesPullList {
		if puller != nil {
			puller.Close()
		}
		close(events)
		<-drained
		note(code + " " + message)
		if logFile != nil {
			logFile.Close()
		}
		stopped := ctx.Err() != nil
		done()
		if stopped {
			return fail("stopped", "")
		}
		return fail(code, message)
	}
	puller, err := dt.Pull(ctx, dt.PullConfig{Console: console, AccountPrefix: prefix, Deriver: deriver, Events: events, Dial: a.savesPullDial})
	if err != nil {
		var refused *dt.PowerError
		switch {
		case errors.As(err, &refused) && refused.Result == 0x11:
			return giveUp(nil, "other_account", "")
		case errors.As(err, &refused) && refused.Result == 0x6:
			return giveUp(nil, "firmware", console.Firmware())
		case errors.As(err, &refused):
			return giveUp(nil, "refused", fmt.Sprintf("%#x", refused.Result))
		case errors.Is(err, dt.ErrNotPressed):
			return giveUp(nil, "not_pressed", "")
		}
		return giveUp(nil, "transfer", err.Error())
	}
	db, err := puller.Metadata(ctx)
	if err != nil {
		return giveUp(puller, "transfer", err.Error())
	}
	users, saves, err := dt.ReadMetadata(db)
	if err != nil {
		return giveUp(puller, "transfer", err.Error())
	}
	note(fmt.Sprintf("metadata: %d bytes, %d users, %d saves", len(db), len(users), len(saves)))
	names := map[uint32]string{}
	for _, u := range users {
		names[u.ID] = u.Name
	}
	out := SavesPullList{Games: []SavesPullGame{}}
	for _, s := range saves {
		g := SavesPullGame{ID: s.ID, TitleID: s.TitleID, User: names[s.UserID], Size: int64(s.Size)}
		if t, ok := titles.Lookup(s.TitleID); ok {
			g.Name = t.Name
		}
		out.Games = append(out.Games, g)
	}
	sort.SliceStable(out.Games, func(i, j int) bool {
		x, y := out.Games[i], out.Games[j]
		if (x.Name == "") != (y.Name == "") {
			return x.Name != ""
		}
		if x.Name != y.Name {
			return strings.ToLower(x.Name) < strings.ToLower(y.Name)
		}
		return x.TitleID < y.TitleID
	})
	session := &savesPullSession{puller: puller, ctx: ctx, done: func() { close(events); <-drained; done() }, console: console, users: users, saves: saves, account: account, log: logFile}
	idle := savesPullIdle
	if a.savesPullIdle != 0 {
		idle = a.savesPullIdle
	}
	a.mutex.Lock()
	a.savesPull = session
	session.idle = time.AfterFunc(idle, func() {
		a.mutex.Lock()
		mine := a.savesPull == session
		if mine {
			a.savesPull = nil
		}
		a.mutex.Unlock()
		if mine {
			note("nothing asked for too long: the transfer is ended")
			session.end()
		}
	})
	a.mutex.Unlock()
	return out
}

// savesPullTake takes the open transfer, nil when there is none.
func (a *App) savesPullTake() *savesPullSession {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	s := a.savesPull
	a.savesPull = nil
	if s != nil && s.idle != nil {
		s.idle.Stop()
	}
	return s
}

// end tells the other console the transfer is over, so that it goes back to normal.
func (s *savesPullSession) end() {
	s.puller.Close()
	s.done()
	if s.log != nil {
		s.log.Close()
	}
}

// SavesPullClose ends the open transfer with nothing brought (the person went back, or MaxPack closes).
func (a *App) SavesPullClose() {
	if s := a.savesPullTake(); s != nil {
		s.end()
	}
}

// SavesPullFetch brings the saves of the games chosen (their ids in the list) and ends the transfer. Each save image
// becomes an exact backup in the saves folder; Names has them. "saves:progress" events of Kind "pull" tell the game
// at work (Name its title id) and its bytes.
func (a *App) SavesPullFetch(ids []uint32) SavesResult {
	s := a.savesPullTake()
	if s == nil {
		return SavesResult{Error: "no_transfer"}
	}
	defer s.end()
	note := func(text string) {
		if s.log != nil {
			fmt.Fprintf(s.log, "%s note: %s\n", time.Now().Format("15:04:05.000"), text)
		}
	}
	byID := map[uint32]dt.RemoteSave{}
	for _, save := range s.saves {
		byID[save.ID] = save
	}
	folder := a.SavesFolder()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	work, err := os.MkdirTemp(folder, ".pull-")
	if err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	defer os.RemoveAll(work)
	var names []string
	for _, id := range ids {
		save, ok := byID[id]
		if !ok {
			return SavesResult{Error: "bad_request", Message: "that game is not in the list", Names: names}
		}
		type image struct {
			dir, file, sum string
			size           int64
		}
		var images []image
		// a PS4 save's sealed key, "<dir>.bin" beside its image: it goes into the backup with the image
		keys := map[string]image{}
		n := 0
		err := s.puller.Fetch(s.ctx, id, func(p string, size uint64) (io.WriteCloser, error) {
			// the save images of the game's folder; the console's spare copy of each is the same image again
			base := path.Base(p)
			dir := strings.TrimPrefix(base, "sdimg_")
			isKey := strings.HasPrefix(save.TitleID, "CUSA") && strings.HasSuffix(base, ".bin") && size <= 4096
			if isKey {
				dir = strings.TrimSuffix(base, ".bin")
			}
			if path.Dir(p)+"/" != save.Path || (dir == base && !isKey) || strings.HasPrefix(dir, "sce_bu_") || !savesDirPattern.MatchString(dir) {
				note("left out: " + base)
				return nil, nil
			}
			n++
			f, err := os.Create(filepath.Join(work, fmt.Sprintf("%d-%d", id, n)))
			if err != nil {
				return nil, err
			}
			img := &pullImage{f: f, sum: sha256.New(), want: int64(size)}
			img.done = func() {
				got := image{dir, f.Name(), hex.EncodeToString(img.sum.Sum(nil)), img.got}
				if isKey {
					keys[dir] = got
				} else {
					images = append(images, got)
				}
			}
			return img, nil
		}, func(got uint64) {
			a.savesProgress(SavesProgress{Kind: "pull", Name: save.TitleID, Done: int64(got), Total: int64(save.Size)})
		})
		if err != nil {
			note("fetch " + save.TitleID + ": " + err.Error())
			if s.ctx.Err() != nil {
				return SavesResult{Error: "stopped", Names: names}
			}
			return SavesResult{Error: "transfer", Message: err.Error(), Names: names}
		}
		note(fmt.Sprintf("fetched %s: %d images", save.TitleID, len(images)))
		for _, img := range images {
			var key *pullKey
			if k, ok := keys[img.dir]; ok {
				key = &pullKey{k.file, k.sum, k.size}
			}
			name, err := a.savesPullKeep(s, save, img.dir, img.file, img.sum, img.size, key)
			if err != nil {
				return SavesResult{Error: "io", Message: err.Error(), Names: names}
			}
			names = append(names, name)
		}
	}
	return SavesResult{Names: names}
}

// pullImage writes a save image as it comes, with its SHA-256; a file shorter than its header said is an error.
type pullImage struct {
	f   *os.File
	sum interface {
		io.Writer
		Sum([]byte) []byte
	}
	want int64
	got  int64
	done func()
}

func (p *pullImage) Write(b []byte) (int, error) {
	n, err := p.f.Write(b)
	p.sum.Write(b[:n])
	p.got += int64(n)
	return n, err
}

func (p *pullImage) Close() error {
	if err := p.f.Close(); err != nil {
		return err
	}
	if p.got != p.want {
		return errors.New("a save image came short")
	}
	p.done()
	return nil
}

// pullKey is a PS4 save's key as it came: where it was written, its SHA-256 and its size.
type pullKey struct {
	file, sum string
	size      int64
}

// savesPullKeep writes a save image that came from another console as an exact backup of the saves folder, and gives
// its name. Its manifest says the console it is of (not the other console's own id: a hash of it), so the console
// MaxPack runs on knows the image is not its own.
func (a *App) savesPullKeep(s *savesPullSession, save dt.RemoteSave, dir, image, sum string, size int64, key *pullKey) (string, error) {
	folder := a.SavesFolder()
	uid := fmt.Sprintf("%08x", save.UserID)
	now := time.Now().UTC()
	var to string
	for i := 0; ; i++ {
		to = filepath.Join(folder, fmt.Sprintf("%s_%s_%s_%s_x.mpsave", save.TitleID, dir, uid, now.Add(time.Duration(i)*time.Second).Format("20060102-150405")))
		if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
			break
		}
		if i > 1000 {
			return "", errors.New("no free name for the backup")
		}
	}
	if !savesValidName(filepath.Base(to)) {
		return "", errors.New("the other console names a save MaxPack does not take")
	}
	account := s.account
	var accountNumber uint64
	for _, u := range s.users {
		if u.ID == save.UserID && u.AccountID != 0 {
			account = fmt.Sprintf("%016X", u.AccountID)
		}
	}
	fmt.Sscanf(account, "%X", &accountNumber)
	title := save.TitleID
	if t, ok := titles.Lookup(save.TitleID); ok {
		title = t.Name
	}
	console := sha256.Sum256([]byte("maxpack-pull:" + s.console.HostID))
	files := []any{map[string]any{"path": "image/sdimg_" + dir, "size": size, "mode": 0o666, "uid": 0, "gid": 0, "sha256": sum}}
	type entry struct {
		name string
		from io.Reader
	}
	entries := []entry{{"image/sdimg_" + dir, nil}}
	if key != nil {
		k, err := os.Open(key.file)
		if err != nil {
			return "", err
		}
		defer k.Close()
		files = append(files, map[string]any{"path": "image/" + dir + ".bin", "size": key.size, "mode": 0o600, "uid": 0, "gid": 0, "sha256": key.sum})
		entries = append(entries, entry{"image/" + dir + ".bin", k})
	}
	manifest := map[string]any{
		"format": 1, "kind": "encrypted", "title_id": save.TitleID, "dir_name": dir, "uid": uid, "account_id": account,
		"console": hex.EncodeToString(console[:16]), "source": "data-transfer", "fw": s.console.Firmware(), "created": now.Format(time.RFC3339),
		"maxpack": version, "converted_from": nil, "skipped": []any{},
		"files": files,
		"db_row": map[string]any{"title_id": save.TitleID, "game_title_id": save.TitleID, "dir_name": dir, "user_id": save.UserID, "account_id": json.Number(fmt.Sprint(int64(accountNumber))),
			"main_title": title, "sub_title": "", "detail": "", "blocks": size / 65536, "size_kib": size / 1024, "system_blocks": 0, "is_broken": 0, "fake_broken": 0,
			"mtime": now.Format("2006-01-02T15:04:05.00Z")},
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", err
	}
	in, err := os.Open(image)
	if err != nil {
		return "", err
	}
	defer in.Close()
	part := to + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			out.Close()
			os.Remove(part)
		}
	}()
	w := zip.NewWriter(out)
	entries[0].from = in
	for _, entry := range append(entries, entry{"manifest.json", strings.NewReader(string(raw))}) {
		h := &zip.FileHeader{Name: entry.name, Method: zip.Store, Modified: now}
		h.SetMode(0o644)
		zw, err := w.CreateHeader(h)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(zw, entry.from); err != nil {
			return "", err
		}
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(part, to); err != nil {
		return "", err
	}
	ok = true
	return filepath.Base(to), nil
}
