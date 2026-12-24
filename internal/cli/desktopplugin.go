package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/desktopplugin"
)

const installPluginCommand = "spov desktop-plugin install"

// newDesktopPluginCmd installs spov's plugin in the OpenCode desktop app.
//
// @decision(DL-285) @decision(DL-281)
func newDesktopPluginCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "desktop-plugin",
		Short: "Add spov to your OpenCode desktop app",
		Long: "Installs, checks and removes spov's plugin for the OpenCode desktop app. It adds a list of your" +
			" sandboxes to the app, sends the project you have open to a sandbox, and brings its work back.",
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "install",
			Short: "Install the plugin, or replace it with this spov's",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				dir, err := env.pluginDir()
				if err != nil {
					return err
				}
				spov, err := env.commandPath()
				if err != nil {
					return err
				}
				if err := desktopplugin.Install(dir, spov); err != nil {
					return pluginError(err)
				}
				_, err = fmt.Fprintf(env.Out, "Installed the spov plugin in %s.\n"+
					"OpenCode asks you to allow it the next time it starts. It asks for the right to run programs, which is how the plugin runs spov.\n", dir)
				return err
			},
		},
		&cobra.Command{
			Use:   "remove",
			Short: "Remove the plugin",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				dir, err := env.pluginDir()
				if err != nil {
					return err
				}
				removed, err := desktopplugin.Remove(dir)
				if err != nil {
					return pluginError(err)
				}
				if !removed {
					_, err = fmt.Fprintln(env.Out, "The spov plugin is not installed.")
					return err
				}
				_, err = fmt.Fprintf(env.Out, "Removed the spov plugin from %s. It is gone once OpenCode restarts.\n", dir)
				return err
			},
		},
		newPluginStatusCmd(env),
	)
	return cmd
}

// PluginStatusView is what `spov desktop-plugin status --json` prints. The
// installed plugin reads it, so its fields may only grow.
//
// @decision(DL-285)
type PluginStatusView struct {
	Installed bool   `json:"installed"`
	Current   bool   `json:"current"`
	Path      string `json:"path"`
	Spov      string `json:"spov,omitempty"`
}

func newPluginStatusCmd(env *Env) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Say whether the plugin is installed and up to date",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := env.pluginDir()
			if err != nil {
				return err
			}
			st, err := desktopplugin.Read(dir)
			if err != nil {
				return pluginError(err)
			}
			if asJSON {
				return writeJSON(env.Out, PluginStatusView{Installed: st.Installed, Current: st.Current, Path: dir, Spov: st.Spov})
			}
			line := "The spov plugin is not installed. `" + installPluginCommand + "` installs it."
			switch {
			case st.Installed && st.Current:
				line = "The spov plugin is installed and up to date, in " + dir + "."
			case st.Installed:
				line = "The spov plugin is installed, but not the one this spov has. `" + installPluginCommand + "` replaces it."
			}
			_, err = fmt.Fprintln(env.Out, line)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the status as JSON, and nothing else on stdout")
	return cmd
}

func pluginError(err error) error {
	if errors.Is(err, desktopplugin.ErrForeign) {
		return fmt.Errorf("%w; move it away first", err)
	}
	return err
}

func (e *Env) goos() string {
	if e.DesktopOS != "" {
		return e.DesktopOS
	}
	return runtime.GOOS
}

// pluginDir is where the desktop app looks for spov's plugin. The app's
// folder and what its browser reaches are checked on Linux and macOS.
//
// @decision(DL-285) @decision(DL-286)
func (e *Env) pluginDir() (string, error) {
	switch e.goos() {
	case "linux":
	case "darwin":
		home := e.homeDir()
		if home == "" {
			return "", errors.New("no home directory to install the plugin in: set HOME")
		}
		return desktopplugin.MacDir(home), nil
	default:
		return "", errors.New("the desktop plugin works only on Linux and macOS")
	}
	data := e.Environ.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home := e.homeDir()
		if home == "" {
			return "", errors.New("no data directory to install the plugin in: set HOME or XDG_DATA_HOME")
		}
		data = filepath.Join(home, ".local", "share")
	}
	return desktopplugin.Dir(data), nil
}

// commandPath is the running spov by the path it was called by, links
// kept: a Homebrew upgrade moves what the link leads to.
//
// @decision(DL-285)
func (e *Env) commandPath() (string, error) {
	if e.CommandPath != nil {
		return e.CommandPath()
	}
	called := os.Args[0]
	if !strings.ContainsRune(called, filepath.Separator) {
		look := e.LookPath
		if look == nil {
			look = exec.LookPath
		}
		if found, err := look(called); err == nil {
			called = found
		}
	}
	if path, err := filepath.Abs(called); err == nil {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return e.executable()
}

// finishPlugin refreshes an installed desktop plugin after an update, and
// is nil when none is installed. The refreshed copy runs the spov the old
// one did, while that is still there.
//
// @decision(DL-285) @decision(DL-200)
func (e *Env) finishPlugin() *FinishStep {
	dir, err := e.pluginDir()
	if err != nil {
		return nil
	}
	st, err := desktopplugin.Read(dir)
	if err != nil || !st.Installed {
		return nil
	}
	if st.Current {
		return &FinishStep{State: "present", Detail: "the desktop plugin is up to date"}
	}
	spov := st.Spov
	if info, err := os.Stat(spov); !filepath.IsAbs(spov) || err != nil || !info.Mode().IsRegular() {
		if spov, err = e.commandPath(); err != nil {
			return &FinishStep{State: "failed", Detail: fmt.Sprintf("the desktop plugin was not updated: %v", err)}
		}
	}
	if err := desktopplugin.Install(dir, spov); err != nil {
		return &FinishStep{State: "failed", Detail: fmt.Sprintf("the desktop plugin was not updated: %v", err)}
	}
	return &FinishStep{State: "installed", Detail: "updated the desktop plugin; OpenCode asks to allow it again when it next starts"}
}

// mentionDesktopPlugin names the plugin's command after a ready init,
// where the desktop app is installed and the plugin is not.
//
// @decision(DL-285)
func (r *initRun) mentionDesktopPlugin(ctx context.Context) {
	dir, err := r.env.pluginDir()
	if err != nil {
		return
	}
	if st, err := desktopplugin.Read(dir); err != nil || st.Installed {
		return
	}
	if _, err := r.env.locateDesktop(ctx, r.cfg, r.cfg.OpenCode.Version); err != nil {
		return
	}
	r.out(r.st.prose(2, roleDim, "In your OpenCode desktop app: `"+installPluginCommand+"` adds spov to it")...)
}
