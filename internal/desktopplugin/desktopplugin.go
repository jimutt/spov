// Package desktopplugin holds spov's plugin for the OpenCode desktop app
// and puts it in the app's plugin folder. The plugin runs the spov CLI
// and holds no credential.
//
// @decision(DL-281) @decision(DL-285)
package desktopplugin

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
)

//go:embed spov
var files embed.FS

// installedFile holds what an installation records: the spov to run.
const installedFile = "installed.js"

// ErrForeign reports something at the plugin's place that is not spov's
// plugin.
var ErrForeign = errors.New("not spov's plugin")

// Status is what is installed at a folder.
type Status struct {
	Installed bool
	// Spov is the spov the installed copy runs.
	Spov string
	// Current says its files are the ones this build would write.
	Current bool
}

// Dir is the plugin's folder on Linux, under the user's data directory.
//
// @decision(DL-285)
func Dir(data string) string { return filepath.Join(data, "rune-opencode", "plugins", "spov") }

// MacDir is the plugin's folder on macOS, under the home directory. The
// app does not read XDG_DATA_HOME there.
//
// @decision(DL-286)
func MacDir(home string) string {
	return filepath.Join(home, "Library", "Application Support", "rune-opencode.stable", "plugins", "spov")
}

// render is the plugin's files, for a copy that runs spov.
func render(spov string) (map[string][]byte, error) {
	root, err := fs.Sub(files, "spov")
	if err != nil {
		return nil, err
	}
	out, err := readTree(root)
	if err != nil {
		return nil, err
	}
	record, err := json.Marshal(map[string]string{"spov": spov})
	if err != nil {
		return nil, err
	}
	out[installedFile] = []byte("module.exports = " + string(record) + ";\n")
	return out, nil
}

// readTree is every file under root, by its slash-separated path.
//
// @decision(DL-287)
func readTree(root fs.FS) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out[path], err = fs.ReadFile(root, path)
		return err
	})
	return out, err
}

var (
	ownID        = regexp.MustCompile(`(?m)^id\s*=\s*"spov"\s*$`)
	recordedSpov = regexp.MustCompile(`(?m)^module\.exports = (\{.*\});$`)
)

// Read says what is installed at dir. Anything there but spov's plugin or
// an empty folder is ErrForeign.
func Read(dir string) (Status, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	if !info.IsDir() {
		return Status{}, fmt.Errorf("%s: %w", dir, ErrForeign)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Status{}, err
	}
	if len(entries) == 0 {
		return Status{}, nil
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.toml"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, err
	}
	if !ownID.Match(manifest) {
		return Status{}, fmt.Errorf("%s: %w", dir, ErrForeign)
	}
	st := Status{Installed: true}
	if body, err := os.ReadFile(filepath.Join(dir, installedFile)); err == nil {
		if m := recordedSpov.FindSubmatch(body); m != nil {
			var record struct {
				Spov string `json:"spov"`
			}
			if json.Unmarshal(m[1], &record) == nil {
				st.Spov = record.Spov
			}
		}
	}
	want, err := render(st.Spov)
	if err != nil {
		return Status{}, err
	}
	got, err := readTree(os.DirFS(dir))
	st.Current = err == nil && maps.EqualFunc(got, want, bytes.Equal)
	return st, nil
}

// Install writes the plugin to dir, for a copy that runs spov, replacing
// an earlier copy whole.
//
// @decision(DL-285)
func Install(dir, spov string) error {
	if _, err := Read(dir); err != nil {
		return err
	}
	want, err := render(spov)
	if err != nil {
		return err
	}
	// Built beside the app's plugin folder, where the app looks for none.
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(parent), ".spov-plugin-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	fresh, old := filepath.Join(tmp, "new"), filepath.Join(tmp, "old")
	if err := os.Mkdir(fresh, 0o755); err != nil {
		return err
	}
	for name, body := range want {
		path := filepath.Join(fresh, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}
	}
	moved := false
	if err := os.Rename(dir, old); err == nil {
		moved = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(fresh, dir); err != nil {
		if moved {
			return errors.Join(err, os.Rename(old, dir))
		}
		return err
	}
	return nil
}

// Remove deletes the plugin at dir and reports whether there was one.
//
// @decision(DL-285)
func Remove(dir string) (bool, error) {
	st, err := Read(dir)
	if err != nil || !st.Installed {
		return false, err
	}
	return true, os.RemoveAll(dir)
}
