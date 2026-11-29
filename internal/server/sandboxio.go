package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jimutt/spov/internal/proxy"
	"github.com/jimutt/spov/internal/redact"
)

const (
	// MaxSandboxReadBytes bounds one response read from a sandbox. A
	// conversation is text; anything near this is not one.
	//
	// @decision(DL-018)
	MaxSandboxReadBytes = 8 << 20
	// SandboxReadTimeout bounds one plain read. The event stream is
	// long-lived and is not bounded by it.
	//
	// @decision(DL-018)
	SandboxReadTimeout = 30 * time.Second
	// MaxLogFrameBytes bounds one frame of the event stream held whole:
	// one attachment at OpenCode's limit, as base64, with its envelope.
	// A longer frame is skipped.
	//
	// @decision(DL-018) @decision(DL-205)
	MaxLogFrameBytes = 32 << 20
	// DialHeaderTimeout bounds how long the sandbox may take to answer
	// with headers. The body that follows is unbounded by design.
	//
	// @decision(DL-018)
	DialHeaderTimeout = 30 * time.Second
)

// The whole of this file is the recorder's, and the recorder's alone.
// Anything added here inherits that constraint.
//
// @decision(DL-018)

// ErrSandboxUnauthorized is a sandbox refusing the credential it was
// given. It is its own error because a cached connection has to be able
// to tell "this token no longer works" from every other way a request
// can fail: the first is fixed by minting again, and nothing else is.
//
// @decision(DL-030)
var ErrSandboxUnauthorized = errors.New("server: the sandbox refused the connection credential")

// sandboxStatus turns a response status the caller did not want into an
// error, naming an authentication failure as one.
//
// 403 counts: the connect token is what the edge checks, and a token it
// will not accept can be refused either way.
//
// @decision(DL-030)
func sandboxStatus(what string, code int, status string) error {
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return fmt.Errorf("%s: %w (%s)", what, ErrSandboxUnauthorized, status)
	}
	return fmt.Errorf("%s: the sandbox answered %s", what, status)
}

// The acts sandboxStatus is called for. Each names the ACT and not the
// actor, so the message says "the sandbox" once rather than twice.
const (
	actRead       = "reading the conversation"
	actOpenStream = "opening the event stream"
	actReadFile   = "reading a file"
	actWrite      = "writing"
)

// openSandboxEvents opens the volatile event stream over a connection
// already minted. A held-open stream does not reset Modal's idle
// timeout.
//
// @decision(DL-018) @decision(DL-030) @decision(DL-017)
func openSandboxEvents(ctx context.Context, conn Connection) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, conn.URL+"/api/event", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.AddCookie(&http.Cookie{Name: proxy.TokenCookie, Value: conn.Token})
	req.SetBasicAuth(conn.User, conn.Password)
	// No whole-request timeout — the stream is long-lived by design —
	// but the headers must arrive promptly, or a sandbox that accepts
	// the connection and says nothing leaves the reader on an empty
	// stream with no error to show. Redirects are refused: they are the
	// one way this credential could be carried somewhere it was not
	// minted for.
	client := &http.Client{
		Transport:     &http.Transport{ResponseHeaderTimeout: DialHeaderTimeout},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("open the sandbox event stream: %s", redact.Error(err))
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, sandboxStatus(actOpenStream, resp.StatusCode, resp.Status)
	}
	return resp.Body, nil
}

// sandboxGet performs one authenticated read against the sandbox: the
// connect token as a cookie, Basic for OpenCode.
//
// @decision(DL-018) @decision(DL-030)
func sandboxGet(ctx context.Context, url, token, user, password string) ([]byte, error) {
	return sandboxRead(ctx, url, token, user, password, MaxSandboxReadBytes, false)
}

// sandboxGetBounded is sandboxGet for a body of at most limit bytes: a
// longer one is refused once limit+1 bytes are read, rather than cut
// short.
//
// @decision(DL-018) @decision(DL-159)
func sandboxGetBounded(ctx context.Context, url, token, user, password string, limit int64) ([]byte, error) {
	return sandboxRead(ctx, url, token, user, password, limit, true)
}

// sandboxRead reads up to limit bytes of one response, refusing a longer
// body when strict and cutting it short otherwise.
func sandboxRead(ctx context.Context, url, token, user, password string, limit int64, strict bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.AddCookie(&http.Cookie{Name: proxy.TokenCookie, Value: token})
	req.SetBasicAuth(user, password)
	// Redirects are refused: they are the one way this credential could
	// be carried to a host it was not minted for.
	client := &http.Client{
		Timeout:       SandboxReadTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read the sandbox: %s", redact.Error(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, sandboxStatus(actRead, resp.StatusCode, resp.Status)
	}
	if !strict {
		return io.ReadAll(io.LimitReader(resp.Body, limit))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read the sandbox: %s", redact.Error(err))
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%w: over %d bytes", errSandboxBodyTooLarge, limit)
	}
	return body, nil
}

// errSandboxBodyTooLarge is a bounded read's body past its bound.
//
// @decision(DL-159)
var errSandboxBodyTooLarge = errors.New("the sandbox's answer is too large")

// readSSEFrames delivers each frame's data to fn until the stream ends,
// fn returns false, or ctx is cancelled. Multi-line data is joined, and
// comments are skipped. A frame over MaxLogFrameBytes is not held: the
// rest of it is discarded as it arrives, skipped is told its start and
// its size, and the stream goes on.
//
// @decision(DL-018) @decision(DL-017) @decision(DL-205)
func readSSEFrames(ctx context.Context, body io.Reader, fn func(raw string) bool, skipped func(head []byte, size int)) error {
	r := bufio.NewReaderSize(body, 64<<10)
	var data []string
	// size counts the frame's data lines; over marks a frame past the
	// bound, of which only head is kept.
	size, over := 0, false
	var head []byte
	// line is the line being read and lineLen its length, kept even
	// while the line itself is not.
	var line []byte
	lineLen := 0
	keepHead := func(b []byte) {
		if room := frameHeadBytes - len(head); room > 0 {
			head = append(head, b[:min(room, len(b))]...)
		}
	}
	endFrame := func() bool {
		defer func() { data, size, over, head = nil, 0, false, nil }()
		if over {
			if skipped != nil {
				skipped(head, size)
			}
			return true
		}
		if len(data) == 0 {
			return true
		}
		return fn(strings.Join(data, "\n"))
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		chunk, err := r.ReadSlice('\n')
		lineLen += len(chunk)
		// The line's data, less its "data: " and its newline.
		if !over && size+lineLen-len("data: ")-1 > MaxLogFrameBytes {
			// The frame is past its bound: keep its start, drop the rest.
			over = true
			for _, d := range data {
				keepHead([]byte(d))
			}
			keepHead(bytes.TrimPrefix(line, []byte("data:")))
			data, line = nil, nil
		}
		if over {
			keepHead(chunk)
		} else {
			line = append(line, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		done := err == nil || (errors.Is(err, io.EOF) && lineLen > 0)
		if done {
			text := strings.TrimRight(string(line), "\r\n")
			blank := lineLen <= 2 && strings.TrimRight(string(chunk), "\r\n") == "" && len(text) == 0
			if over {
				if blank {
					if !endFrame() {
						return nil
					}
				} else {
					size += lineLen
				}
			} else {
				switch {
				case strings.HasPrefix(text, ":"):
				case strings.HasPrefix(text, "data:"):
					size += len(text)
					data = append(data, strings.TrimPrefix(strings.TrimPrefix(text, "data:"), " "))
				case text == "":
					if !endFrame() {
						return nil
					}
				}
			}
			line, lineLen = line[:0], 0
			// A large frame's buffer is not kept for the next one.
			if cap(line) > 64<<10 {
				line = nil
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				endFrame()
				return nil
			}
			return err
		}
	}
}
