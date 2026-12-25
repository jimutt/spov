package desktopplugin

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestInstallReplacesOnlyItsOwnFolder(t *testing.T) {
	dir := Dir(t.TempDir())
	if st, err := Read(dir); err != nil || st.Installed {
		t.Fatalf("nothing there: %+v, %v", st, err)
	}
	spov := `/home/o"b/bin/spov`
	if err := Install(dir, spov); err != nil {
		t.Fatal(err)
	}
	st, err := Read(dir)
	if err != nil || !st.Installed || !st.Current || st.Spov != spov {
		t.Fatalf("installed: %+v, %v", st, err)
	}

	// A changed file and one left from an older version are both older
	// copies, and an install leaves neither.
	for _, name := range []string{"app.js", "dropped.js", "icons/spov.svg", "icons/dropped.svg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if st, _ := Read(dir); !st.Installed || st.Current {
			t.Errorf("with %s changed: %+v", name, st)
		}
		if err := Install(dir, spov); err != nil {
			t.Fatal(err)
		}
		if st, _ := Read(dir); !st.Current {
			t.Errorf("after an install over %s: %+v", name, st)
		}
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(filepath.Dir(dir)), ".spov-plugin-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}

	if removed, err := Remove(dir); err != nil || !removed {
		t.Fatalf("remove: %v, %v", removed, err)
	}
	if removed, err := Remove(dir); err != nil || removed {
		t.Fatalf("a second remove: %v, %v", removed, err)
	}
}

func TestSomeoneElsesFolderIsLeftAlone(t *testing.T) {
	for name, make := range map[string]func(dir string) error{
		"another plugin": func(dir string) error {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte("id = \"spov-other\"\n"), 0o600)
		},
		"files": func(dir string) error {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o600)
		},
		"a link": func(dir string) error {
			if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
				return err
			}
			return os.Symlink(t.TempDir(), dir)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := Dir(t.TempDir())
			if err := make(dir); err != nil {
				t.Fatal(err)
			}
			if err := Install(dir, "/bin/spov"); !errors.Is(err, ErrForeign) {
				t.Errorf("install: %v", err)
			}
			if _, err := Remove(dir); !errors.Is(err, ErrForeign) {
				t.Errorf("remove: %v", err)
			}
			if _, err := os.Lstat(dir); err != nil {
				t.Errorf("it is gone: %v", err)
			}
		})
	}
}

// The app loads only these kinds of file, and asks for each capability.
//
// @decision(DL-281)
func TestThePluginAsksForNoMoreThanItNeeds(t *testing.T) {
	want, err := render("/bin/spov")
	if err != nil {
		t.Fatal(err)
	}
	for name := range want {
		icon := strings.HasPrefix(name, "icons/") && filepath.Ext(name) == ".svg"
		if ext := filepath.Ext(name); ext != ".js" && ext != ".toml" && !icon {
			t.Errorf("%s is not a file the app loads", name)
		}
	}
	manifest := string(want["plugin.toml"])
	if !strings.Contains(manifest, `capabilities = ["process", "servers"]`) {
		t.Errorf("capabilities:\n%s", manifest)
	}
	for name, body := range want {
		if m := regexp.MustCompile(`GetService\("(Http|WebSocket|Secrets|Embeds)"\)`).Find(body); m != nil {
			t.Errorf("%s uses %s; everything goes through the CLI", name, m)
		}
	}
}

// The plugin's icon is the web app's mark with a stroke around it, in the
// bottom right corner of a square view box, so a change to one is a change
// to both.
//
// @decision(DL-287)
func TestTheIconIsSpovsMark(t *testing.T) {
	want, err := render("/bin/spov")
	if err != nil {
		t.Fatal(err)
	}
	favicon, err := os.ReadFile("../../web/public/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	icon := want["icons/spov.svg"]
	for _, attr := range []string{`\sd="[^"]+"`, `fill-rule="evenodd"`} {
		re := regexp.MustCompile(attr)
		if mark := re.Find(favicon); mark == nil || !bytes.Equal(mark, re.Find(icon)) {
			t.Errorf("%s: the icon differs from web/public/favicon.svg", attr)
		}
	}
	box := func(svg []byte) (x, y, w, h int) {
		found := regexp.MustCompile(`viewBox="[^"]+"`).Find(svg)
		if _, err := fmt.Sscanf(string(found), `viewBox="%d %d %d %d"`, &x, &y, &w, &h); err != nil {
			t.Fatalf("view box %q: %v", found, err)
		}
		return x, y, w, h
	}
	var stroke int
	found := regexp.MustCompile(`stroke-width="[^"]+"`).Find(icon)
	if _, err := fmt.Sscanf(string(found), `stroke-width="%d"`, &stroke); err != nil {
		t.Fatalf("stroke width %q: %v", found, err)
	}
	x, y, w, h := box(favicon)
	gotX, gotY, gotW, gotH := box(icon)
	if gotW != gotH || gotX+gotW != x+w+stroke/2 || gotY+gotH != y+h+stroke/2 || gotW < w+stroke {
		t.Errorf("the icon's view box is %d %d %d %d, not a square with the mark in its bottom right corner", gotX, gotY, gotW, gotH)
	}
}

// TestThePluginRuns drives the real process half against a stand-in app.
//
// @decision(DL-281) @decision(DL-282) @decision(DL-283) @decision(DL-284)
func TestThePluginRuns(t *testing.T) {
	js := ""
	for _, name := range []string{"bun", "node"} {
		if p, err := exec.LookPath(name); err == nil {
			js = p
			break
		}
	}
	if js == "" {
		t.Skip("neither bun nor node is installed")
	}
	root := t.TempDir()
	dir := Dir(root)
	if err := Install(dir, "/bin/spov"); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(root, "node_modules", "@opencode", "plugin")
	if err := os.MkdirAll(stub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "index.js"), []byte("exports.defineApp = exports.defineWindow = (f) => f;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stub = filepath.Join(root, "node_modules", "@opencode", "ui")
	if err := os.MkdirAll(stub, 0o700); err != nil {
		t.Fatal(err)
	}
	ui := "module.exports = new Proxy({}, { get: (_, kind) => (...args) => ({ kind, args }) });\n"
	if err := os.WriteFile(filepath.Join(stub, "index.js"), []byte(ui), 0o600); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("testdata/run.js")
	if err != nil {
		t.Fatal(err)
	}
	names, err := exec.Command(js, script, dir, "names").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Fields(string(names)) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if out, err := exec.Command(js, script, dir, name).CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}
