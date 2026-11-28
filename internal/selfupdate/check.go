package selfupdate

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

// CheckFile is the update check's cache, in spov's state directory.
const CheckFile = "update-check.json"

// CheckEvery is how old a cached answer may be before it is asked again.
const CheckEvery = 24 * time.Hour

// maxCheckFile bounds what is read back from the cache.
const maxCheckFile = 4 << 10

// Checked is the cached answer: the latest release when the check
// worked, and when it was asked. A failed check is kept with no
// version, so it is not asked again for a day.
//
// @decision(DL-198)
type Checked struct {
	Latest string    `json:"latest,omitempty"`
	At     time.Time `json:"at"`
}

// Fresh reports whether the answer may stand at now. A time in the
// future counts as expired.
func (c Checked) Fresh(now time.Time) bool {
	return !c.At.IsZero() && !c.At.After(now) && now.Sub(c.At) < CheckEvery
}

// Newer is the cached latest when it is a release above current.
func (c Checked) Newer(current string) (string, bool) {
	if !ValidVersion(c.Latest) || Compare(c.Latest, current) <= 0 {
		return "", false
	}
	return c.Latest, true
}

// ReadChecked reads the cache in dir. A missing or unreadable file is
// an answer never asked for.
//
// @decision(DL-198)
func ReadChecked(dir string) Checked {
	f, err := os.Open(filepath.Join(dir, CheckFile))
	if err != nil {
		return Checked{}
	}
	defer func() { _ = f.Close() }()
	var c Checked
	if err := json.NewDecoder(io.LimitReader(f, maxCheckFile)).Decode(&c); err != nil {
		return Checked{}
	}
	return c
}

// Refresh asks for the latest release within timeout and caches the
// answer. A failed request is cached too, keeping the release an earlier
// answer named, so it is asked again a day later; one the caller gave up
// on (ctx ended) is not. When the cache cannot be written, every run
// asks again: a CLI has nowhere else to keep the answer.
//
// @decision(DL-198)
func Refresh(ctx context.Context, r Releases, dir string, now time.Time, timeout time.Duration) Checked {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := Checked{At: now.UTC()}
	latest, err := r.Latest(rctx)
	switch {
	case err == nil:
		c.Latest = latest
	case ctx.Err() != nil:
		return ReadChecked(dir)
	default:
		c.Latest = ReadChecked(dir).Latest
	}
	_ = writeChecked(dir, c)
	return c
}

// writeChecked writes the cache atomically: a reader never sees half of
// it.
func writeChecked(dir string, c Checked) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, CheckFile+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, CheckFile))
}
