package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// login --server's write: created, appended byte for byte, left alone
// when it already names the server, and a different server replaced
// only on a yes and only as one plain line.
//
// @decision(DL-255) @decision(DL-124)
func TestSetServerURLEditsOnlyWhatItMust(t *testing.T) {
	const url = "https://spov.example.com"
	write := func(t *testing.T, body string) string {
		path := filepath.Join(t.TempDir(), "spov", "config.yaml")
		if body != "" {
			_ = os.MkdirAll(filepath.Dir(path), 0o700)
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	read := func(t *testing.T, path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	path := write(t, "")
	if out, err := SetServerURL(path, url, false); err != nil || !out.Written || !strings.Contains(read(t, path), "server:\n  url: \""+url+"\"\n") {
		t.Errorf("no file: %+v %v\n%s", out, err, read(t, path))
	}

	body := "# mine\nsandbox:\n  cpu: 2 # two\n"
	path = write(t, body)
	if out, err := SetServerURL(path, url, false); err != nil || !out.Written || read(t, path) != body+"\n"+ServerSnippet(url, "\n") {
		t.Errorf("append: %+v %v\n%q", out, err, read(t, path))
	}

	path = write(t, "server:\n  url: "+url+"/\n")
	if out, _ := SetServerURL(path, url, true); !out.Same || out.Written {
		t.Errorf("the same server: %+v", out)
	}

	body = "sandbox:\n  cpu: 2\nserver:\n  url: https://old.example.com   # work\n  token_name: x\n"
	path = write(t, body)
	if out, _ := SetServerURL(path, url, false); out.Current != "https://old.example.com" || out.Written || read(t, path) != body {
		t.Errorf("another server without a yes: %+v", out)
	}
	out, err := SetServerURL(path, url, true)
	want := "sandbox:\n  cpu: 2\nserver:\n  url: \"" + url + "\"   # work\n  token_name: x\n"
	if err != nil || !out.Written || read(t, path) != want {
		t.Errorf("another server with a yes: %+v %v\n%q", out, err, read(t, path))
	}
	if err := out.Restore(); err != nil || read(t, path) != body {
		t.Errorf("restore: %v\n%q", err, read(t, path))
	}

	// A quoted value holding " #", and its own comment after it.
	body = "server:\n  url: \"https://old/a #b\"\t# keep\n"
	path = write(t, body)
	if _, err := SetServerURL(path, url, true); err != nil || read(t, path) != "server:\n  url: \""+url+"\"\t# keep\n" {
		t.Errorf("a quoted value with a hash: %v\n%q", err, read(t, path))
	}

	// A server mapping with no usable url is refused either way, and
	// said to have a server mapping.
	for _, replace := range []bool{false, true} {
		for _, body := range []string{"server:\n  trusted_proxies: [10.0.0.0/8]\n", "server:\n  url:\n"} {
			path := write(t, body)
			out, err := SetServerURL(path, url, replace)
			if err != nil || !out.NotEditable || !out.HasServer || out.Written || read(t, path) != body {
				t.Errorf("%q, replace %v: %+v %v", body, replace, out, err)
			}
		}
	}

	for name, body := range map[string]string{
		"flow server":   "server: {url: https://old.example.com}\n",
		"block scalar":  "server:\n  url: |\n    https://old.example.com\n",
		"no url":        "server:\n  token_name: x\n",
		"document mark": "---\nserver:\n  url: https://old.example.com\n",
	} {
		path := write(t, body)
		out, err := SetServerURL(path, url, true)
		if err != nil || out.Written || read(t, path) != body {
			t.Errorf("%s: %+v %v\n%q", name, out, err, read(t, path))
		}
	}
	path = write(t, "---\nsandbox:\n  cpu: 2\n")
	if out, _ := SetServerURL(path, url, false); !out.NotEditable || out.Written {
		t.Errorf("a marked document with no server: %+v", out)
	}
}
