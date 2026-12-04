package server

import (
	"context"
	"fmt"
	"time"

	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/store"
)

// The report retention's bounds and pace.
//
// @decision(DL-234)
const (
	MinReportRetention    = time.Hour
	JobFileExpiryInterval = time.Hour
	JobFileExpiryBatch    = 100
)

// CheckReportRetention refuses a retention that is negative or under
// MinReportRetention; zero keeps files forever.
//
// @decision(DL-234)
func CheckReportRetention(d time.Duration) error {
	if d < 0 || (d > 0 && d < MinReportRetention) {
		return fmt.Errorf("reports.retention is %s: use 0 to keep reports forever, or at least %s", d, MinReportRetention)
	}
	return nil
}

// RunJobFileExpiry expires finished report jobs' collected files at
// start and every JobFileExpiryInterval until ctx ends. It runs where
// the reconciler runs, and not at all while the retention is zero.
//
// @decision(DL-234)
func (s *Service) RunJobFileExpiry(ctx context.Context) {
	if s.deps.ReportRetention <= 0 {
		return
	}
	t := time.NewTicker(JobFileExpiryInterval)
	defer t.Stop()
	for {
		_, _ = s.ExpireJobFiles(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ExpireJobFiles deletes the collected files of every finished report
// job that stopped longer than the retention ago, in batches of
// JobFileExpiryBatch until one comes back short. A failed batch ends
// the pass; the next one tries again.
//
// @decision(DL-234)
func (s *Service) ExpireJobFiles(ctx context.Context) (store.FileExpiry, error) {
	var total store.FileExpiry
	if s.deps.ReportRetention <= 0 {
		return total, nil
	}
	before := s.deps.Now().Add(-s.deps.ReportRetention)
	for ctx.Err() == nil {
		got, err := s.deps.Store.Jobs().ExpireFiles(ctx, before, JobFileExpiryBatch)
		if err != nil {
			if ctx.Err() == nil {
				s.deps.Warn("expiring report files: " + redact.Error(err))
			}
			return total, err
		}
		s.deps.Metrics.JobFilesExpired(ctx, got.Files, got.Bytes)
		total.Jobs += got.Jobs
		total.Files += got.Files
		total.Bytes += got.Bytes
		if got.Jobs < JobFileExpiryBatch {
			break
		}
	}
	return total, ctx.Err()
}
