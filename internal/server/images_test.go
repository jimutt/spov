package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/store"
)

// The images' first bytes, which is all the server types them by.
var (
	aPNG  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	aJPEG = append([]byte("\xff\xd8\xff\xe0"), bytes.Repeat([]byte{2}, 64)...)
	aBMP  = append([]byte("BM"), bytes.Repeat([]byte{3}, 64)...)
)

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// imageSandbox is a running session whose sandbox answers POST /prompt
// as OpenCode 2.4.2 does: with the whole payload echoed back (S-IM1).
type imageSandbox struct {
	svc  *Service
	sess store.Session
	p    auth.Principal

	mu      sync.Mutex
	prompts []map[string]any
}

func newImageSandbox(t *testing.T) *imageSandbox {
	t.Helper()
	f := &imageSandbox{}
	svc, job, _ := jobSandbox(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/prompt") {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.prompts = append(f.prompts, body)
		f.mu.Unlock()
		// The echo is the whole payload, far past what spov reads of
		// it, with an id that is not the one sent.
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"payload":`+string(raw)+`,"padding":"`+strings.Repeat("x", MaxCreatedSessionBytes)+`","id":"msg_notthis"}}`)
	})
	ctx := context.Background()
	sess, err := svc.deps.Store.Sessions().Get(ctx, job.OrgID, job.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	setJobState(t, svc, job, store.JobRunning)
	if _, err := svc.deps.Store.Conversations().UpsertConversation(ctx, store.Conversation{
		ID: store.NewID(svc.deps.Now()), OrgID: sess.OrgID, SessionID: sess.ID, OpenCodeID: "ses_1",
	}); err != nil {
		t.Fatal(err)
	}
	f.svc, f.sess, f.p = svc, sess, auth.Principal{OrgID: sess.OrgID, UserID: sess.OwnerID}
	return f
}

// What reaches the prompt is the person's text and the person's images,
// in order, typed by their bytes, and nothing else.
//
// @decision(DL-204)
func TestAMessagesImagesReachThePromptAsTheyWereSent(t *testing.T) {
	f := newImageSandbox(t)
	sent, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, SteerRequest{
		Text:   "the bug, as it looks",
		Images: []SteerImage{{Name: "before.png", Data: b64(aPNG)}, {Data: b64(aJPEG)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.prompts) != 1 {
		t.Fatalf("%d prompts", len(f.prompts))
	}
	body := f.prompts[0]
	files, _ := body["files"].([]any)
	want := []map[string]any{
		{"uri": "data:image/png;base64," + b64(aPNG), "name": "before.png"},
		{"uri": "data:image/jpeg;base64," + b64(aJPEG), "name": "image-2.jpg"},
	}
	if len(files) != len(want) {
		t.Fatalf("files %#v", body["files"])
	}
	for i, file := range files {
		got := file.(map[string]any)
		if len(got) != 2 || got["uri"] != want[i]["uri"] || got["name"] != want[i]["name"] {
			t.Errorf("file %d: %#v, want %#v", i, got, want[i])
		}
	}
	if body["text"] != "the bug, as it looks" {
		t.Errorf("text %#v", body["text"])
	}
	// An id spov minted, since the answer echoes past what is read.
	id, _ := body["id"].(string)
	if !regexp.MustCompile(`^msg_[0-9a-f]{12}[0-9A-Za-z]{14}$`).MatchString(id) || sent.ID != id {
		t.Errorf("sent the id %q, answered %q", id, sent.ID)
	}
}

// An image's type is read from its bytes, never from its name or a
// claim, and only the four types OpenCode sends on are taken.
//
// @decision(DL-204)
func TestAnImageIsTypedFromItsBytes(t *testing.T) {
	got, err := validImages([]SteerImage{{Name: "shot.jpg", Data: b64(aPNG)}})
	if err != nil || got[0].mime != "image/png" || got[0].name != "shot.jpg" {
		t.Fatalf("a PNG named .jpg: %+v, %v", got, err)
	}
	_, err = validImages([]SteerImage{{Name: "diagram.bmp", Data: b64(aBMP)}})
	if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "diagram.bmp") {
		t.Fatalf("a BMP: %v", err)
	}
}

// Every limit is checked before the sandbox is asked.
//
// @decision(DL-204)
func TestTheImageLimitsAreCheckedBeforeTheSandbox(t *testing.T) {
	f := newImageSandbox(t)
	seven := b64(append(append([]byte{}, aPNG...), make([]byte, 7<<20)...))
	for name, req := range map[string]SteerRequest{
		"five images":     {Text: "x", Images: []SteerImage{{Data: b64(aPNG)}, {Data: b64(aPNG)}, {Data: b64(aPNG)}, {Data: b64(aPNG)}, {Data: b64(aPNG)}}},
		"one over 10 MiB": {Text: "x", Images: []SteerImage{{Data: b64(append(append([]byte{}, aPNG...), make([]byte, MaxMessageImageBytes)...))}}},
		"over 20 MiB":     {Text: "x", Images: []SteerImage{{Data: seven}, {Data: seven}, {Data: seven}}},
		"not base64":      {Text: "x", Images: []SteerImage{{Data: "not base64!"}}},
		"a path name":     {Text: "x", Images: []SteerImage{{Name: "../shot.png", Data: b64(aPNG)}}},
		"a control name":  {Text: "x", Images: []SteerImage{{Name: "shot\u202e.png", Data: b64(aPNG)}}},
		"a long name":     {Text: "x", Images: []SteerImage{{Name: strings.Repeat("a", MaxImageNameBytes+1), Data: b64(aPNG)}}},
		"nothing at all":  {Text: "  "},
	} {
		if _, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, req); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.prompts) != 0 {
		t.Errorf("%d refused sends reached the sandbox", len(f.prompts))
	}
	// Images alone are a message.
	if _, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, SteerRequest{Images: []SteerImage{{Data: b64(aPNG)}}}); err != nil {
		t.Fatalf("images alone: %v", err)
	}
	if f.prompts[0]["text"] != "" {
		t.Errorf("text %#v", f.prompts[0]["text"])
	}
}

// The marker counts a message's images and holds none of their bytes or
// names.
//
// @decision(DL-204)
func TestTheSteerMarkerCountsImagesAndHoldsNothingOfThem(t *testing.T) {
	f := newImageSandbox(t)
	if _, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, SteerRequest{
		Text: "two", Images: []SteerImage{{Name: "secret-name.png", Data: b64(aPNG)}, {Data: b64(aJPEG)}},
	}); err != nil {
		t.Fatal(err)
	}
	events, err := f.svc.deps.Store.Conversations().ListEvents(context.Background(), f.sess.OrgID, f.sess.ID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		if e.Name != MarkerSteered {
			continue
		}
		found = true
		var r jobs.SteerRecord
		if err := json.Unmarshal(e.Raw, &r); err != nil || r.Images != 2 {
			t.Errorf("the record %s: %v", e.Raw, err)
		}
		all := string(e.Raw) + e.Text
		if strings.Contains(all, "secret-name") || strings.Contains(all, b64(aPNG)[:12]) {
			t.Errorf("the marker holds an image: %s / %s", e.Raw, e.Text)
		}
	}
	if !found {
		t.Fatal("no marker")
	}
}

// At most two sends with images per user and eight per replica are
// served at once, and a refusal says when to come back.
//
// @decision(DL-204)
func TestSendsWithImagesInFlightAreCapped(t *testing.T) {
	c := newImageSends(ImageSendsPerUser, ImageSendsPerReplica)
	var held []func()
	for range ImageSendsPerUser {
		release, err := c.take("u1")
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, release)
	}
	if _, err := c.take("u1"); !errors.Is(err, ErrTooManyImageSends) {
		t.Fatalf("a third for one user: %v", err)
	}
	held[0]()
	held[0]()
	if _, err := c.take("u1"); err != nil {
		t.Fatalf("after a release: %v", err)
	}
	for i := range ImageSendsPerReplica - ImageSendsPerUser {
		if _, err := c.take("user-" + string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.take("another"); !errors.Is(err, ErrTooManyImageSends) {
		t.Fatalf("past the replica's eight: %v", err)
	}
	herr := toSteerHumaError(ErrTooManyImageSends)
	se, _ := errors.AsType[huma.StatusError](herr)
	he, _ := errors.AsType[huma.HeadersError](herr)
	if se == nil || he == nil || se.GetStatus() != http.StatusTooManyRequests || he.GetHeaders().Get("Retry-After") == "" {
		t.Errorf("the refusal %#v", herr)
	}
}

// A resume's message is stored until the sandbox runs, so it takes no
// image.
//
// @decision(DL-204)
func TestAResumesMessageTakesNoImages(t *testing.T) {
	f := newImageSandbox(t)
	_, err := f.svc.firstMessage(context.Background(), f.sess, &SteerRequest{Text: "x", Images: []SteerImage{{Data: b64(aPNG)}}})
	if !errors.Is(err, ErrImagesOnAResume) {
		t.Fatalf("got %v", err)
	}
}

// The send route takes a message's images, and is not a create.
//
// @decision(DL-204)
func TestTheSendRouteTakesItsImagesRoom(t *testing.T) {
	if got := maxBodyBytesFor("/api/v1/sessions/s1/messages"); got != MaxMessageBodyBytes {
		t.Errorf("the send's body limit is %d", got)
	}
	if got := maxBodyBytesFor("/api/v1/sessions/s1/messages/msg_1"); got != MaxBodyBytes {
		t.Errorf("a cancel's body limit is %d", got)
	}
	if createOperations["send-message"] {
		t.Error("a send is counted as a create")
	}
	// 20 MiB of images as base64 with room for the rest of the body.
	if MaxMessageBodyBytes < base64.StdEncoding.EncodedLen(MaxMessageImagesBytes)+MaxMessageBytes+1<<20 {
		t.Errorf("the body limit %d cannot hold the images", MaxMessageBodyBytes)
	}
}
