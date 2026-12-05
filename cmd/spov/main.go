// Command spov launches OpenCode sessions in on-demand Modal sandboxes.
//
// @decision(DL-001)
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/jimutt/spov/internal/cli"
	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/credentials"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run wires the command tree to the real process and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	return exitStatus(execute(args, stdout, stderr), stderr)
}

// exitStatus reports err on stderr and returns the exit code. A command
// that exits by an outcome names its own code; every other error is 1.
// The text is printed with its control characters made visible, since an
// error can quote a sandbox.
//
// @decision(DL-103) @decision(DL-136)
func exitStatus(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var exit *cli.ExitError
	if errors.As(err, &exit) {
		if exit.Err != nil {
			_, _ = fmt.Fprintln(stderr, "spov: "+cli.Printable(exit.Err.Error()))
		}
		return exit.Code
	}
	_, _ = fmt.Fprintln(stderr, "spov: "+cli.Printable(err.Error()))
	return 1
}

// interactiveSelector returns the repository picker only when there is a
// terminal to drive it. The picker reads /dev/tty rather than stdin, so
// stdin being a character device is not enough: a run under `< /dev/null`
// would otherwise fail with an opaque TTY error instead of spov's own
// message.
//
// @decision(DL-023)
func interactiveSelector() func([]cli.RepoChoice) ([]cli.RepoChoice, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	_ = tty.Close()
	return cli.SelectReposInteractively
}

// interruptContext is cancelled by the first Ctrl-C, termination or
// hangup (the terminal closed). A sandbox bills for its whole lifetime,
// so that signal must unwind the launch rather than kill the process,
// letting `fly` sync back and terminate what it created.
//
// With handBack, Ctrl-C and termination are then handed back, so a
// second one ends the process and the user is never stuck on a cleanup
// that is itself hanging. A hangup never is: a closing terminal sends
// more than one, and nobody at a closed terminal can mean the second.
// Its catcher is registered first and kept, so no later hangup finds the
// default action. A hangup the process was started ignoring (nohup)
// stays ignored. The returned channel closes once the signals are handed
// back, or the context is done without handBack.
//
// @decision(DL-239)
func interruptContext(handBack bool) (context.Context, context.CancelFunc, <-chan struct{}) {
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	var hup chan os.Signal
	if !signal.Ignored(syscall.SIGHUP) {
		hup = make(chan os.Signal, 1)
		signal.Notify(hup, syscall.SIGHUP)
		sigs = append(sigs, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), sigs...)
	handedBack := make(chan struct{})
	go func() {
		<-ctx.Done()
		if handBack {
			stop()
		}
		close(handedBack)
	}()
	return ctx, func() {
		stop()
		if hup != nil {
			signal.Stop(hup)
		}
	}, handedBack
}

// handsSignalsBack reports whether a second signal may end this command:
// not for `spov serve`, whose orderly shutdown (draining streams,
// closing the journal) must not be cut by a second stop request.
//
// @decision(DL-239)
func handsSignalsBack(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a != "serve"
		}
	}
	return true
}

func execute(args []string, stdout, stderr io.Writer) error {
	wd, err := os.Getwd()
	if err != nil {
		return err
	}

	ctx, stop, _ := interruptContext(handsSignalsBack(args))
	defer stop()

	env := cli.Env{
		Out:     stdout,
		Err:     stderr,
		Environ: config.OSEnv{},
		Workdir: wd,
		Stdin:   os.Stdin,
		// Only offer the picker on a real terminal: piped or scripted
		// runs must fail with a clear message rather than hang on a
		// prompt nobody can answer.
		SelectRepos: interactiveSelector(),
	}
	// The store is created but not probed here: FallbackStore only talks
	// to the keyring on first use, so commands needing no secrets pay
	// nothing.
	if userPath, err := config.UserConfigPath(config.OSEnv{}); err == nil {
		env.Credentials = credentials.Default(credentials.ConfigDir(userPath), stderr)
	}

	root := cli.NewRoot(env)
	root.SetArgs(args)
	return root.ExecuteContext(ctx)
}
