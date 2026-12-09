// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestBuildMetadata(t *testing.T) {
	entries := []Entry{{
		ID:      1,
		TitleID: "PPSA01325",
		Dir:     "sce_sdmemory",
		Files:   []File{{Path: "memory.dat", Size: 1048576}, {Path: "sce_sys/param.sfo", Size: 2860}},
	}}
	const destUser = 0x11dcf0c6
	const destAccount = 0x0D52645A981203C7
	b, err := BuildMetadata(destUser, destAccount, entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) == 0 || string(b[:16]) != "SQLite format 3\x00" {
		t.Fatalf("not a sqlite file (%d bytes)", len(b))
	}

	// Reopen the produced file and check the rows.
	f, err := os.CreateTemp("", "mp-dt-check-*.db")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.Write(b)
	f.Close()
	db, err := sql.Open("sqlite", f.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var uid, acct int64
	var npenv string
	if err := db.QueryRow("SELECT user_id, account_id, npenv FROM user_info_tbl").Scan(&uid, &acct, &npenv); err != nil {
		t.Fatal(err)
	}
	if uid != destUser || acct != destAccount || npenv != "np" {
		t.Errorf("user row: user_id %#x account_id %#x npenv %q", uid, acct, npenv)
	}

	// The console's views are there and answer.
	var views int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='view'").Scan(&views); err != nil || views != 5 {
		t.Errorf("views %d (%v), want 5", views, err)
	}
	if _, err := db.Exec("SELECT * FROM app_info_vtbl"); err != nil {
		t.Errorf("app_info_vtbl: %v", err)
	}
	// device_info describes the source: one PS5 row.
	var plat string
	if err := db.QueryRow("SELECT platform FROM device_info_tbl").Scan(&plat); err != nil {
		t.Fatalf("device_info: %v", err)
	}
	if plat != "PS5" {
		t.Errorf("device platform %q", plat)
	}

	var path, title string
	var tType int
	var actual, zone int64
	if err := db.QueryRow("SELECT path, title_id, target_type, actual_size, required_zone_size FROM dir_entry_info_tbl WHERE id=1").Scan(&path, &title, &tType, &actual, &zone); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(path, "/user/home/11dcf0c6/savedata_prospero/PPSA01325") {
		t.Errorf("dir path has wrong user segment or title: %q", path)
	}
	if tType != 3 {
		t.Errorf("target_type %d, want 3", tType)
	}
	if actual != 1048576+2860 {
		t.Errorf("actual_size %d, want %d", actual, 1048576+2860)
	}
	if title != "" || zone != 0 {
		t.Errorf("dir_entry title_id should be empty and zone 0, got %q %d", title, zone)
	}
	// The title lives in users_savedata_tbl.
	var sdTitle string
	if err := db.QueryRow("SELECT title_id FROM users_savedata_tbl WHERE user_id=?", int64(destUser)).Scan(&sdTitle); err != nil {
		t.Fatal(err)
	}
	if sdTitle != "PPSA01325" {
		t.Errorf("users_savedata title_id %q", sdTitle)
	}

	var sdCount int
	if err := db.QueryRow("SELECT count(*) FROM users_savedata_tbl WHERE user_id=? AND title_id='PPSA01325'", int64(destUser)).Scan(&sdCount); err != nil {
		t.Fatal(err)
	}
	if sdCount != 1 {
		t.Errorf("users_savedata rows %d, want 1", sdCount)
	}
}
