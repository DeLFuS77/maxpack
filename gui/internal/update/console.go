// SPDX-License-Identifier: GPL-3.0-or-later

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/internal/minisign"
)

// MaxPack for the console updates itself from its own releases (DeLFuS77/maxpack-ps5), whose SHA256SUMS its author
// signs with the same release keys, with the trusted comment "MaxPack for the console X.Y.Z". A console with no
// internet is given the same three files by the window (Console › Update MaxPack for the console): LatestConsole
// gets them and checks them as the console will, and the console checks them again before it runs anything.

// maxConsoleELF is the most the console takes as its ELF.
const maxConsoleELF = 32 << 20

// ConsoleRelease is the latest release of MaxPack for the console, signed and checked: its version, its signed list
// and signature, and its ELF, whose SHA-256 is the one the list gives. Version "" when there is none to give (no
// release, or one that is not X.Y.Z).
type ConsoleRelease struct {
	Version   string
	Sums      []byte
	Signature []byte
	ELF       []byte
}

// IsNewer tells whether version a is newer than b (each X.Y.Z or a pre-release of it).
func IsNewer(a, b string) bool { return newer(a, b) }

// LatestConsole gets the latest release of MaxPack for the console and checks it: SHA256SUMS signed by one of the
// keys with the trusted comment exactly ConsoleSigned and the tag's version, then maxpack.elf, downloaded only after
// that, whose SHA-256 must be the one the list gives. Everything over HTTPS, to GitHub's hosts only (c.Hosts).
func LatestConsole(ctx context.Context, c Config) (ConsoleRelease, error) {
	keys, err := minisign.ParsePublicKeys(c.PublicKey)
	if err != nil {
		return ConsoleRelease{}, err
	}
	if len(keys) == 0 {
		return ConsoleRelease{}, ErrNoKey
	}
	g := getter{c: c, client: client(c)}
	body, err := g.get(ctx, c.API+"/repos/"+ConsoleRepo+"/releases/latest", maxRelease, map[string]string{"Accept": "application/vnd.github+json"})
	if err != nil {
		return ConsoleRelease{}, err
	}
	var latest struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &latest); err != nil {
		return ConsoleRelease{}, fail("network", "the latest console release: %v", err)
	}
	if releaseTag.FindStringSubmatch(latest.Tag) == nil {
		return ConsoleRelease{}, nil
	}
	version := strings.TrimPrefix(latest.Tag, "v")
	sizes := map[string]int64{}
	for _, asset := range latest.Assets {
		sizes[asset.Name] = asset.Size
	}
	for _, name := range []string{"SHA256SUMS", "SHA256SUMS.minisig"} {
		if _, ok := sizes[name]; !ok {
			return ConsoleRelease{}, fail("unsigned", "MaxPack for the console %s has no %s", version, name)
		}
	}
	files := c.Downloads + "/" + ConsoleRepo + "/releases/download/" + latest.Tag + "/"
	sums, err := g.get(ctx, files+"SHA256SUMS", maxSums, nil)
	if err != nil {
		return ConsoleRelease{}, err
	}
	signature, err := g.get(ctx, files+"SHA256SUMS.minisig", maxSignature, nil)
	if err != nil {
		return ConsoleRelease{}, err
	}
	trusted, err := minisign.VerifyAny(keys, sums, signature)
	if err != nil {
		return ConsoleRelease{}, &Error{Code: "bad_signature", Err: err}
	}
	if trusted != ConsoleSigned+version {
		return ConsoleRelease{}, fail("bad_signature", "the signed list is of %q, not %s%s", trusted, ConsoleSigned, version)
	}
	want, ok := listed(sums, "maxpack.elf")
	if !ok {
		return ConsoleRelease{}, fail("not_listed", "the signed list of MaxPack for the console %s has no maxpack.elf", version)
	}
	if size, ok := sizes["maxpack.elf"]; !ok || size <= 0 || size > maxConsoleELF {
		return ConsoleRelease{}, fail("not_listed", "MaxPack for the console %s has no maxpack.elf of a size it can have", version)
	}
	elf, err := g.get(ctx, files+"maxpack.elf", maxConsoleELF, nil)
	if err != nil {
		return ConsoleRelease{}, err
	}
	if sum := sha256.Sum256(elf); hex.EncodeToString(sum[:]) != want {
		return ConsoleRelease{}, fail("bad_download", "maxpack.elf is not the file the signed list gives")
	}
	return ConsoleRelease{Version: version, Sums: sums, Signature: signature, ELF: elf}, nil
}
