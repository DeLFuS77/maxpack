// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/titles"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The Saves section: the saves of MaxPack for the console (GET /api/saves and the routes beside it), behind the
// pairing code of Settings, as Send to console. Backups are made and restored by the console; the window lists them,
// downloads them to the saves folder of this PC and uploads one from it. It never deletes anything.

// SavesView is the console's /api/saves as it came (Data), or why there is none (Error).
type SavesView struct {
	Error   string          `json:"error"`   // "", "no_console", "unreachable", "bad_code", "locked", "receive_off", "old_console" or "console"
	Code    string          `json:"code"`    // with "console": the console's code
	Message string          `json:"message"` // the console's words or the error, in English
	Data    json.RawMessage `json:"data"`
	Folder  string          `json:"folder"` // the saves folder of this PC
	Files   []SavesFile     `json:"files"`  // the backups in it
}

// SavesFile is a backup in the saves folder of this PC.
type SavesFile struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	// Names: for a zip of a game's backups, the backups it holds (so the list can tell which copy it is)
	Names []string `json:"names,omitempty"`
}

// SavesResult is the end of an action: Error "" when it went, else as SavesView's (and "bad_name", "exists", "io",
// "cancelled"); Path is the file downloaded (or the one there already, with "exists").
type SavesResult struct {
	Error   string   `json:"error"`
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Path    string   `json:"path"`
	Names   []string `json:"names"` // SavesUnzip: the backups of the zip, now in the saves folder
}

// SavesProgress is the "saves:progress" event of a download or an upload.
type SavesProgress struct {
	Kind  string `json:"kind"` // "download" or "upload"
	Name  string `json:"name"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
}

const (
	savesAskTimeout   = 15 * time.Second
	savesDefaultPiece = 64 << 20
)

// A backup's name as the console makes and takes it (maxpack_logic::saves::is_backup_name).
var savesNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,193}\.mpsave$`)

func savesValidName(name string) bool {
	return len(name) >= 8 && savesNamePattern.MatchString(name) && !strings.HasPrefix(name, ".") && !strings.Contains(name, "..")
}

var savesAskClient = consoleHTTPClient(savesAskTimeout)

// savesTransferClient has no overall time limit (a backup may be large); the context cancels it.
var savesTransferClient = func() *http.Client {
	c := consoleHTTPClient(0)
	t := c.Transport.(*http.Transport)
	t.ExpectContinueTimeout = 10 * time.Second
	t.ResponseHeaderTimeout = 2 * time.Minute
	return c
}()

// target: the console's address and code (Settings, unless a test stands in).
func (a *App) savesConsole() (string, string) {
	if a.savesTarget != nil {
		return a.savesTarget()
	}
	s := a.GetSettings()
	return s.ConsoleIP, s.ConsoleCode
}

// SavesFolder is where backups go on this PC: Settings' SavesFolder, or Documents\MaxPack\Saves.
func (a *App) SavesFolder() string {
	if a.savesFolder != nil {
		return a.savesFolder()
	}
	if f := strings.TrimSpace(a.GetSettings().SavesFolder); f != "" {
		return f
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Documents", "MaxPack", "Saves")
}

// savesFail turns a request's failure into its error: the console's answer when there is one.
func savesFail(status int, body []byte, err error) (string, string, string) {
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return "cancelled", "", ""
		}
		return "unreachable", "", err.Error()
	}
	var v struct {
		Error  string `json:"error"`
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	json.Unmarshal(body, &v)
	switch {
	case status == 401 || v.Error == "bad_code":
		return "bad_code", "", v.Detail
	case status == 429 || v.Error == "locked":
		return "locked", "", v.Detail
	case status == 403 || v.Error == "off":
		return "receive_off", "", v.Detail
	}
	code := v.Code
	if code == "" {
		code = v.Error
	}
	if code == "" {
		code = strconv.Itoa(status)
	}
	return "console", code, v.Detail
}

// savesAsk makes one short request of the console: its body when it answers 200.
func (a *App) savesAsk(method, path string, body any) ([]byte, SavesResult) {
	return a.savesAskWith(context.Background(), savesAskClient, method, path, body)
}

// savesAskWith is savesAsk with a context and a client of its own (a finish that takes long).
func (a *App) savesAskWith(ctx context.Context, client *http.Client, method, path string, body any) ([]byte, SavesResult) {
	addr, code := a.savesConsole()
	if addr == "" || code == "" {
		return nil, SavesResult{Error: "no_console"}
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, consoleURL(addr, path), rd)
	if err != nil {
		return nil, SavesResult{Error: "unreachable", Message: err.Error()}
	}
	req.Header.Set("X-MaxPack-Code", code)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		e, c, m := savesFail(0, nil, err)
		return nil, SavesResult{Error: e, Code: c, Message: m}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, consoleMaxBody))
	if err != nil {
		return nil, SavesResult{Error: "unreachable", Message: err.Error()}
	}
	if resp.StatusCode != 200 {
		e, c, m := savesFail(resp.StatusCode, data, nil)
		return nil, SavesResult{Error: e, Code: c, Message: m}
	}
	// a 200 that says ok:false (the console's actions answer so only on refusal, but be sure)
	var ok struct {
		OK     *bool  `json:"ok"`
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(data, &ok) == nil && ok.OK != nil && !*ok.OK {
		return nil, SavesResult{Error: "console", Code: ok.Code, Message: ok.Detail}
	}
	return data, SavesResult{}
}

// SavesList is the console's saves and backups, and the backups in the saves folder of this PC.
func (a *App) SavesList() SavesView {
	v := SavesView{Folder: a.SavesFolder()}
	v.Files = savesFiles(v.Folder)
	data, r := a.savesAsk("GET", "/api/saves", nil)
	// a MaxPack for the console from before saves answers 404 (in plain text)
	if r.Error == "console" && (r.Code == "not_found" || r.Code == "404") {
		r.Error = "old_console"
	}
	v.Error, v.Code, v.Message, v.Data = r.Error, r.Code, r.Message, data
	return v
}

var (
	savesUserID  = regexp.MustCompile(`^[0-9a-f]{8}$`)
	savesDirName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,31}$`)
)

// SavesIcon is the icon the console keeps of a save, as a PNG data URL: what the lists show for a game that is no
// longer installed (an installed one has its own, ConsoleIcon). "" when there is none, when the console is one from
// before this, or when what came is no PNG.
func (a *App) SavesIcon(uid, titleID, dir string) string {
	// a save's name as the console takes it: a dot may be inside, never first nor two together
	if !savesUserID.MatchString(uid) || !savesTitleID.MatchString(titleID) || !savesDirName.MatchString(dir) || strings.Contains(dir, "..") {
		return ""
	}
	q := url.Values{"uid": {uid}, "title_id": {titleID}, "dir": {dir}}
	data, r := a.savesAsk("GET", "/api/saves/icon?"+q.Encode(), nil)
	if r.Error != "" || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

// SavesTitles is what the table of PlayStation titles that comes with MaxPack (gui/titles) says of these title ids:
// the name, the region and the concept of each one it has. It names the games the console no longer has installed.
func (a *App) SavesTitles(ids []string) map[string]titles.Title {
	out := map[string]titles.Title{}
	for _, id := range ids {
		if t, ok := titles.Lookup(id); ok {
			out[id] = t
		}
	}
	return out
}

// savesFiles lists the backups in folder, and the zips of a game's backups (saveszip.go), newest first.
func savesFiles(folder string) []SavesFile {
	files := []SavesFile{}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return files
	}
	for _, e := range entries {
		if e.IsDir() || (!savesValidName(e.Name()) && !savesZipName.MatchString(e.Name())) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		file := SavesFile{Name: e.Name(), Path: filepath.Join(folder, e.Name()), Size: info.Size(), Mtime: info.ModTime().Unix()}
		if savesZipName.MatchString(file.Name) {
			file.Names = savesZipNames(file.Path)
		}
		files = append(files, file)
	}
	for i := 1; i < len(files); i++ {
		for j := i; j > 0 && files[j].Mtime > files[j-1].Mtime; j-- {
			files[j], files[j-1] = files[j-1], files[j]
		}
	}
	return files
}

// SavesBackup asks the console for a backup of a save: kind "encrypted" (Backup) or "decrypted" (Copy for another
// user), on its drive.
func (a *App) SavesBackup(uid, titleID, dir, kind, drive string) SavesResult {
	_, r := a.savesAsk("POST", "/api/saves/backup", map[string]string{"uid": uid, "title_id": titleID, "dir": dir, "kind": kind, "drive": drive})
	return r
}

// SavesCancel stops the console's backup or restore at work.
func (a *App) SavesCancel() SavesResult {
	_, r := a.savesAsk("POST", "/api/saves/cancel", nil)
	return r
}

// SavesRestore puts a backup on the console into the save uid/titleID/dir (the console checks which may go where
// and makes its automatic backup first). otherGame says the target is a save of another game on purpose (the same
// game of another region, with another title id): without it the console refuses another game's save.
func (a *App) SavesRestore(drive, name, uid, titleID, dir string, otherGame bool) SavesResult {
	body := map[string]any{"drive": drive, "name": name, "uid": uid, "title_id": titleID, "dir": dir}
	if otherGame {
		body["other_game"] = true
	}
	_, r := a.savesAsk("POST", "/api/saves/restore", body)
	return r
}

// savesTitleID is a game's id as the console writes it: four capitals and five digits (PPSA a PS5 game, CUSA a PS4 one).
var savesTitleID = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}$`)

// SavesConvert asks the console for a backup of a PS5 save made under another title id: the same game of another
// region, for a console that has that one ("To another console" then sends it). What cannot be is refused here,
// before the console is asked; a console from before this answers that it has no such route.
func (a *App) SavesConvert(uid, titleID, dir, newTitleID, drive string) SavesResult {
	newTitleID = strings.ToUpper(strings.TrimSpace(newTitleID))
	switch {
	case !savesTitleID.MatchString(newTitleID) || !savesTitleID.MatchString(titleID):
		return SavesResult{Error: "bad_title"}
	case newTitleID == titleID:
		return SavesResult{Error: "same_game"}
	case strings.HasPrefix(newTitleID, "CUSA") != strings.HasPrefix(titleID, "CUSA"):
		return SavesResult{Error: "other_platform"}
	case strings.HasPrefix(titleID, "CUSA"):
		return SavesResult{Error: "ps4_convert"}
	case !strings.HasPrefix(titleID, "PPSA") || !strings.HasPrefix(newTitleID, "PPSA"):
		// a PS5 game is PPSA: no other four letters are a game whose save this could become
		return SavesResult{Error: "other_platform"}
	}
	_, r := a.savesAsk("POST", "/api/saves/convert", map[string]string{"uid": uid, "title_id": titleID, "dir": dir, "new_title_id": newTitleID, "drive": drive})
	if r.Error == "console" && r.Code == "not_found" {
		return SavesResult{Error: "old_console"}
	}
	return r
}

// savesBegin starts a download or an upload: one at a time, which SavesStop cancels.
func (a *App) savesBegin() (context.Context, func(), bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.savesStop != nil {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.savesStop = cancel
	return ctx, func() {
		a.mutex.Lock()
		a.savesStop = nil
		a.mutex.Unlock()
		cancel()
	}, true
}

// SavesStop cancels the download or upload at work.
func (a *App) SavesStop() {
	a.mutex.Lock()
	stop := a.savesStop
	a.mutex.Unlock()
	if stop != nil {
		stop()
	}
}

func (a *App) savesProgress(p SavesProgress) {
	if a.emit != nil {
		a.emit("saves:progress", p)
		return
	}
	a.send("saves:progress", p)
}

// SavesDownload copies a backup of the console to the saves folder of this PC, under its name: never over a file
// there (Error "exists", with its Path). It goes to "<name>.part" first.
// size is the one the console's list gave (0: not known); a console that sends another one is refused.
func (a *App) SavesDownload(drive, name string, size int64) SavesResult {
	if !savesValidName(name) || filepath.Base(name) != name {
		return SavesResult{Error: "bad_name"}
	}
	ctx, done, ok := a.savesBegin()
	if !ok {
		return SavesResult{Error: "busy"}
	}
	defer done()
	return a.savesFetch(ctx, a.SavesFolder(), drive, name, size)
}

// savesFetch is SavesDownload's work, into folder: the console's backup name of drive, to folder/name.
func (a *App) savesFetch(ctx context.Context, folder, drive, name string, size int64) SavesResult {
	to := filepath.Join(folder, name)
	if _, err := os.Lstat(to); err == nil {
		return SavesResult{Error: "exists", Path: to}
	}
	addr, code := a.savesConsole()
	if addr == "" || code == "" {
		return SavesResult{Error: "no_console"}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	q := url.Values{"drive": {drive}, "name": {name}}
	req, err := http.NewRequestWithContext(ctx, "GET", consoleURL(addr, "/api/saves/file?"+q.Encode()), nil)
	if err != nil {
		return SavesResult{Error: "unreachable", Message: err.Error()}
	}
	req.Header.Set("X-MaxPack-Code", code)
	resp, err := savesTransferClient.Do(req)
	if err != nil {
		e, c, m := savesFail(0, nil, err)
		return SavesResult{Error: e, Code: c, Message: m}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		e, c, m := savesFail(resp.StatusCode, body, nil)
		return SavesResult{Error: e, Code: c, Message: m}
	}
	part := to + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	total := resp.ContentLength
	var n int64
	if size > 0 && total != size {
		err = fmt.Errorf("the console sends %d bytes, not the %d it listed", total, size)
	} else {
		if size <= 0 {
			size = total
		}
		n, err = io.Copy(f, &savesCounter{r: io.LimitReader(resp.Body, size+1), every: 1 << 20, tell: func(done int64) {
			a.savesProgress(SavesProgress{Kind: "download", Name: name, Done: done, Total: total})
		}})
		if err == nil && n != size {
			err = fmt.Errorf("the console sent %d of %d bytes", n, size)
		}
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return SavesResult{Error: "cancelled"}
		}
		return SavesResult{Error: "io", Message: err.Error()}
	}
	// a link never replaces a file that came meanwhile (a rename on Windows would); where a link cannot be made, a
	// rename once the name is still free
	if err := os.Link(part, to); err != nil {
		if _, serr := os.Lstat(to); serr == nil {
			os.Remove(part)
			return SavesResult{Error: "exists", Path: to}
		}
		if err := os.Rename(part, to); err != nil {
			os.Remove(part)
			return SavesResult{Error: "io", Message: err.Error()}
		}
	} else {
		os.Remove(part)
	}
	a.savesProgress(SavesProgress{Kind: "download", Name: name, Done: n, Total: n})
	return SavesResult{Path: to}
}

// SavesUpload sends a backup of this PC to the console's saves, in pieces, and asks the console to check it whole.
// Its file name must be a backup's (as MaxPack names them): the console lists it under that name.
func (a *App) SavesUpload(path string) SavesResult {
	name := filepath.Base(path)
	if !savesValidName(name) {
		return SavesResult{Error: "bad_name"}
	}
	addr, code := a.savesConsole()
	if addr == "" || code == "" {
		return SavesResult{Error: "no_console"}
	}
	f, err := os.Open(path)
	if err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	size := info.Size()
	ctx, done, ok := a.savesBegin()
	if !ok {
		return SavesResult{Error: "busy"}
	}
	defer done()
	piece := a.savesPiece
	if piece <= 0 {
		piece = savesDefaultPiece
	}
	for off := int64(0); off < size || off == 0; {
		n := min(piece, size-off)
		q := url.Values{"name": {name}, "offset": {strconv.FormatInt(off, 10)}}
		body := &savesCounter{r: io.NewSectionReader(f, off, n), every: 1 << 20, tell: func(d int64) {
			a.savesProgress(SavesProgress{Kind: "upload", Name: name, Done: off + d, Total: size})
		}}
		req, err := http.NewRequestWithContext(ctx, "PUT", consoleURL(addr, "/api/saves/upload?"+q.Encode()), body)
		if err != nil {
			return SavesResult{Error: "unreachable", Message: err.Error()}
		}
		req.ContentLength = n
		req.Header.Set("X-MaxPack-Code", code)
		req.Header.Set("Expect", "100-continue")
		resp, err := savesTransferClient.Do(req)
		if err != nil {
			e, c, m := savesFail(0, nil, err)
			if ctx.Err() != nil {
				e = "cancelled"
			}
			return SavesResult{Error: e, Code: c, Message: m}
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			e, c, m := savesFail(resp.StatusCode, data, nil)
			return SavesResult{Error: e, Code: c, Message: m}
		}
		off += n
		if size == 0 {
			break
		}
	}
	// the console reads the whole backup back before it answers: some time per MiB
	finishCtx, stop := context.WithTimeout(ctx, savesAskTimeout+time.Duration(size>>20)*200*time.Millisecond)
	defer stop()
	_, r := a.savesAskWith(finishCtx, savesTransferClient, "POST", "/api/saves/upload/finish", map[string]any{"name": name, "size": size})
	if r.Error == "unreachable" || (r.Error == "cancelled" && ctx.Err() == nil) {
		// no answer in time: the console may have taken it all the same
		if v := a.SavesList(); v.Error == "" && strings.Contains(string(v.Data), `"`+name+`"`) {
			r = SavesResult{}
		}
	}
	if r.Error == "" {
		a.savesProgress(SavesProgress{Kind: "upload", Name: name, Done: size, Total: size})
	}
	return r
}

// SavesOpenFolder opens the saves folder of this PC in the file manager (made first when it is not there).
func (a *App) SavesOpenFolder() error {
	folder := a.SavesFolder()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return system.OpenFile(folder)
}

// savesCounter tells how much went through it, every `every` bytes.
type savesCounter struct {
	r      io.Reader
	every  int64
	tell   func(done int64)
	done   int64
	toldAt int64
}

func (c *savesCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.done-c.toldAt >= c.every {
		c.toldAt = c.done
		c.tell(c.done)
	}
	return n, err
}

// SavesChoose asks for a backup (.mpsave) to upload, starting in the saves folder; "" when none was chosen.
func (a *App) SavesChoose() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		DefaultDirectory: system.Existing(a.SavesFolder()),
		Filters:          []wailsruntime.FileFilter{{DisplayName: "*.mpsave", Pattern: "*.mpsave"}},
	})
}

// SavesChooseFolder asks for another saves folder and keeps it in Settings; "" when none was chosen.
func (a *App) SavesChooseFolder() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	folder, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{DefaultDirectory: system.Existing(a.SavesFolder())})
	if err != nil || folder == "" {
		return "", err
	}
	s := a.GetSettings()
	s.SavesFolder = folder
	return folder, a.SetSettings(s)
}
