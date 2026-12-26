package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jimutt/spov/internal/opencode/contract"
	"github.com/jimutt/spov/internal/session"
	"github.com/jimutt/spov/internal/store"
)

const (
	carriedTokens = `"cost":0.25,"tokens":{"input":1,"output":2,"reasoning":0,"cache":{"read":0,"write":0}},"time":{"created":1788266065984,"updated":1788266065990}`
	carriedRoot   = `{"data":{"info":{"id":"ses_root","projectID":"p","title":"Fix the parser","agent":"mine","model":{"providerID":"local","id":"llama"},` +
		`"permissions":[{"action":"*","resource":"*","effect":"allow"}],"location":{"directory":"/home/me/app"},` + carriedTokens + `},"messages":[` +
		`{"id":"msg_1","type":"user","text":"Look at this","time":{"created":1788266065984},"files":[{"data":"aGVsbG8=","mime":"image/png","source":{"type":"inline"},"name":"shot.png"}]},` +
		`{"id":"msg_2","type":"user","text":"And fix it","time":{"created":1788266065985}}]}}`
	carriedChild = `{"info":{"id":"ses_child","parentID":"ses_root","projectID":"p","location":{"directory":"/home/me/app"},` + carriedTokens + `},"messages":[` +
		`{"id":"msg_3","type":"user","text":"Search","time":{"created":1788266065986}}]}`
)

// importStub is a sandbox's OpenCode that takes imports, and refuses the
// conversations named in refuse.
type importStub struct {
	*httptest.Server
	noHead bool
	mu     sync.Mutex
	bodies []map[string]any
}

func newImportStub(t *testing.T, refuse ...string) *importStub {
	t.Helper()
	stub := &importStub{}
	stub.Server = httptest.NewServer(contract.Checked(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && stub.noHead {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodPost {
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/experimental/session/"), "/log")
			_, _ = io.WriteString(w, logItem(t, `{"type":"log.synced","aggregateID":"`+id+`","seq":2}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		id, _ := body["info"].(map[string]any)["id"].(string)
		for _, no := range refuse {
			if id == no {
				http.Error(w, `{"_tag":"InvalidRequestError","message":"no"}`, http.StatusBadRequest)
				return
			}
		}
		stub.mu.Lock()
		stub.bodies = append(stub.bodies, body)
		stub.mu.Unlock()
		_, _ = io.WriteString(w, `{"data":{"id":"`+id+`"}}`)
	})))
	t.Cleanup(stub.Close)
	return stub
}

// carryInto launches a session that carries exports into the stub, and
// returns it once it runs.
func carryInto(t *testing.T, stub *importStub, exports string) (*apiFixture, store.Session) {
	t.Helper()
	f := newAPIFixtureWith(t, func(d *Deps) {
		launch := d.Launch
		d.Launch = func(ctx context.Context, opts session.Options, steps session.StepReporter) (*session.Session, error) {
			if !opts.Carried {
				t.Error("the launch does not say that a conversation came along")
			}
			live, err := launch(ctx, opts, steps)
			if live != nil {
				live.URL, live.Landing = stub.URL, "/workspace/app"
			}
			return live, err
		}
	})
	packed, err := PackConversations(strings.NewReader(exports))
	if err != nil {
		t.Fatal(err)
	}
	id := f.create(SessionRequest{Name: "carry", Repos: []RepoRef{{Platform: "github", Owner: "acme", Name: "app"}}, Conversation: packed})
	f.events(id)
	sess := f.session(id)
	if sess.State != store.StateRunning {
		t.Fatalf("the session is %s: %s", sess.State, sess.Error)
	}
	return f, sess
}

// A carried conversation is imported into the sandbox's own folder with
// none of the other computer's settings, and stored without its
// attachments' bytes, before the session runs.
//
// @decision(DL-291)
func TestALaunchBringsTheConversationItCarries(t *testing.T) {
	stub := newImportStub(t)
	f, sess := carryInto(t, stub, carriedRoot+"\n"+carriedChild)
	ctx := context.Background()

	if len(stub.bodies) != 2 {
		t.Fatalf("%d imports, want the root and its subagent", len(stub.bodies))
	}
	root := stub.bodies[0]
	info := root["info"].(map[string]any)
	if got := root["location"].(map[string]any)["directory"]; got != "/workspace/app" {
		t.Errorf("imported into %v", got)
	}
	for _, key := range []string{"permissions", "agent", "metadata", "revert", "fork"} {
		if info[key] != nil {
			t.Errorf("%s came along: %v", key, info[key])
		}
	}
	if m, _ := info["model"].(map[string]any); m["id"] == "llama" {
		t.Errorf("the other computer's model came along: %v", m)
	}
	if info["title"] != "Fix the parser" || info["cost"] != 0.25 {
		t.Errorf("info %v", info)
	}
	first := root["messages"].([]any)[0].(map[string]any)
	if first["files"].([]any)[0].(map[string]any)["data"] != "aGVsbG8=" {
		t.Error("the image's bytes did not reach the sandbox")
	}

	convs, err := f.store.Conversations().ListConversations(ctx, sess.OrgID, sess.ID)
	if err != nil || len(convs) != 2 {
		t.Fatalf("stored %d conversations, %v", len(convs), err)
	}
	primary, _ := store.Primary(convs)
	if primary.OpenCodeID != "ses_root" || primary.SeqBase != 0 || primary.SeqAfter != 2 || primary.Title != "Fix the parser" {
		t.Errorf("the main conversation is %+v", primary)
	}
	msgs, err := f.store.Conversations().ListMessages(ctx, sess.OrgID, sess.ID)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("stored %d messages, %v", len(msgs), err)
	}
	for _, m := range msgs {
		if strings.Contains(string(m.Raw), "aGVsbG8=") {
			t.Error("an attachment's bytes are stored")
		}
	}
	if !sess.Request.Carried || sess.Request.Conversations != nil {
		t.Error("the stored request should say a conversation came along, and not hold it")
	}
}

// @decision(DL-291)
func TestALaunchGoesOnWithoutAConversationItCannotImport(t *testing.T) {
	stub := newImportStub(t, "ses_root")
	f, sess := carryInto(t, stub, carriedRoot+carriedChild)
	ctx := context.Background()
	if len(stub.bodies) != 0 {
		t.Errorf("imported %d without their root", len(stub.bodies))
	}
	if convs, _ := f.store.Conversations().ListConversations(ctx, sess.OrgID, sess.ID); len(convs) != 0 {
		t.Errorf("stored %d conversations the sandbox does not have", len(convs))
	}
	if _, err := f.store.Conversations().FindEvent(ctx, sess.OrgID, sess.ID, MarkerImportFailed, nil); err != nil {
		t.Errorf("the failure is not in the log: %v", err)
	}
}

// The sandbox has what it imported, so it is stored whatever becomes of
// the read after it.
//
// @decision(DL-291)
func TestAConversationWhoseLogCannotBeReadIsStillThere(t *testing.T) {
	stub := newImportStub(t)
	stub.noHead = true
	f, sess := carryInto(t, stub, carriedRoot+carriedChild)
	convs, _ := f.store.Conversations().ListConversations(context.Background(), sess.OrgID, sess.ID)
	if len(convs) != 2 || convs[0].SeqAfter != 2 {
		t.Errorf("stored %+v", convs)
	}
}

// @decision(DL-291)
func TestACarriedConversationIsChecked(t *testing.T) {
	for name, tc := range map[string]struct{ in, says string }{
		"empty":               {"", "empty"},
		"not JSON":            {"hello", "not JSON"},
		"not an export":       {`{"a":1}`, "not an OpenCode session export"},
		"a subagent alone":    {carriedChild, "is a subagent's"},
		"twice":               {carriedRoot + strings.ReplaceAll(carriedRoot, `"msg_`, `"msg_b`), "there twice"},
		"a second root":       {carriedRoot + strings.ReplaceAll(strings.Replace(carriedChild, `"parentID":"ses_root",`, "", 1), "ses_child", "ses_two"), "does not follow"},
		"a message id reused": {carriedRoot + strings.Replace(carriedChild, "msg_3", "msg_1", 1), "no id of its own"},
		"a path as an id":     {strings.ReplaceAll(carriedRoot, "ses_root", "../ses"), "not an OpenCode session export"},
	} {
		if _, err := PackConversations(strings.NewReader(tc.in)); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v, want %q", name, err, tc.says)
		}
	}
	for name, in := range map[string]string{
		"a list of nothing":  strings.Replace(carriedChild, `"messages":[`, `"messages":[`+strings.Repeat("0,", 1<<20), 1),
		"nested without end": strings.Repeat(`{"data":`, 4<<20),
	} {
		var err error
		if spent := testing.AllocsPerRun(1, func() { _, err = parseCarried([]byte(in)) }); err == nil || spent > 1000 {
			t.Errorf("%s: %v after %.0f allocations", name, err, spent)
		}
	}
	undone, err := parseCarried([]byte(strings.Replace(carriedRoot, `"agent":"mine"`, `"revert":{"messageID":"msg_2"}`, 1)))
	if err != nil || len(undone[0].Messages) != 1 {
		t.Errorf("an undone message came along: %v, %d messages", err, len(undone[0].Messages))
	}
	writing, err := parseCarried([]byte(strings.Replace(carriedRoot, `{"id":"msg_2",`, `{"id":"msg_9","type":"assistant","time":{"created":1}},{"id":"msg_2",`, 1)))
	if err != nil || len(writing[0].Messages) != 2 {
		t.Errorf("a message still being written came along: %v", err)
	}
	big := strings.Replace(carriedRoot, "And fix it", strings.Repeat("a", MaxCarriedBytes), 1)
	if _, err := PackConversations(strings.NewReader(big)); err == nil || !strings.Contains(err.Error(), "over 128 MiB") {
		t.Errorf("too large: %v", err)
	}
	for _, field := range []string{"***", "aGVsbG8=", strings.Repeat("A", MaxCarriedPackedBytes*4/3+64)} {
		if _, err := unpackConversations(field); err == nil {
			t.Errorf("%.10s… was taken", field)
		}
	}
	f := newAPIFixture(t)
	req := SessionRequest{Repos: []RepoRef{{Platform: "github", Owner: "acme", Name: "app"}}, Conversation: "***"}
	if res, _ := f.do(http.MethodPost, "/api/v1/sessions", req); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a bad conversation answered %d", res.StatusCode)
	}
}
