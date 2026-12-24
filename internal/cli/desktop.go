package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/server/client"
)

// desktopStartGrace is how long the desktop app must stay open for its
// closing to end the session.
//
// @decision(DL-268)
const desktopStartGrace = 10 * time.Second

// maxDesktopProfiles bounds the search for a free profile.
const maxDesktopProfiles = 64

// addDesktopFlag registers --desktop against the flags it cannot be
// combined with.
//
// @decision(DL-268) @decision(DL-280)
func addDesktopFlag(cmd *cobra.Command, desktop *bool, excludes ...string) {
	cmd.Flags().BoolVar(desktop, "desktop", false, "open the OpenCode desktop app instead of the terminal TUI")
	for _, other := range excludes {
		cmd.MarkFlagsMutuallyExclusive("desktop", other)
	}
}

// findDesktop checks, before anything is launched, that the desktop app
// can be opened here, finds it and holds a profile for it. Not wanted,
// it is nil.
//
// @decision(DL-268) @decision(DL-270) @decision(DL-240)
func (e *Env) findDesktop(ctx context.Context, cfg config.Config, wanted bool) (*desktopApp, error) {
	if !wanted {
		return nil, nil
	}
	goos := e.DesktopOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if !hasDisplay(goos, e.Environ.Getenv) {
		return nil, errors.New("--desktop needs a graphical display, and neither DISPLAY nor WAYLAND_DISPLAY is set")
	}
	want, _ := expectedOpenCodeVersion(ctx, e, cfg)
	app, err := e.locateDesktop(ctx, cfg, want)
	if errors.Is(err, opencode.ErrDesktopNotFound) {
		return nil, errors.New("the OpenCode desktop app was not found; install it from https://opencode.ai/download," +
			" set desktop.path in your user file to where it is, or use --web")
	}
	if err != nil {
		return nil, err
	}
	profile, err := e.takeDesktopProfile()
	if err != nil {
		return nil, err
	}
	// Said before the launch, while a Ctrl-C still costs nothing.
	if note := uncheckedPlatform(goos); note != "" {
		e.launchWarning(note)
	}
	return &desktopApp{Located: app, profile: profile}, nil
}

// locateDesktop finds the installed desktop app.
//
// @decision(DL-270)
func (e *Env) locateDesktop(ctx context.Context, cfg config.Config, want string) (opencode.Located, error) {
	if e.LocateDesktop != nil {
		return e.LocateDesktop(ctx, want)
	}
	return opencode.DesktopLocator{Configured: cfg.Desktop.Path, HomeDir: e.homeDir(), LookPath: e.LookPath}.Locate(ctx, want)
}

// desktopApp is the desktop app a command is to open, with the profile it
// holds for it. Nil when the command opens something else.
type desktopApp struct {
	opencode.Located
	profile desktopProfile
}

// release lets another session use the app's profile.
func (a *desktopApp) release() {
	if a != nil {
		_ = a.profile.lock.Close()
	}
}

// hasDisplay reports whether a window can be opened. Only Linux says so
// in the environment.
//
// @decision(DL-268)
func hasDisplay(goos string, getenv func(string) string) bool {
	return goos != "linux" || getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}

// uncheckedPlatform is the warning where the app's handling of a
// sandbox's address was never measured, empty where it was.
//
// @decision(DL-280) @decision(DL-277)
func uncheckedPlatform(goos string) string {
	if goos == "linux" || goos == "darwin" {
		return ""
	}
	return "--desktop is checked only on Linux and macOS; here the sandbox's agent may be able to reach this computer's network" +
		" through the app's browser"
}

// warnDesktop warns about an app of another release than the pin.
//
// @decision(DL-270)
func (e *Env) warnDesktop(app *desktopApp, expected, source string) {
	if app == nil || app.Drift <= opencode.PatchDrift {
		return
	}
	version := app.Version
	if version == "" {
		version = "of an unknown version"
	}
	e.launchWarning(fmt.Sprintf("the OpenCode desktop app is %s, and %s %s; an app from another release may not match the server",
		version, source, expected))
}

// openGUI opens the browser, or the desktop app when one was found, on a
// session and returns when the person is done with it. An error means
// the session was not used and is to be left running.
//
// @decision(DL-268) @decision(DL-025)
func (e *Env) openGUI(ctx context.Context, c *client.Client, sess *liveSession, app *desktopApp, conversation string) error {
	// A Ctrl-C before anything opened ends the session as one after it
	// does.
	if ctx.Err() != nil {
		return nil
	}
	if app == nil {
		return runWebSession(ctx, e, sess.URL)
	}
	if conversation == "" {
		var err error
		if conversation, err = c.OpenConversation(ctx, sess.View.ID); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if client.IsUnservedRoute(err) {
				return errors.New("this spov server is too old for --desktop; update it, or use --web")
			}
			return fmt.Errorf("opening a conversation for the desktop app: %w", err)
		}
	}
	// @decision(DL-245) @decision(DL-280)
	e.pauseForWarnings(ctx)
	if ctx.Err() != nil {
		return nil
	}

	_, _ = fmt.Fprint(e.Err, "\nOpening the OpenCode desktop app. Close it, or press Ctrl-C, when you are done.\n")
	// @decision(DL-279)
	if own := filepath.Join(app.profile.dir, "downloads"); !linkDownloads(own, e.downloadsDir()) {
		_, _ = fmt.Fprintf(e.Err, "Files you download in it are saved in %s\n", own)
	}
	run := e.RunDesktop
	if run == nil {
		run = func(ctx context.Context, d opencode.Desktop) (opencode.DesktopExit, error) { return d.Run(ctx) }
	}
	exit, err := run(ctx, opencode.Desktop{
		BinaryPath: app.Path, ServerURL: sess.URL, Session: conversation,
		ProfileDir: app.profile.dir, LogPath: app.profile.log,
		// Said at once, since a second Ctrl-C would end spov before the
		// sync-back and the stop.
		Closing: func() { _, _ = fmt.Fprintln(e.Err, "\nClosing the desktop app...") },
	})
	if err != nil {
		return err
	}
	if !exit.Interrupted && exit.Ran < desktopStartGrace {
		msg := fmt.Sprintf("the desktop app closed after %s, so the session was left running", humanDuration(exit.Ran))
		if exit.LastLine != "" {
			msg += "; it last said: " + printableLine(exit.LastLine)
		}
		return errors.New(msg)
	}
	if !exit.Interrupted && exit.Code != 0 {
		e.sayLine(fmt.Sprintf("The desktop app ended with an error (exit code %d); its output is in %s", exit.Code, app.profile.log))
	}
	return nil
}

// desktopProfile is a profile of the desktop app that this process holds.
//
// @decision(DL-271)
type desktopProfile struct {
	dir, log string
	lock     *os.File
}

// takeDesktopProfile holds the first profile no other spov is using,
// creating it when there is none.
//
// @decision(DL-271)
func (e *Env) takeDesktopProfile() (desktopProfile, error) {
	data := e.dataDir()
	if data == "" {
		return desktopProfile{}, errors.New("no data directory for the desktop app's profile: set HOME or XDG_DATA_HOME")
	}
	root := filepath.Join(data, "desktop")
	for n := 1; n <= maxDesktopProfiles; n++ {
		dir := filepath.Join(root, strconv.Itoa(n))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return desktopProfile{}, fmt.Errorf("the desktop app's profile: %w", err)
		}
		lock, err := os.OpenFile(dir+".lock", os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return desktopProfile{}, fmt.Errorf("the desktop app's profile: %w", err)
		}
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return desktopProfile{dir: dir, log: dir + ".log", lock: lock}, nil
		}
		_ = lock.Close()
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return desktopProfile{}, fmt.Errorf("the desktop app's profile: %w", err)
		}
	}
	return desktopProfile{}, fmt.Errorf("all %d desktop app profiles under %s are in use", maxDesktopProfiles, root)
}

// downloadsDir is the user's own download folder, "" when there is none:
// what the desktop's user-dirs.dirs names, else Downloads in the home
// folder.
//
// @decision(DL-279)
func (e *Env) downloadsDir() string {
	home := e.homeDir()
	if home == "" {
		return ""
	}
	config := e.Environ.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	dirs := []string{filepath.Join(home, "Downloads")}
	if data, err := os.ReadFile(filepath.Join(config, "user-dirs.dirs")); err == nil {
		// The home folder itself is how that file says there is none.
		if dir := userDownloads(string(data), home); dir != "" && dir != filepath.Clean(home) {
			dirs = append([]string{dir}, dirs...)
		}
	}
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

// userDownloads reads XDG_DOWNLOAD_DIR from a user-dirs.dirs file, whose
// values are quoted and absolute or under $HOME.
func userDownloads(file, home string) string {
	// A shell reads the file, so the last assignment counts.
	all := downloadDirLine.FindAllStringSubmatch(file, -1)
	if len(all) == 0 {
		return ""
	}
	value := shellEscape.ReplaceAllString(all[len(all)-1][1], "$1")
	if rest, under := strings.CutPrefix(value, "$HOME"); under && (rest == "" || rest[0] == '/') {
		value = home + rest
	}
	if !filepath.IsAbs(value) {
		return ""
	}
	return filepath.Clean(value)
}

var (
	downloadDirLine = regexp.MustCompile(`(?m)^[ \t]*XDG_DOWNLOAD_DIR="((?:[^"\\\n]|\\.)*)"`)
	shellEscape     = regexp.MustCompile(`\\(.)`)
)

// linkDownloads makes a profile's download folder a link to the user's,
// and reports whether it is one. With no such folder an older link is
// removed, so the app makes a folder of its own again. Anything but a link
// or an empty folder is left as it is.
//
// @decision(DL-279)
func linkDownloads(own, user string) bool {
	info, err := os.Lstat(own)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return false
	case info.Mode()&os.ModeSymlink != 0:
		if to, err := os.Readlink(own); err == nil && user != "" && to == user {
			return true
		}
		if os.Remove(own) != nil {
			return false
		}
	case !info.IsDir() || user == "" || os.Remove(own) != nil:
		return false
	}
	return user != "" && os.Symlink(user, own) == nil
}
