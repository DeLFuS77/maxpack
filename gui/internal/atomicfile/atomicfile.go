// SPDX-License-Identifier: GPL-3.0-or-later

// Package atomicfile writes a file whole or not at all, for what MaxPack keeps between runs: the settings, the
// history and the exports.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write puts data in path through a temporary file in the same folder (written, synced and closed, given perm), then
// renamed over the file there, so a power cut leaves the old file or the new one, never half of it. The temporary
// file is removed when anything fails.
func Write(path string, data []byte, perm os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(temp.Name(), perm)
	}
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		os.Remove(temp.Name())
	}
	return err
}
