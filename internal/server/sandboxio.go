package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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
// comments and other fields are skipped. A frame whose data is over
// MaxLogFrameBytes is not held: the rest of it is discarded as it
// arrives, skipped is told its start and its size, and the stream goes
// on. A line that is not data is never held, whatever its length.
//
// @decision(DL-018) @decision(DL-017) @decision(DL-205)
func readSSEFrames(ctx context.Context, body io.Reader, fn func(raw string) bool, skipped func(head []byte, size int)) error {
	const (
		kindNone = iota
		kindData
		kindBlank
		kindOther
	)
	r := bufio.NewReaderSize(body, 64<<10)
	// The frame: its data lines joined, how many, their size, and
	// whether it went past the bound, of which only head is kept.
	var data bytes.Buffer
	lines, size, over := 0, 0, false
	var head []byte
	// The line being read: its kind, decided by its first bytes, and,
	// for a data line within the bound, its bytes.
	var line []byte
	kind, lineLen := kindNone, 0
	keepHead := func(b []byte) {
		if room := frameHeadBytes - len(head); room > 0 {
			head = append(head, b[:min(room, len(b))]...)
		}
	}
	goOver := func(b []byte) {
		over = true
		keepHead(data.Bytes())
		keepHead(b)
		data = bytes.Buffer{}
		line = nil
	}
	endFrame := func() bool {
		wasOver, n, h, sz := over, lines, head, size
		var raw string
		if !over && n > 0 {
			raw = data.String()
		}
		if data.Cap() > 64<<10 {
			data = bytes.Buffer{}
		} else {
			data.Reset()
		}
		lines, size, over, head = 0, 0, false, nil
		switch {
		case wasOver:
			if skipped != nil {
				skipped(h, sz)
			}
			return true
		case n == 0:
			return true
		}
		return fn(raw)
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		chunk, err := r.ReadSlice('\n')
		if kind == kindNone && len(chunk) > 0 {
			switch {
			case bytes.Equal(chunk, []byte("\n")) || bytes.Equal(chunk, []byte("\r\n")):
				kind = kindBlank
			case bytes.HasPrefix(chunk, []byte("data:")):
				kind = kindData
			default:
				kind = kindOther
			}
		}
		lineLen += len(chunk)
		if kind == kindData {
			switch {
			case over:
				keepHead(chunk)
				size += len(chunk)
			case size+len(line)+len(chunk) > MaxLogFrameBytes+len("data: \r\n"):
				// Past the bound whatever its ending: drop it now.
				goOver(append(bytes.TrimPrefix(line, []byte("data:")), chunk...))
				size += lineLen
			default:
				line = append(line, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if lineLen > 0 && (err == nil || errors.Is(err, io.EOF)) {
			switch kind {
			case kindBlank:
				if !endFrame() {
					return nil
				}
			case kindData:
				if !over {
					// One "\n", then one "\r", then "data:" and one space.
					content := bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
					content = bytes.TrimPrefix(bytes.TrimPrefix(content, []byte("data:")), []byte(" "))
					if size+len(content) > MaxLogFrameBytes {
						goOver(content)
						size += len(content)
					} else {
						if lines > 0 {
							data.WriteByte('\n')
						}
						data.Write(content)
						size += len(content)
						lines++
					}
				}
			}
			line, kind, lineLen = line[:0], kindNone, 0
			// A large line's buffer is not kept for the next one.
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
