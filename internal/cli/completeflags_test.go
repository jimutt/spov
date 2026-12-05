package cli

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The flags with fixed values complete them without a server; models,
// repositories and the credential targets come from the server.
//
// @decision(DL-256)
func TestTheFlagsCompleteTheirValues(t *testing.T) {
	f := newAPIFixture(t)
	for args, want := range map[string]string{
		"jobs create --kind ":                  "pr report sync",
		"jobs schedule create nightly --kind ": "pr report",
		"fly --git-access ":                    "repos all",
		"jobs create --pr-policy ":             "spov goal",
	} {
		got := strings.Join(completions(t, f.env, strings.Split(args, " ")...), " ")
		if got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	models := completions(t, f.env, "fly", "--model", "")
	if len(models) == 0 || !strings.Contains(models[0], "/") {
		t.Errorf("--model offers %v", models)
	}
	repos := completions(t, f.env, "fly", "--repo", "")
	if !slices.Contains(repos, "alice/spov") {
		t.Errorf("--repo offers %v", repos)
	}
	targets := completions(t, f.env, "credentials", "add", "")
	if !slices.Contains(targets, "codefloe") && !slices.ContainsFunc(targets, func(s string) bool { return strings.HasSuffix(s, "_API_KEY") }) {
		t.Errorf("credentials add offers %v", targets)
	}
}

// With no server running, the new completions offer nothing and start
// none.
//
// @decision(DL-256) @decision(DL-023)
func TestTheFlagCompletionsNeverStartAServer(t *testing.T) {
	for _, args := range [][]string{{"fly", "--model", ""}, {"fly", "--repo", ""}, {"fly", "--credentials", ""}, {"credentials", "add", ""}} {
		env := Env{StateDir: t.TempDir(), Spawn: func(context.Context) error { t.Error("a completion spawned a server"); return nil }}
		if got := completions(t, env, args...); len(got) != 0 {
			t.Errorf("%v with no server offers %v", args, got)
		}
	}
}

// A comma-separated list completes its next name, leaving out those
// already given, with or without a space after the comma.
//
// @decision(DL-256)
func TestACommaListCompletesItsNextName(t *testing.T) {
	names := []string{"npm", "maven", "nuget"}
	for typed, want := range map[string]string{
		"":           "npm maven nuget",
		"n":          "npm nuget",
		"npm,":       "npm,maven npm,nuget",
		"npm, nu":    "npm, nuget",
		"npm,nuget,": "npm,nuget,maven",
	} {
		if got := strings.Join(nextInList(typed, names), " "); got != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
}
