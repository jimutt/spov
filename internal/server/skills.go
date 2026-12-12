package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/store"
)

// The bounds on a skill list read from a sandbox, what it may answer,
// and a skill's instructions served back from the store.
//
// @decision(DL-209) @decision(DL-212)
const (
	// MaxSkillListBytes bounds the sandbox's answer, which carries every
	// SKILL.md body.
	MaxSkillListBytes = 1 << 20
	// SkillListTimeout bounds the read.
	SkillListTimeout = 5 * time.Second
	// MaxSkills is how many skills a list answers.
	MaxSkills = 200
	// MaxSkillField bounds a skill's id and name; a longer one is left out.
	MaxSkillField = 200
	// MaxSkillDescription is where a description is clipped.
	MaxSkillDescription = 300
	// MaxSkillsPerMessage is how many skills one message may attach.
	MaxSkillsPerMessage = 5
	// MaxSkillTextBytes bounds a skill's instructions as served back.
	MaxSkillTextBytes = 64 << 10
)

// ErrSkillsUnread is a sandbox whose skill list could not be read.
var ErrSkillsUnread = errors.New("the sandbox's skills could not be read")

// ErrTooManySkillReads refuses a skill list read when the session's
// connection mints for the minute are spent, so reads never take the
// recorder's reserve (DL-019, DL-030).
var ErrTooManySkillReads = errors.New("too many reads of this session's skills; try again shortly")

// ErrSkillNotLoaded is a skill the sandbox has but could not load.
var ErrSkillNotLoaded = errors.New("the sandbox could not load that skill")

// SkillView is one skill a running session's sandbox offers. Its
// SKILL.md body never leaves the server, and nor does its path: Repo is
// all the path says.
//
// @decision(DL-209) @decision(DL-264)
type SkillView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Repo        string `json:"repo,omitempty" doc:"The workspace directory of the repository the skill's file is in; absent for OpenCode's own skills and global ones"`
}

// SkillList is the answer to a session's skill list.
type SkillList struct {
	Skills []SkillView `json:"skills"`
}

// SkillRef names a skill a person's message attached.
//
// @decision(DL-212)
type SkillRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Skills reads the skills a running session's sandbox offers at its
// landing, live, on a person's act: nothing of it is stored. A request
// to a sandbox resets its idle clock, so only the composer asks, when a
// slash is typed (DL-211).
//
// @decision(DL-209) @decision(DL-018)
func (s *Service) Skills(ctx context.Context, p auth.Principal, ref string) (SkillList, error) {
	sess, err := s.Get(ctx, p, ref)
	if err != nil {
		return SkillList{}, err
	}
	if sess.State != store.StateRunning || sess.SandboxID == "" {
		return SkillList{}, fmt.Errorf("%w (state %s)", ErrSessionNotRunning, sess.State)
	}
	if err := s.mintBudgetLeft(ctx, sess, ErrTooManySkillReads); err != nil {
		return SkillList{}, err
	}
	location := url.Values{"location[directory]": {sessionDir(sess)}}.Encode()
	// One deadline for the whole call, a re-mint and its retry included.
	ctx, cancel := context.WithTimeout(ctx, SkillListTimeout)
	defer cancel()
	var raw []byte
	err = s.withConnection(ctx, p, sess, func(conn Connection) error {
		out, err := sandboxGetBounded(ctx, conn.URL+"/api/skill?"+location, conn.Token, conn.User, conn.Password, MaxSkillListBytes)
		// A refused credential is withConnection's to retry; any other
		// failure of the read itself is the sandbox's list.
		if err != nil && !errors.Is(err, ErrSandboxUnauthorized) {
			return fmt.Errorf("%w: %s", ErrSkillsUnread, strings.TrimPrefix(redact.Error(err), actRead+": "))
		}
		raw = out
		return err
	})
	if err != nil {
		return SkillList{}, err
	}
	return skillsOf(raw)
}

// skillsOf projects OpenCode's skill list to what the composer needs.
func skillsOf(raw []byte) (SkillList, error) {
	var answer struct {
		Data []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Path        string `json:"path"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return SkillList{}, fmt.Errorf("%w: its answer is not a skill list", ErrSkillsUnread)
	}
	list := SkillList{Skills: []SkillView{}}
	seen := map[string]bool{}
	for _, sk := range answer.Data {
		if len(list.Skills) == MaxSkills {
			break
		}
		if !skillField(sk.ID) || !skillField(sk.Name) || seen[sk.ID] {
			continue
		}
		seen[sk.ID] = true
		list.Skills = append(list.Skills, SkillView{ID: sk.ID, Name: sk.Name, Description: clipRunes(strings.TrimSpace(sk.Description), MaxSkillDescription), Repo: skillRepo(sk.Path)})
	}
	return list, nil
}

// skillRepo names the workspace directory a skill's file lies in, the
// repository it comes from, or "" for a file outside the workspace
// (OpenCode's own skills, global ones), at its top, or in a directory
// spov owns.
//
// @decision(DL-264)
func skillRepo(p string) string {
	if !path.IsAbs(p) {
		return ""
	}
	rest, ok := strings.CutPrefix(path.Clean(p), opencode.WorkspaceRoot+"/")
	if !ok {
		return ""
	}
	dir, _, ok := strings.Cut(rest, "/")
	if !ok || strings.HasPrefix(dir, ".") || slices.Contains(git.ReservedDirs, dir) || !skillField(dir) {
		return ""
	}
	return dir
}

// skillField is an id or a name the list may carry: present, valid
// UTF-8, at most MaxSkillField characters, and free of control and
// format characters, which could make one name read as another.
func skillField(s string) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxSkillField {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// clipRunes cuts s to at most n characters, on a character boundary.
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// SteerSkill is one skill a message attaches, and where its `/id`
// mention sits in the message's text as sent, in UTF-16 code units, as
// a browser and OpenCode count.
//
// @decision(DL-210)
type SteerSkill struct {
	ID    string `json:"id" minLength:"1" maxLength:"200" doc:"The skill's id, as the skill list gives it"`
	Start *int   `json:"start,omitempty" minimum:"0" doc:"Where the skill's mention starts in the text as sent, in UTF-16 code units"`
	End   *int   `json:"end,omitempty" minimum:"1" doc:"Where it ends"`
}

// skillAttachments checks a message's skills against its text and
// builds the prompt's `skills`, each with its mention when given. The
// offsets are into sent, the text as the caller wrote it; the prompt
// carries trimmed, so they move by what trimming took off its start.
//
// @decision(DL-210)
func skillAttachments(sent, trimmed string, skills []SteerSkill) ([]map[string]any, error) {
	if len(skills) == 0 {
		return nil, nil
	}
	if len(skills) > MaxSkillsPerMessage {
		return nil, fmt.Errorf("%w: a message attaches at most %d skills", ErrInvalidRequest, MaxSkillsPerMessage)
	}
	units := utf16.Encode([]rune(trimmed))
	lead := len(utf16.Encode([]rune(sent))) - len(utf16.Encode([]rune(strings.TrimLeftFunc(sent, unicode.IsSpace))))
	seen := map[string]bool{}
	out := make([]map[string]any, 0, len(skills))
	for _, sk := range skills {
		if !skillField(sk.ID) {
			return nil, fmt.Errorf("%w: a skill's id is 1 to %d printable characters", ErrInvalidRequest, MaxSkillField)
		}
		if seen[sk.ID] {
			return nil, fmt.Errorf("%w: skill %s is attached twice", ErrInvalidRequest, sk.ID)
		}
		seen[sk.ID] = true
		att := map[string]any{"id": sk.ID}
		switch {
		case sk.Start == nil && sk.End == nil:
		case sk.Start == nil || sk.End == nil || *sk.Start-lead < 0 || *sk.Start >= *sk.End || *sk.End-lead > len(units):
			return nil, fmt.Errorf("%w: skill %s's mention does not lie within the text", ErrInvalidRequest, sk.ID)
		default:
			start, end := *sk.Start-lead, *sk.End-lead
			att["mention"] = map[string]any{"start": start, "end": end, "text": string(utf16.Decode(units[start:end]))}
		}
		out = append(out, att)
	}
	return out, nil
}

// skillRefusal turns OpenCode's refusal of a prompt's skills into the
// caller's error: the skill is the caller's mistake, not the sandbox's.
//
// @decision(DL-210)
func skillRefusal(err error) error {
	var ref *sandboxRefusal
	if !errors.As(err, &ref) || ref.Field != "skills" {
		return err
	}
	reason := printableOneLine(clipRunes(ref.Message, 200))
	if ref.Tag == "SkillLoadError" {
		return fmt.Errorf("%w: %s", ErrSkillNotLoaded, reason)
	}
	return fmt.Errorf("%w: %s", ErrInvalidRequest, reason)
}

// printableOneLine drops control characters, so a sandbox's words are
// one line of text.
func printableOneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
}

// skillsJSON is the part of an inbox item's payload or a stored user
// message that names the skills it attached.
type skillsJSON []struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

func (sk skillsJSON) refs() []SkillRef {
	var out []SkillRef
	seen := map[string]bool{}
	for _, s := range sk {
		if len(out) == MaxSkillsPerMessage {
			break
		}
		if skillField(s.ID) && skillField(s.Name) && !seen[s.ID] {
			seen[s.ID] = true
			out = append(out, SkillRef{ID: s.ID, Name: s.Name})
		}
	}
	return out
}

// storedSkills names the skills a person's inbox item attached, from
// `item.payload.skills` of its session.inbox.enqueued frame (spike
// S-SK1). Never the skills' text.
//
// @decision(DL-212)
func storedSkills(ev store.Event, role string) []SkillRef {
	if ev.Source != store.SourceOpenCode || ev.Name != jobs.EventInboxEnqueued || role != "user" || len(ev.Raw) == 0 {
		return nil
	}
	var frame struct {
		Data struct {
			Item struct {
				Payload struct {
					Skills skillsJSON `json:"skills"`
				} `json:"payload"`
			} `json:"item"`
		} `json:"data"`
	}
	if json.Unmarshal(ev.Raw, &frame) != nil {
		return nil
	}
	return frame.Data.Item.Payload.Skills.refs()
}

// messageSkills names the skills a stored user message attached.
//
// @decision(DL-212)
func messageSkills(m store.Message) []SkillRef {
	if m.Role != "user" || len(m.Raw) == 0 {
		return nil
	}
	var raw struct {
		Skills skillsJSON `json:"skills"`
	}
	if json.Unmarshal(m.Raw, &raw) != nil {
		return nil
	}
	return raw.Skills.refs()
}

// SkillText is a skill's instructions as OpenCode added them to a
// message.
//
// @decision(DL-212)
type SkillText struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// SkillText reads the instructions a skill added to one of the
// session's messages, from that message's stored enqueue: never the
// sandbox.
//
// @decision(DL-212) @decision(DL-018)
func (s *Service) SkillText(ctx context.Context, p auth.Principal, ref, messageID, skillID string) (SkillText, error) {
	sess, err := s.Get(ctx, p, ref)
	if err != nil {
		return SkillText{}, err
	}
	if validMessageID(messageID) != nil || !skillField(skillID) {
		return SkillText{}, fmt.Errorf("%w: no such skill on that message", store.ErrNotFound)
	}
	ev, err := s.deps.Store.Conversations().FindEvent(ctx, sess.OrgID, sess.ID, jobs.EventInboxEnqueued, []byte(`"inboxID":"`+messageID+`"`))
	if err != nil {
		return SkillText{}, err
	}
	var frame struct {
		Data struct {
			InboxID string `json:"inboxID"`
			Item    struct {
				Type    string `json:"type"`
				Payload struct {
					Skills skillsJSON `json:"skills"`
				} `json:"payload"`
			} `json:"item"`
		} `json:"data"`
	}
	if ev.Source != store.SourceOpenCode || json.Unmarshal(ev.Raw, &frame) != nil || frame.Data.InboxID != messageID || frame.Data.Item.Type != "user" {
		return SkillText{}, fmt.Errorf("%w: no such skill on that message", store.ErrNotFound)
	}
	for _, sk := range frame.Data.Item.Payload.Skills {
		if sk.ID != skillID || !skillField(sk.Name) {
			continue
		}
		text := unwrapSkillText(sk.Text)
		out := SkillText{ID: sk.ID, Name: sk.Name, Text: text}
		if len(text) > MaxSkillTextBytes {
			cut := MaxSkillTextBytes
			for cut > 0 && !utf8.RuneStart(text[cut]) {
				cut--
			}
			out.Text, out.Truncated = text[:cut], true
		}
		return out, nil
	}
	return SkillText{}, fmt.Errorf("%w: no such skill on that message", store.ErrNotFound)
}

// unwrapSkillText drops OpenCode's <skill_content> wrapper and its
// <skill_files> listing, leaving the instructions.
func unwrapSkillText(s string) string {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "<skill_content"); ok {
		if i := strings.Index(rest, ">"); i >= 0 {
			s = rest[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "</skill_content>")
	}
	if i := strings.Index(s, "<skill_files>"); i >= 0 {
		if j := strings.Index(s[i:], "</skill_files>"); j >= 0 {
			s = s[:i] + s[i+j+len("</skill_files>"):]
		}
	}
	return strings.TrimSpace(s)
}

type skillsInput struct {
	Ref string `path:"ref" doc:"Session id or name"`
}

type skillsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         SkillList
}

type skillTextInput struct {
	Ref     string `path:"ref" doc:"Session id or name"`
	Message string `path:"message" doc:"The message's id"`
	Skill   string `path:"skill" doc:"The skill's id"`
}

type skillTextOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         SkillText
}

// registerSkills mounts the skill list and a message's skill text.
//
// @decision(DL-209) @decision(DL-212)
func (s *Server) registerSkills() {
	register(s.api, huma.Operation{
		OperationID: "list-skills", Method: http.MethodGet, Path: "/api/v1/sessions/{ref}/skills",
		Summary: "The skills a running session's sandbox offers, read from it now",
		Tags:    []string{"sessions"}, Errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusBadGateway},
	}, func(ctx context.Context, in *skillsInput) (*skillsOutput, error) {
		list, err := s.svc.Skills(ctx, principal(ctx), in.Ref)
		if err != nil {
			return nil, toSkillsHumaError(err)
		}
		return &skillsOutput{CacheControl: "no-store", Body: list}, nil
	})
	register(s.api, huma.Operation{
		OperationID: "get-message-skill", Method: http.MethodGet, Path: "/api/v1/sessions/{ref}/messages/{message}/skills/{skill}",
		Summary: "The instructions a skill added to a message",
		Tags:    []string{"sessions"}, Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *skillTextInput) (*skillTextOutput, error) {
		text, err := s.svc.SkillText(ctx, principal(ctx), in.Ref, in.Message, in.Skill)
		if err != nil {
			return nil, toHumaError(err)
		}
		return &skillTextOutput{CacheControl: "no-store", Body: text}, nil
	})
}

// toSkillsHumaError answers a sandbox that could not be read as a 502
// and a spent mint budget as a 429.
func toSkillsHumaError(err error) error {
	switch {
	case errors.Is(err, ErrSkillsUnread):
		return huma.Error502BadGateway(err.Error())
	case errors.Is(err, ErrTooManySkillReads):
		return huma.Error429TooManyRequests(err.Error())
	}
	return toHumaError(err)
}
