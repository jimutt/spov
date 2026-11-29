package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/store"
)

// The recorder's handling of what carries an attachment. spov keeps no
// attachment's bytes: they are taken out of a frame or a message as it
// is read, and only the file's name, type, size and digest stay in the
// row.
//
// @decision(DL-205)
const (
	// MaxAttachmentMessageBytes bounds the read of one message alone,
	// once a page of them was over the page's bound.
	MaxAttachmentMessageBytes = 32 << 20
	// MarkerFrameSkipped is the note a frame or a message too large to
	// read leaves, once per conversation and span.
	MarkerFrameSkipped = "spov.recorder.frame.skipped"
	// MaxStoredFrameBytes bounds a frame once its attachments' bytes are
	// out: what a row was built to hold. A longer one is skipped.
	MaxStoredFrameBytes = 1 << 20
	// frameHeadBytes is how much of a skipped frame's start is kept to
	// name it.
	frameHeadBytes = 4 << 10
	// attachmentSHAKey and attachmentSizeKey replace an attachment's
	// data in the row that names it. stripFiles is their only writer.
	attachmentSHAKey  = "spov_sha256"
	attachmentSizeKey = "spov_size"
)

// stripFiles takes the bytes out of each entry of a files list that has
// a string data: the entry keeps every other field and gains the digest
// and the size of the bytes it held. A digest or size the sandbox wrote
// itself is removed from every entry, so only this function names one.
// It reports whether anything changed.
//
// @decision(DL-205)
func stripFiles(files json.RawMessage) (json.RawMessage, bool) {
	var entries []json.RawMessage
	if json.Unmarshal(files, &entries) != nil {
		return files, false
	}
	changed := false
	for i, entry := range entries {
		var fields map[string]json.RawMessage
		if json.Unmarshal(entry, &fields) != nil {
			continue
		}
		_, forgedSHA := fields[attachmentSHAKey]
		_, forgedSize := fields[attachmentSizeKey]
		delete(fields, attachmentSHAKey)
		delete(fields, attachmentSizeKey)
		var data string
		if json.Unmarshal(fields["data"], &data) != nil {
			if forgedSHA || forgedSize {
				if out, err := marshalRaw(fields); err == nil {
					entries[i], changed = out, true
				}
			}
			continue
		}
		delete(fields, "data")
		// Bytes that are not base64 are dropped and named by nothing.
		if raw, err := base64.StdEncoding.DecodeString(data); err == nil {
			sum := sha256.Sum256(raw)
			fields[attachmentSHAKey], _ = json.Marshal(hex.EncodeToString(sum[:]))
			fields[attachmentSizeKey], _ = json.Marshal(len(raw))
		}
		out, err := marshalRaw(fields)
		if err != nil {
			continue
		}
		entries[i] = out
		changed = true
	}
	if !changed {
		return files, false
	}
	out, err := marshalRaw(entries)
	if err != nil {
		return files, false
	}
	return out, true
}

// marshalRaw encodes without escaping HTML, so the sandbox's text keeps
// its bytes; json.Marshal would turn a "<" into "\u003c".
func marshalRaw(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// stripAt replaces the files list at path inside obj, a JSON object.
// Every level the path does not reach is left as it was.
func stripAt(obj json.RawMessage, path ...string) (json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(obj, &fields) != nil {
		return obj, false
	}
	inner, ok := fields[path[0]]
	if !ok {
		return obj, false
	}
	var out json.RawMessage
	var changed bool
	if len(path) == 1 {
		out, changed = stripFiles(inner)
	} else {
		out, changed = stripAt(inner, path[1:]...)
	}
	if !changed {
		return obj, false
	}
	fields[path[0]] = out
	whole, err := marshalRaw(fields)
	if err != nil {
		return obj, false
	}
	return whole, true
}

// stripFrame takes the attachments out of one event frame: an inbox
// item's files, at data.item.payload.files.
//
// @decision(DL-205)
func stripFrame(raw string) string {
	if !mayCarryFiles([]byte(raw)) {
		return raw
	}
	out, changed := stripAt(json.RawMessage(raw), "data", "item", "payload", "files")
	if !changed {
		return raw
	}
	return string(out)
}

// stripMessagePage takes the attachments out of a page of stored
// messages, each message's own files, in either shape parseMessages
// reads: a {data} envelope or a bare list.
//
// @decision(DL-205)
func stripMessagePage(body []byte) []byte {
	if !mayCarryFiles(body) {
		return body
	}
	var page map[string]json.RawMessage
	var msgs []json.RawMessage
	if json.Unmarshal(body, &msgs) != nil {
		if json.Unmarshal(body, &page) != nil || json.Unmarshal(page["data"], &msgs) != nil {
			return body
		}
	}
	changed := false
	for i, m := range msgs {
		if out, ok := stripAt(m, "files"); ok {
			msgs[i], changed = out, true
		}
	}
	if !changed {
		return body
	}
	if page == nil {
		out, err := marshalRaw(msgs)
		if err != nil {
			return body
		}
		return out
	}
	page["data"], _ = marshalRaw(msgs)
	out, err := marshalRaw(page)
	if err != nil {
		return body
	}
	return out
}

// mayCarryFiles is a cheap test before a frame is parsed for files.
func mayCarryFiles(b []byte) bool {
	return bytes.Contains(b, []byte(`"files"`)) &&
		(bytes.Contains(b, []byte(`"data"`)) || bytes.Contains(b, []byte(`"spov_`)))
}

// skippedFrame is a frame the stream reader did not hold: its type and
// conversation when its start names them, and its size.
//
// @decision(DL-205)
type skippedFrame struct {
	name, session string
	size          int
}

var (
	frameTypeRe    = regexp.MustCompile(`"type"\s*:\s*"([A-Za-z0-9._-]{1,100})"`)
	frameSessionRe = regexp.MustCompile(`"sessionID"\s*:\s*"([A-Za-z0-9_-]{1,100})"`)
)

// skippedFrameOf names a skipped frame from its start.
func skippedFrameOf(head []byte, size int) skippedFrame {
	f := skippedFrame{size: size}
	if m := frameTypeRe.FindSubmatch(head); m != nil {
		f.name = string(m[1])
	}
	if m := frameSessionRe.FindSubmatch(head); m != nil {
		f.session = string(m[1])
	}
	return f
}

// skippedText is the note a skipped frame or message leaves.
func skippedText(what string, size int) string {
	if what == "" {
		what = "an event"
	}
	return what + " of " + strconv.Itoa(size>>20) + " MiB was too large to record and was skipped"
}

// missingAttachmentNote stands in, as a text file, for each attachment
// when a conversation is imported: spov kept none of their bytes.
//
// @decision(DL-205)
const missingAttachmentNote = "[an attachment spov did not keep]"

// noteAttachments puts a text note in place of each file of a stored
// message that has no bytes, which is every file spov stripped, so
// OpenCode takes the message back whole and the agent is told a file
// was there.
//
// @decision(DL-205) @decision(DL-089)
func noteAttachments(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"files"`)) {
		return raw
	}
	var msg map[string]json.RawMessage
	if json.Unmarshal(raw, &msg) != nil {
		return raw
	}
	var entries []map[string]json.RawMessage
	if json.Unmarshal(msg["files"], &entries) != nil {
		return raw
	}
	note, _ := json.Marshal(base64.StdEncoding.EncodeToString([]byte(missingAttachmentNote)))
	plain, _ := json.Marshal("text/plain")
	changed := false
	for _, fields := range entries {
		var data string
		if json.Unmarshal(fields["data"], &data) == nil {
			continue
		}
		delete(fields, attachmentSHAKey)
		delete(fields, attachmentSizeKey)
		fields["data"], fields["mime"] = note, plain
		changed = true
	}
	if !changed {
		return raw
	}
	files, err := marshalRaw(entries)
	if err != nil {
		return raw
	}
	msg["files"] = files
	out, err := marshalRaw(msg)
	if err != nil {
		return raw
	}
	return out
}

// AttachmentRef names one file a message carried. spov keeps none of
// its bytes.
//
// @decision(DL-206)
type AttachmentRef struct {
	SHA256 string `json:"sha256"`
	Name   string `json:"name"`
	Mime   string `json:"mime"`
	Size   int64  `json:"size"`
}

// maxAttachmentRefs bounds the attachments named on one message.
const maxAttachmentRefs = 32

var shaHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// attachmentRefs reads the stripped entries of a files list, in order.
//
// @decision(DL-206)
func attachmentRefs(files json.RawMessage) []AttachmentRef {
	var entries []struct {
		SHA  string `json:"spov_sha256"`
		Size int64  `json:"spov_size"`
		Mime string `json:"mime"`
		Name string `json:"name"`
	}
	if len(files) == 0 || json.Unmarshal(files, &entries) != nil {
		return nil
	}
	var out []AttachmentRef
	for _, e := range entries {
		if len(out) == maxAttachmentRefs {
			break
		}
		if !shaHex.MatchString(e.SHA) || e.Size < 0 {
			continue
		}
		out = append(out, AttachmentRef{SHA256: e.SHA, Name: clipRunes(e.Name, MaxImageNameBytes), Mime: clipRunes(e.Mime, 100), Size: e.Size})
	}
	return out
}

// storedAttachments names the attachments an inbox item carried, on
// its enqueue frame only, which is the frame a message is named from.
//
// @decision(DL-206)
func storedAttachments(ev store.Event) []AttachmentRef {
	if ev.Source != store.SourceOpenCode || ev.Name != jobs.EventInboxEnqueued || !bytes.Contains(ev.Raw, []byte(attachmentSHAKey)) {
		return nil
	}
	var frame struct {
		Data struct {
			Item struct {
				Payload struct {
					Files json.RawMessage `json:"files"`
				} `json:"payload"`
			} `json:"item"`
		} `json:"data"`
	}
	if json.Unmarshal(ev.Raw, &frame) != nil {
		return nil
	}
	return attachmentRefs(frame.Data.Item.Payload.Files)
}

// messageAttachments names the attachments a stored message carried.
//
// @decision(DL-206)
func messageAttachments(m store.Message) []AttachmentRef {
	if !bytes.Contains(m.Raw, []byte(attachmentSHAKey)) {
		return nil
	}
	var raw struct {
		Files json.RawMessage `json:"files"`
	}
	if json.Unmarshal(m.Raw, &raw) != nil {
		return nil
	}
	return attachmentRefs(raw.Files)
}
