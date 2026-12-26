package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/session"
	"github.com/jimutt/spov/internal/store"
)

// MaxCarriedBytes and MaxCarriedPackedBytes bound the conversation a
// launch carries, unpacked and gzipped.
//
// @decision(DL-291)
const (
	MaxCarriedBytes       = 128 << 20
	MaxCarriedPackedBytes = 40 << 20
)

// carryingAtOnce is how many conversations one process unpacks at a time,
// and how many it imports; the others wait. A large one takes several
// times its size in memory at either point.
//
// @decision(DL-291)
const carryingAtOnce = 1

// carriedStoreTimeout bounds writing one conversation to the store.
//
// @decision(DL-291)
const carriedStoreTimeout = 2 * time.Minute

// carriedBatch is how many messages one store write takes.
const carriedBatch = 50

var (
	carriedSessionID = regexp.MustCompile(`^ses_[A-Za-z0-9_-]{1,128}$`)
	carriedMessageID = regexp.MustCompile(`^msg_[A-Za-z0-9_.-]{1,128}$`)
)

// CarriedTooLargeError is a conversation over what a launch carries.
//
// @decision(DL-291)
type CarriedTooLargeError struct{ Packed bool }

func (e CarriedTooLargeError) Error() string {
	if e.Packed {
		return fmt.Sprintf("the conversation is too large to send: over %d MiB compressed", MaxCarriedPackedBytes>>20)
	}
	return fmt.Sprintf("the conversation is too large to send: over %d MiB", MaxCarriedBytes>>20)
}

// PackConversations reads OpenCode session exports, consecutive JSON
// values with the root first, checks them, and returns them as a
// request's conversation field takes them.
//
// @decision(DL-291) @decision(DL-292)
func PackConversations(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxCarriedBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > MaxCarriedBytes {
		return "", CarriedTooLargeError{}
	}
	if _, err := parseCarried(raw); err != nil {
		return "", err
	}
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write(raw)
	if err := zw.Close(); err != nil {
		return "", err
	}
	if packed.Len() > MaxCarriedPackedBytes {
		return "", CarriedTooLargeError{Packed: true}
	}
	return base64.StdEncoding.EncodeToString(packed.Bytes()), nil
}

// unpackConversations reads a request's conversation field, never
// unpacking past the bound.
//
// @decision(DL-291)
func unpackConversations(field string) ([]store.CarriedConversation, error) {
	if field == "" {
		return nil, nil
	}
	if base64.StdEncoding.DecodedLen(len(field)) > MaxCarriedPackedBytes+2 {
		return nil, CarriedTooLargeError{Packed: true}
	}
	packed, err := base64.StdEncoding.DecodeString(field)
	if err != nil {
		return nil, errors.New("conversation is not valid base64")
	}
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, errors.New("conversation is not gzip")
	}
	raw, err := io.ReadAll(io.LimitReader(zr, MaxCarriedBytes+1))
	if err != nil {
		return nil, errors.New("conversation is not whole gzip")
	}
	if len(raw) > MaxCarriedBytes {
		return nil, CarriedTooLargeError{}
	}
	return parseCarried(raw)
}

// MaxCarriedMessages bounds the messages of all a launch carries.
//
// @decision(DL-291)
const MaxCarriedMessages = 100_000

var errNotAnExport = errors.New("the conversation is not an OpenCode session export: it has no info with a session id, or no messages")

// carriedReader reads exports one message at a time, so what is not one
// costs no more than its first element.
type carriedReader struct {
	dec      *json.Decoder
	messages map[string]bool
}

// export reads one {info, messages}, or one inside {data}.
func (r *carriedReader) export(inside bool) (info json.RawMessage, messages []json.RawMessage, err error) {
	t, err := r.dec.Token()
	if errors.Is(err, io.EOF) {
		return nil, nil, io.EOF
	}
	if err != nil {
		return nil, nil, errNotJSON
	}
	if t != json.Delim('{') {
		return nil, nil, errNotAnExport
	}
	for r.dec.More() {
		key, err := r.dec.Token()
		if err != nil {
			return nil, nil, errNotJSON
		}
		switch key {
		case "data":
			// Once only: each level would take stack.
			if inside {
				return nil, nil, errNotAnExport
			}
			if info, messages, err = r.export(true); errors.Is(err, io.EOF) {
				err = errNotJSON
			}
		case "info":
			err = notJSON(r.dec.Decode(&info))
		case "messages":
			messages, err = r.list()
		default:
			var ignored json.RawMessage
			err = notJSON(r.dec.Decode(&ignored))
		}
		if err != nil {
			return nil, nil, err
		}
	}
	_, err = r.dec.Token()
	return info, messages, notJSON(err)
}

func (r *carriedReader) list() ([]json.RawMessage, error) {
	if t, err := r.dec.Token(); err != nil {
		return nil, errNotJSON
	} else if t != json.Delim('[') {
		return nil, errNotAnExport
	}
	out := []json.RawMessage{}
	for r.dec.More() {
		if len(r.messages) == MaxCarriedMessages {
			return nil, fmt.Errorf("the conversation is too large to send: over %d messages", MaxCarriedMessages)
		}
		var m json.RawMessage
		if err := r.dec.Decode(&m); err != nil {
			return nil, errNotJSON
		}
		id, unfinished := carriedMessage(m)
		if !carriedMessageID.MatchString(id) || r.messages[id] {
			return nil, errors.New("the conversation has a message with no id of its own")
		}
		r.messages[id] = true
		if !unfinished {
			out = append(out, m)
		}
	}
	_, err := r.dec.Token()
	return out, notJSON(err)
}

var errNotJSON = errors.New("the conversation is not an OpenCode session export: it is not JSON")

func notJSON(err error) error {
	if err != nil {
		return errNotJSON
	}
	return nil
}

// carriedMessage is a message's id, and whether it was still being
// written, which OpenCode's own export leaves out.
func carriedMessage(m json.RawMessage) (id string, unfinished bool) {
	var msg struct {
		ID     string `json:"id"`
		Type   string `json:"type"`
		Status string `json:"status"`
		Time   struct {
			Completed *float64 `json:"completed"`
		} `json:"time"`
	}
	if json.Unmarshal(m, &msg) != nil {
		return "", false
	}
	switch msg.Type {
	case "assistant":
		unfinished = msg.Time.Completed == nil
	case "shell", "compaction":
		unfinished = msg.Status == "running"
	}
	return msg.ID, unfinished
}

// parseCarried reads the exports: a root, then its subagents'
// conversations, each after its parent.
//
// @decision(DL-291)
func parseCarried(raw []byte) ([]store.CarriedConversation, error) {
	var out []store.CarriedConversation
	seen := map[string]bool{}
	r := &carriedReader{dec: json.NewDecoder(bytes.NewReader(raw)), messages: map[string]bool{}}
	for {
		rawInfo, messages, err := r.export(false)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		var info struct {
			ID     string `json:"id"`
			Parent string `json:"parentID"`
			Title  string `json:"title"`
			Revert *struct {
				Message string `json:"messageID"`
			} `json:"revert"`
		}
		if json.Unmarshal(rawInfo, &info) != nil || !carriedSessionID.MatchString(info.ID) || messages == nil {
			return nil, errNotAnExport
		}
		switch {
		case seen[info.ID]:
			return nil, fmt.Errorf("the conversation %s is there twice", info.ID)
		case len(out) == 0 && info.Parent != "":
			return nil, fmt.Errorf("the conversation %s is a subagent's; send the one that started it first", info.ID)
		case len(out) > 0 && !seen[info.Parent]:
			return nil, fmt.Errorf("the conversation %s does not follow the one that started it", info.ID)
		case len(out) == MaxSessionConversations:
			return nil, fmt.Errorf("the conversation has over %d subagents' conversations", MaxSessionConversations-1)
		}
		seen[info.ID] = true
		// An undo not yet made final hides its message and all after it.
		if info.Revert != nil {
			if at := slices.IndexFunc(messages, func(m json.RawMessage) bool { id, _ := carriedMessage(m); return id == info.Revert.Message }); at >= 0 {
				messages = messages[:at]
			}
		}
		out = append(out, store.CarriedConversation{
			ID: info.ID, Parent: info.Parent, Title: store.CleanTitle(info.Title), Info: rawInfo, Messages: messages,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("the conversation is empty")
	}
	return out, nil
}

// carriedFacts are what a Session.Info keeps of the conversation itself.
// They are numbers, so nothing else and nothing large comes with them.
//
// @decision(DL-291) @decision(DL-131)
type carriedFacts struct {
	Cost   float64 `json:"cost"`
	Tokens struct {
		Input     float64 `json:"input"`
		Output    float64 `json:"output"`
		Reasoning float64 `json:"reasoning"`
		Cache     struct {
			Read  float64 `json:"read"`
			Write float64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
	Time struct {
		Created float64 `json:"created"`
		Updated float64 `json:"updated"`
		Busy    float64 `json:"busy,omitempty"`
		Idle    float64 `json:"idle,omitempty"`
	} `json:"time"`
}

// carriedInfo is the Session.Info a carried conversation is imported
// with: what it was, in this sandbox's folder and on this launch's
// model, and nothing that was a setting of the other computer.
//
// @decision(DL-291)
func carriedInfo(c store.CarriedConversation, landing, model string) ([]byte, error) {
	var facts carriedFacts
	if err := json.Unmarshal(c.Info, &facts); err != nil {
		return nil, err
	}
	info := map[string]any{
		"id": c.ID, "projectID": "global", "location": map[string]any{"directory": landing},
		"cost": facts.Cost, "tokens": facts.Tokens, "time": facts.Time,
	}
	if c.Title != "" {
		info["title"] = c.Title
	}
	if c.Parent != "" {
		info["parentID"] = c.Parent
	}
	if ref, ok := modelRef(model); ok {
		info["model"] = ref
	}
	return json.Marshal(info)
}

// carryConversations imports the conversations a launch carries through
// the launcher's own connection, then stores each, before the session
// runs. One that fails is noted and left out with its subagents, and
// the launch goes on.
//
// @decision(DL-291)
func (s *Service) carryConversations(ctx context.Context, sess store.Session, live *session.Session, carried []store.CarriedConversation, log *launchLog) {
	select {
	case s.importing <- struct{}{}:
		defer func() { <-s.importing }()
	case <-ctx.Done():
	}
	ctx, cancel := context.WithTimeout(ctx, ImportBudget)
	defer cancel()
	conn := Connection{URL: live.URL, User: opencode.BasicAuthUser, Password: live.Password}
	landing := cmpOr(live.Landing, opencode.WorkspaceRoot)
	// @decision(DL-014) @decision(DL-188)
	model, err := s.openingModel(ctx, conn, sess)
	if err != nil {
		s.deps.Warn(fmt.Sprintf("launch %s: the carried conversation's model: %s", sess.ID, redact.Error(err)))
		model = sess.Request.Model
	}
	imported := map[string]bool{}
	skipped := 0
	for _, c := range carried {
		if c.Parent != "" && !imported[c.Parent] {
			skipped++
			continue
		}
		on := ""
		if c.Parent == "" {
			on = model
		}
		info, err := carriedInfo(c, landing, on)
		var after int64
		if err == nil {
			messages := make([]json.RawMessage, len(c.Messages))
			for i, m := range c.Messages {
				messages[i] = noteAttachments(m)
			}
			after, err = importConversation(ctx, conn, info, landing, messages)
		}
		// Imported all the same: the head is asked for once more, and else
		// is where an import leaves it, one step a message.
		var unread headUnreadError
		if errors.As(err, &unread) {
			again, cancel := context.WithTimeout(context.WithoutCancel(ctx), SandboxReadTimeout)
			if after, err = logHead(again, conn, c.ID); err != nil {
				after, err = int64(len(c.Messages)), nil
			}
			cancel()
		}
		if err != nil {
			s.deps.Warn(fmt.Sprintf("launch %s: import %s: %s", sess.ID, c.ID, redact.Error(err)))
			what := "the conversation you sent could not be restored, so the agent will not see it"
			if c.Parent != "" {
				what = "a subagent's conversation could not be restored"
			}
			log.Warning(what)
			s.noteImportFailed(context.WithoutCancel(ctx), sess, c.ID, what, err)
			continue
		}
		imported[c.ID] = true
		if err := s.storeCarried(context.WithoutCancel(ctx), sess, c, info, after); err != nil {
			s.deps.Warn(fmt.Sprintf("launch %s: record the carried conversation %s: %s", sess.ID, c.ID, redact.Error(err)))
		}
	}
	if skipped > 0 && imported[carried[0].ID] {
		log.Warning(fmt.Sprintf("%d conversations that subagent started were left out with it", skipped))
	}
}

// storeCarried records an imported conversation as the recorder would
// have, and where its durable log goes on from.
//
// @decision(DL-291) @decision(DL-089)
func (s *Service) storeCarried(ctx context.Context, sess store.Session, c store.CarriedConversation, info []byte, after int64) error {
	ctx, cancel := context.WithTimeout(ctx, carriedStoreTimeout)
	defer cancel()
	convs := s.deps.Store.Conversations()
	conv, err := convs.UpsertConversation(ctx, store.Conversation{
		ID: store.NewID(s.deps.Now()), OrgID: sess.OrgID, SessionID: sess.ID, OpenCodeID: c.ID,
		Title: c.Title, Info: info, ParentOpenCodeID: c.Parent,
	})
	if err != nil {
		return err
	}
	if err := convs.SetSeqOffset(ctx, sess.OrgID, conv.ID, 0, after); err != nil {
		return err
	}
	for start := 0; start < len(c.Messages); start += carriedBatch {
		page, err := json.Marshal(c.Messages[start:min(start+carriedBatch, len(c.Messages))])
		if err != nil {
			return err
		}
		// @decision(DL-205)
		if _, err := convs.PutMessages(ctx, storedMessages(sess, conv.ID, stripMessagePage(page), s.deps.Now)); err != nil {
			return err
		}
	}
	return nil
}
