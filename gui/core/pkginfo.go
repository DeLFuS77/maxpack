// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// PackageInfo is what `maxpack pkginfo` says of one PS5 package: its kind ("game", "update" or "dlc") and its
// title, or why the engine could not read it (Error, with the engine's words).
type PackageInfo struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	ContentID string `json:"content_id"`
	TitleID   string `json:"title_id"`
	Error     string `json:"error"`
}

// ParsePackageInfo reads the answer of `maxpack pkginfo`.
func ParsePackageInfo(out []byte) ([]PackageInfo, error) {
	var infos []PackageInfo
	if err := json.Unmarshal(bytes.TrimSpace(out), &infos); err != nil {
		return nil, fmt.Errorf("pkginfo: invalid response: %w", err)
	}
	return infos, nil
}

// PackagesInfo asks the engine what each package in paths is, from its headers only (it reads a few KiB of each).
// The answer has one entry for each path, in order; a package it cannot read has its Error.
func PackagesInfo(core string, paths []string) ([]PackageInfo, error) {
	if len(paths) == 0 {
		return []PackageInfo{}, nil
	}
	var stderr bytes.Buffer
	command := hide(exec.Command(core, append([]string{"pkginfo"}, paths...)...))
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("pkginfo: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	infos, err := ParsePackageInfo(out)
	if err != nil {
		return nil, err
	}
	if len(infos) != len(paths) {
		return nil, fmt.Errorf("pkginfo: %d answers for %d packages", len(infos), len(paths))
	}
	return infos, nil
}
