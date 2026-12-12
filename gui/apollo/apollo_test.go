// SPDX-License-Identifier: GPL-3.0-or-later

package apollo

import (
	"regexp"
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

// A second look at the files that come with MaxPack, with another rule than the one that chose them: outside the
// lines that only carry text or codes for the person (names, targets, options, Save Wizard codes, searches and
// writes, prints), no line may hold a quoted text of twelve characters or more, or a bytes literal of four or more, which
// is what a key or a password written into a script looks like.
func TestBundleHasNoLongLiteral(t *testing.T) {
	code := regexp.MustCompile(`^[0-9A-Fa-f]{8} [0-9A-Fa-f]{8}$`)
	plain := regexp.MustCompile(`(?i)^(search|write|insert|delete|copy|msgbox|print)\b`)
	// each quoted text of the line, one after another; a bytes literal (b'...') of any length counts too
	quoted := regexp.MustCompile(`(b?)(?:'([^']*)'|"([^"]*)")`)
	for _, id := range IDs() {
		text, _, _ := File(id)
		for n, line := range strings.Split(string(text), "\n") {
			l := strings.TrimSpace(line)
			if l == "" || strings.ContainsAny(l[:1], ";[{:") || code.MatchString(l) || plain.MatchString(l) {
				continue
			}
			for _, m := range quoted.FindAllStringSubmatch(l, -1) {
				if text := m[2] + m[3]; len(text) >= 12 || (m[1] == "b" && len(text) >= 4) {
					t.Errorf("%s line %d holds a long quoted text: %s", id, n+1, l)
				}
			}
		}
	}
}

func TestProtects(t *testing.T) {
	for text, want := range map[string]bool{
		"[A]\nwrite at 0x10: 0xFF\n":                                            false,
		"; decrypt blowfish_ecb(\"k\")\n[A]\nwrite at 0x10: 0xFF\n":             false,
		"[D (Required)]\nDECRYPT blowfish_ecb(\"k\")\n":                         true,
		"[S (Required)]\nset [h]:hmac_sha1(\"k\")\n":                            true,
		"[P]\npassword = b'x'\n":                                                true,
		"[C (Required)]\nset [h]:md5\nwrite at 0x0:[h]\n":                       false,
		"[P]\nxor_key = b'x'\n":                                                 true,
		"[P]\nSECRET = bytes.fromhex('00')\n":                                   true,
		"[P]\nh = hashlib.sha256(savedata + b'x')\n":                            true,
		"[P]\nkey: bytes = b'x'\n":                                              true,
		"[P]\nrc4(savedata, b'x')\n":                                            true,
		"[S (Required)]\nset [h]:xor:[k]\n":                                     true,
		"[All Secret Rooms, with the Skeleton Key]\n28000504 00000001\n":        false,
		"{IN}01=Password Hint;02=Blowfish Sword{/IN}\n[A]\n28000504 00000001\n": false,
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
