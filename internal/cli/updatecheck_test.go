package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/selfupdate"
	"github.com/jimutt/spov/internal/server/client"
)

// checkFixture is a release build at installed, on a terminal, with a
// releases page whose latest is latest, counting the times it is asked.
type checkFixture struct {
	env   *Env
	out   *bytes.Buffer
	err   *bytes.Buffer
	asked *atomic.Int32
}

func newCheckFixture(t *testing.T, installed, latest string) *checkFixture {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Location", "/jimutt/spov/releases/tag/v"+latest)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	f := &checkFixture{out: &bytes.Buffer{}, err: &bytes.Buffer{}, asked: &asked}
	f.env = &Env{
		Out: f.out, Err: f.err,
		Environ:          config.MapEnv{Vars: map[string]string{"XDG_CONFIG_HOME": t.TempDir()}},
		StateDir:         t.TempDir(),
		BuildVersion:     installed,
		Executable:       func() (string, error) { return "/home/me/.local/bin/spov", nil },
		ReleasesURL:      srv.URL + "/jimutt/spov/releases",
		StderrIsTerminal: func() bool { return true },
	}
	return f
}

func (f *checkFixture) version(t *testing.T) {
	t.Helper()
	f.out.Reset()
	f.err.Reset()
	root := NewRoot(*f.env)
	root.SetArgs([]string{"version"})
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// spov version asks once a day and names a newer release.
//
// @decision(DL-198)
func TestVersionNamesANewerReleaseAndAsksOnceADay(t *testing.T) {
	f := newCheckFixture(t, "0.11.0", "0.11.2")
	f.version(t)
	if got := strings.TrimSpace(f.err.String()); got != "spov 0.11.2 is available (you have 0.11.0): spov update" {
		t.Errorf("stderr: %q", got)
	}
	if !strings.HasPrefix(f.out.String(), "spov ") || strings.Count(f.out.String(), "\n") != 1 {
		t.Errorf("stdout is not the version line alone: %q", f.out)
	}
	f.version(t)
	if n := f.asked.Load(); n != 1 {
		t.Errorf("asked %d times in a day", n)
	}
	if !strings.Contains(f.err.String(), "0.11.2 is available") {
		t.Errorf("the cached answer was not said: %q", f.err)
	}
	if _, err := os.Stat(filepath.Join(f.env.StateDir, selfupdate.CheckFile)); err != nil {
		t.Error(err)
	}
}

func TestNothingIsSaidAtTheLatestRelease(t *testing.T) {
	f := newCheckFixture(t, "0.11.2", "0.11.2")
	f.version(t)
	if f.err.Len() != 0 || f.asked.Load() != 1 {
		t.Errorf("stderr %q after %d requests", f.err, f.asked.Load())
	}
}

// Off means no request at all.
//
// @decision(DL-198)
func TestWhenTheCheckIsOffNothingIsAsked(t *testing.T) {
	for name, change := range map[string]func(*checkFixture){
		"the setting":    func(f *checkFixture) { f.env.Environ.(config.MapEnv).Vars["SPOV_UPDATES_CHECK"] = "false" },
		"CI":             func(f *checkFixture) { f.env.Environ.(config.MapEnv).Vars["CI"] = "true" },
		"a pipe":         func(f *checkFixture) { f.env.StderrIsTerminal = func() bool { return false } },
		"a source build": func(f *checkFixture) { f.env.BuildVersion = "dev" },
		"a snapshot":     func(f *checkFixture) { f.env.BuildVersion = "0.11.1-SNAPSHOT-abcdef1" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newCheckFixture(t, "0.11.0", "0.11.2")
			change(f)
			f.version(t)
			if f.asked.Load() != 0 || f.err.Len() != 0 {
				t.Errorf("asked %d times, said %q", f.asked.Load(), f.err)
			}
		})
	}
}

func TestAHomebrewInstallIsToldToUpgradeTheCask(t *testing.T) {
	f := newCheckFixture(t, "0.11.0", "0.11.2")
	f.env.Executable = func() (string, error) { return "/opt/homebrew/Caskroom/spov/0.11.0/spov", nil }
	f.version(t)
	if !strings.Contains(f.err.String(), ": brew upgrade --cask spov") {
		t.Errorf("stderr: %q", f.err)
	}
}

// fly says what an earlier run learned when its view closes, and asks
// again in the background only when that answer is a day old.
//
// @decision(DL-198)
func TestFlySaysAnEarlierAnswerAndAsksAgainInTheBackground(t *testing.T) {
	f := newCheckFixture(t, "0.11.0", "0.11.3")
	now := time.Now()
	f.env.Now = func() time.Time { return now }
	write := func(c selfupdate.Checked) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.env.StateDir, selfupdate.CheckFile), []byte(`{"latest":"`+c.Latest+`","at":"`+c.At.Format(time.RFC3339)+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(selfupdate.Checked{Latest: "0.11.2", At: now.Add(-time.Hour)})
	f.env.startUpdateCheck(t.Context())
	if f.env.updateCheckDone != nil || f.asked.Load() != 0 {
		t.Error("a fresh answer was asked again")
	}
	closeView(f.env)
	closeView(f.env)
	if got := f.err.String(); strings.Count(got, "spov 0.11.2 is available (you have 0.11.0): spov update") != 1 {
		t.Errorf("stderr: %q", got)
	}

	write(selfupdate.Checked{Latest: "0.11.2", At: now.Add(-25 * time.Hour)})
	f.env.startUpdateCheck(t.Context())
	if f.env.updateCheckDone == nil {
		t.Fatal("a stale answer was not asked again")
	}
	<-f.env.updateCheckDone
	if got := selfupdate.ReadChecked(f.env.StateDir); got.Latest != "0.11.3" {
		t.Errorf("the background check cached %+v", got)
	}
}

func TestVersionSaysWhichBuildAHostedServerRuns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"user_id":"u","org_id":"o","server_version":"0.10.2","quota":{}}`))
	}))
	t.Cleanup(srv.Close)
	f := newCheckFixture(t, "0.11.0", "0.11.0")
	f.env.Environ.(config.MapEnv).Vars["SPOV_SERVER"] = srv.URL
	f.env.Environ.(config.MapEnv).Vars["SPOV_UPDATES_CHECK"] = "false"
	f.env.Client = client.New(srv.URL, "tok")
	f.version(t)
	if got := strings.TrimSpace(f.err.String()); got != "the server runs 0.10.2 (this spov is 0.11.0)" {
		t.Errorf("stderr: %q", got)
	}
}
