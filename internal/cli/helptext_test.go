package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Every command's help is free of pflag's artefacts: a backtick in a
// flag's usage makes pflag print the quoted words as the flag's value
// placeholder, and every boolean flag would otherwise read
// --flag[=true|false].
//
// @decision(DL-023)
func TestHelpShowsNoFlagArtefacts(t *testing.T) {
	root := NewRoot(Env{})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if strings.Contains(f.Usage, "`") {
				t.Errorf("%s --%s: a backtick in its usage becomes the value's placeholder: %q", c.CommandPath(), f.Name, f.Usage)
			}
		})
		var out bytes.Buffer
		c.SetOut(&out)
		if err := c.Usage(); err != nil {
			t.Errorf("%s: %v", c.CommandPath(), err)
		}
		if strings.Contains(out.String(), boolSuffix) {
			t.Errorf("%s help shows %s:\n%s", c.CommandPath(), boolSuffix, out.String())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
}
