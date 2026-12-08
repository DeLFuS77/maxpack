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
	"path/filepath"
	"strconv"
	"strings"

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

// transferFile is one decrypted file inside the backup: its zip entry name ("files/…"), its console-relative path and
// its size.
type transferFile struct {
	entry string
	rel   string
	size  uint64
}

// openTransferSource reads an open-backup .mpsave and prepares it for transfer to the given destination user.
func openTransferSource(mpsavePath string, destUserID, destAccountID uint64, login string) (*transferSource, error) {
	z, err := zip.OpenReader(mpsavePath)
	if err != nil {
		return nil, err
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
		return nil, errors.New("no manifest.json: not a backup MaxPack made")
	}
	rc, err := mf.Open()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(rc, 1<<20))
	rc.Close()
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Kind    string `json:"kind"`
		TitleID string `json:"title_id"`
		DirName string `json:"dir_name"`
		Files   []struct {
			Path string      `json:"path"`
			Size json.Number `json:"size"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	if manifest.Kind != "decrypted" {
		return nil, errors.New("only an open backup (copia para otro usuario) can be transferred")
	}
	if manifest.TitleID == "" || manifest.DirName == "" {
		return nil, errors.New("manifest.json names no save")
	}
	src := &transferSource{path: mpsavePath, titleID: manifest.TitleID, dir: manifest.DirName, destUserID: destUserID, destAccountID: destAccountID, login: login}
	for _, f := range manifest.Files {
		if !strings.HasPrefix(f.Path, "files/") || strings.HasSuffix(f.Path, "/") {
			continue // only the decrypted file tree; skip image/, meta/, directories
		}
		size, err := f.Size.Int64()
		if err != nil || size < 0 {
			return nil, fmt.Errorf("manifest file %q has a bad size", f.Path)
		}
		src.files = append(src.files, transferFile{entry: f.Path, rel: strings.TrimPrefix(f.Path, "files/"), size: uint64(size)})
	}
	if len(src.files) == 0 {
		return nil, errors.New("the backup has no decrypted files to send")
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
		entry := f.entry
		items[i] = dt.SaveItem{
			Header: header,
			Size:   f.size,
			Open:   func() (io.ReadCloser, error) { return openZipEntry(s.path, entry) },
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

	events := make(chan dt.Event, 32)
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
