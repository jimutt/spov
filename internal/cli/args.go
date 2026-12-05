package cli

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// argNouns names what a command's argument is, by the command's group,
// and the command that lists them.
var argNouns = map[string][2]string{
	"spov":        {"a session", "spov ls"},
	"jobs":        {"a job", "spov jobs"},
	"schedule":    {"a schedule", "spov jobs schedule"},
	"templates":   {"a template", "spov templates"},
	"credentials": {"a credential", "spov credentials"},
}

// needArgs is cobra's RangeArgs, with a missing argument said in words:
// what to name, the command's form, and where to find one.
//
// @decision(DL-251)
func needArgs(least, most int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) >= least {
			return cobra.RangeArgs(least, most)(cmd, args)
		}
		return missingArg(cmd)
	}
}

func missingArg(cmd *cobra.Command) error {
	form := strings.TrimSpace(cmd.CommandPath() + " " + strings.TrimSpace(strings.TrimPrefix(cmd.Use, cmd.Name())))
	group := ""
	if cmd.Parent() != nil {
		group = cmd.Parent().Name()
	}
	noun, ok := argNouns[group]
	switch {
	case !ok:
		return fmt.Errorf("%s needs an argument: %s", cmd.CommandPath(), form)
	case cmd.Name() == "create":
		return fmt.Errorf("name the new %s: %s", strings.TrimPrefix(noun[0], "a "), form)
	case group == "credentials" && cmd.Name() == "add":
		return fmt.Errorf("name what the credential is for: %s; `spov credentials` lists the platforms and keys this server takes", form)
	}
	return fmt.Errorf("name %s: %s; `%s` lists them", noun[0], form, noun[1])
}

// jobArg is a job command's reference: the job's ID, or its session's
// name job-<id>, which `spov ls` shows, read as that ID.
//
// @decision(DL-251)
func jobArg(ref string) string {
	rest, ok := strings.CutPrefix(ref, "job-")
	if !ok || len(rest) != 26 {
		return ref
	}
	for _, r := range strings.ToUpper(rest) {
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", r) {
			return ref
		}
	}
	return strings.ToUpper(rest)
}

// confirmRemoval asks question on a terminal, default no, unless yes;
// without a terminal it refuses and names --yes. what is the act, for
// that refusal.
//
// @decision(DL-253)
func (e *Env) confirmRemoval(yes bool, question, what string) error {
	if yes {
		return nil
	}
	ok, err := e.confirm(question + " [y/N] ")
	if err != nil {
		return fmt.Errorf("%w; pass --yes to %s", err, what)
	}
	if !ok {
		return errors.New("nothing was changed")
	}
	return nil
}

// upperFirst is s with its first letter a capital, for a detail written
// to follow a colon that is printed as a sentence.
func upperFirst(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+utf8.RuneLen(r):]
	}
	return s
}
