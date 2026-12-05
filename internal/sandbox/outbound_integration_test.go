//go:build integration

package sandbox

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestIntegrationEgressOutboundPolicy measures DL-259's translation on
// real sandboxes: what the agent preset lets out and what it blocks,
// that the open preset lets everything out, that SetEgress narrows a
// running sandbox, and that the sandboxes are V2 ones Get and List find.
//
//	go test -tags integration ./internal/sandbox/ -run TestIntegrationEgressOutboundPolicy -v
//
// @decision(DL-259) @decision(DL-031)
func TestIntegrationEgressOutboundPolicy(t *testing.T) {
	p := newIntegrationProvider(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	start := func(t *testing.T, label string, egress EgressPolicy) (Handle, Info) {
		t.Helper()
		name := fmt.Sprintf("spov-test-egress-%s-%d", label, time.Now().UnixNano())
		h, err := p.Create(ctx, Spec{
			Name:        name,
			Image:       testImage(),
			Command:     []string{"sleep", "infinity"},
			Egress:      egress,
			CPU:         0.25,
			MemoryMiB:   512,
			Timeout:     10 * time.Minute,
			IdleTimeout: 5 * time.Minute,
			Tags:        BuildTags(TagSet{Name: name, User: "integration-test", CreatedAt: time.Now()}),
		})
		if err != nil {
			t.Fatalf("create under %s: %v", label, err)
		}
		t.Cleanup(func() {
			if err := h.Terminate(context.WithoutCancel(ctx)); err != nil {
				t.Errorf("cleanup terminate: %v", err)
			}
		})
		info, err := h.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return h, info
	}
	// reaches reports whether a request to url got any HTTP answer.
	reaches := func(t *testing.T, h Handle, url string) bool {
		t.Helper()
		res, err := h.Exec(ctx, []string{"bash", "-c",
			"curl -sS -k -o /dev/null -w '%{http_code}' --max-time 15 " + url})
		if err != nil {
			t.Fatal(err)
		}
		code := strings.TrimSpace(res.Stdout)
		t.Logf("RESULT %s: exit %d, status %q, %s", url, res.ExitCode, code, strings.TrimSpace(res.Stderr))
		return res.ExitCode == 0 && code != "" && code != "000"
	}
	type probe struct {
		url  string
		want bool
	}
	check := func(t *testing.T, h Handle, probes []probe) {
		t.Helper()
		for _, pr := range probes {
			if got := reaches(t, h, pr.url); got != pr.want {
				t.Errorf("%s reached = %v, want %v", pr.url, got, pr.want)
			}
		}
	}
	notV1 := func(t *testing.T, id string) {
		t.Helper()
		if isV1ID(id) {
			t.Errorf("sandbox %s has a V1 ID; spov's sandboxes are V2 ones", id)
		}
	}

	agentOnly := []probe{
		{"https://api.github.com", true},
		{"https://example.com", false},
		{"http://github.com", false},
		{"https://1.1.1.1", false},
	}

	t.Run("agent", func(t *testing.T) {
		h, info := start(t, "agent", EgressAgent())
		notV1(t, info.ID)
		check(t, h, agentOnly)
	})

	t.Run("open, then narrowed to agent", func(t *testing.T) {
		h, info := start(t, "open", EgressOpen())
		notV1(t, info.ID)
		check(t, h, []probe{
			{"https://api.github.com", true},
			{"https://example.com", true},
			{"http://example.com", true},
			{"https://1.1.1.1", true},
		})

		if err := h.SetEgress(ctx, EgressAgent()); err != nil {
			t.Fatalf("narrow to agent: %v", err)
		}
		time.Sleep(3 * time.Second)
		check(t, h, agentOnly)

		byName, err := p.Get(ctx, info.Tags[TagName])
		if err != nil {
			t.Fatalf("get by name: %v", err)
		}
		if got, _ := byName.Info(ctx); got.ID != info.ID {
			t.Errorf("by name: %q, want %q", got.ID, info.ID)
		}
		infos, err := p.List(ctx, map[string]string{TagName: info.Tags[TagName]})
		if err != nil {
			t.Fatal(err)
		}
		if len(infos) != 1 || infos[0].ID != info.ID {
			t.Errorf("list by its name tag: %v", infos)
		}
	})
}

// isV1ID is the shape of a V1 backend's sandbox ID: sb- and 22
// characters of base 62.
func isV1ID(id string) bool {
	suffix, ok := strings.CutPrefix(id, "sb-")
	if !ok || len(suffix) != 22 {
		return false
	}
	for _, r := range suffix {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}
