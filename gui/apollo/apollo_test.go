// SPDX-License-Identifier: GPL-3.0-or-later

package apollo

import (
	"strings"
	"testing"
)

func TestBundle(t *testing.T) {
	ids := IDs()
	if len(ids) < 200 {
		t.Fatalf("%d files", len(ids))
	}
	for _, id := range ids {
		text, blob, ok := File(id)
		if !ok || len(text) == 0 || len(blob) != 40 || len(id) != 9 {
			t.Fatalf("%s: %d bytes, blob %q", id, len(text), blob)
		}
		if Protects(text) {
			t.Fatalf("%s has a line that decrypts, encrypts or signs: it must not come with MaxPack", id)
		}
		if strings.Contains(string(text), "\r") || strings.Contains(string(text), "\n@@ ") {
			t.Fatalf("%s is not as the list keeps a file", id)
		}
	}
	if text, _, ok := File("CUSA11260"); !ok || !strings.Contains(string(text), "Update MD5 Hash (Required)") {
		t.Fatal("Death Stranding's file is not there whole")
	}
	if _, _, ok := File("CUSA07820"); ok {
		t.Fatal("a file with keys came with MaxPack")
	}
}

func TestProtects(t *testing.T) {
	for text, want := range map[string]bool{
		"[A]\nwrite at 0x10: 0xFF\n":                                false,
		"; decrypt blowfish_ecb(\"k\")\n[A]\nwrite at 0x10: 0xFF\n": false,
		"[D (Required)]\nDECRYPT blowfish_ecb(\"k\")\n":             true,
		"[S (Required)]\nset [h]:hmac_sha1(\"k\")\n":                true,
		"[P]\npassword = b'x'\n":                                    true,
		"[C (Required)]\nset [h]:md5\nwrite at 0x0:[h]\n":           false,
	} {
		if Protects([]byte(text)) != want {
			t.Fatalf("%q: want %v", text, want)
		}
	}
}

func TestBlob(t *testing.T) {
	if Blob(nil) != "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391" || Blob([]byte("hello\n")) != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Fatal("not git's blob id")
	}
}
