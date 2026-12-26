// SPDX-License-Identifier: GPL-3.0-or-later

package core

import "testing"

// What `maxpack pkginfo` says, as the engine prints it: a package it read and one it did not.
func TestParsePackageInfo(t *testing.T) {
	infos, err := ParsePackageInfo([]byte(`[{"path":"D:/g.pkg","kind":"game","content_id":"UP0000-PPSA00000_00-MAXPACKTEST00000","title_id":"PPSA00000"},` +
		`{"path":"D:/r.pkg","error":"D:/r.pkg: a retail package"}]` + "\n"))
	if err != nil || len(infos) != 2 {
		t.Fatalf("%v, %v", infos, err)
	}
	if infos[0].Kind != "game" || infos[0].TitleID != "PPSA00000" || infos[0].Error != "" {
		t.Fatalf("%+v", infos[0])
	}
	if infos[1].Error == "" || infos[1].Kind != "" {
		t.Fatalf("%+v", infos[1])
	}
	if _, err := ParsePackageInfo([]byte("not json")); err == nil {
		t.Fatal("no error for a bad answer")
	}
}

func TestPackagesInfoNothing(t *testing.T) {
	infos, err := PackagesInfo("no-such-engine", nil)
	if err != nil || infos == nil || len(infos) != 0 {
		t.Fatalf("%v, %v", infos, err)
	}
}
