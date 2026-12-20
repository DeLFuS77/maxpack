// SPDX-License-Identifier: GPL-3.0-or-later

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/minisign/minisigntest"
)

// consoleRelease is a release of MaxPack for the console as its build drafts it and its author signs it
// (releasesign -console): maxpack.elf, SHA256SUMS that lists it, payloads.json, and the signature with the trusted
// comment "MaxPack for the console X.Y.Z".
func consoleRelease(tag string) *release {
	private, id, _ := testKey()
	elf := []byte("\x7fELF the payload of " + tag)
	sum := sha256.Sum256(elf)
	files := map[string][]byte{"maxpack.elf": elf, "payloads.json": []byte("{}")}
	files["SHA256SUMS"] = []byte(hex.EncodeToString(sum[:]) + "  maxpack.elf\n")
	files["SHA256SUMS.minisig"] = minisigntest.Sign(private, id, files["SHA256SUMS"], true, ConsoleSigned+strings.TrimPrefix(tag, "v"))
	return &release{tag: tag, assets: files, repo: ConsoleRepo}
}

// The latest release of MaxPack for the console, signed for its version: its list, signature and ELF, the ELF
// checked against the signed list, for the console to check once more.
func TestLatestConsole(t *testing.T) {
	r := consoleRelease("v1.7.0")
	server := httptest.NewTLSServer(r)
	defer server.Close()
	got, err := LatestConsole(context.Background(), config(t, server, "1.7.0"))
	if err != nil || got.Version != "1.7.0" {
		t.Fatalf("%+v, %v", got.Version, err)
	}
	if string(got.ELF) != string(r.assets["maxpack.elf"]) || string(got.Sums) != string(r.assets["SHA256SUMS"]) ||
		string(got.Signature) != string(r.assets["SHA256SUMS.minisig"]) {
		t.Fatal("not the release's files")
	}
	want := "/repos/DeLFuS77/maxpack-ps5/releases/latest /DeLFuS77/maxpack-ps5/releases/download/v1.7.0/SHA256SUMS " +
		"/DeLFuS77/maxpack-ps5/releases/download/v1.7.0/SHA256SUMS.minisig /DeLFuS77/maxpack-ps5/releases/download/v1.7.0/maxpack.elf"
	if got := r.requests(); got != want {
		t.Fatalf("asked %s", got)
	}
}

// What is not a signed release of the console's is never given: the ELF is not downloaded before the signature
// checks out.
func TestLatestConsoleRefuses(t *testing.T) {
	private, id, _ := testKey()
	for what, c := range map[string]struct {
		change func(r *release)
		code   string
	}{
		"no signature": {func(r *release) { delete(r.assets, "SHA256SUMS.minisig") }, "unsigned"},
		"no list":      {func(r *release) { delete(r.assets, "SHA256SUMS") }, "unsigned"},
		"a PC release's comment": {func(r *release) {
			r.assets["SHA256SUMS.minisig"] = minisigntest.Sign(private, id, r.assets["SHA256SUMS"], true, "MaxPack 1.7.0")
		}, "bad_signature"},
		"an older version's signed list": {func(r *release) {
			r.assets["SHA256SUMS.minisig"] = minisigntest.Sign(private, id, r.assets["SHA256SUMS"], true, ConsoleSigned+"1.6.0")
		}, "bad_signature"},
		"the list changed after signing": {func(r *release) { r.assets["SHA256SUMS"] = append(r.assets["SHA256SUMS"], 'x') }, "bad_signature"},
		"the ELF is not the one listed":  {func(r *release) { r.assets["maxpack.elf"] = []byte("\x7fELF another") }, "bad_download"},
		"no ELF in the list": {func(r *release) {
			r.assets["SHA256SUMS"] = []byte(strings.Repeat("a", 64) + "  payloads.json\n")
			r.assets["SHA256SUMS.minisig"] = minisigntest.Sign(private, id, r.assets["SHA256SUMS"], true, ConsoleSigned+"1.7.0")
		}, "not_listed"},
	} {
		r := consoleRelease("v1.7.0")
		c.change(r)
		server := httptest.NewTLSServer(r)
		got, err := LatestConsole(context.Background(), config(t, server, "1.7.0"))
		server.Close()
		if codeOf(err) != c.code || got.ELF != nil {
			t.Errorf("%s: %v (%s), not %s", what, err, codeOf(err), c.code)
		}
		if c.code == "bad_signature" && strings.Contains(r.requests(), "maxpack.elf") {
			t.Errorf("%s: the ELF was downloaded", what)
		}
	}
	// a pre-release or another tag is no release to give: nothing, and no error
	r := consoleRelease("v1.7.0-beta.1")
	server := httptest.NewTLSServer(r)
	defer server.Close()
	if got, err := LatestConsole(context.Background(), config(t, server, "1.7.0")); err != nil || got.Version != "" {
		t.Errorf("a pre-release: %+v %v", got.Version, err)
	}
	// without a key it looks for nothing
	c := config(t, server, "1.7.0")
	c.PublicKey = ""
	if _, err := LatestConsole(context.Background(), c); err != ErrNoKey {
		t.Errorf("no key: %v", err)
	}
}

func TestIsNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.7.0", "1.6.0", true}, {"1.7.0", "1.7.0-beta.1", true}, {"1.7.0", "1.7.0", false}, {"1.6.0", "1.7.0", false}, {"1.7.0", "", false}} {
		if IsNewer(c.a, c.b) != c.want {
			t.Errorf("%s over %s: %v", c.a, c.b, !c.want)
		}
	}
}
