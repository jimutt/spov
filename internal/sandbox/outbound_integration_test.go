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
	// A probe is a script whose success means the traffic got out. want
	// is reached, blocked, or measured (logged and recorded in DL-259).
	type probe struct {
		label, script string
		want          string
	}
	const (
		reached  = "reached"
		blocked  = "blocked"
		measured = "measured"
	)
	curl := func(args string) string {
		return "code=$(curl -sS -k -o /dev/null -w '%{http_code}' --max-time 15 " + args + ") && [ \"$code\" != 000 ]"
	}
	run := func(t *testing.T, where string, exec func(script string) (ExecResult, error), probes []probe) {
		t.Helper()
		for _, pr := range probes {
			res, err := exec(pr.script)
			if err != nil {
				t.Fatalf("%s: %s: %v", where, pr.label, err)
			}
			got := blocked
			if res.ExitCode == 0 {
				got = reached
			}
			t.Logf("RESULT %s, %s: %s (exit %d) %s", where, pr.label, got, res.ExitCode, strings.TrimSpace(res.Stdout+" "+res.Stderr))
			if pr.want != measured && got != pr.want {
				t.Errorf("%s: %s %s, want %s", where, pr.label, got, pr.want)
			}
		}
	}
	inMain := func(h Handle) func(string) (ExecResult, error) {
		return func(script string) (ExecResult, error) { return h.Exec(ctx, []string{"bash", "-c", script}) }
	}
	inSidecar := func(h Handle, name string) func(string) (ExecResult, error) {
		return func(script string) (ExecResult, error) {
			return h.SidecarExecInput(ctx, name, []string{"bash", "-c", script}, nil)
		}
	}
	notV1 := func(t *testing.T, id string) {
		t.Helper()
		if isV1ID(id) {
			t.Errorf("sandbox %s has a V1 ID; spov's sandboxes are V2 ones", id)
		}
	}

	agentOnly := []probe{
		{"a listed domain over TLS", curl("https://api.github.com"), reached},
		{"an unlisted domain over TLS", curl("https://example.com"), blocked},
		{"a listed domain over plain HTTP", curl("http://github.com"), blocked},
		{"a listed domain on another port", "timeout 10 bash -c '</dev/tcp/github.com/22'", blocked},
		{"an address over TLS", curl("https://1.1.1.1"), blocked},
		{"an IPv6 address over TLS", curl("-6 'https://[2606:4700:4700::1111]'"), blocked},
		{"a listed name resolves", "getent hosts api.github.com", reached},
		{"an unlisted name resolves", "getent hosts example.com", blocked},
		// An allowed server name sent to another address: the route matches
		// by SNI, so this measures what that means on Modal.
		{"a listed server name sent to an unlisted address", curl("--resolve api.github.com:443:1.1.1.1 https://api.github.com"), measured},
	}
	openAll := []probe{
		{"a listed domain over TLS", curl("https://api.github.com"), reached},
		{"an unlisted domain over TLS", curl("https://example.com"), reached},
		{"plain HTTP", curl("http://example.com"), reached},
		{"an address over TLS", curl("https://1.1.1.1"), reached},
		{"an IPv6 address over TLS", curl("-6 'https://[2606:4700:4700::1111]'"), measured},
	}

	t.Run("agent", func(t *testing.T) {
		h, info := start(t, "agent", EgressAgent())
		notV1(t, info.ID)
		run(t, "main under agent", inMain(h), agentOnly)
	})

	t.Run("open, then narrowed to agent", func(t *testing.T) {
		h, info := start(t, "open", EgressOpen())
		notV1(t, info.ID)
		run(t, "main under open", inMain(h), openAll)

		if err := h.SetEgress(ctx, EgressAgent()); err != nil {
			t.Fatalf("narrow to agent: %v", err)
		}
		time.Sleep(3 * time.Second)
		run(t, "main narrowed to agent", inMain(h), agentOnly)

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

	// The main container's policy changes leave a sidecar's own egress
	// as it was created, both ways, and main still reaches the sidecar
	// with its own egress blocked, as it must reach the credential proxy.
	t.Run("a sidecar keeps its own egress", func(t *testing.T) {
		h, _ := start(t, "sidecar", EgressAgent())
		const name = "probe"
		if err := h.StartSidecar(ctx, Sidecar{Name: name, Image: testImage(), Egress: EgressAgent(),
			// perl is the one listener the image has.
			Command: []string{"sh", "-c", "perl -MIO::Socket -e 'my $s=IO::Socket::INET->new(LocalPort=>8080,Listen=>5,ReuseAddr=>1);" +
				"while(my $c=$s->accept){close $c}' >/dev/null 2>&1 & sleep infinity"}}); err != nil {
			t.Fatalf("start the sidecar: %v", err)
		}
		for i := 0; ; i++ {
			if running, err := h.SidecarRunning(ctx, name); err == nil && running {
				break
			}
			if i == 30 {
				t.Fatal("the sidecar did not come up in 30s")
			}
			time.Sleep(time.Second)
		}
		sidecarOnly := []probe{
			{"a listed domain over TLS", curl("https://api.github.com"), reached},
			{"an unlisted domain over TLS", curl("https://example.com"), blocked},
		}
		toSidecar := probe{"the sidecar", "for i in $(seq 20); do (exec 3<>/dev/tcp/" + name + "/8080) 2>/dev/null && exit 0; sleep 1; done; exit 1", reached}
		run(t, "sidecar at start", inSidecar(h, name), sidecarOnly)
		run(t, "main under agent", inMain(h), []probe{toSidecar})

		if err := h.SetEgress(ctx, EgressOpen()); err != nil {
			t.Fatalf("open main: %v", err)
		}
		time.Sleep(3 * time.Second)
		run(t, "main opened", inMain(h), []probe{{"an unlisted domain over TLS", curl("https://example.com"), reached}})
		run(t, "sidecar with main opened", inSidecar(h, name), sidecarOnly)

		if err := h.SetEgress(ctx, EgressPolicy{Preset: PresetCustom}); err != nil {
			t.Fatalf("block main: %v", err)
		}
		time.Sleep(3 * time.Second)
		run(t, "main blocked", inMain(h), []probe{{"a listed domain over TLS", curl("https://api.github.com"), blocked}, toSidecar})
		run(t, "sidecar with main blocked", inSidecar(h, name), sidecarOnly)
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
