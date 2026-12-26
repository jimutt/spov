//go:build integration

package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "image/jpeg"

	"github.com/jimutt/spov/internal/opencode"
)

// Spike S-IM1: what the pinned OpenCode does with an image a person
// attaches to a message as a data: URL in the prompt's files, the way
// the browser would send a screenshot. A fake model with image input and
// one without record what reaches the provider; a reader of its own,
// with no frame bound, measures every frame, beside the recorder's
// readSSEFrames on a second stream. Then the stored messages, the
// session log, the media route, and an import of the conversation into a
// second server as a transcript resume makes it. No Modal, no key.
//
//	SPOV_PROBE=1 go test -tags integration ./internal/server/ -run SIM1 -v
//
// @decision(DL-204)
func TestIntegrationSIM1ImageAttachments(t *testing.T) {
	if os.Getenv("SPOV_PROBE") == "" && os.Getenv("SPOV_PROBE_OPENCODE") == "" {
		t.Skip("set SPOV_PROBE=1 to run the spike")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	model := newVisionModel(t)
	bin := probeBinary(ctx, t)
	work := t.TempDir()
	writeVisionConfig(t, work, model.URL)
	conn := startProbeServerWith(ctx, t, bin, model.URL, work, "")
	if _, err := opencode.NewClient(conn.URL, conn.Password).WaitHealthy(ctx, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	frames := measureFrames(ctx, t, conn)
	bounded := boundedReader(ctx, t, conn)

	root := &spikeRun{t: t, ctx: ctx, conn: conn}

	open := func(modelID string) *spikeRun {
		id, err := createConversation(ctx, conn, work)
		if err != nil {
			t.Fatal(err)
		}
		if err := setConversationModel(ctx, conn, id, "probe/"+modelID); err != nil {
			t.Fatal(err)
		}
		return &spikeRun{t: t, ctx: ctx, conn: conn, id: id, start: time.Now()}
	}
	// send posts one prompt with files and waits for its turn to end;
	// it returns the status, the answer and what the provider was sent.
	send := func(r *spikeRun, text string, files ...map[string]any) (int, []byte, []visionRequest) {
		t.Helper()
		before, turns := model.count(), frames.turnsEnded(r.id)
		body := map[string]any{"id": spikeMsgID(), "text": text, "resume": true, "delivery": "steer"}
		if files != nil {
			body["files"] = files
		}
		code, out := r.do(http.MethodPost, "/prompt", body)
		if code >= 300 {
			return code, out, nil
		}
		if !probeWait(ctx, func() bool { return frames.turnsEnded(r.id) > turns }) {
			t.Errorf("the turn after %q never ended", text)
		}
		return code, out, model.since(before)
	}

	small := encodePNG(t, flatImage(64, 48))
	screenshot := encodePNG(t, screenshotImage(1920, 1080))
	large := encodePNG(t, noiseImage(2600, 1400))
	t.Logf("images: small %d B, a flat 1920x1080 screenshot %d B, a noisy 2600x1400 %d B", len(small), len(screenshot), len(large))

	vis := open("vis")

	// 1. A small PNG reaches the model as an image part, and is stored
	// inline.
	code, out, reqs := send(vis, "SMALL describe this", dataFile("image/png", small, "small.png"))
	t.Logf("small: %d %s", code, clip(string(out), 200))
	if parts := imageParts(reqs); len(parts) == 0 || !strings.HasPrefix(parts[0], "data:image/png;base64,") {
		t.Errorf("the small image did not reach the model as an image part: %v", summarise(reqs))
	}
	t.Logf("small: the provider was sent %v", summarise(reqs))
	// The list is built by the first turn (DL-183).
	_, models := root.doRoot(http.MethodGet, modelListPath)
	for _, id := range []string{"vis", "txt"} {
		t.Logf("GET %s: probe/%s capabilities %s", modelListPath, id, capabilitiesOf(models, "probe", id))
	}

	// 2. A message that is only an image.
	code, out, reqs = send(vis, "", dataFile("image/png", small, "only.png"))
	t.Logf("image with empty text: %d %s; provider %v", code, clip(string(out), 300), summarise(reqs))

	// 3. A large noisy PNG, over both default image limits.
	code, out, reqs = send(vis, "LARGE what about this", dataFile("image/png", large, "large.png"))
	t.Logf("large: %d (answer %d B); provider %v", code, len(out), summarise(reqs))
	if parts := imageParts(reqs); len(parts) > 0 {
		last := parts[len(parts)-1]
		mime, data, _ := strings.Cut(strings.TrimPrefix(last, "data:"), ";base64,")
		w, h := decodedSize(data)
		t.Logf("large: normalised to %s %dx%d, %d B of base64", mime, w, h, len(data))
		if w > 2000 || h > 2000 || len(data) > 5<<20 {
			t.Errorf("the large image was not normalised within 2000x2000 and 5 MB of base64")
		}
	}

	// 4. A realistic screenshot and the small one together.
	code, _, reqs = send(vis, "TWO compare these", dataFile("image/png", screenshot, "screen.png"), dataFile("image/png", small, "small.png"))
	t.Logf("two: %d; provider %v", code, summarise(reqs))

	// 4b. A Retina screenshot, over the dimension limit but not the size.
	retina := encodePNG(t, screenshotImage(2880, 1800))
	code, _, reqs = send(vis, "RETINA this one", dataFile("image/png", retina, "retina.png"))
	if parts := imageParts(lastRequest(reqs)); code < 300 && len(parts) > 0 {
		mime, data, _ := strings.Cut(strings.TrimPrefix(parts[len(parts)-1], "data:"), ";base64,")
		w, h := decodedSize(data)
		t.Logf("retina: %d B as sent, normalised to %s %dx%d, %d B of base64", len(retina), mime, w, h, len(data))
	}

	// 5. A later turn without an image: the history's images are sent
	// again on every request.
	_, _, reqs = send(vis, "LATER no image this time")
	t.Logf("a later turn: the provider was sent %d image parts in its last request", len(imageParts(lastRequest(reqs))))

	// 6. A BMP, which OpenCode does not pass on; and a PNG labelled JPEG.
	code, out, reqs = send(vis, "BMP this one", dataFile("image/bmp", encodeBMP(32, 32), "x.bmp"))
	t.Logf("bmp: %d %s; provider %v", code, clip(string(out), 200), summarise(lastRequest(reqs)))
	if last := summarise(lastRequest(reqs)); len(last) > 0 {
		t.Logf("bmp: the agent was told of the dropped file: %v", strings.Contains(last[0], "x.bmp"))
	}
	code, _, reqs = send(vis, "LIE labelled jpeg", dataFile("image/jpeg", small, "lie.jpg"))
	t.Logf("png labelled jpeg: %d; provider %v", code, summarise(lastRequest(reqs)))

	// 7. Over 20 MiB decoded.
	huge := make([]byte, 21<<20)
	_, _ = rand.Read(huge)
	copy(huge, small[:8])
	code, out, _ = send(vis, "HUGE too big", dataFile("image/png", huge, "huge.png"))
	t.Logf("21 MiB: %d %s", code, clip(string(out), 300))
	if code < 400 {
		t.Errorf("a 21 MiB attachment was accepted: %d", code)
	}

	// 8. A model without image input.
	txt := open("txt")
	code, _, reqs = send(txt, "TEXTONLY what is in this", dataFile("image/png", small, "small.png"))
	t.Logf("text-only model: %d; provider %v; execution frames %v", code, summarise(reqs), frames.executions(txt.id))

	time.Sleep(time.Second)

	// The frames: which carry the bytes, and how large they are.
	t.Logf("frames over 64 KiB:\n%s", frames.large(64<<10))
	t.Logf("frames naming files, by type: %v", frames.withFiles())
	// Past what a row stores, so the recorder has to take the bytes out,
	// and within what its reader takes (DL-205).
	if n := frames.largest("session.inbox.enqueued"); n <= MaxStoredFrameBytes || n > MaxLogFrameBytes {
		t.Errorf("the largest enqueue frame is %d B, want one over %d and within %d", n, MaxStoredFrameBytes, MaxLogFrameBytes)
	}
	for _, name := range []string{"session.inbox.delivered", "session.execution.started"} {
		if n := frames.largest(name); n > 64<<10 {
			t.Errorf("a %s frame is %d B: it carries the image too", name, n)
		}
	}
	t.Logf("the recorder's reader: %v", bounded.result())

	// The stored messages: shape, size of a page, and the media route.
	code, msgs := vis.do(http.MethodGet, "/message?limit=50", nil)
	t.Logf("GET /message?limit=50: %d, %d B (MaxSandboxReadBytes is %d)", code, len(msgs), MaxSandboxReadBytes)
	stored := storedFiles(t, msgs)
	for _, f := range stored {
		t.Logf("stored file: %s", f.describe())
	}
	if len(stored) == 0 {
		t.Fatal("no stored message carries files")
	}
	first := stored[len(stored)-1]
	if first.Source["type"] != "inline" || first.Source["uri"] != nil {
		t.Errorf("a data: attachment's source is %v, want inline with no uri", first.Source)
	}
	for _, f := range stored {
		raw, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		code, body := root.doRoot(http.MethodGet, "/api/experimental/media/"+hex.EncodeToString(sum[:]))
		t.Logf("media route for %s (%s): %d %s", f.Name, f.Mime, code, clip(string(body), 120))
		break
	}
	code, logBody := root.doRoot(http.MethodGet, "/api/experimental/session/"+vis.id+"/log?after=0&follow=false")
	t.Logf("session log (follow off): %d, %d B, holds base64 image data: %v", code, len(logBody), bytes.Contains(logBody, []byte("iVBORw0KGgo")))

	// A transcript resume: the stored messages imported into another
	// server, then a turn there.
	_, infoRaw := vis.do(http.MethodGet, "", nil)
	var info struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(infoRaw, &info)
	var list struct {
		Data []json.RawMessage `json:"data"`
	}
	_, all := vis.do(http.MethodGet, "/message?order=asc&limit=200", nil)
	_ = json.Unmarshal(all, &list)
	work2 := t.TempDir()
	writeVisionConfig(t, work2, model.URL)
	conn2 := startProbeServerWith(ctx, t, bin, model.URL, work2, "")
	if _, err := opencode.NewClient(conn2.URL, conn2.Password).WaitHealthy(ctx, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"info": info.Data, "messages": list.Data})
	t.Logf("import body: %d B for %d messages", len(payload), len(list.Data))
	if _, err := importConversation(ctx, conn2, info.Data, "", list.Data); err != nil {
		t.Errorf("importing the conversation with its images: %v", err)
	} else {
		again := &spikeRun{t: t, ctx: ctx, conn: conn2, id: vis.id, start: time.Now()}
		frames2 := measureFrames(ctx, t, conn2)
		before, turns := model.count(), frames2.turnsEnded(again.id)
		again.do(http.MethodPost, "/prompt", map[string]any{"id": spikeMsgID(), "text": "AFTERIMPORT still there?", "resume": true})
		probeWait(ctx, func() bool { return frames2.turnsEnded(again.id) > turns })
		t.Logf("after the import: the provider was sent %d image parts", len(imageParts(lastRequest(model.since(before)))))
	}
}

// writeVisionConfig gives the probe provider a model with image input
// and one without, in the project's config beside the probe's own.
func writeVisionConfig(t *testing.T, work, modelURL string) {
	t.Helper()
	cfg, _ := json.Marshal(map[string]any{"providers": map[string]any{"probe": map[string]any{
		"name": "Probe", "package": probeProviderPackage,
		"settings": map[string]any{"baseURL": modelURL + "/v1", "apiKey": "probe"},
		"models": map[string]any{
			"vis": map[string]any{"name": "vis", "capabilities": map[string]any{"input": []string{"text", "image"}, "output": []string{"text"}, "tools": true}},
			"txt": map[string]any{"name": "txt", "capabilities": map[string]any{"input": []string{"text"}, "output": []string{"text"}, "tools": true}},
		},
	}}})
	if err := os.WriteFile(filepath.Join(work, "opencode.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
}

func capabilitiesOf(list []byte, provider, id string) string {
	var doc any
	_ = json.Unmarshal(list, &doc)
	var found string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["providerID"] == provider && (x["id"] == id || x["modelID"] == id) && found == "" {
				b, _ := json.Marshal(x["capabilities"])
				found = string(b)
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc)
	return found
}

func dataFile(mime string, b []byte, name string) map[string]any {
	return map[string]any{"uri": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), "name": name}
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func flatImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x * 4), uint8(y * 5), 128, 255})
		}
	}
	return img
}

// screenshotImage looks like a page: flat panels, rules and lines of
// "text", which compresses as a real screenshot does.
func screenshotImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	var seed [1]byte
	for y := range h {
		for x := range w {
			c := color.NRGBA{250, 250, 250, 255}
			switch {
			case x < 280:
				c = color.NRGBA{32, 36, 44, 255}
			case y < 64:
				c = color.NRGBA{240, 242, 245, 255}
			case y%28 < 14 && x > 320 && x < 1500 && (x/7+y/28)%9 != 0:
				_, _ = rand.Read(seed[:])
				if seed[0] < 110 {
					c = color.NRGBA{40, 40, 40, 255}
				}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

func noiseImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	_, _ = rand.Read(img.Pix)
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

func encodeBMP(w, h int) []byte {
	row := (w*3 + 3) &^ 3
	var buf bytes.Buffer
	buf.WriteString("BM")
	_ = binary.Write(&buf, binary.LittleEndian, []uint32{uint32(54 + row*h), 0, 54, 40, uint32(w), uint32(h)})
	_ = binary.Write(&buf, binary.LittleEndian, []uint16{1, 24})
	_ = binary.Write(&buf, binary.LittleEndian, []uint32{0, uint32(row * h), 2835, 2835, 0, 0})
	buf.Write(make([]byte, row*h))
	return buf.Bytes()
}

func decodedSize(b64 string) (int, int) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// visionRequest is one chat request's user content, image parts kept
// whole.
type visionRequest struct {
	Model string
	Parts []string
}

type visionModel struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []visionRequest
}

func newVisionModel(t *testing.T) *visionModel {
	t.Helper()
	m := &visionModel{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"data":[{"id":"vis","object":"model"},{"id":"txt","object":"model"}]}`)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools []json.RawMessage `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Tools) > 0 {
			vr := visionRequest{Model: req.Model}
			for _, msg := range req.Messages {
				if msg.Role != "user" {
					continue
				}
				var s string
				if json.Unmarshal(msg.Content, &s) == nil {
					vr.Parts = append(vr.Parts, "text:"+s)
					continue
				}
				var parts []struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				}
				_ = json.Unmarshal(msg.Content, &parts)
				for _, p := range parts {
					if p.Type == "image_url" {
						vr.Parts = append(vr.Parts, p.ImageURL.URL)
					} else {
						vr.Parts = append(vr.Parts, p.Type+":"+p.Text)
					}
				}
			}
			m.mu.Lock()
			m.reqs = append(m.reqs, vr)
			m.mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","created":0,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`+"\n\n")
		_, _ = io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","created":0,"model":"m","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(m.Server.Close)
	return m
}

func (m *visionModel) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.reqs)
}

func (m *visionModel) since(n int) []visionRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]visionRequest(nil), m.reqs[n:]...)
}

func lastRequest(reqs []visionRequest) []visionRequest {
	if len(reqs) == 0 {
		return nil
	}
	return reqs[len(reqs)-1:]
}

func imageParts(reqs []visionRequest) []string {
	var out []string
	for _, r := range reqs {
		for _, p := range r.Parts {
			if strings.HasPrefix(p, "data:") || strings.HasPrefix(p, "http") {
				out = append(out, p)
			}
		}
	}
	return out
}

// summarise names each request's model and its user parts, an image
// part by its type and size.
func summarise(reqs []visionRequest) []string {
	var out []string
	for _, r := range reqs {
		var parts []string
		for _, p := range r.Parts {
			if strings.HasPrefix(p, "data:") {
				mime, data, _ := strings.Cut(strings.TrimPrefix(p, "data:"), ";base64,")
				parts = append(parts, fmt.Sprintf("[%s %d B]", mime, len(data)))
				continue
			}
			parts = append(parts, fmt.Sprintf("%q", clip(p, 140)))
		}
		out = append(out, r.Model+" "+strings.Join(parts, " "))
	}
	return out
}

// measuredFrames is every frame of an event stream read with no bound:
// its type, session, size and whether it holds image bytes.
type measuredFrames struct {
	mu  sync.Mutex
	all []measuredFrame
}

type measuredFrame struct {
	Name, Session string
	Size          int
	Files         bool
}

func measureFrames(ctx context.Context, t *testing.T, conn Connection) *measuredFrames {
	t.Helper()
	body, err := openSandboxEvents(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = body.Close() })
	m := &measuredFrames{}
	go func() {
		rd := bufio.NewReaderSize(body, 1<<20)
		for {
			line, err := rd.ReadString('\n')
			if strings.HasPrefix(line, "data:") {
				raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				var frame map[string]any
				if json.Unmarshal([]byte(raw), &frame) == nil {
					m.mu.Lock()
					m.all = append(m.all, measuredFrame{
						Name: find(frame, nameKeys), Session: find(frame, sessionKeys), Size: len(line),
						Files: strings.Contains(raw, `"files":[{`),
					})
					m.mu.Unlock()
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return m
}

func (m *measuredFrames) turnsEnded(session string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, f := range m.all {
		if f.Session == session && (f.Name == "session.execution.succeeded" || f.Name == "session.execution.failed") {
			n++
		}
	}
	return n
}

func (m *measuredFrames) executions(session string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, f := range m.all {
		if f.Session == session && strings.HasPrefix(f.Name, "session.execution.") {
			out = append(out, strings.TrimPrefix(f.Name, "session.execution."))
		}
	}
	return out
}

func (m *measuredFrames) large(over int) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	for _, f := range m.all {
		if f.Size > over {
			fmt.Fprintf(&b, "\t%-28s %9d B\n", f.Name, f.Size)
		}
	}
	return b.String()
}

func (m *measuredFrames) largest(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, f := range m.all {
		if f.Name == name {
			n = max(n, f.Size)
		}
	}
	return n
}

func (m *measuredFrames) withFiles() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int{}
	for _, f := range m.all {
		if f.Files {
			out[f.Name]++
		}
	}
	return out
}

// boundedRead is the recorder's own reader on a second stream: how many
// frames it delivered and the error that ended it.
type boundedRead struct {
	mu     sync.Mutex
	frames int
	err    error
	done   bool
}

func boundedReader(ctx context.Context, t *testing.T, conn Connection) *boundedRead {
	t.Helper()
	body, err := openSandboxEvents(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = body.Close() })
	b := &boundedRead{}
	go func() {
		err := readSSEFrames(ctx, body, func(string) bool {
			b.mu.Lock()
			b.frames++
			b.mu.Unlock()
			return true
		}, nil)
		b.mu.Lock()
		b.err, b.done = err, true
		b.mu.Unlock()
	}()
	return b
}

func (b *boundedRead) result() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.done {
		return fmt.Sprintf("still reading after %d frames", b.frames)
	}
	return fmt.Sprintf("ended after %d frames: %v", b.frames, b.err)
}

type storedFile struct {
	Data        string         `json:"data"`
	Mime        string         `json:"mime"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Source      map[string]any `json:"source"`
	Mention     any            `json:"mention"`
	Keys        []string       `json:"-"`
}

func (f storedFile) describe() string {
	w, h := decodedSize(f.Data)
	return fmt.Sprintf("%s %s %dx%d %d B base64, source %v, keys %v", f.Name, f.Mime, w, h, len(f.Data), f.Source, f.Keys)
}

// storedFiles is every file of the listed messages, newest first.
func storedFiles(t *testing.T, msgs []byte) []storedFile {
	t.Helper()
	var list struct {
		Data []struct {
			Type  string            `json:"type"`
			Files []json.RawMessage `json:"files"`
		} `json:"data"`
	}
	if err := json.Unmarshal(msgs, &list); err != nil {
		t.Fatalf("the messages: %v", err)
	}
	var out []storedFile
	for _, m := range list.Data {
		for _, raw := range m.Files {
			var f storedFile
			_ = json.Unmarshal(raw, &f)
			var keys map[string]any
			_ = json.Unmarshal(raw, &keys)
			for k := range keys {
				f.Keys = append(f.Keys, k)
			}
			out = append(out, f)
		}
	}
	return out
}
