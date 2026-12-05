package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/server/client"
)

// expiryServer serves one report job, with files_expired_at when stamp
// is set, and answers its file endpoint with fileStatus.
func expiryServer(t *testing.T, stamp string, fileStatus int, fileReads *atomic.Int32) *client.Client {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/file") {
			fileReads.Add(1)
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(fileStatus)
			_, _ = fmt.Fprintf(w, `{"status":%d,"title":"Gone","detail":"this job's files expired"}`, fileStatus)
			return
		}
		expired := ""
		if stamp != "" {
			expired = `,"files_expired_at":"` + stamp + `"`
		}
		_, _ = fmt.Fprintf(w, `{"id":"job_1","session_id":"s","kind":"report","state":"succeeded","goal":"g",`+
			`"created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-03T10:00:00Z"%s,"deliverables":[`+
			`{"kind":"report","status":"verified","path":"r.md","title":"r"}]}`, expired)
	}))
	t.Cleanup(api.Close)
	return client.New(api.URL, "tok")
}

// A report of a job whose files expired is never asked for: the command
// says when they expired and fails. One that expires between the job's
// read and the file's is worded the same, without the date.
//
// @decision(DL-235)
func TestReportSaysTheFilesExpired(t *testing.T) {
	var reads atomic.Int32
	c := expiryServer(t, "2026-12-03T10:00:00Z", http.StatusGone, &reads)
	for _, args := range [][]string{{"jobs", "report", "job_1"}, {"jobs", "report", "job_1", "r.md", "--save", t.TempDir()}} {
		_, _, err := runWith(t, Env{Client: c}, args...)
		// In the CLI's one date form (DL-252).
		want := "the reports of job job_1 expired on " + formatDate(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), time.Now())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if n := reads.Load(); n != 0 {
		t.Errorf("an expired job's file was asked for %d times", n)
	}

	c = expiryServer(t, "", http.StatusGone, &reads)
	if _, _, err := runWith(t, Env{Client: c}, "jobs", "report", "job_1"); err == nil ||
		!strings.Contains(err.Error(), "the reports of job job_1 expired under the server's report retention") {
		t.Errorf("a 410 from the file endpoint: %v", err)
	}
}

// @decision(DL-235)
func TestJobsShowSaysWhenTheFilesExpired(t *testing.T) {
	var reads atomic.Int32
	out, _, err := runWith(t, Env{Client: expiryServer(t, "2026-12-03T10:00:00Z", http.StatusGone, &reads)}, "jobs", "show", "job_1")
	if err != nil {
		t.Fatal(err)
	}
	// In the CLI's one time form (DL-252).
	if !strings.Contains(out, "Files expired") || !strings.Contains(out, formatWhen(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), time.Now())) {
		t.Errorf("jobs show does not say the files expired:\n%s", out)
	}
}
