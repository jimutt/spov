package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/store"
)

// OpenConversationTimeout bounds opening a conversation: reaching the
// sandbox, creating it, and reading the model list its reasoning mode is
// checked against. A client waits a little longer.
//
// @decision(DL-269)
const OpenConversationTimeout = 90 * time.Second

// OpenedConversation names a session's main conversation.
//
// @decision(DL-269)
type OpenedConversation struct {
	ID string `json:"id" doc:"OpenCode conversation id"`
}

// OpenConversation returns a running interactive session's main
// conversation, creating it when the session has none. A recorded one is
// answered without reaching the sandbox.
//
// @decision(DL-269) @decision(DL-019)
func (s *Service) OpenConversation(ctx context.Context, p auth.Principal, ref string) (OpenedConversation, error) {
	sess, err := s.Get(ctx, p, ref)
	if err != nil {
		return OpenedConversation{}, err
	}
	if sess.State != store.StateRunning || sess.SandboxID == "" {
		return OpenedConversation{}, fmt.Errorf("%w (state %s)", ErrSessionNotRunning, sess.State)
	}
	_, err = s.deps.Store.Jobs().BySession(ctx, sess.OrgID, sess.ID)
	switch {
	case err == nil:
		return OpenedConversation{}, fmt.Errorf("%w: a job's conversation is opened by its run", ErrJobNotSteerable)
	case !errors.Is(err, store.ErrNotFound):
		return OpenedConversation{}, err
	}
	conversation, err := s.steerInto(ctx, sess, "")
	if err == nil {
		return OpenedConversation{ID: conversation}, nil
	}
	if !errors.Is(err, ErrNoConversation) {
		return OpenedConversation{}, err
	}
	if err := s.mintBudgetLeft(ctx, sess, ErrTooManyMessages); err != nil {
		return OpenedConversation{}, err
	}
	// Finished even when the caller gives up, so what was created is
	// recorded and a second call finds it.
	opening, cancel := context.WithTimeout(context.WithoutCancel(ctx), OpenConversationTimeout)
	defer cancel()
	err = s.withConnection(opening, p, sess, func(conn Connection) error {
		id, err := s.firstConversation(opening, conn, sess)
		conversation = id
		return err
	})
	if err != nil {
		return OpenedConversation{}, err
	}
	// @decision(DL-017)
	if s.OnStart != nil {
		s.OnStart(sess)
	}
	return OpenedConversation{ID: conversation}, nil
}

type openConversationInput struct {
	Ref string `path:"ref" doc:"Session ID or name"`
}

type openConversationOutput struct {
	Body OpenedConversation
}

// registerOpenConversation mounts POST /api/v1/sessions/{ref}/conversation.
//
// @decision(DL-269)
func (s *Server) registerOpenConversation() {
	register(s.api, huma.Operation{
		OperationID: "open-conversation", Method: http.MethodPost, Path: "/api/v1/sessions/{ref}/conversation",
		Summary: "Open a running session's main conversation, creating it if there is none", DefaultStatus: http.StatusOK,
		Tags: []string{"sessions"}, Errors: []int{http.StatusConflict, http.StatusTooManyRequests},
	}, func(ctx context.Context, in *openConversationInput) (*openConversationOutput, error) {
		out, err := s.svc.OpenConversation(ctx, principal(ctx), in.Ref)
		if err != nil {
			return nil, toSteerHumaError(err)
		}
		return &openConversationOutput{Body: out}, nil
	})
}
