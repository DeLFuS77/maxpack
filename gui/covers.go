// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/DeLFuS77/maxpack/gui/internal/portable"
	"github.com/DeLFuS77/maxpack/gui/settings"
	"github.com/DeLFuS77/maxpack/gui/titles"
)

// Covers from the PlayStation Store, for the games of the Saves section that the console no longer has installed
// and whose saves keep no icon: only with Settings' StoreCovers on (off as it comes: until then MaxPack does not go
// to the store, and the store does not learn which title ids are asked). A cover is asked once and kept in the
// covers folder of MaxPack's data; a title no store has is not asked again while MaxPack runs.

// coversStoreBase is the store's address of a title's image: <base>/<country>/<language>/999/<title id>_00/image.
const coversStoreBase = "https://store.playstation.com/store/api/chihiro/00_09_000/titlecontainer"

// coversMost is the most a cover may be: the store's are some KiB at the size asked.
const coversMost = 2 << 20

// coversStores are the stores asked, each as <country>/<language>: a title is in the store of its region.
var coversStores = []string{"US/en", "GB/en", "JP/ja", "HK/en", "KR/ko"}

// coversStoreOf is the store of a region of the table of titles ("" for none).
var coversStoreOf = map[string]string{"US": "US/en", "EU": "GB/en", "JP": "JP/ja", "Asia": "HK/en", "KR": "KR/ko"}

var coversClient = &http.Client{Timeout: 12 * time.Second}

func (a *App) coversDir() string {
	if a.coversFolder != nil {
		return a.coversFolder()
	}
	folder, err := portable.DataFolder()
	if err != nil {
		return ""
	}
	return filepath.Join(folder, "covers")
}

// coverKind is the image a file begins as: "jpeg", "png", or "" for what is neither.
func coverKind(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return "jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	}
	return ""
}

func coverURL(data []byte) string {
	kind := coverKind(data)
	if kind == "" {
		return ""
	}
	return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// SavesCover is the store's cover of a title id, as a data URL: from the covers folder when it is kept there, else
// from the store (the one of the title's region first), which is asked only with Settings' StoreCovers on. "" for
// none.
func (a *App) SavesCover(titleID string) string {
	if !savesTitleID.MatchString(titleID) {
		return ""
	}
	dir := a.coversDir()
	if dir == "" {
		return ""
	}
	kept := filepath.Join(dir, titleID+".jpg")
	if data, err := os.ReadFile(kept); err == nil {
		if url := coverURL(data); url != "" {
			return url
		}
	}
	if saved, _ := settings.Load(); !saved.StoreCovers {
		return ""
	}
	a.mutex.Lock()
	none := a.coversNone[titleID]
	a.mutex.Unlock()
	if none {
		return ""
	}
	base := a.coversBase
	if base == "" {
		base = coversStoreBase
	}
	// its own cover, in every store; else the cover of another title id of the same game (the store has none for
	// some), in that one's store and the two largest: a few of them at most
	type ask struct{ id, store string }
	asks := []ask{}
	for _, store := range coversStoresOf(titleID, coversStores) {
		asks = append(asks, ask{titleID, store})
	}
	for n, sib := range titles.Siblings(titleID) {
		if n == coversSiblings {
			break
		}
		for _, store := range coversStoresOf(sib, coversStores[:2]) {
			asks = append(asks, ask{sib, store})
		}
	}
	for _, q := range asks {
		data, reached := coverFetch(base + "/" + q.store + "/999/" + q.id + "_00/image?w=256&h=256")
		if !reached {
			// no network, or no store: nothing is known of the title, and the other stores are not tried in vain
			return ""
		}
		url := coverURL(data)
		if url == "" {
			continue
		}
		// kept whole or not at all; a cover that cannot be kept is still shown
		if os.MkdirAll(dir, 0o755) == nil {
			part := kept + ".part"
			if os.WriteFile(part, data, 0o644) == nil {
				if os.Rename(part, kept) != nil {
					os.Remove(part)
				}
			}
		}
		return url
	}
	a.mutex.Lock()
	if a.coversNone == nil {
		a.coversNone = map[string]bool{}
	}
	a.coversNone[titleID] = true
	a.mutex.Unlock()
	return ""
}

// coversSiblings is how many other title ids of the same game are asked for a cover.
const coversSiblings = 6

// coversStoresOf are the stores to ask for a title id: the one of its region first, then the others of the list.
func coversStoresOf(titleID string, others []string) []string {
	stores := []string{}
	if t, ok := titles.Lookup(titleID); ok && coversStoreOf[t.Region] != "" {
		stores = append(stores, coversStoreOf[t.Region])
	}
	for _, s := range others {
		if len(stores) == 0 || s != stores[0] {
			stores = append(stores, s)
		}
	}
	return stores
}

// coverFetch is what an address gives, nil unless it answers 200 with at most coversMost bytes; reached is whether
// it answered at all (false: no network, or the store is down).
func coverFetch(url string) (data []byte, reached bool) {
	resp, err := coversClient.Get(url)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, true
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, coversMost+1))
	if err != nil {
		return nil, false
	}
	if len(data) > coversMost {
		return nil, true
	}
	return data, true
}
