//go:build unix

package git

import (
	"context"
	"testing"
)

// A landing's git processes run in a process group of their own, so a
// hangup or interrupt sent to the terminal's group cannot kill one
// mid-write; others keep spov's group.
//
// @decision(DL-239)
func TestALandingsGitRunsInItsOwnProcessGroup(t *testing.T) {
	plain := Command(context.Background(), t.TempDir(), nil, "status")
	if plain.SysProcAttr != nil && plain.SysProcAttr.Setpgid {
		t.Error("a git command outside a landing left spov's process group")
	}
	landed := Command(whileLanding(context.Background()), t.TempDir(), nil, "status")
	if landed.SysProcAttr == nil || !landed.SysProcAttr.Setpgid {
		t.Error("a landing's git command shares spov's process group")
	}
}
