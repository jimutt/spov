//go:build !unix

package git

import "os/exec"

// ownGroup leaves cmd as it is where a terminal does not signal a group.
func ownGroup(*exec.Cmd) {}
