package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/opencode"
)

// A missing argument says what to name, the command's form and where to
// find one, for every command that takes a reference.
//
// @decision(DL-251)
func TestAMissingArgumentIsSaidInWords(t *testing.T) {
	for args, want := range map[string]string{
		"attach":               "name a session: spov attach <name|id>; `spov ls` lists them",
		"jobs show":            "name a job: spov jobs show <job>; `spov jobs` lists them",
		"jobs schedule pause":  "name a schedule: spov jobs schedule pause <name>",
		"jobs schedule create": "name the new schedule: spov jobs schedule create <name> [goal]",
		"templates remove":     "name a template: spov templates remove <name>",
		"credentials add":      "name what the credential is for",
	} {
		root := NewRoot(Env{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}})
		root.SetArgs(strings.Fields(args))
		err := root.Execute()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("spov %s: %v, want %q", args, err, want)
		}
	}
	// No command that takes a reference is left with cobra's own words.
	var visit func(c *cobra.Command)
	visit = func(c *cobra.Command) {
		if strings.Contains(c.Use, "<") && c.Args != nil && c.Name() != "stop" {
			if err := c.Args(c, nil); err == nil || strings.Contains(err.Error(), "arg(s)") {
				t.Errorf("`%s` with no argument: %v", c.CommandPath(), err)
			}
		}
		for _, sub := range c.Commands() {
			visit(sub)
		}
	}
	visit(NewRoot(Env{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}))
}

// A job's session name, which `spov ls` shows, is read as the job.
//
// @decision(DL-251)
func TestAJobsSessionNameNamesTheJob(t *testing.T) {
	for in, want := range map[string]string{
		"job-01jex4q8z3v7abcdefghjkmnpq": "01JEX4Q8Z3V7ABCDEFGHJKMNPQ",
		"01JEX4Q8Z3V7ABCDEFGHJKMNPQ":     "01JEX4Q8Z3V7ABCDEFGHJKMNPQ",
		"job-short":                      "job-short",
		"job-01jex4q8z3v7abcdefghjkmnpu": "job-01jex4q8z3v7abcdefghjkmnpu",
	} {
		if got := jobArg(in); got != want {
			t.Errorf("jobArg(%q) = %q, want %q", in, got, want)
		}
	}
}

// fly, resume and attach share their attach flags.
//
// @decision(DL-254)
func TestResumeTakesTheAttachFlagsFlyHas(t *testing.T) {
	root := NewRoot(Env{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}})
	for _, name := range []string{"fly", "resume", "attach"} {
		cmd, _, err := root.Find([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		for _, flag := range []string{"web", "allow-version-mismatch", "plain"} {
			if cmd.Flags().Lookup(flag) == nil {
				t.Errorf("spov %s has no --%s", name, flag)
			}
		}
	}
}

// Without noAllowFlag, resume's client gate is fly's: a major mismatch
// names --allow-version-mismatch, and the flag bridges it.
//
// @decision(DL-254) @decision(DL-035)
func TestTheClientGateNamesTheFlagEveryLaunchHas(t *testing.T) {
	mismatch := opencode.ClientVersionMismatchError{Found: "1.9.0", Want: "2.4.2"}
	if err := clientGate(mismatch, flyOptions{}); err == nil || !strings.Contains(err.Error(), "--allow-version-mismatch") {
		t.Errorf("without the flag: %v", err)
	}
	if err := clientGate(mismatch, flyOptions{AllowVersionMismatch: true}); err != nil {
		t.Errorf("with the flag: %v", err)
	}
}
