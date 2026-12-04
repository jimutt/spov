package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	yamlv3 "gopkg.in/yaml.v3"
)

// ServerOutcome is what SetServerURL did with the user file.
//
// @decision(DL-255)
type ServerOutcome struct {
	// Written says the file was created, appended to or had its url line
	// replaced.
	Written bool
	// Same says the file already names the URL; nothing was written.
	Same bool
	// Current is the URL the file names in place of the new one; when it
	// is set and replace was false, nothing was written.
	Current string
	// NotEditable says the file was left alone: its shape is not one
	// SetServerURL edits. HasServer says it has a server mapping, so
	// what to add is a url under it, not a second server block.
	NotEditable bool
	HasServer   bool

	path    string
	before  []byte
	existed bool
}

// Restore puts the file back as it was before a Written outcome.
func (o ServerOutcome) Restore() error {
	if !o.Written {
		return nil
	}
	if !o.existed {
		return os.Remove(o.path)
	}
	return writeThrough(o.path, o.before)
}

// ServerSnippet is the YAML for server.url, as SetServerURL writes it
// and as a caller prints it for a file it would not edit.
//
// @decision(DL-255)
func ServerSnippet(url, newline string) string {
	return "server:" + newline + "  url: " + strconv.Quote(url) + newline
}

// SetServerURL makes the user file at path name url as server.url, as
// narrowly as an edit can be: it creates the file, appends a server
// block to one that has none, or, only with replace, rewrites the one
// line of an existing url that is a plain scalar on its own line in a
// block mapping. Anything else is left alone and NotEditable. A
// symbolic link is written through.
//
// @decision(DL-255) @decision(DL-124)
func SetServerURL(path, url string, replace bool) (ServerOutcome, error) {
	out := ServerOutcome{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		body := "# spov's configuration for this user. Every key is in docs/configuration.md:\n" +
			"# https://github.com/jimutt/spov/blob/main/docs/configuration.md\n" + ServerSnippet(url, "\n")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return out, fmt.Errorf("config: %w", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return out, fmt.Errorf("config: write %s: %w", path, err)
		}
		out.Written = true
		return out, nil
	case err != nil:
		return out, fmt.Errorf("config: read %s: %w", path, err)
	}
	out.before, out.existed = raw, true
	top, err := yaml.Parser().Unmarshal(raw)
	if err != nil {
		return out, fmt.Errorf("config: parse %s: %w", path, err)
	}
	newline := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		newline = "\r\n"
	}
	srv, has := top["server"]
	if !has {
		if !appendable(raw) {
			out.NotEditable = true
			return out, nil
		}
		body := append([]byte{}, raw...)
		if len(body) > 0 && !bytes.HasSuffix(body, []byte("\n")) {
			body = append(body, newline...)
		}
		if len(bytes.TrimSpace(body)) > 0 {
			body = append(body, newline...)
		}
		body = append(body, ServerSnippet(url, newline)...)
		return out.write(body, url)
	}
	m, _ := srv.(map[string]any)
	current, _ := m["url"].(string)
	out.HasServer = true
	switch {
	case m == nil:
		out.NotEditable = true
		return out, nil
	case strings.TrimRight(current, "/") == strings.TrimRight(url, "/"):
		out.Same = true
		return out, nil
	case current == "":
		// A server mapping with no url to replace: adding a key inside
		// someone's mapping is an edit this writer does not make.
		out.NotEditable = true
		return out, nil
	}
	out.Current = current
	if !replace {
		return out, nil
	}
	line, comment, ok := urlLine(raw)
	if !ok {
		out.NotEditable = true
		return out, nil
	}
	lines := strings.SplitAfter(string(raw), "\n")
	old := lines[line]
	ending := old[len(strings.TrimRight(old, "\r\n")):]
	indent := old[:len(old)-len(strings.TrimLeft(old, " "))]
	replaced := indent + "url: " + strconv.Quote(url)
	// The value's own comment, as the parser read it, stays with the
	// space before it.
	if i := strings.LastIndex(old, comment); comment != "" && i >= 0 {
		start := len(strings.TrimRight(old[:i], " \t"))
		replaced += strings.TrimRight(old[start:], "\r\n")
	}
	lines[line] = replaced + ending
	return out.write([]byte(strings.Join(lines, "")), url)
}

// write puts body in place and checks it reads back with url, or puts
// the file back.
func (o ServerOutcome) write(body []byte, url string) (ServerOutcome, error) {
	if err := writeThrough(o.path, body); err != nil {
		return o, err
	}
	o.Written = true
	top, err := yaml.Parser().Unmarshal(body)
	m, _ := top["server"].(map[string]any)
	if got, _ := m["url"].(string); err != nil || got != url {
		if rerr := o.Restore(); rerr != nil {
			return o, fmt.Errorf("config: %s did not take the server's address and could not be put back: %w", o.path, rerr)
		}
		o.Written, o.NotEditable = false, true
	}
	return o, nil
}

// urlLine is the index of the line holding server.url's value, when
// the document is one block mapping at column zero, server is a block
// mapping in it, and url is a plain or quoted scalar on its own key's
// line.
func urlLine(raw []byte) (int, string, bool) {
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(raw, &doc); err != nil || len(doc.Content) != 1 {
		return 0, "", false
	}
	root := doc.Content[0]
	if root.Kind != yamlv3.MappingNode || root.Style&yamlv3.FlowStyle != 0 || !appendable(raw) {
		return 0, "", false
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, val := root.Content[i], root.Content[i+1]
		if key.Value != "server" {
			continue
		}
		if val.Kind != yamlv3.MappingNode || val.Style&yamlv3.FlowStyle != 0 {
			return 0, "", false
		}
		for j := 0; j+1 < len(val.Content); j += 2 {
			k, v := val.Content[j], val.Content[j+1]
			if k.Value != "url" {
				continue
			}
			if v.Kind != yamlv3.ScalarNode || v.Line != k.Line || v.Style&(yamlv3.LiteralStyle|yamlv3.FoldedStyle) != 0 ||
				k.Column <= 1 || v.Tag == "!!null" && v.Value == "" {
				return 0, "", false
			}
			return k.Line - 1, v.LineComment, true
		}
		return 0, "", false
	}
	return 0, "", false
}
