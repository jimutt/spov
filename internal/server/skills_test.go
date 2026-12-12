package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/opencode/contract"
	"github.com/jimutt/spov/internal/store"
)

// realSkillInboxFrame is a person's message that attached a skill, as
// spike S-SK1 captured it at 2.4.2 (the skill's id and its directory
// renamed).
//
// @decision(DL-212)
const realSkillInboxFrame = `{"id":"evt_000000000008SyntheticId008","created":1795985301124,` +
	`"type":"session.inbox.enqueued","location":{"directory":"/workspace/spov"},` +
	`"data":{"inboxID":"msg_000000000007SyntheticId007","sessionID":"ses_000000000019SyntheticId019",` +
	`"item":{"type":"user","payload":{"text":"/review the diff","skills":[{"id":"review","name":"review",` +
	`"text":"<skill_content name=\"review\">\n# Skill: review\n\nRead the diff, then list what is risky.\n\n` +
	`Base directory for this skill: /workspace/spov/.opencode/skill/review\n\n<skill_files>\n</skill_files>\n</skill_content>",` +
	`"mention":{"start":0,"end":7,"text":"/review"}}]},"delivery":"steer"}},` +
	`"durable":{"aggregateID":"ses_000000000019SyntheticId019","seq":31,"version":1}}`

const realSkillMessageID = "msg_000000000007SyntheticId007"

// skillSandbox is a running session whose sandbox answers the skill
// list with list, and POST /prompt by refusing a skill it does not have
// as OpenCode does (spike S-SK1).
type skillSandbox struct {
	svc  *Service
	sess store.Session
	p    auth.Principal
	conv string

	mu      sync.Mutex
	lists   []string
	prompts []map[string]any
}

func newSkillSandbox(t *testing.T, list string, known ...string) *skillSandbox {
	t.Helper()
	f := &skillSandbox{}
	svc, job, _ := jobSandbox(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/api/skill"):
			f.lists = append(f.lists, r.URL.Query().Get("location[directory]"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, list)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/prompt"):
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			f.prompts = append(f.prompts, body)
			skills, _ := body["skills"].([]any)
			for _, s := range skills {
				id, _ := s.(map[string]any)["id"].(string)
				if !contains(known, id) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"_tag":"InvalidRequestError","message":"Skill not found: `+id+`","field":"skills"}`)
					return
				}
			}
			mid, _ := body["id"].(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"id":"`+mid+`","sessionID":"ses","time":{"created":1},"type":"user","payload":{"text":"x"},"delivery":"steer"}}`)
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	})
	ctx := context.Background()
	sess, err := svc.deps.Store.Sessions().Get(ctx, job.OrgID, job.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	setJobState(t, svc, job, store.JobRunning)
	f.conv = store.NewID(svc.deps.Now())
	if _, err := svc.deps.Store.Conversations().UpsertConversation(ctx, store.Conversation{
		ID: f.conv, OrgID: sess.OrgID, SessionID: sess.ID, OpenCodeID: "ses_1",
	}); err != nil {
		t.Fatal(err)
	}
	f.svc, f.sess, f.p = svc, sess, auth.Principal{OrgID: sess.OrgID, UserID: sess.OwnerID}
	return f
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// A skill list as the pinned build answers it, SKILL.md bodies included.
const aSkillList = `{"location":{"directory":"/workspace/spov"},"data":[` +
	`{"id":"opencode","name":"OpenCode","description":"Questions about OpenCode itself.","path":"skill://opencode/SKILL.md","content":"SECRET-BODY-1"},` +
	`{"id":"review","name":"review","description":"  Review a diff.  ","path":"/workspace/spov/.opencode/skill/review/SKILL.md","content":"SECRET-BODY-2"},` +
	`{"id":"dld-sandbox:lookup","name":"dld-sandbox:lookup","path":"/workspace/dld-sandbox/.agents/skills/lookup/SKILL.md","content":"SECRET-BODY-3"},` +
	`{"id":"bad\u0007id","name":"x","path":"/p","content":""}]}`

// A skill's repository is the workspace directory its file lies in, and
// nothing else the path says reaches the browser.
//
// @decision(DL-264)
func TestASkillsRepoIsTheWorkspaceDirectoryItsFileIsIn(t *testing.T) {
	for p, want := range map[string]string{
		"/workspace/spov/.claude/skills/x/SKILL.md":        "spov",
		"/workspace/spov/sub/.opencode/skill/x.md":         "spov",
		"/workspace/./spov//.agents/skills/x/SKILL.md":     "spov",
		"/workspace/../workspace/spov/.claude/skills/x.md": "spov",
		"skill://opencode/SKILL.md":                        "",
		"/root/.claude/skills/x/SKILL.md":                  "",
		"/workspace/.claude/skills/x/SKILL.md":             "",
		"/workspace/out/x/SKILL.md":                        "",
		"/workspace/.scratch/x/SKILL.md":                   "",
		"/workspace/x.md":                                  "",
		"/workspace/../etc/x/SKILL.md":                     "",
		"/workspacex/spov/SKILL.md":                        "",
		"workspace/spov/SKILL.md":                          "",
		"/workspace/bad\adir/SKILL.md":                     "",
		"":                                                 "",
	} {
		if got := skillRepo(p); got != want {
			t.Errorf("skillRepo(%q) = %q, want %q", p, got, want)
		}
	}
}

// The list is read from the sandbox at the session's landing when
// asked, and answers names and descriptions only.
//
// @decision(DL-209)
func TestTheSkillListIsReadLiveAndCutToNamesAndDescriptions(t *testing.T) {
	f := newSkillSandbox(t, aSkillList)
	list, err := f.svc.Skills(context.Background(), f.p, f.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []SkillView{
		{ID: "opencode", Name: "OpenCode", Description: "Questions about OpenCode itself."},
		{ID: "review", Name: "review", Description: "Review a diff.", Repo: "spov"},
		{ID: "dld-sandbox:lookup", Name: "dld-sandbox:lookup", Repo: "dld-sandbox"},
	}
	if len(list.Skills) != len(want) || list.Skills[0] != want[0] || list.Skills[1] != want[1] || list.Skills[2] != want[2] {
		t.Errorf("skills = %+v, want %+v", list.Skills, want)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "SECRET-BODY") || strings.Contains(string(raw), "path") || strings.Contains(string(raw), "/workspace") {
		t.Errorf("the answer carries a SKILL.md body or a path: %s", raw)
	}
	if len(f.lists) != 1 || f.lists[0] != sessionDir(f.sess) {
		t.Errorf("the sandbox was asked %v, want once at %q", f.lists, sessionDir(f.sess))
	}
}

func TestASkillListOverItsBoundIsRefusedWhole(t *testing.T) {
	big := `{"location":{"directory":"/w"},"data":[{"id":"a","name":"a","path":"/p","content":"` + strings.Repeat("x", MaxSkillListBytes) + `"}]}`
	f := newSkillSandbox(t, big)
	if _, err := f.svc.Skills(context.Background(), f.p, f.sess.ID); !errors.Is(err, ErrSkillsUnread) {
		t.Fatalf("got %v", err)
	}
}

func TestAStoppedSessionOffersNoSkillsAndAsksNoSandbox(t *testing.T) {
	f := newSkillSandbox(t, aSkillList)
	ctx := context.Background()
	if _, err := f.svc.deps.Store.Sessions().MarkStopped(ctx, f.sess.OrgID, f.sess.ID, store.StateStopped, f.svc.deps.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Skills(ctx, f.p, f.sess.ID); !errors.Is(err, ErrSessionNotRunning) {
		t.Fatalf("got %v", err)
	}
	if len(f.lists) != 0 {
		t.Error("a stopped session's sandbox was asked")
	}
}

// A message's skills ride on the prompt route beside its id and its
// metadata, each with its mention read from the text.
//
// @decision(DL-210)
func TestAMessageAttachesSkillsOnThePromptRoute(t *testing.T) {
	f := newSkillSandbox(t, aSkillList, "review")
	start, end := 0, 7
	sent, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, SteerRequest{
		Text: "/review the diff", ID: "msg_withskill", After: "continue",
		Skills: []SteerSkill{{ID: "review", Start: &start, End: &end}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sent.ID != "msg_withskill" || len(f.prompts) != 1 {
		t.Fatalf("sent %+v after %d prompts", sent, len(f.prompts))
	}
	body := f.prompts[0]
	skills, _ := body["skills"].([]any)
	if len(skills) != 1 {
		t.Fatalf("the prompt's skills: %#v", body["skills"])
	}
	sk := skills[0].(map[string]any)
	mention, _ := sk["mention"].(map[string]any)
	if sk["id"] != "review" || mention["text"] != "/review" || mention["start"] != float64(0) || mention["end"] != float64(7) {
		t.Errorf("the skill sent: %#v", sk)
	}
	if body["id"] != "msg_withskill" || body["text"] != "/review the diff" || body["metadata"] == nil {
		t.Errorf("the prompt lost what a message carries: %#v", body)
	}
}

func TestASkillTheSandboxDoesNotHaveIsTheCallersMistake(t *testing.T) {
	f := newSkillSandbox(t, aSkillList, "review")
	_, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, SteerRequest{Text: "/nope hi", Skills: []SteerSkill{{ID: "nope"}}})
	if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "Skill not found: nope") {
		t.Fatalf("got %v", err)
	}
	if status := toSteerHumaError(err).(interface{ GetStatus() int }).GetStatus(); status != http.StatusUnprocessableEntity {
		t.Errorf("status %d, want 422", status)
	}
}

func TestASkillsMentionAndCountAreCheckedBeforeTheSandbox(t *testing.T) {
	f := newSkillSandbox(t, aSkillList, "review")
	two, nine := 2, 9
	for name, skills := range map[string][]SteerSkill{
		"past the text":   {{ID: "review", Start: &two, End: &nine}},
		"only a start":    {{ID: "review", Start: &two}},
		"a control in id": {{ID: "re\nview"}},
		"too many":        {{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}, {ID: "f"}},
	} {
		if _, err := f.svc.Steer(context.Background(), f.p, f.sess.ID, SteerRequest{Text: "/review", Skills: skills}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if len(f.prompts) != 0 {
		t.Errorf("the sandbox saw %d prompts", len(f.prompts))
	}
}

// A person's message names the skills it attached, on the log and as
// a stored message, and never carries their text.
//
// @decision(DL-212)
func TestAMessageNamesTheSkillsItAttached(t *testing.T) {
	ev := store.Event{Source: store.SourceOpenCode, Name: jobs.EventInboxEnqueued, Raw: []byte(realSkillInboxFrame)}
	if got := storedSkills(ev, "user"); len(got) != 1 || got[0] != (SkillRef{ID: "review", Name: "review"}) {
		t.Errorf("storedSkills = %+v", got)
	}
	if got := storedSkills(ev, "synthetic"); got != nil {
		t.Errorf("a synthetic item named skills: %+v", got)
	}
	msg := store.Message{Role: "user", Raw: []byte(`{"id":"msg_1","text":"/review x","skills":[{"id":"review","name":"review","text":"<skill_content>long</skill_content>"}]}`)}
	if got := messageSkills(msg); len(got) != 1 || got[0].ID != "review" {
		t.Errorf("messageSkills = %+v", got)
	}
	raw, _ := json.Marshal(storedSkills(ev, "user"))
	if strings.Contains(string(raw), "Read the diff") {
		t.Errorf("a skill's text reached its name: %s", raw)
	}
}

// A skill's instructions are read back from the message's stored
// enqueue, its wrappers removed, and from nowhere else.
//
// @decision(DL-212)
func TestASkillsInstructionsAreReadFromTheStore(t *testing.T) {
	f := newSkillSandbox(t, aSkillList)
	ctx := context.Background()
	contract.CheckEventFrame(t, []byte(realSkillInboxFrame))
	if _, err := f.svc.deps.Store.Conversations().PutEvents(ctx, []store.Event{{
		ID: store.NewID(f.svc.deps.Now()), OrgID: f.sess.OrgID, SessionID: f.sess.ID, ConversationID: f.conv,
		Source: store.SourceOpenCode, Seq: 1,
		Name: jobs.EventInboxEnqueued, At: f.svc.deps.Now(), Raw: []byte(realSkillInboxFrame),
	}}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.SkillText(ctx, f.p, f.sess.ID, realSkillMessageID, "review")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "review" || !strings.HasPrefix(got.Text, "# Skill: review") || strings.Contains(got.Text, "skill_content") || strings.Contains(got.Text, "skill_files") {
		t.Errorf("got %+v", got)
	}
	if _, err := f.svc.SkillText(ctx, f.p, f.sess.ID, realSkillMessageID, "other"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a skill the message did not attach: %v", err)
	}
	if len(f.lists) != 0 || len(f.prompts) != 0 {
		t.Error("reading a skill's instructions reached the sandbox")
	}
}

func TestUnwrapSkillText(t *testing.T) {
	for in, want := range map[string]string{
		"<skill_content name=\"a\">\n# A\n\nbody\n<skill_files>\nx\n</skill_files>\n</skill_content>": "# A\n\nbody",
		"plain": "plain",
	} {
		if got := unwrapSkillText(in); got != want {
			t.Errorf("unwrapSkillText(%q) = %q, want %q", in, got, want)
		}
	}
}

// A stored user message that attached a skill, as S-SK1 read it back:
// its text is what the person wrote, never the skill's instructions or
// the mention repeated.
//
// @decision(DL-212)
func TestAMessagesTextLeavesOutTheSkillItAttached(t *testing.T) {
	body := `{"data":[{"id":"msg_01a229101f57spike0001","time":{"created":1795985252210},"type":"user",` +
		`"text":"/alpha say hello","skills":[{"id":"alpha","name":"alpha",` +
		`"text":"<skill_content name=\"alpha\">\n# Skill: alpha\n\nSKILL-BODY-ALPHA: answer in one word.\n</skill_content>",` +
		`"mention":{"start":0,"end":6,"text":"/alpha"}}]}]}`
	got := parseMessages([]byte(body))
	if len(got) != 1 || got[0].Text != "/alpha say hello" {
		t.Fatalf("parsed %+v", got)
	}
	if refs := messageSkills(store.Message{Role: "user", Raw: got[0].Raw}); len(refs) != 1 || refs[0].ID != "alpha" {
		t.Errorf("the message no longer names its skill: %+v", refs)
	}
}

// Offsets count UTF-16 code units in the text as sent, as a browser
// does, so an emoji or leading space before the mention moves nothing.
//
// @decision(DL-210)
func TestAMentionIsCountedAsTheBrowserCounts(t *testing.T) {
	sent := "  😀 /review it"
	trimmed := strings.TrimSpace(sent)
	start, end := 5, 12 // two spaces, a surrogate pair, a space, then "/review"
	got, err := skillAttachments(sent, trimmed, []SteerSkill{{ID: "review", Start: &start, End: &end}})
	if err != nil {
		t.Fatal(err)
	}
	m := got[0]["mention"].(map[string]any)
	if m["text"] != "/review" || m["start"] != 3 || m["end"] != 10 {
		t.Errorf("mention = %#v", m)
	}
	zero, one := 0, 1
	if _, err := skillAttachments(sent, trimmed, []SteerSkill{{ID: "review", Start: &zero, End: &one}}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("a mention inside the trimmed space: %v", err)
	}
	if _, err := skillAttachments("/a /a", "/a /a", []SteerSkill{{ID: "a"}, {ID: "a"}}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("a skill attached twice: %v", err)
	}
	if _, err := skillAttachments("x", "x", []SteerSkill{{ID: "a\u202ex"}}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("an id with a bidi override: %v", err)
	}
}

func TestASkillTheSandboxCannotLoadIsItsFault(t *testing.T) {
	ref := &sandboxRefusal{err: errors.New("writing: the sandbox answered 502"), Tag: "SkillLoadError", Field: "skills", Message: "skill broken has no SKILL.md"}
	err := skillRefusal(ref)
	if !errors.Is(err, ErrSkillNotLoaded) {
		t.Fatalf("got %v", err)
	}
	if status := toSteerHumaError(err).(interface{ GetStatus() int }).GetStatus(); status != http.StatusBadGateway {
		t.Errorf("status %d", status)
	}
}

func TestAMessageNamesAtMostFiveSkills(t *testing.T) {
	var sk skillsJSON
	for i := range 7 {
		sk = append(sk, struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Text string `json:"text"`
		}{ID: string(rune('a' + i)), Name: "n"})
	}
	if got := sk.refs(); len(got) != MaxSkillsPerMessage {
		t.Errorf("named %d", len(got))
	}
}

func TestALongSkillTextIsCutOnACharacterBoundary(t *testing.T) {
	f := newSkillSandbox(t, aSkillList)
	ctx := context.Background()
	long := strings.Repeat("é", MaxSkillTextBytes)
	frame := strings.Replace(realSkillInboxFrame, "Read the diff, then list what is risky.", long, 1)
	if _, err := f.svc.deps.Store.Conversations().PutEvents(ctx, []store.Event{{
		ID: store.NewID(f.svc.deps.Now()), OrgID: f.sess.OrgID, SessionID: f.sess.ID, ConversationID: f.conv,
		Source: store.SourceOpenCode, Seq: 1, Name: jobs.EventInboxEnqueued, At: f.svc.deps.Now(), Raw: []byte(frame),
	}}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.SkillText(ctx, f.p, f.sess.ID, realSkillMessageID, "review")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || len(got.Text) > MaxSkillTextBytes || !utf8.ValidString(got.Text) {
		t.Errorf("truncated %v, %d bytes, valid %v", got.Truncated, len(got.Text), utf8.ValidString(got.Text))
	}
}

// Over HTTP: the list is never cached, a stopped session is a 409 and
// a sandbox that fails is a 502; an unknown skill is a 422.
//
// @decision(DL-209) @decision(DL-210)
func TestTheSkillRoutesAnswerAsDecided(t *testing.T) {
	f := newAPIFixture(t)
	sess := runningSession(t, f)
	res, body := f.do(http.MethodGet, "/api/v1/sessions/"+sess.ID+"/skills", nil)
	// The API fixture's sandbox has no skill route: a 502, never a 500.
	if res.StatusCode != http.StatusBadGateway {
		t.Errorf("a sandbox that cannot list: %d %s", res.StatusCode, body)
	}
	if _, err := f.store.Sessions().MarkStopped(context.Background(), sess.OrgID, sess.ID, store.StateStopped, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if res, body := f.do(http.MethodGet, "/api/v1/sessions/"+sess.ID+"/skills", nil); res.StatusCode != http.StatusConflict {
		t.Errorf("a stopped session: %d %s", res.StatusCode, body)
	}
}
