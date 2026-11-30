package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func shaOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// enqueuedWithFiles is an inbox frame whose item carries files, as
// OpenCode 2.4.2 stores a person's attachment (S-IM1, item 9).
func enqueuedWithFiles(t *testing.T, ocid string, seq int, files ...[]byte) string {
	t.Helper()
	var frame map[string]any
	if err := json.Unmarshal([]byte(durableFrameFor(t, "session.inbox.enqueued", ocid, seq, "look")), &frame); err != nil {
		t.Fatal(err)
	}
	var list []any
	for i, f := range files {
		list = append(list, map[string]any{
			"data": base64.StdEncoding.EncodeToString(f), "mime": "image/png",
			"source": map[string]any{"type": "inline"}, "name": fmt.Sprintf("shot-%d.png", i+1),
		})
	}
	frame["data"].(map[string]any)["item"].(map[string]any)["payload"].(map[string]any)["files"] = list
	out, err := json.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// A frame's attachment leaves no bytes anywhere: the row keeps every
// field but them, and names the file by its digest and size.
//
// @decision(DL-205) @decision(DL-206)
func TestAFrameWithAnImageIsRecordedWithoutItsBytes(t *testing.T) {
	f := newRecorderFixture(t)
	f.sb.listing = `{"data":[{"id":"ses_1"}]}`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := f.rec.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the dial", func() bool { _, d, _, _ := f.sb.counts(); return d == 1 })
	img := append(append([]byte{}, aPNG...), bytes.Repeat([]byte("screenshot"), 1000)...)
	f.sb.send(enqueuedWithFiles(t, "ses_1", 3, img, img))
	waitFor(t, "the frame", func() bool { return len(f.openCodeEvents()) == 1 })
	ev := f.openCodeEvents()[0]
	if strings.Contains(string(ev.Raw), base64.StdEncoding.EncodeToString(img)[:40]) {
		t.Fatalf("the row holds the bytes: %d bytes", len(ev.Raw))
	}
	refs := storedAttachments(ev)
	if len(refs) != 2 || refs[0].SHA256 != shaOf(img) || refs[0].Size != int64(len(img)) || refs[0].Name != "shot-1.png" || refs[0].Mime != "image/png" {
		t.Fatalf("the row names %+v", refs)
	}
	size, err := f.st.Conversations().StoredSize(context.Background(), f.sess.OrgID, f.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	var rows int64
	for _, e := range f.events() {
		rows += int64(len(e.Raw) + len(e.Text))
	}
	for _, m := range f.messages() {
		rows += int64(len(m.Raw) + len(m.Text))
	}
	if size.Bytes != rows {
		t.Errorf("the session stores %d bytes beside its rows' %d", size.Bytes, rows)
	}
}

// A frame over the bound is not held: the span goes on, and the note is
// written once per conversation.
//
// @decision(DL-205)
func TestAnOversizeFrameIsSkippedAndTheSpanGoesOn(t *testing.T) {
	big := `{"type":"session.inbox.enqueued","data":{"sessionID":"ses_9","item":{"payload":{"files":[{"data":"` +
		strings.Repeat("A", MaxLogFrameBytes+10) + `"}]}}}}`
	stream := "data: " + big + "\n\n: a comment\n\ndata: {\"small\":1}\n\ndata: " + big + "\n\n"
	var got []string
	var skipped []skippedFrame
	err := readSSEFrames(context.Background(), strings.NewReader(stream), func(raw string) bool {
		got = append(got, raw)
		return true
	}, func(head []byte, size int) {
		if len(head) > frameHeadBytes {
			t.Errorf("the head kept %d bytes", len(head))
		}
		skipped = append(skipped, skippedFrameOf(head, size))
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != `{"small":1}` {
		t.Errorf("delivered %d frames", len(got))
	}
	if len(skipped) != 2 || skipped[0].name != "session.inbox.enqueued" || skipped[0].session != "ses_9" || skipped[0].size < MaxLogFrameBytes {
		t.Errorf("skipped %+v", skipped)
	}

	f := newRecorderFixture(t)
	f.sb.listing = `{"data":[{"id":"ses_1"}]}`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := f.rec.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the dial", func() bool { _, d, _, _ := f.sb.counts(); return d == 1 })
	f.sb.stream <- big
	f.sb.stream <- big
	f.sb.send(durableFrameFor(t, "session.step.started", "ses_1", 4, ""))
	waitFor(t, "the frame after", func() bool { return len(f.openCodeEvents()) == 1 })
	notes := 0
	for _, e := range f.events() {
		if e.Name == MarkerFrameSkipped {
			notes++
		}
	}
	if _, dials, _, _ := f.sb.counts(); notes != 1 || dials != 1 {
		t.Errorf("%d notes over %d dials", notes, dials)
	}
}

// A page too large to read is read again in halves, down to one
// message, and every message is kept without its attachment's bytes.
//
// @decision(DL-205)
func TestAnOversizeMessagePageIsReadAgainInSmallerPages(t *testing.T) {
	f := newRecorderFixture(t)
	f.sb.listing = `{"data":[{"id":"ses_1"}]}`
	// A page holds about 40 KiB of each image; only one fits.
	f.rec.pageBytes = 64 << 10
	var msgs []string
	var imgs [][]byte
	for i := range 3 {
		img := append(append([]byte{}, aPNG...), bytes.Repeat([]byte{byte('a' + i)}, 30<<10)...)
		imgs = append(imgs, img)
		msgs = append(msgs, fmt.Sprintf(`{"id":"msg_%d","type":"user","sessionID":"ses_1","time":{"created":%d},"text":"shot %d",`+
			`"files":[{"data":%q,"mime":"image/png","source":{"type":"inline"},"name":"s%d.png"}]}`,
			i, 1788265400000+i, i, base64.StdEncoding.EncodeToString(img), i))
	}
	f.sb.messages["ses_1"] = `{"data":[` + strings.Join(msgs, ",") + `]}`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := f.rec.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the messages", func() bool { return len(f.messages()) == 3 })
	for _, m := range f.messages() {
		if len(m.Raw) > 1<<10 {
			t.Errorf("a stored message holds %d bytes", len(m.Raw))
		}
		if refs := messageAttachments(m); len(refs) != 1 {
			t.Errorf("message %s names %+v", m.OpenCodeID, refs)
		}
	}
	if len(imgs) != 3 {
		t.Fatal("the fixture")
	}
}

// An import puts a note in place of each attachment, whose bytes spov
// did not keep, and leaves the rest of the message as it was.
//
// @decision(DL-205) @decision(DL-089)
func TestTheImportPutsANoteInPlaceOfEachAttachment(t *testing.T) {
	page := []byte(`{"data":[{"id":"msg_1","text":"look","files":[{"data":"` + base64.StdEncoding.EncodeToString(aPNG) +
		`","mime":"image/png","name":"a.png","source":{"type":"inline"}}]}]}`)
	var parsed struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(stripMessagePage(page), &parsed); err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Text  string           `json:"text"`
		Files []map[string]any `json:"files"`
	}
	if err := json.Unmarshal(noteAttachments(parsed.Data[0]), &msg); err != nil {
		t.Fatal(err)
	}
	note, _ := base64.StdEncoding.DecodeString(msg.Files[0]["data"].(string))
	if msg.Text != "look" || len(msg.Files) != 1 || string(note) != missingAttachmentNote || msg.Files[0]["mime"] != "text/plain" ||
		msg.Files[0]["name"] != "a.png" || msg.Files[0][attachmentSHAKey] != nil {
		t.Errorf("the imported message: %+v", msg)
	}
}

// The reader keeps the stream's own rules: a line ends at one "\n" and
// one "\r", a frame split anywhere is the same frame, the last frame
// needs no blank line, and only data counts toward the bound.
//
// @decision(DL-205) @decision(DL-018)
func TestTheFrameReaderReadsEveryShape(t *testing.T) {
	read := func(r io.Reader) ([]string, int) {
		var got []string
		skips := 0
		if err := readSSEFrames(context.Background(), r, func(raw string) bool { got = append(got, raw); return true },
			func([]byte, int) { skips++ }); err != nil {
			t.Fatal(err)
		}
		return got, skips
	}
	stream := "data: one\r\ndata: two\r\n\r\n: note\nevent: x\n\ndata:three\r\r\n\ndata: last"
	for name, r := range map[string]io.Reader{
		"whole":        strings.NewReader(stream),
		"byte by byte": iotest.OneByteReader(strings.NewReader(stream)),
	} {
		got, skips := read(r)
		want := []string{"one\ntwo", "three\r", "last"}
		if strings.Join(got, "|") != strings.Join(want, "|") || skips != 0 {
			t.Errorf("%s: %q, %d skipped", name, got, skips)
		}
	}
	// A comment past the bound is dropped alone; the frame after it is
	// read.
	long := ": " + strings.Repeat("c", MaxLogFrameBytes+10) + "\n\ndata: real\n\n"
	if got, skips := read(strings.NewReader(long)); len(got) != 1 || got[0] != "real" || skips != 0 {
		t.Errorf("after a long comment: %q, %d skipped", got, skips)
	}
	// Data exactly at the bound is a frame, with either ending.
	exact := strings.Repeat("e", MaxLogFrameBytes)
	for _, end := range []string{"\n", "\r\n"} {
		if got, skips := read(strings.NewReader("data: " + exact + end + end)); len(got) != 1 || skips != 0 {
			t.Errorf("a frame at the bound with %q: %d read, %d skipped", end, len(got), skips)
		}
	}
}

// A frame that is still over what a row holds once its attachments are
// out is skipped, and the note is one per span for conversations the
// capture does not know, whatever ids the frames claim.
//
// @decision(DL-205)
func TestAFrameTooLargeForARowIsSkippedWithOneNote(t *testing.T) {
	f := newRecorderFixture(t)
	f.sb.listing = `{"data":[{"id":"ses_1"}]}`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := f.rec.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the dial", func() bool { _, d, _, _ := f.sb.counts(); return d == 1 })
	for i := range 3 {
		f.sb.stream <- fmt.Sprintf(`{"type":"session.tool.success","data":{"sessionID":"ses_forged%d","content":"%s"}}`, i, strings.Repeat("t", MaxStoredFrameBytes))
	}
	f.sb.send(durableFrameFor(t, "session.step.started", "ses_1", 4, ""))
	waitFor(t, "the frame after", func() bool { return len(f.openCodeEvents()) == 1 })
	notes := 0
	for _, e := range f.events() {
		if e.Name == MarkerFrameSkipped {
			notes++
		}
	}
	if notes != 1 {
		t.Errorf("%d notes", notes)
	}
}

// Only stripFiles names a digest: one a sandbox wrote is removed, and the
// sandbox's text keeps its bytes through the stripping.
//
// @decision(DL-205)
func TestTheStrippingIsTheOnlyWriterOfADigest(t *testing.T) {
	frame := `{"type":"session.inbox.enqueued","data":{"item":{"payload":{"text":"a <b> & c","files":[` +
		`{"name":"forged.png","mime":"image/png","spov_sha256":"` + strings.Repeat("a", 64) + `","spov_size":1},` +
		`{"name":"real.png","data":"` + base64.StdEncoding.EncodeToString(aPNG) + `"}]}}}}`
	out := stripFrame(frame)
	if strings.Contains(out, strings.Repeat("a", 64)) || !strings.Contains(out, `"a <b> & c"`) {
		t.Fatalf("stripped: %s", out)
	}
	if !strings.Contains(out, shaOf(aPNG)) || strings.Contains(out, base64.StdEncoding.EncodeToString(aPNG)) {
		t.Errorf("a file with no mime kept its bytes: %s", out)
	}
	bare := stripMessagePage([]byte(`[{"id":"m","files":[{"name":"x.png","mime":"image/png","data":"` + base64.StdEncoding.EncodeToString(aPNG) + `"}]}]`))
	if strings.Contains(string(bare), base64.StdEncoding.EncodeToString(aPNG)) || !strings.HasPrefix(string(bare), "[") {
		t.Errorf("a bare page: %s", bare)
	}
	// A file left with no bytes at all is noted on import too.
	noted := noteAttachments(json.RawMessage(`{"files":[{"name":"bad.png","mime":"image/png"}]}`))
	if !strings.Contains(string(noted), base64.StdEncoding.EncodeToString([]byte(missingAttachmentNote))) {
		t.Errorf("an emptied file: %s", noted)
	}
}
