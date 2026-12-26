package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
)

// readConversation is the conversation --conversation names, checked and
// packed for the request; empty without the flag.
//
// @decision(DL-292)
func (e *Env) readConversation(opts flyOptions) (string, error) {
	if opts.Conversation == "" {
		return "", nil
	}
	var in io.Reader
	if opts.Conversation == "-" {
		if !opts.NoAttach {
			return "", errors.New("--conversation - reads stdin, which the TUI needs: add --no-attach or --json, or name a file")
		}
		if e.Stdin == nil {
			return "", errors.New("--conversation -: there is no stdin to read")
		}
		in = e.Stdin
	} else {
		f, err := os.Open(opts.Conversation)
		if err != nil {
			return "", fmt.Errorf("--conversation: %w", err)
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	packed, err := server.PackConversations(in)
	if err != nil {
		return "", fmt.Errorf("--conversation: %w", err)
	}
	return packed, nil
}

// conversationRefused words an older server's refusal of the field it
// does not know.
//
// @decision(DL-292)
func conversationRefused(err error, carried string) error {
	if client.IsUnknownField(err, "conversation") {
		return errors.New("this spov server is too old for --conversation; update it, or launch without")
	}
	if carried != "" && client.StatusOf(err) == http.StatusRequestEntityTooLarge {
		return errors.New("the server refused the launch as too large; launch without --conversation")
	}
	return err
}
