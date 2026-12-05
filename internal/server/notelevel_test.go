package server

import (
	"encoding/json"
	"strings"
	"testing"
)

// A launch's notes carry their level on the wire: a launch with no model
// provider key warns, and a note of information carries none.
//
// @decision(DL-245)
func TestALaunchsWarningsSayTheyAreWarnings(t *testing.T) {
	f := newAPIFixture(t)
	id := f.create(repoReq("beta"))
	var warned bool
	for _, ev := range f.events(id) {
		if ev.Name != "note" {
			continue
		}
		var n NoteEvent
		if err := json.Unmarshal(ev.Data, &n); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(n.Message, "no model provider key") {
			warned = n.Level == NoteWarning
		} else if n.Level != "" {
			t.Errorf("an information note carries level %q: %s", n.Level, n.Message)
		}
	}
	if !warned {
		t.Error("the launch did not warn that no model provider key is configured")
	}
}
