package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What the two programs print for --version, recorded from 2.6.7 and
// 2.6.5. Re-check both on an OpenCode bump.
//
// @decision(DL-270)
const (
	desktopVersionOutput = "opencode-rune 2.6.7 (stable)\n"
	cliVersionOutput     = "opencode v2.6.5\n"
)

func TestTheDesktopAppIsToldFromTheCLIByItsVersionOutput(t *testing.T) {
	for _, tt := range []struct {
		out, version string
		ok           bool
	}{
		{desktopVersionOutput, "2.6.7", true},
		{"a notice\nopencode-rune v2.7.0\n", "2.7.0", true},
		{"opencode-rune\n", "", true},
		{cliVersionOutput, "", false},
		{"2.6.7\n", "", false},
		{"", "", false},
	} {
		got, ok := parseDesktopVersion(tt.out)
		if got != tt.version || ok != tt.ok {
			t.Errorf("parseDesktopVersion(%q) = %q, %v", tt.out, got, ok)
		}
	}
}

// @decision(DL-270) @decision(DL-286)
func TestTheDesktopAppIsFoundWhereItIsInstalled(t *testing.T) {
	const app, cli = desktopVersionOutput, cliVersionOutput
	mac := "Applications/OpenCode.app/Contents/MacOS/OpenCode"
	for name, tt := range map[string]struct {
		goos, configured string
		installed        map[string]string
		onPath           string
		want             string
		err              string
	}{
		"on PATH first":              {goos: "linux", onPath: "/p/opencode-desktop", installed: map[string]string{"/p/opencode-desktop": app, "/usr/bin/opencode": app}, want: "/p/opencode-desktop"},
		"the Linux package":          {goos: "linux", installed: map[string]string{"/usr/bin/opencode": app}, want: "/usr/bin/opencode"},
		"the CLI under that name":    {goos: "linux", installed: map[string]string{"/usr/bin/opencode": cli}, err: "no OpenCode desktop app found"},
		"past an impostor on PATH":   {goos: "linux", onPath: "/p/opencode-desktop", installed: map[string]string{"/p/opencode-desktop": cli, "/usr/bin/opencode": app}, want: "/usr/bin/opencode"},
		"macOS":                      {goos: "darwin", installed: map[string]string{"/" + mac: app}, want: "/" + mac},
		"macOS, the user's own":      {goos: "darwin", installed: map[string]string{"/home/u/" + mac: app}, want: "/home/u/" + mac},
		"not Linux's place on macOS": {goos: "darwin", installed: map[string]string{"/usr/bin/opencode": app}, err: "no OpenCode desktop app found"},
		"configured":                 {goos: "linux", configured: "~/oc", installed: map[string]string{"/home/u/oc": app, "/usr/bin/opencode": app}, want: "/home/u/oc"},
		"configured wrongly":         {goos: "linux", configured: "/x", installed: map[string]string{"/x": cli, "/usr/bin/opencode": app}, err: "desktop.path: /x is not"},
		"configured and missing":     {goos: "linux", configured: "/gone", installed: map[string]string{"/usr/bin/opencode": app}, err: "desktop.path"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := DesktopLocator{
				Configured: tt.configured, HomeDir: "/home/u", GOOS: tt.goos,
				LookPath: func(name string) (string, error) {
					if name != DesktopBinaryName || tt.onPath == "" {
						return "", os.ErrNotExist
					}
					return tt.onPath, nil
				},
				VersionOutput: func(_ context.Context, path string) (string, error) {
					if out, ok := tt.installed[path]; ok {
						return out, nil
					}
					return "", os.ErrNotExist
				},
			}.Locate(context.Background(), "2.6.5")
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || got.Path != tt.want || got.Version != "2.6.7" || got.Drift != PatchDrift {
				t.Errorf("found %+v, %v; want %s", got, err, tt.want)
			}
		})
	}
}

// The Linux package's /usr/bin/opencode is the desktop app, which is no
// TUI client.
//
// @decision(DL-270) @decision(DL-035)
func TestTheClientLocatorSkipsTheDesktopApp(t *testing.T) {
	dir := t.TempDir()
	app := writeProgram(t, filepath.Join(dir, "app"), "echo 'opencode-rune 2.6.7 (stable)'")
	l := Locator{LookPath: func(string) (string, error) { return app, nil }}
	_, err := l.Locate(context.Background(), "2.6.5")
	if !errors.Is(err, ErrBinaryNotFound) || !strings.Contains(err.Error(), "desktop app") {
		t.Errorf("err = %v, want no client found and why", err)
	}
	if strings.Contains(err.Error(), "(stable)") || strings.Contains(err.Error(), "%!") {
		t.Errorf("a confusing message: %v", err)
	}

	home := filepath.Join(dir, "home")
	cli := writeProgram(t, filepath.Join(home, InstallDir, BinaryName), "echo 'opencode v2.6.4'")
	l.HomeDir = home
	if got, err := l.Locate(context.Background(), "2.6.5"); err != nil || got.Path != cli {
		t.Errorf("found %+v, %v; want the CLI beside it", got, err)
	}
}

func writeProgram(t *testing.T, path, script string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// @decision(DL-268) @decision(DL-271)
func TestTheDesktopAppIsStartedOnTheSessionInSpovsProfile(t *testing.T) {
	d := Desktop{
		BinaryPath: "/app", ServerURL: "http://127.0.0.1:9", Session: "ses_1", ProfileDir: "/data/desktop/1",
		Environ: []string{"PATH=/bin", "OPENCODE_SERVER_PASSWORD=x", "OPENCODE_PASSWORD=x", "OPENCODE_SERVER_URL=http://other",
			"RUNE_DIRS_ROOT=/elsewhere", "RUNE_GPU_BACKEND=x", "HTTP_PROXY=http://corp:1", "NO_PROXY=localhost,.corp"},
	}
	cmd, err := d.Command()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/app", "--server", "http://[::ffff:127.0.0.1]:9", "--session", "ses_1"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("args = %v", cmd.Args)
	}
	if want := []string{"PATH=/bin", "HTTP_PROXY=http://corp:1", "NO_PROXY=[::ffff:127.0.0.1],localhost,.corp",
		"no_proxy=[::ffff:127.0.0.1],localhost,.corp", "RUNE_DIRS_ROOT=/data/desktop/1"}; !slices.Equal(cmd.Env, want) {
		t.Errorf("env = %v, want %v", cmd.Env, want)
	}
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Error("the terminal's Ctrl-C would reach the app")
	}
	for name, broken := range map[string]func(*Desktop){
		"binary":  func(d *Desktop) { d.BinaryPath = "" },
		"server":  func(d *Desktop) { d.ServerURL = "" },
		"session": func(d *Desktop) { d.Session = "" },
		"profile": func(d *Desktop) { d.ProfileDir = "" },
		// The app takes these for this computer, or they are not the proxy.
		//
		// @decision(DL-277)
		"port":           func(d *Desktop) { d.ServerURL = "http://127.0.0.1" },
		"mapped address": func(d *Desktop) { d.ServerURL = "http://localhost:9" },
		"proxy address":  func(d *Desktop) { d.ServerURL = "https://sandbox.example:9" },
	} {
		b := d
		broken(&b)
		if _, err := b.Command(); err == nil {
			t.Errorf("no %s was accepted", name)
		}
	}
}

func desktopScript(t *testing.T, script string) Desktop {
	t.Helper()
	dir := t.TempDir()
	return Desktop{
		BinaryPath: writeProgram(t, filepath.Join(dir, "app"), script), ServerURL: "http://127.0.0.1:9", Session: "ses_1",
		ProfileDir: dir, LogPath: filepath.Join(dir, "log"),
	}
}

func TestTheDesktopAppsExitIsReported(t *testing.T) {
	d := desktopScript(t, "echo first; echo 'no display' >&2; exit 3")
	if err := os.WriteFile(d.LogPath, []byte("from an earlier launch, and longer than this one's output\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exit, err := d.Run(context.Background())
	if err != nil || exit.Code != 3 || exit.Interrupted || exit.LastLine != "no display" || exit.Ran <= 0 {
		t.Errorf("exit = %+v, %v", exit, err)
	}
	quiet, err := desktopScript(t, "exit 0").Run(context.Background())
	if err != nil || quiet.Code != 0 || quiet.LastLine != "" {
		t.Errorf("a quiet exit = %+v, %v", quiet, err)
	}
	d.BinaryPath = filepath.Join(d.ProfileDir, "gone")
	if _, err := d.Run(context.Background()); err == nil {
		t.Error("a missing program started")
	}
}

// An interrupt closes the app, and one that will not close is killed.
//
// @decision(DL-268)
func TestAnInterruptClosesTheDesktopApp(t *testing.T) {
	for name, script := range map[string]string{
		"asked":  "trap 'echo closing; exit 0' TERM; echo up; while :; do sleep 0.02; done",
		"killed": "exec 2>/dev/null; trap '' TERM; echo up; while :; do sleep 0.02; done",
	} {
		t.Run(name, func(t *testing.T) {
			d := desktopScript(t, script)
			d.CloseGrace = 2 * time.Second
			if name == "killed" {
				d.CloseGrace = 50 * time.Millisecond
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				for {
					if b, _ := os.ReadFile(d.LogPath); strings.Contains(string(b), "up") {
						cancel()
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
			said := false
			d.Closing = func() { said = true }
			exit, err := d.Run(ctx)
			if err != nil || !exit.Interrupted || !said {
				t.Fatalf("exit = %+v, %v; said it was closing: %v", exit, err, said)
			}
			if want := map[string]string{"asked": "closing", "killed": "up"}[name]; exit.LastLine != want {
				t.Errorf("the app last said %q, want %q", exit.LastLine, want)
			}
		})
	}
}
