// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// randHex returns n random bytes as a lowercase hex string (for the source device id and the user uuid).
func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// The retail console asks for a metadata database (opcode 0xB2, fileType 1) before it pulls the files: a small SQLite
// file that tells it whose save this is and which entries to expect. Account binding for the upload is in this DB
// (the destination local user id and the path's user segment), not in the files — the console re-seals with its own
// key. The 8-table schema is PS5's own (learned from GarlicTransfer's template; here rebuilt from scratch).

// File is one file inside a save: its console-relative path (e.g. "sce_sys/param.sfo") and byte size.
type File struct {
	Path string
	Size uint64
}

// Entry is one save to transfer: a stable id, its game id (PPSA…), its directory name and its files.
type Entry struct {
	ID      uint32
	TitleID string
	Dir     string
	Files   []File
}

// backup is the size of the console's spare copies among the files (sdimg_sce_bu_*).
func (e Entry) backup() uint64 {
	var n uint64
	for _, f := range e.Files {
		if strings.Contains(f.Path, "/sdimg_sce_bu_") || strings.HasPrefix(f.Path, "sdimg_sce_bu_") {
			n += f.Size
		}
	}
	return n
}

func (e Entry) total() uint64 {
	var n uint64
	for _, f := range e.Files {
		n += f.Size
	}
	return n
}

// The PS5 metadata schema (CREATE statements), rebuilt from the fields PS5 uses. Only the tables the upload needs are
// filled; the rest exist but stay empty.
var metadataSchema = []string{
	`CREATE TABLE app_info_tbl (title_id TEXT NOT NULL, title_name TEXT NOT NULL, storage_type INTEGER NOT NULL, application_type INTEGER NOT NULL, contents_location INTEGER NOT NULL, format_type INTEGER NOT NULL, recently_play INTEGER NOT NULL, last_played_time INTEGER NOT NULL, bgft_task_id INTEGER NOT NULL, flag INTEGER NOT NULL, already_exists INTEGER NOT NULL)`,
	`CREATE TABLE app_service_ac_tbl (title_id TEXT NOT NULL, ac_title_id TEXT NOT NULL)`,
	`CREATE TABLE app_service_fgc_tbl (title_id TEXT NOT NULL, fgc_content_id TEXT NOT NULL)`,
	`CREATE TABLE capture_info_tbl (path TEXT NOT NULL, user_id TEXT NOT NULL, transferred_user_id TEXT NOT NULL, size INTEGER NOT NULL, file_type INTEGER NOT NULL, content_type INTEGER NOT NULL, thumbnail_ext TEXT, sdr_ext TEXT, thumbnail_sdr_ext TEXT, content_8k_ext TEXT NOT NULL, sdr_content_8k_ext TEXT NOT NULL, total_size INTEGER NOT NULL, already_exists INTEGER, nsid1_required_size INTEGER NOT NULL, nsid2_required_size INTEGER NOT NULL, json_data TEXT, excluded_flag INTEGER NOT NULL, primary_id INTEGER NOT NULL)`,
	`CREATE TABLE device_info_tbl (bd_drive INTEGER NOT NULL, platform TEXT NOT NULL, device_id TEXT NOT NULL, network_type INTEGER NOT NULL, direct_access INTEGER NOT NULL, device_model INTEGER NOT NULL, product_sub_code INTEGER NOT NULL)`,
	`CREATE TABLE dir_entry_info_tbl (id INTEGER NOT NULL, path TEXT NOT NULL, partition INTEGER NOT NULL, target_type INTEGER NOT NULL, target_subtype INTEGER NOT NULL, title_id TEXT, content_id TEXT, actual_size INTEGER NOT NULL, transfer_size INTEGER NOT NULL, required_size INTEGER NOT NULL, required_zone_size INTEGER NOT NULL, PRIMARY KEY(id))`,
	`CREATE TABLE user_info_tbl (user_id INTEGER NOT NULL, user_name TEXT, trophy_sync INTEGER NOT NULL, account_id INTEGER, login_id TEXT, online_id TEXT, avatar TEXT, npenv TEXT NOT NULL, online_user INTEGER NOT NULL, target_owner INTEGER NOT NULL, target_user_id INTEGER NOT NULL, uuid TEXT, savedata_auto_upload INTEGER NOT NULL, savedata_auto_sync INTEGER NOT NULL)`,
	`CREATE TABLE users_savedata_tbl (user_id INTEGER NOT NULL, title_id TEXT NOT NULL, path_to_title_id TEXT NOT NULL, size INTEGER NOT NULL, bu_size INTEGER NOT NULL, format_type INTEGER NOT NULL, upload_setting INTEGER NOT NULL, already_exists INTEGER NOT NULL, last_modified_time INTEGER NOT NULL)`,
}

// SavedataRoot is the PS5 save partition segment of a save path.
const SavedataRoot = "savedata_prospero"

// savePath is the console path of a title's save folder for a given user, e.g.
// "/user/home/11dcf0c6/savedata_prospero/PPSA01325".
func savePath(destUserID uint64, titleID string) string {
	return fmt.Sprintf("/user/home/%08x/%s/%s", destUserID, SavedataRoot, titleID)
}

// BuildMetadata builds the metadata DB for the destination user and the selected saves, and returns the SQLite file
// bytes. destUserID is the destination console's local user id (the 8-hex value, as an integer) and destAccountID its
// 8-byte account id as an integer. The column values follow a real PS5 metadata DB (GarlicTransfer's template): a
// device_info row describing the source device, dir_entry_info with an empty title_id (the title lives in the path),
// and users_savedata keyed by the title id.
func BuildMetadata(destUserID, destAccountID uint64, entries []Entry) ([]byte, error) {
	tmp, err := os.CreateTemp("", "mp-dt-meta-*.db")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	tmp.Close()
	defer os.Remove(path)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if err := writeMetadata(db, destUserID, destAccountID, entries); err != nil {
		db.Close()
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func writeMetadata(db *sql.DB, destUserID, destAccountID uint64, entries []Entry) error {
	for _, stmt := range metadataSchema {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("dt: schema: %w", err)
		}
	}
	for _, stmt := range metadataViews {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("dt: view: %w", err)
		}
	}
	// The source device the save is "coming from": a PS5, with a fresh device id (values as a real PS5's own row).
	if _, err := db.Exec(
		`INSERT INTO device_info_tbl (bd_drive, platform, device_id, network_type, direct_access, device_model, product_sub_code) VALUES (1, 'PS5', ?, 1, 0, 0, 20)`,
		randHex(16)); err != nil {
		return err
	}
	// One destination user, bound by its user id and account id.
	if _, err := db.Exec(
		`INSERT INTO user_info_tbl (user_id, user_name, trophy_sync, account_id, login_id, online_id, avatar, npenv, online_user, target_owner, target_user_id, uuid, savedata_auto_upload, savedata_auto_sync) VALUES (?, 'user', 0, ?, 'user', 'user', '', 'np', 1, 1, 0, ?, 1, 1)`,
		int64(destUserID), int64(destAccountID), randHex(8)); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, e := range entries {
		dir := savePath(destUserID, e.TitleID)
		total := int64(e.total())
		// The title lives in the path; dir_entry_info.title_id stays empty, as on a real console.
		if _, err := db.Exec(
			`INSERT INTO dir_entry_info_tbl (id, path, partition, target_type, target_subtype, title_id, content_id, actual_size, transfer_size, required_size, required_zone_size) VALUES (?, ?, 1, 3, 0, '', '', ?, ?, ?, 0)`,
			int64(e.ID), dir+"/", total, total, total); err != nil {
			return err
		}
		if _, err := db.Exec(
			`INSERT INTO users_savedata_tbl (user_id, title_id, path_to_title_id, size, bu_size, format_type, upload_setting, already_exists, last_modified_time) VALUES (?, ?, ?, ?, ?, 1, 1, 0, ?)`,
			int64(destUserID), e.TitleID, e.TitleID, total, int64(e.backup()), now); err != nil {
			return err
		}
	}
	return nil
}
