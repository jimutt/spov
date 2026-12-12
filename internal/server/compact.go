package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/store"
)

// Compacting: asking a running session's sandbox to summarise its
// conversation's older context. A write once per human act, like a
// message, on OpenCode's own compaction route rather than the prompt
// route, so the request is a `compaction` inbox item and never a
// person's words.
//
// @decision(DL-260)

// MarkerCompacted records who asked for a compaction. It is not one of
// recorderMarkers, so it counts as activity for the idle stop.
//
// @decision(DL-260) @decision(DL-215)
const MarkerCompacted = store.SpovNamespace + "session.compacted"

// CompactRequest asks for a session's conversation to be compacted.
//
// @decision(DL-260)
type CompactRequest struct {
	Conversation string `json:"conversation,omitempty" doc:"OpenCode conversation id; omitted, the session's oldest"`
	Delivery     string `json:"delivery,omitempty" enum:"steer,queue" doc:"steer (the default) compacts at the agent's next step; queue waits for the whole turn to end"`
	ID           string `json:"id,omitempty" maxLength:"128" doc:"Client-minted msg_ id; also the idempotency key"`
}

// Compaction is what the sandbox admitted.
//
// @decision(DL-260)
type Compaction struct {
	ID           string `json:"id,omitempty"`
	Conversation string `json:"conversation"`
	Delivery     string `json:"delivery"`
}

// Compact relays one compaction request into a session's sandbox. It
// needs a conversation to compact, so unlike a message it never opens
// one; on a job it is refused where a message is.
//
// @decision(DL-260)
func (s *Service) Compact(ctx context.Context, p auth.Principal, ref string, req CompactRequest) (Compaction, error) {
	delivery, id, err := validCompact(req)
	if err != nil {
		return Compaction{}, err
	}
	sess, err := s.Get(ctx, p, ref)
	if err != nil {
		return Compaction{}, err
	}
	if sess.State != store.StateRunning || sess.SandboxID == "" {
		return Compaction{}, fmt.Errorf("%w (state %s)", ErrSessionNotRunning, sess.State)
	}
	if _, err := s.steerableJob(ctx, sess); err != nil {
		return Compaction{}, err
	}
	conversation, err := s.steerInto(ctx, sess, req.Conversation)
	if err != nil {
		return Compaction{}, err
	}
	if err := s.mintBudgetLeft(ctx, sess, ErrTooManyMessages); err != nil {
		return Compaction{}, err
	}
	if !s.messages.take(sess.ID, s.deps.Now()) {
		return Compaction{}, fmt.Errorf("%w (a compaction counts as a message)", ErrTooManyMessages)
	}
	body, err := json.Marshal(compactBody(id, delivery))
	if err != nil {
		return Compaction{}, fmt.Errorf("encoding the compaction: %w", err)
	}
	var answer []byte
	err = s.withConnection(ctx, p, sess, func(conn Connection) error {
		out, err := sandboxPostJSON(ctx, conn, compactURL(conn, conversation), body)
		answer = out
		return err
	})
	if err != nil {
		return Compaction{}, err
	}
	sent := Compaction{ID: promptedID(answer, id), Conversation: conversation, Delivery: delivery}
	s.recordCompact(ctx, p, sess, sent)
	// @decision(DL-017)
	if s.OnStart != nil {
		s.OnStart(sess)
	}
	return sent, nil
}

// validCompact checks the delivery and the id, as validSteer does a
// message's.
//
// @decision(DL-260)
func validCompact(req CompactRequest) (delivery, id string, err error) {
	delivery = strings.TrimSpace(req.Delivery)
	switch delivery {
	case "":
		delivery = DeliverySteer
	case DeliverySteer, DeliveryQueue:
	default:
		return "", "", fmt.Errorf("%w: delivery %q is neither %s nor %s",
			ErrInvalidRequest, delivery, DeliverySteer, DeliveryQueue)
	}
	id = strings.TrimSpace(req.ID)
	if id != "" {
		if err := validMessageID(id); err != nil {
			return "", "", err
		}
	}
	return delivery, id, nil
}

// compactBody is what OpenCode's compaction route is sent: the delivery
// always, the id when the caller minted one.
//
// @decision(DL-260)
func compactBody(id, delivery string) map[string]any {
	body := map[string]any{"delivery": delivery}
	if id != "" {
		body["id"] = id
	}
	return body
}

// compactURL is a conversation's compaction route.
//
// @decision(DL-260)
func compactURL(conn Connection, conversation string) string {
	return conn.URL + "/api/session/" + url.PathEscape(conversation) + "/compact"
}

// recordCompact writes the audit marker after the request, detached, and
// only warns on failure, as recordSteer does.
//
// @decision(DL-260)
func (s *Service) recordCompact(ctx context.Context, p auth.Principal, sess store.Session, sent Compaction) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), SandboxReadTimeout)
	defer cancel()
	now := s.deps.Now()
	note := "compaction asked by " + cancelledBy(p)
	if sent.Delivery == DeliveryQueue {
		note += " (queued)"
	}
	if sent.ID != "" {
		note += ": " + sent.ID
	}
	_, err := s.deps.Store.Conversations().PutEvents(ctx, []store.Event{{
		ID: store.NewID(now), OrgID: sess.OrgID, SessionID: sess.ID,
		Source: store.SourceSpov, Name: MarkerCompacted, Text: note, At: now,
	}})
	if err != nil {
		s.deps.Warn(fmt.Sprintf("compact %s: recording the act: %s", sess.ID, redact.Error(err)))
	}
}

type compactInput struct {
	Ref  string `path:"ref" doc:"Session ID or name"`
	Body CompactRequest
}

type compactOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         Compaction
}

// registerCompact mounts POST /api/v1/sessions/{ref}/compact.
//
// @decision(DL-260)
func (s *Server) registerCompact() {
	register(s.api, huma.Operation{
		OperationID: "compact-session", Method: http.MethodPost, Path: "/api/v1/sessions/{ref}/compact",
		Summary: "Compact a running session's conversation", DefaultStatus: http.StatusAccepted,
		Tags: []string{"sessions"}, Errors: []int{http.StatusConflict, http.StatusTooManyRequests},
	}, func(ctx context.Context, in *compactInput) (*compactOutput, error) {
		out, err := s.svc.Compact(ctx, principal(ctx), in.Ref, in.Body)
		if err != nil {
			return nil, toSteerHumaError(err)
		}
		return &compactOutput{CacheControl: "no-store", Body: out}, nil
	})
}
