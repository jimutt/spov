package server

import (
	"encoding/json"
	"strings"

	"github.com/jimutt/spov/internal/store"
)

// A compaction's end, on the wire: what a stored compaction message and
// the live frames that end one say, read from their raw shapes (spike
// S-CP1) so the browser never reads it out of text.
//
// @decision(DL-262)

// The two frames that end a compaction, and the stored message's type.
//
// @decision(DL-262)
const (
	eventCompactionEnded  = "session.compaction.ended"
	eventCompactionFailed = "session.compaction.failed"
	compactionRole        = "compaction"
)

// The compaction outcomes and reasons the wire carries.
//
// @decision(DL-262)
const (
	CompactionCompleted = "completed"
	CompactionFailed    = "failed"
)

// MaxCompactionError bounds a failed compaction's error on the wire.
//
// @decision(DL-262)
const MaxCompactionError = 500

// CompactionInfo says a message or an event is a compaction's end. A
// completed one's summary is the item's text.
//
// @decision(DL-262)
type CompactionInfo struct {
	Status string `json:"status" enum:"completed,failed" doc:"How the compaction ended"`
	Reason string `json:"reason,omitempty" enum:"auto,manual" doc:"manual when someone asked for it, auto when OpenCode compacted on its own"`
	Error  string `json:"error,omitempty" doc:"Why a failed compaction failed, as OpenCode says it"`
}

// compactionShape is what both the stored message and the ending frames
// carry.
type compactionShape struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Summary string `json:"summary"`
	Text    string `json:"text"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
}

// info is the wire view of a compaction that ended with status, and the
// text to carry: the summary when it completed, nothing when it failed.
func (c compactionShape) info(status, summary string) (*CompactionInfo, string) {
	reason := c.Reason
	if reason != "auto" && reason != "manual" {
		reason = ""
	}
	switch status {
	case CompactionCompleted:
		return &CompactionInfo{Status: CompactionCompleted, Reason: reason}, strings.TrimSpace(summary)
	case CompactionFailed:
		why := clipRunes(strings.TrimSpace(c.Error.Message), MaxCompactionError)
		return &CompactionInfo{Status: CompactionFailed, Reason: reason, Error: why}, ""
	}
	return nil, ""
}

// messageCompaction reads a stored compaction message. Every other
// message keeps text, the text it is drawn with; a compaction still
// running, or of a shape not read, carries no text and no
// CompactionInfo, so the page draws nothing for it.
//
// @decision(DL-262)
func messageCompaction(m store.Message, text string) (*CompactionInfo, string) {
	if m.Role != compactionRole {
		return nil, text
	}
	var c compactionShape
	if len(m.Raw) == 0 || json.Unmarshal(m.Raw, &c) != nil || c.Type != compactionRole {
		return nil, ""
	}
	return c.info(c.Status, c.Summary)
}

// storedCompaction reads OpenCode's frame that ended a compaction, and
// reports false for every other event.
//
// @decision(DL-262)
func storedCompaction(ev store.Event) (*CompactionInfo, string, bool) {
	if ev.Source != store.SourceOpenCode || len(ev.Raw) == 0 {
		return nil, "", false
	}
	status := ""
	switch ev.Name {
	case eventCompactionEnded:
		status = CompactionCompleted
	case eventCompactionFailed:
		status = CompactionFailed
	default:
		return nil, "", false
	}
	var frame struct {
		Data compactionShape `json:"data"`
	}
	if json.Unmarshal(ev.Raw, &frame) != nil {
		return nil, "", false
	}
	info, text := frame.Data.info(status, frame.Data.Text)
	return info, text, true
}
