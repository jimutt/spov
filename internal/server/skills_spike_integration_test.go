//go:build integration

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/opencode"
)

// Spike S-SK1: what the pinned build does with skills, measured on its
// own binary with a fake model, no Modal and no key. It records where a
// repository's skills are found and the list's shape by location
// (DL-209), what a prompt that attaches a skill sends the model, stores
// and streams, what an unknown skill id answers (DL-210), and whether a
// skill loads in a job's session under spov's plugin. Re-run it on an
// OpenCode bump.
//
//	SPOV_PROBE=1 go test -tags integration ./internal/server/ -run SSK1 -v
//
// @decision(DL-209) @decision(DL-210) @decision(DL-212)
func TestIntegrationSSK1Skills(t *testing.T) {
	if os.Getenv("SPOV_PROBE") == "" && os.Getenv("SPOV_PROBE_OPENCODE") == "" {
		t.Skip("set SPOV_PROBE=1 to run the spike")
	}
	bin := probeBinary(context.Background(), t)
	for _, job := range []bool{false, true} {
		name := "interactive"
		if job {
			name = "job"
		}
		t.Run(name, func(t *testing.T) { runSSK1(t, bin, job) })
	}
	t.Run("multi-repo", func(t *testing.T) { runSSK1MultiRepo(t, bin) })
	t.Run("multi-repo landed in one", func(t *testing.T) { runSSK1Landed(t, bin) })
}

// skillLocations are where a repository may keep a skill; the spike
// writes one to each and records which the list finds.
var skillLocations = map[string]string{
	"alpha": ".opencode/skill",
	"beta":  ".opencode/skills",
	"gamma": ".claude/skills",
}

func runSSK1(t *testing.T, bin string, job bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	work := t.TempDir()
	repo := filepath.Join(work, "repo")
	for skill, dir := range skillLocations {
		path := filepath.Join(repo, dir, skill, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: The %s skill, from %s.\n---\n\nSKILL-BODY-%s: answer in one word.\n", skill, skill, dir, strings.ToUpper(skill))
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// A sandbox's repositories are clones; OpenCode finds a project by
	// its git root.
	if out, err := git.Command(ctx, repo, nil, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}

	model := newSkillModel(t)
	plugin, env := "", []string{}
	if job {
		source, err := opencode.Plugin{
			Kind: "report", Goal: "Say ok, then finish. " + probeComplete, Dir: repo,
		}.Source()
		if err != nil {
			t.Fatal(err)
		}
		plugin, env = source, []string{"OPENCODE_CONFIG_CONTENT=" + opencode.JobConfigJSON("", false, nil)}
	}
	conn := startProbeServerWith(ctx, t, bin, model.URL, repo, plugin, env...)
	if _, err := opencode.NewClient(conn.URL, conn.Password).WaitHealthy(ctx, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	frames := captureFrames(ctx, t, conn)
	run := &spikeRun{t: t, ctx: ctx, conn: conn, start: time.Now()}

	// The list, at the repository and at the server's own default.
	type info struct {
		ID, Name, Description, Path string
		Content                     string
		Autoinvoke                  *bool
	}
	list := func(location string) []info {
		path := "/api/skill"
		if location != "" {
			path += "?" + url.Values{"location[directory]": {location}}.Encode()
		}
		code, raw := run.doRoot(http.MethodGet, path)
		var got struct {
			Location json.RawMessage `json:"location"`
			Data     []info          `json:"data"`
		}
		if code != http.StatusOK || json.Unmarshal(raw, &got) != nil {
			t.Fatalf("GET %s: %d %s", path, code, clip(string(raw), 400))
		}
		t.Logf("RESULT GET %s: location %s, %d skills", path, got.Location, len(got.Data))
		for _, s := range got.Data {
			t.Logf("RESULT   id=%q name=%q description=%q path=%q content=%d bytes autoinvoke=%v", s.ID, s.Name, s.Description, s.Path, len(s.Content), s.Autoinvoke)
		}
		return got.Data
	}
	listed := list(repo)
	list("")
	early, err := createConversation(ctx, conn, repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("RESULT after a conversation %s exists:", early)
	deadline := time.Now().Add(10 * time.Second)
	for listed = list(repo); len(listed) <= 3 && time.Now().Before(deadline); listed = list(repo) {
		time.Sleep(time.Second)
	}
	found := map[string]info{}
	for _, s := range listed {
		found[s.Name] = s
	}
	for skill, dir := range skillLocations {
		t.Logf("RESULT a skill in %s is listed: %v", dir, found[skill].ID != "")
		if found[skill].ID != skill {
			t.Errorf("a repository skill in %s is listed with id %q, not its name", dir, found[skill].ID)
		}
	}
	var chosen info
	for _, skill := range []string{"alpha", "beta", "gamma"} {
		if s, ok := found[skill]; ok {
			chosen = s
			break
		}
	}
	if chosen.ID == "" {
		t.Fatal("no repository skill was listed at any of the locations")
	}

	id, err := createConversation(ctx, conn, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := setConversationModel(ctx, conn, id, "probe/m"); err != nil {
		t.Fatal(err)
	}
	run.id = id

	// A prompt that attaches the skill, its mention at the start of the
	// text as the composer writes it.
	text := "/" + chosen.Name + " say hello"
	mention := map[string]any{"start": 0, "end": len(chosen.Name) + 1, "text": "/" + chosen.Name}
	code, out := run.do(http.MethodPost, "/prompt", map[string]any{
		"id": spikeMsgID(), "text": text, "resume": true, "delivery": "steer",
		"skills": []map[string]any{{"id": chosen.ID, "mention": mention}},
	})
	t.Logf("RESULT a prompt attaching %q -> %d %s", chosen.ID, code, clip(string(out), 300))
	if code >= 300 {
		t.Fatalf("the prompt with a skill was refused: %d %s", code, out)
	}
	if !probeWait(ctx, func() bool { return frames.count(id, "session.execution.succeeded") >= 1 }) {
		t.Fatalf("the turn never ended:\n%s", frames.summary())
	}
	time.Sleep(500 * time.Millisecond)
	body := strings.ToUpper(chosen.Name)
	t.Logf("RESULT the model was sent the skill's body: %v", model.sawAny("SKILL-BODY-"+body))
	if !model.sawAny("SKILL-BODY-" + body) {
		t.Error("the attached skill's body never reached the model")
	}
	// An attached skill is not a frame of its own: it rides in the
	// person's message, on session.inbox.enqueued.
	for _, f := range frames.named(id, "session.inbox.enqueued") {
		t.Logf("RESULT frame session.inbox.enqueued: %s", clip(string(f), 900))
	}
	t.Logf("RESULT session.skill.activated frames for an attached skill: %d", frames.count(id, "session.skill.activated"))
	for _, name := range []string{"permission.asked", "session.tool.failed"} {
		t.Logf("RESULT %s frames: %d", name, frames.count(id, name))
		if frames.count(id, name) != 0 {
			t.Errorf("attaching a skill raised %s", name)
		}
	}
	_, raw := run.do(http.MethodGet, "/message?order=asc&limit=50", nil)
	var msgs struct {
		Data []json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(raw, &msgs)
	for _, m := range msgs.Data {
		var head struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(m, &head)
		if head.Type == "skill" || head.Type == "user" {
			t.Logf("RESULT stored %s message: %s", head.Type, clip(string(m), 400))
		}
	}
	// An id no skill has.
	code, out = run.do(http.MethodPost, "/prompt", map[string]any{
		"id": spikeMsgID(), "text": "/no-such-skill hi", "resume": true, "delivery": "steer",
		"skills": []map[string]any{{"id": "no-such-skill"}},
	})
	t.Logf("RESULT a prompt attaching an unknown id -> %d %s", code, clip(string(out), 400))
	var refusal struct {
		Tag   string `json:"_tag"`
		Field string `json:"field"`
	}
	_ = json.Unmarshal(out, &refusal)
	if code != http.StatusBadRequest || refusal.Tag != "InvalidRequestError" || refusal.Field != "skills" {
		t.Errorf("an unknown skill id is not refused as readRefusal reads it (DL-210): %d %s", code, out)
	}
}

// runSSK1MultiRepo verifies DL-263's spov-skills plugin against the
// pinned OpenCode build when working from a parent workspace containing
// two repositories with both unique and colliding skill names.
//
// @decision(DL-263)
func runSSK1MultiRepo(t *testing.T, bin string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	work := t.TempDir()
	writeSkill := func(repo, rel, body string) {
		p := filepath.Join(work, repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill("repo-a", ".agents/skills/alpha/SKILL.md", "---\nname: Alpha\ndescription: Unique alpha.\n---\n\nSKILL-BODY-ALPHA\n")
	writeSkill("repo-a", ".opencode/skills/deploy/SKILL.md", "---\nname: Deploy\ndescription: Deploy A.\n---\n\nSKILL-BODY-DEPLOY-A\n")
	writeSkill("repo-b", ".claude/skills/deploy/SKILL.md", "---\nname: Deploy\ndescription: Deploy B.\n---\n\nSKILL-BODY-DEPLOY-B\n")
	for _, repo := range []string{"repo-a", "repo-b"} {
		if out, err := git.Command(ctx, filepath.Join(work, repo), nil, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v %s", repo, err, out)
		}
	}

	source, err := (opencode.Entrypoint{
		Clones: []opencode.Clone{
			{URL: "https://example.com/a.git", Dir: "repo-a"},
			{URL: "https://example.com/b.git", Dir: "repo-b"},
		},
	}).SkillsPluginSource()
	if err != nil {
		t.Fatal(err)
	}
	source = strings.ReplaceAll(source, opencode.WorkspaceRoot, work)

	model := newSkillModel(t)
	conn := startProbeServerWith(ctx, t, bin, model.URL, work, source)
	if _, err := opencode.NewClient(conn.URL, conn.Password).WaitHealthy(ctx, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	frames := captureFrames(ctx, t, conn)
	run := &spikeRun{t: t, ctx: ctx, conn: conn, start: time.Now()}

	// Before a conversation exists at /workspace, GET /api/skill does
	// not yet include the workspace's skills (DL-209).
	_, rawBefore := run.doRoot(http.MethodGet, "/api/skill?"+url.Values{"location[directory]": {work}}.Encode())
	t.Logf("RESULT before conv at /workspace: %s", clip(string(rawBefore), 200))

	id, err := createConversation(ctx, conn, work)
	if err != nil {
		t.Fatal(err)
	}
	if err := setConversationModel(ctx, conn, id, "probe/m"); err != nil {
		t.Fatal(err)
	}
	run.id = id

	type listedSkill struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	found := map[string]listedSkill{}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		code, raw := run.doRoot(http.MethodGet, "/api/skill?"+url.Values{"location[directory]": {work}}.Encode())
		var got struct {
			Data []listedSkill `json:"data"`
		}
		if code == http.StatusOK && json.Unmarshal(raw, &got) == nil {
			for _, s := range got.Data {
				found[s.ID] = s
			}
			if _, ok := found["repo-a:deploy"]; ok {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, want := range []string{"repo-a:alpha", "repo-a:deploy", "repo-b:deploy"} {
		if _, ok := found[want]; !ok {
			t.Errorf("multi-repo list missing %q; got %v", want, found)
		}
	}
	for _, bare := range []string{"deploy", "alpha"} {
		if _, ok := found[bare]; ok {
			t.Errorf("a repository's skill should not be registered bare as %q", bare)
		}
	}

	code, out := run.do(http.MethodPost, "/prompt", map[string]any{
		"id": spikeMsgID(), "text": "/repo-a:deploy now", "resume": true, "delivery": "steer",
		"skills": []map[string]any{{"id": "repo-a:deploy", "mention": map[string]any{"start": 0, "end": len("/repo-a:deploy"), "text": "/repo-a:deploy"}}},
	})
	if code >= 300 {
		t.Fatalf("prompt with repo-a:deploy refused: %d %s", code, out)
	}
	if !probeWait(ctx, func() bool { return frames.count(id, "session.execution.succeeded") >= 1 }) {
		t.Fatalf("turn never ended:\n%s", frames.summary())
	}
	if !model.sawAny("SKILL-BODY-DEPLOY-A") {
		t.Error("repo-a:deploy body never reached the model")
	}
}

// skillModel is an OpenAI-compatible fake that answers every
// request "ok" and keeps what it was sent.
type skillModel struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
}

func newSkillModel(t *testing.T) *skillModel {
	t.Helper()
	m := &skillModel{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"data":[{"id":"m","object":"model"}]}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.bodies = append(m.bodies, string(raw))
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","created":0,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(m.Close)
	return m
}

func (m *skillModel) sawAny(s string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.bodies {
		if strings.Contains(b, s) {
			return true
		}
	}
	return false
}

// named are a session's frames of one name, raw.
func (c *capturedFrames) named(session, name string) []json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []json.RawMessage
	for _, f := range c.all {
		if f.Session == session && f.Name == name {
			out = append(out, f.Raw)
		}
	}
	return out
}

// runSSK1Landed is runSSK1MultiRepo for a session that works inside one
// of two repositories. The pinned build runs the plugin's transform
// before it has added the landed repository's own skills, so a sibling's
// skill registered under a bare id the landed repository also uses would
// be replaced by OpenCode's copy; every sibling skill is prefixed instead,
// and the bare ids are the landed repository's.
//
// @decision(DL-263)
func runSSK1Landed(t *testing.T, bin string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	work := t.TempDir()
	writeSkill := func(repo, rel, body string) {
		p := filepath.Join(work, repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill("repo-a", ".claude/skills/deploy/SKILL.md", "---\nname: Deploy\ndescription: Deploy A.\n---\n\nSKILL-BODY-DEPLOY-A\n")
	writeSkill("repo-b", ".agents/skills/deploy/SKILL.md", "---\nname: Deploy\ndescription: Deploy B.\n---\n\nSKILL-BODY-DEPLOY-B\n")
	writeSkill("repo-b", ".agents/skills/beta/SKILL.md", "---\nname: Beta\ndescription: Unique beta.\n---\n\nSKILL-BODY-BETA\n")
	for _, repo := range []string{"repo-a", "repo-b"} {
		if out, err := git.Command(ctx, filepath.Join(work, repo), nil, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v %s", repo, err, out)
		}
	}

	source, err := (opencode.Entrypoint{
		Clones: []opencode.Clone{
			{URL: "https://example.com/a.git", Dir: "repo-a"},
			{URL: "https://example.com/b.git", Dir: "repo-b"},
		},
		Landing: "repo-a",
	}).SkillsPluginSource()
	if err != nil {
		t.Fatal(err)
	}
	source = strings.ReplaceAll(source, opencode.WorkspaceRoot, work)
	landed := filepath.Join(work, "repo-a")

	model := newSkillModel(t)
	conn := startProbeServerWith(ctx, t, bin, model.URL, landed, source)
	if _, err := opencode.NewClient(conn.URL, conn.Password).WaitHealthy(ctx, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	run := &spikeRun{t: t, ctx: ctx, conn: conn, start: time.Now()}
	id, err := createConversation(ctx, conn, landed)
	if err != nil {
		t.Fatal(err)
	}
	run.id = id

	type listedSkill struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	}
	found := map[string]listedSkill{}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		code, raw := run.doRoot(http.MethodGet, "/api/skill?"+url.Values{"location[directory]": {landed}}.Encode())
		var got struct {
			Data []listedSkill `json:"data"`
		}
		if code == http.StatusOK && json.Unmarshal(raw, &got) == nil {
			found = map[string]listedSkill{}
			for _, s := range got.Data {
				found[s.ID] = s
			}
			if _, ok := found["repo-b:deploy"]; ok {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	for id, s := range found {
		t.Logf("RESULT landed list: %s %s", id, s.Path)
	}
	if s, ok := found["deploy"]; !ok || !strings.HasPrefix(s.Path, landed+"/") {
		t.Errorf("the bare deploy should be the landed repository's own; got %+v", s)
	}
	if s, ok := found["repo-b:deploy"]; !ok || !strings.HasPrefix(s.Path, filepath.Join(work, "repo-b")+"/") {
		t.Errorf("the sibling's deploy should be listed as repo-b:deploy; got %v", found)
	}
	if _, ok := found["repo-b:beta"]; !ok {
		t.Errorf("the sibling's unique beta should be listed as repo-b:beta; got %v", found)
	}
	if _, ok := found["beta"]; ok {
		t.Errorf("the sibling's beta should not be registered bare; got %v", found)
	}
}
