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
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/dt"
)

// "Pasar a otra consola": the PC poses as the source console and sends a save to a retail PS5 over Data Transfer. The
// save comes from an open ("para otro usuario") backup (.mpsave) — its decrypted files — which the destination console
// re-seals with its own key. The jailbroken console only derives the session keys. This file joins the protocol engine
// (internal/dt) to the app: it turns a .mpsave into a dt.SaveSource.

// transferSource serves one open backup's files to the Data Transfer engine.
type transferSource struct {
	path          string // the .mpsave on disk
	titleID       string
	dir           string
	destUserID    uint64 // the destination console's local user id (8-hex, as an integer)
	destAccountID uint64 // the destination owner's 8-byte account id
	login         string // the destination user's login id, for the 0xB5 registry read
	files         []transferFile
}

// transferFile is one file to send: its zip entry name in the backup ("image/sdimg_…"), its full console path on the
// destination and its size.
type transferFile struct {
	zip   string // the .mpsave that holds it
	entry string
	rel   string
	size  uint64
}

// exactImage reads an exact backup's manifest: its game, its save directory, the size of its image, and the title
// id the save had on its console when the backup was made under another one (a save converted for another region's
// game; "" for a game's own save).
func exactImage(mpsavePath string) (title, dir, from string, size uint64, err error) {
	z, err := zip.OpenReader(mpsavePath)
	if err != nil {
		return "", "", "", 0, err
	}
	defer z.Close()
	var mf *zip.File
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			mf = f
			break
		}
	}
	if mf == nil {
		return "", "", "", 0, errors.New("no manifest.json: not a backup MaxPack made")
	}
	rc, err := mf.Open()
	if err != nil {
		return "", "", "", 0, err
	}
	raw, err := io.ReadAll(io.LimitReader(rc, 1<<20))
	rc.Close()
	if err != nil {
		return "", "", "", 0, err
	}
	var manifest struct {
		Kind    string `json:"kind"`
		TitleID string `json:"title_id"`
		DirName string `json:"dir_name"`
		// the title the save had before a backup converted it to another region's game
		ConvertedFrom string `json:"converted_from"`
		Files         []struct {
			Path string      `json:"path"`
			Size json.Number `json:"size"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", "", "", 0, fmt.Errorf("manifest.json: %w", err)
	}
	if manifest.Kind != "encrypted" {
		return "", "", "", 0, errors.New("only an exact backup (copia de seguridad) can be transferred")
	}
	if manifest.TitleID == "" || manifest.DirName == "" {
		return "", "", "", 0, errors.New("manifest.json names no save")
	}
	for _, f := range manifest.Files {
		if f.Path == "image/sdimg_"+manifest.DirName {
			n, err := f.Size.Int64()
			if err != nil || n <= 0 {
				return "", "", "", 0, fmt.Errorf("manifest file %q has a bad size", f.Path)
			}
			return manifest.TitleID, manifest.DirName, manifest.ConvertedFrom, uint64(n), nil
		}
	}
	return "", "", "", 0, errors.New("the backup has no save image to send")
}

// openTransferSource prepares an exact backup .mpsave for transfer to the given destination user. A game often keeps
// several saves that only work together (a profile, an autosave, a manual save), and the console takes a game's save
// folder as one entry: the other exact backups of the same game and user in the same folder go along, the newest of
// each save directory. A save converted from another game and a save that is the game's own are named alike (the
// title id is the new one) but never go together: only those converted from the same game, or none of them.
func openTransferSource(mpsavePath string, destUserID, destAccountID uint64, login string) (*transferSource, error) {
	title, dir, from, size, err := exactImage(mpsavePath)
	if err != nil {
		return nil, err
	}
	// (the engine sends a PS5 game's save folder: a PS4 game's is another one, with a key beside each image)
	if strings.HasPrefix(title, "CUSA") {
		return nil, errors.New("the save of a PS4 game cannot be sent to another console yet")
	}
	src := &transferSource{path: mpsavePath, titleID: title, dir: dir, destUserID: destUserID, destAccountID: destAccountID, login: login}
	// The destination takes the sealed save image itself, at its full console path, and beside it the console's own
	// spare copy (sdimg_sce_bu_<dir>): the same image is sent for both.
	folder := fmt.Sprintf("/user/home/%08x/%s/%s/", destUserID, dt.SavedataRoot, title)
	add := func(zipPath, d string, n uint64) {
		src.files = append(src.files,
			transferFile{zip: zipPath, entry: "image/sdimg_" + d, rel: folder + "sdimg_" + d, size: n},
			transferFile{zip: zipPath, entry: "image/sdimg_" + d, rel: folder + "sdimg_sce_bu_" + d, size: n})
	}
	add(mpsavePath, dir, size)
	// Siblings: <TITLE>_<dir>_<uid>_<date>_x.mpsave of the same game and user; names sort by date, the newest first.
	base := filepath.Base(mpsavePath)
	parts := strings.Split(strings.TrimSuffix(base, "_x.mpsave"), "_")
	if strings.HasSuffix(base, "_x.mpsave") && len(parts) >= 4 {
		uid := parts[len(parts)-2]
		siblings, _ := filepath.Glob(filepath.Join(filepath.Dir(mpsavePath), title+"_*_"+uid+"_*_x.mpsave"))
		// the newest first; but a copy brought from another console as it was goes after the others of its save: one
		// made from it since (with changes put in) is the one to send, whatever the clock of the console that made it
		sort.Sort(sort.Reverse(sort.StringSlice(siblings)))
		sort.SliceStable(siblings, func(i, j int) bool {
			return savesManifestSource(siblings[i]) != "data-transfer" && savesManifestSource(siblings[j]) == "data-transfer"
		})
		seen := map[string]bool{dir: true}
		for _, sib := range siblings {
			t, d, f, n, err := exactImage(sib)
			if err != nil || t != title || f != from || seen[d] {
				continue
			}
			seen[d] = true
			add(sib, d, n)
		}
	}
	return src, nil
}

const transferEntryID = 1

// Metadata builds the SQLite metadata DB the destination console reads first.
func (s *transferSource) Metadata() ([]byte, error) {
	files := make([]dt.File, len(s.files))
	for i, f := range s.files {
		files[i] = dt.File{Path: f.rel, Size: f.size}
	}
	return dt.BuildMetadata(s.destUserID, s.destAccountID, []dt.Entry{{ID: transferEntryID, TitleID: s.titleID, Dir: s.dir, Files: files}})
}

// Items returns each file as a GFP5 item: its header and a function that opens its bytes from the .mpsave.
func (s *transferSource) Items() ([]dt.SaveItem, error) {
	items := make([]dt.SaveItem, len(s.files))
	for i, f := range s.files {
		header, err := dt.Gfp5Header(transferEntryID, f.size, f.rel)
		if err != nil {
			return nil, err
		}
		zipPath, entry := f.zip, f.entry
		items[i] = dt.SaveItem{
			Header: header,
			Size:   f.size,
			Open:   func() (io.ReadCloser, error) { return openZipEntry(zipPath, entry) },
		}
	}
	return items, nil
}

// FinalFileID is the id the terminating GFP5 header carries.
func (s *transferSource) FinalFileID() uint32 { return transferEntryID }

// LoginID is the destination user's login id, served for the 0xB5 registry read.
func (s *transferSource) LoginID(uint32) string { return s.login }

// openZipEntry opens one entry of a zip for reading; closing the returned reader closes the zip too.
func openZipEntry(zipPath, entry string) (io.ReadCloser, error) {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	for _, f := range z.File {
		if f.Name == entry {
			rc, err := f.Open()
			if err != nil {
				z.Close()
				return nil, err
			}
			return &zipEntryReader{rc: rc, z: z}, nil
		}
	}
	z.Close()
	return nil, fmt.Errorf("entry %q not found", entry)
}

type zipEntryReader struct {
	rc io.ReadCloser
	z  *zip.ReadCloser
}

func (r *zipEntryReader) Read(p []byte) (int, error) { return r.rc.Read(p) }
func (r *zipEntryReader) Close() error {
	err := r.rc.Close()
	if zErr := r.z.Close(); err == nil {
		err = zErr
	}
	return err
}

// SavesTransferSend poses as a source console and sends the open backup `name` (already downloaded to the saves
// folder of this PC) to a retail PS5 over its Data Transfer feature. destAccountHex is the destination owner's 16-hex
// account id and destUserHex its 8-hex local user id. The jailbroken console (Settings' console) derives the session
// keys. It runs until the other console finishes the transfer or SavesStop is called. Progress arrives as
// "saves:progress" events (Kind "transfer").
func (a *App) SavesTransferSend(name, destAccountHex, destUserHex string) SavesResult {
	if !savesValidName(name) || filepath.Base(name) != name {
		return SavesResult{Error: "bad_name"}
	}
	prefix, err := accountPrefix(destAccountHex)
	if err != nil {
		return SavesResult{Error: "bad_account", Message: err.Error()}
	}
	destAccount, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(destAccountHex), "0x"), 16, 64)
	if err != nil {
		return SavesResult{Error: "bad_account", Message: "the account id is not valid"}
	}
	userHex := strings.TrimPrefix(strings.TrimSpace(destUserHex), "0x")
	destUser, err := strconv.ParseUint(userHex, 16, 32)
	if err != nil || len(userHex) != 8 {
		return SavesResult{Error: "bad_user", Message: "the user id must be 8 hex digits"}
	}
	addr, code := a.savesConsole()
	if addr == "" || code == "" {
		return SavesResult{Error: "no_console"}
	}
	src, err := openTransferSource(filepath.Join(a.SavesFolder(), name), destUser, destAccount, "")
	if err != nil {
		return SavesResult{Error: "bad_backup", Message: err.Error()}
	}
	ip, err := localIPToward(addr)
	if err != nil {
		return SavesResult{Error: "no_network", Message: err.Error()}
	}
	cfg := dt.Config{
		HostID: "020000000001", HostName: "MaxPack", SystemVersion: "13600007",
		CommandPort: 1004, DataPort: 1005, DiscoveryPort: 1006, AdvertiseIP: ip, AccountPrefix: prefix,
	}
	deriver := dt.HTTPDeriver{BaseURL: consoleURL(addr, ""), Code: code, Client: savesTransferClient}

	ctx, done, ok := a.savesBegin()
	if !ok {
		return SavesResult{Error: "busy"}
	}
	defer done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	events := make(chan dt.Event, 256)
	logFile, _ := os.OpenFile(filepath.Join(a.SavesFolder(), "transfer.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if logFile != nil {
		defer logFile.Close()
	}
	srv, err := dt.NewServer(cfg, deriver, src, events)
	if err != nil {
		return SavesResult{Error: "io", Message: err.Error()}
	}
	var finished bool
	var failure string
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for e := range events {
			if logFile != nil {
				fmt.Fprintf(logFile, "%s %s: %s\n", time.Now().Format("15:04:05.000"), e.Kind, e.Detail)
			}
			if e.Kind == "log" {
				continue
			}
			a.savesProgress(SavesProgress{Kind: "transfer", Name: e.Detail})
			switch e.Kind {
			case "done":
				finished = true
				cancel()
			case "error":
				failure = e.Detail
				cancel()
			}
		}
	}()
	runErr := srv.Run(ctx)
	close(events)
	<-drained
	switch {
	case finished:
		return SavesResult{} // the other console completed the transfer
	case failure != "":
		return SavesResult{Error: "transfer", Message: failure}
	case ctx.Err() != nil:
		return SavesResult{Error: "stopped"}
	case runErr != nil:
		return SavesResult{Error: "io", Message: runErr.Error()}
	default:
		return SavesResult{}
	}
}

// SavesTransferInfo reads, from the backup `name` in the saves folder, the account id (16 hex) and the user id (8 hex)
// it was made with, so the transfer dialog comes filled in: with the same PSN account on both consoles nothing has to
// be typed.
func (a *App) SavesTransferInfo(name string) map[string]string {
	out := map[string]string{"account": "", "user": ""}
	if !savesValidName(name) || filepath.Base(name) != name {
		return out
	}
	z, err := zip.OpenReader(filepath.Join(a.SavesFolder(), name))
	if err != nil {
		return out
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return out
		}
		raw, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		var m struct {
			AccountID string `json:"account_id"`
			UID       string `json:"uid"`
		}
		if json.Unmarshal(raw, &m) == nil {
			out["account"], out["user"] = m.AccountID, m.UID
		}
	}
	return out
}

// localIPToward returns this PC's IPv4 address on the route to the console — the address the other console should open
// the data channel to. It opens a UDP socket toward the console (no packets are sent) and reads the chosen local
// address.
func localIPToward(consoleAddr string) (net.IP, error) {
	host := consoleAddr
	if h, _, err := net.SplitHostPort(consoleAddr); err == nil {
		host = h
	}
	conn, err := net.Dial("udp", net.JoinHostPort(host, "9"))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	ip := conn.LocalAddr().(*net.UDPAddr).IP.To4()
	if ip == nil {
		return nil, errors.New("no IPv4 address toward the console")
	}
	return ip, nil
}

// accountPrefix is the 32-byte power-request approval prefix the destination checks: SHA-256 of the destination
// owner's 8-byte account id. accountHex is the 16-hex account id (as the backup manifest shows it).
func accountPrefix(accountHex string) ([]byte, error) {
	accountHex = strings.TrimPrefix(strings.TrimSpace(accountHex), "0x")
	if len(accountHex) != 16 {
		return nil, fmt.Errorf("the account id must be 16 hex digits")
	}
	b, err := hex.DecodeString(accountHex)
	if err != nil {
		return nil, fmt.Errorf("the account id is not valid hex")
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}
