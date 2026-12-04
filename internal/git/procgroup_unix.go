//go:build unix

package git

import (
	"os/exec"
	"syscall"
)

// ownGroup puts cmd in a process group of its own, so a hangup or an
// interrupt the terminal sends its foreground group reaches spov, which
// holds it while a landing writes, and not the git that is writing.
//
// @decision(DL-239)
func ownGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}
