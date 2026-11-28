package selfupdate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// workPrefix names an update's directory beside the binary.
const workPrefix = ".spov-update-"

// StaleAfter is how old a work directory left by a killed run must be
// before a later update removes it.
const StaleAfter = 24 * time.Hour

// ErrUnwritable is a binary whose directory spov cannot write to.
var ErrUnwritable = errors.New("cannot write to the directory spov is installed in")

// WorkDir makes a private directory beside target, on the same
// filesystem, so the final rename is atomic. It first removes work
// directories that earlier runs left behind more than StaleAfter ago.
//
// @decision(DL-199)
func WorkDir(target string, now time.Time) (string, error) {
	dir := filepath.Dir(target)
	removeStale(dir, workPrefix, now)
	work, err := os.MkdirTemp(dir, workPrefix+"*")
	if errors.Is(err, fs.ErrPermission) {
		return "", fmt.Errorf("%w (%s)", ErrUnwritable, dir)
	}
	if err != nil {
		return "", err
	}
	return work, nil
}

// removeStale removes directories under dir named with prefix that a
// killed run left more than StaleAfter ago.
func removeStale(dir, prefix string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < StaleAfter {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}

// Swap puts the verified binary at newPath in target's place. The
// rename replaces the file atomically; a process already running the
// old binary keeps its own.
//
// @decision(DL-199)
func Swap(newPath, target string) error {
	if err := os.Chmod(newPath, 0o755); err != nil {
		return err
	}
	if err := os.Rename(newPath, target); err != nil {
		return fmt.Errorf("replacing %s: %w", target, err)
	}
	if d, err := os.Open(filepath.Dir(target)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// Installed is where the running binary lives, symlinks resolved, so a
// swap replaces the file a link points to and keeps the link.
//
// @decision(DL-199)
func Installed() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// FromHomebrew reports whether path lies in a Homebrew Caskroom.
//
// @decision(DL-199) @decision(DL-081)
func FromHomebrew(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == "Caskroom" {
			return true
		}
	}
	return false
}
