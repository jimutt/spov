//go:build unix

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestSignalHelper is the child of the tests below; it does nothing on
// its own. SPOV_SIGNAL_HELPER says which case it plays.
func TestSignalHelper(t *testing.T) {
	mode := os.Getenv("SPOV_SIGNAL_HELPER")
	if mode == "" {
		t.Skip("run by the signal tests")
	}
	if mode == "nohup" {
		signal.Ignore(syscall.SIGHUP)
	}
	ctx, _, handedBack := interruptContext(mode != "serve")
	self := os.Getpid()
	// A closing terminal sends its hangups back to back.
	_ = syscall.Kill(self, syscall.SIGHUP)
	_ = syscall.Kill(self, syscall.SIGHUP)
	select {
	case <-ctx.Done():
		fmt.Println("unwinding")
	case <-time.After(500 * time.Millisecond):
		fmt.Println("not cancelled")
		os.Exit(0)
	}
	<-handedBack
	_ = syscall.Kill(self, syscall.SIGHUP)
	time.Sleep(100 * time.Millisecond)
	fmt.Println("survived the hangups")
	_ = syscall.Kill(self, syscall.SIGINT)
	time.Sleep(3 * time.Second)
	fmt.Println("the second interrupt was swallowed")
	os.Exit(0)
}

func runSignalHelper(t *testing.T, mode string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSignalHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), "SPOV_SIGNAL_HELPER="+mode)
	out, err := cmd.Output()
	return string(out), err
}

func killedBy(err error, sig syscall.Signal) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.Sys().(syscall.WaitStatus).Signal() == sig
}

// A hangup unwinds a command as Ctrl-C does, the further hangups a
// closing terminal sends do not cut the cleanup short, and a second
// Ctrl-C ends the process.
//
// @decision(DL-239)
func TestAHangupUnwindsAndOnlyASecondInterruptEnds(t *testing.T) {
	out, err := runSignalHelper(t, "cli")
	if !strings.Contains(out, "unwinding") || !strings.Contains(out, "survived the hangups") || strings.Contains(out, "swallowed") {
		t.Errorf("helper said %q", out)
	}
	if !killedBy(err, syscall.SIGINT) {
		t.Errorf("helper ended with %v, want killed by the second interrupt", err)
	}
}

// Under nohup a hangup stays ignored; and `spov serve` keeps every later
// signal for its orderly shutdown.
//
// @decision(DL-239)
func TestNohupAndServeKeepTheirSignals(t *testing.T) {
	if out, _ := runSignalHelper(t, "nohup"); !strings.Contains(out, "not cancelled") {
		t.Errorf("under nohup a hangup cancelled the command: %q", out)
	}
	out, err := runSignalHelper(t, "serve")
	if !strings.Contains(out, "swallowed") || err != nil {
		t.Errorf("serve's second interrupt: %q, %v; want it kept", out, err)
	}
	for args, want := range map[string]bool{"fly": true, "--server x fly": true, "serve --local": false, "": true} {
		if got := handsSignalsBack(strings.Fields(args)); got != want {
			t.Errorf("handsSignalsBack(%q) = %v", args, got)
		}
	}
}
