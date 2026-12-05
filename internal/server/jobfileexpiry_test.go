package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/store"
	"github.com/jimutt/spov/internal/telemetry/telemetrytest"
)

// A retention is zero, which keeps files forever, or at least an hour.
//
// @decision(DL-234)
func TestTheReportRetentionIsZeroOrAtLeastAnHour(t *testing.T) {
	for d, ok := range map[time.Duration]bool{
		0: true, time.Hour: true, 720 * time.Hour: true,
		-time.Hour: false, time.Minute: false, 59 * time.Minute: false,
	} {
		if err := CheckReportRetention(d); (err == nil) != ok {
			t.Errorf("CheckReportRetention(%s) = %v, want ok %v", d, err, ok)
		}
	}
}

// A finished report job's files are deleted once it stopped longer than
// the retention ago; the job then says when, keeps its inventory, and
// its file endpoint answers 410 for every path, to its owner only.
//
// @decision(DL-234) @decision(DL-235)
func TestAnExpiredJobsFilesAreGoneAndTheJobSaysWhen(t *testing.T) {
	var ahead time.Duration
	f, _ := jobFixtureWith(t, func(d *Deps) {
		d.ReportRetention = time.Hour
		d.Now = func() time.Time { return time.Now().Add(ahead) }
	})
	ctx := context.Background()
	req := jobRequest()
	req.Kind = store.JobKindReport
	resp, raw := f.do(http.MethodPost, "/api/v1/jobs", req)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create: %d %s", resp.StatusCode, raw)
	}
	var view JobView
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	const body = "# Findings\n"
	if _, err := f.store.Jobs().PutJobFile(ctx, auth.LocalID, store.JobFile{
		JobID: view.ID, Path: "findings.md", ContentType: "text/markdown; charset=utf-8", Size: int64(len(body)), Body: []byte(body),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Jobs().PutDeliverable(ctx, auth.LocalID, store.Deliverable{
		JobID: view.ID, Key: store.ReportKey("findings.md"), Kind: store.DeliverableReport,
		Status: store.DeliverableVerified, Path: "findings.md", Title: "Findings", Size: int64(len(body)),
	}); err != nil {
		t.Fatal(err)
	}
	j, err := f.store.Jobs().Get(ctx, auth.LocalID, view.ID)
	if err != nil {
		t.Fatal(err)
	}
	j.State = store.JobCancelled
	if err := f.store.Jobs().Update(ctx, j); err != nil {
		t.Fatal(err)
	}

	svc := f.srv.Service()
	if got, err := svc.ExpireJobFiles(ctx); err != nil || got != (store.FileExpiry{}) {
		t.Fatalf("a job inside the retention: %+v, %v", got, err)
	}
	if resp, _ := f.do(http.MethodGet, "/api/v1/jobs/"+view.ID+"/file?path=findings.md", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("a kept file: %d", resp.StatusCode)
	}

	ahead = 2 * time.Hour
	if got, err := svc.ExpireJobFiles(ctx); err != nil || got != (store.FileExpiry{Jobs: 1, Files: 1, Bytes: int64(len(body))}) {
		t.Fatalf("a job past the retention: %+v, %v", got, err)
	}
	resp, raw = f.do(http.MethodGet, "/api/v1/jobs/"+view.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read: %d %s", resp.StatusCode, raw)
	}
	var back JobView
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.FilesExpiredAt == nil {
		t.Fatalf("the view does not say the files expired: %s", raw)
	}
	if len(back.Deliverables) != 1 || back.Deliverables[0].Status != store.DeliverableVerified || back.Deliverables[0].Path != "findings.md" {
		t.Errorf("the inventory after expiry = %+v", back.Deliverables)
	}
	date := back.FilesExpiredAt.UTC().Format(time.DateOnly)
	for _, path := range []string{"findings.md", "never-collected.md"} {
		resp, raw := f.do(http.MethodGet, "/api/v1/jobs/"+view.ID+"/file?path="+path, nil)
		if resp.StatusCode != http.StatusGone || !strings.Contains(string(raw), "expired on "+date) {
			t.Errorf("%s: %d %s, want 410 naming %s", path, resp.StatusCode, raw, date)
		}
	}
	// Same org, another user, not an admin: told nothing of the job.
	colleague := auth.Principal{OrgID: auth.LocalID, UserID: "someone-else"}
	var expired FilesExpiredError
	if _, err := svc.GetJobFile(ctx, colleague, view.ID, "findings.md"); !errors.Is(err, store.ErrNotFound) || errors.As(err, &expired) {
		t.Errorf("a colleague's read of an expired job's file = %v, want not found", err)
	}
}

// seedFinishedReports stores n succeeded report jobs, each stopped now
// with one one-byte file.
func seedFinishedReports(t *testing.T, st store.Store, n int) {
	t.Helper()
	ctx := context.Background()
	for i := range n {
		sess := store.Session{ID: store.NewID(time.Now()), OrgID: auth.LocalID, OwnerID: auth.LocalID,
			Name: fmt.Sprintf("s%d", i), State: store.StateStopped}
		if err := st.Sessions().Create(ctx, sess); err != nil {
			t.Fatal(err)
		}
		stopped := time.Now()
		j := store.Job{ID: store.NewID(time.Now()), OrgID: auth.LocalID, OwnerID: auth.LocalID, SessionID: sess.ID,
			Kind: store.JobKindReport, State: store.JobSucceeded, Goal: "report", StoppedAt: &stopped}
		if err := st.Jobs().Create(ctx, j); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Jobs().PutJobFile(ctx, auth.LocalID, store.JobFile{JobID: j.ID, Path: "r.md", ContentType: "text/markdown", Size: 1, Body: []byte("x")}); err != nil {
			t.Fatal(err)
		}
	}
}

// The pass works in batches until one comes back short, counts what it
// removed, and does nothing while the retention is zero.
//
// @decision(DL-234)
func TestTheExpiryPassRunsBatchesUntilOneIsShort(t *testing.T) {
	r := telemetrytest.New(t)
	f, _ := jobFixtureWith(t, func(d *Deps) {
		d.Now = func() time.Time { return time.Now().Add(48 * time.Hour) }
		d.Metrics = r.Metrics
	})
	ctx := context.Background()
	n := JobFileExpiryBatch + 1
	seedFinishedReports(t, f.store, n)
	svc := f.srv.Service()
	svc.deps.ReportRetention = 0
	if got, err := svc.ExpireJobFiles(ctx); err != nil || got != (store.FileExpiry{}) {
		t.Fatalf("with no retention: %+v, %v", got, err)
	}
	svc.deps.ReportRetention = time.Hour
	if got, err := svc.ExpireJobFiles(ctx); err != nil || got.Jobs != n || got.Files != n {
		t.Fatalf("a pass over %d jobs: %+v, %v", n, got, err)
	}
	if got := r.Count("spov_job_files_expired"); got != int64(n) {
		t.Errorf("files counted = %d, want %d", got, n)
	}
	if got := r.Count("spov_job_files_expired_bytes"); got != int64(n) {
		t.Errorf("bytes counted = %d, want %d", got, n)
	}
}

// failingExpiry fails the failAt'th ExpireFiles call.
type failingExpiry struct {
	store.JobStore
	calls, failAt int
}

func (f *failingExpiry) ExpireFiles(ctx context.Context, before time.Time, limit int) (store.FileExpiry, error) {
	f.calls++
	if f.calls == f.failAt {
		return store.FileExpiry{}, errors.New("store: the batch failed")
	}
	return f.JobStore.ExpireFiles(ctx, before, limit)
}

type expiryStore struct {
	*store.Memory
	jobs *failingExpiry
}

func (s expiryStore) Jobs() store.JobStore { return s.jobs }

// A failed batch is warned about once and ends the pass, keeping what
// the batches before it removed; the next pass picks up the rest.
//
// @decision(DL-234)
func TestAFailedBatchEndsThePassAndTheNextOneGoesOn(t *testing.T) {
	var warned []string
	var jobs *failingExpiry
	f, _ := jobFixtureWith(t, func(d *Deps) {
		d.Now = func() time.Time { return time.Now().Add(48 * time.Hour) }
		d.ReportRetention = time.Hour
		d.Warn = func(s string) { warned = append(warned, s) }
		mem := d.Store.(*store.Memory)
		jobs = &failingExpiry{JobStore: mem.Jobs(), failAt: 2}
		d.Store = expiryStore{Memory: mem, jobs: jobs}
	})
	ctx := context.Background()
	n := JobFileExpiryBatch + 1
	seedFinishedReports(t, f.store, n)
	svc := f.srv.Service()
	got, err := svc.ExpireJobFiles(ctx)
	if err == nil || got.Jobs != JobFileExpiryBatch {
		t.Fatalf("a pass whose second batch failed = %+v, %v; want the first batch and the error", got, err)
	}
	var expiryWarnings int
	for _, w := range warned {
		if strings.Contains(w, "expiring report files") {
			expiryWarnings++
		}
	}
	if expiryWarnings != 1 {
		t.Errorf("warnings = %q, want one about the expiry", warned)
	}
	if got, err := svc.ExpireJobFiles(ctx); err != nil || got.Jobs != 1 {
		t.Errorf("the next pass = %+v, %v; want the job left over", got, err)
	}
}
