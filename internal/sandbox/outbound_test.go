package sandbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	modal "github.com/modal-labs/modal-client/go"
	pb "github.com/modal-labs/modal-client/go/proto/modal_proto"
	"google.golang.org/grpc"
)

// stubControlPlane stands in for Modal's control plane. It records the
// sandbox creates and policy changes the SDK sends after its own checks,
// and refuses each with errStub; any other call panics on the nil
// embedded client, which fails the test that made it.
type stubControlPlane struct {
	pb.ModalClientClient

	mu      sync.Mutex
	v2      []*pb.SandboxCreateV2Request
	v1      int
	updates []*pb.SandboxSetOutboundPolicyRequest
}

var errStub = errors.New("stub control plane: refused")

func (s *stubControlPlane) SandboxCreateV2(_ context.Context, in *pb.SandboxCreateV2Request, _ ...grpc.CallOption) (*pb.SandboxCreateV2Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.v2 = append(s.v2, in)
	return nil, errStub
}

func (s *stubControlPlane) SandboxCreate(context.Context, *pb.SandboxCreateRequest, ...grpc.CallOption) (*pb.SandboxCreateResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.v1++
	return nil, errStub
}

func (s *stubControlPlane) SandboxSetOutboundPolicyV2(_ context.Context, in *pb.SandboxSetOutboundPolicyRequest, _ ...grpc.CallOption) (*pb.SandboxSetOutboundPolicyResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updates = append(s.updates, in)
	return &pb.SandboxSetOutboundPolicyResponse{}, nil
}

// stubProvider is a ModalProvider whose client, made as NewModalProvider
// makes it, talks to a stub control plane. profile, when not empty, is
// the .modal.toml the SDK reads.
func stubProvider(t *testing.T, profile string) (*ModalProvider, *stubControlPlane) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "modal.toml")
	if profile != "" {
		if err := os.WriteFile(path, []byte(profile), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MODAL_CONFIG_PATH", path)
	t.Setenv("MODAL_PROFILE", "")
	stub := &stubControlPlane{}
	client, err := v2Client(&modal.ClientParams{
		TokenID: "ak-stub", TokenSecret: "as-stub",
		ControlPlaneClient: stub,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return &ModalProvider{client: client, app: &modal.App{AppID: "ap-stub", Name: "spov"}, env: "test"}, stub
}

// createThroughSDK sends spec's create parameters through the SDK's own
// Create, which checks them before it calls the control plane. A nil
// error means Modal's checks passed and the stub was reached.
func createThroughSDK(t *testing.T, p *ModalProvider, spec Spec) error {
	t.Helper()
	params, err := p.createParams(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.client.Sandboxes.Create(context.Background(), p.app, &modal.Image{ImageID: "im-stub"}, params)
	if errors.Is(err, errStub) {
		return nil
	}
	if err == nil {
		t.Fatal("the stub never refuses a create; something else answered")
	}
	return err
}

type wireRoute struct {
	kind  string
	items []string
}

// wireRoutes reads a policy as the control plane receives it.
func wireRoutes(t *testing.T, p *pb.OutboundPolicy) []wireRoute {
	t.Helper()
	if p == nil {
		t.Fatal("no outbound policy reached the control plane")
	}
	if p.GetTlsDecryption().GetAllowed() {
		t.Error("the policy allows Modal to decrypt the sandbox's TLS")
	}
	var out []wireRoute
	for _, r := range p.GetRoutes() {
		switch {
		case r.GetIp() != nil:
			out = append(out, wireRoute{"ip", r.GetIp().GetCidrs()})
		case r.GetTls() != nil:
			out = append(out, wireRoute{"tls", r.GetTls().GetDomains()})
		case r.GetHttps() != nil:
			t.Errorf("an HTTPS route was sent: %v", r.GetHttps().GetDomains())
			out = append(out, wireRoute{"https", r.GetHttps().GetDomains()})
		case r.GetAny() != nil && r.GetAny().GetRedirect().GetBlock() != nil:
			out = append(out, wireRoute{"block", nil})
		case r.GetAny() != nil:
			out = append(out, wireRoute{"allow", nil})
		default:
			t.Errorf("a route of no known kind: %v", r)
		}
	}
	return out
}

// Every policy spov can make is one Modal's own checks take, and it
// reaches the control plane as DL-259's routes: an open one as one
// allow-all route, any other as its addresses, its domains and a block.
//
// @decision(DL-259)
func TestEveryEgressPolicyIsOneModalAccepts(t *testing.T) {
	p, stub := stubProvider(t, "")
	domainsOf := func(e EgressPolicy) []wireRoute {
		return []wireRoute{{"tls", e.Domains}, {"block", nil}}
	}
	withForges := EgressAgent().WithForgeHosts("codeberg.org", "gitlab.example.com:8443")
	withRoutes := EgressInstall().WithRouteHosts("npm.pkg.github.com", "maven.example.com")
	extra := EgressAgent().WithDomains("*.example.com", "xn--mnchen-3ya.de")
	cases := map[string]struct {
		egress EgressPolicy
		want   []wireRoute
	}{
		"open":                 {EgressOpen(), []wireRoute{{"allow", nil}}},
		"install":              {EgressInstall(), domainsOf(EgressInstall())},
		"agent":                {EgressAgent(), domainsOf(EgressAgent())},
		"agent with forges":    {withForges, domainsOf(withForges)},
		"install with routes":  {withRoutes, domainsOf(withRoutes)},
		"custom extra domains": {extra, domainsOf(extra)},
		"addresses and domains": {
			EgressPolicy{Preset: PresetCustom, CIDRs: []string{"203.0.113.0/24"}, Domains: []string{"example.com"}},
			[]wireRoute{{"ip", []string{"203.0.113.0/24"}}, {"tls", []string{"example.com"}}, {"block", nil}},
		},
		"nothing at all": {EgressPolicy{Preset: PresetCustom}, []wireRoute{{"block", nil}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			spec := validSpec()
			spec.Egress = c.egress
			before := len(stub.v2)
			if err := createThroughSDK(t, p, spec); err != nil {
				t.Fatalf("Modal refused the policy: %v", err)
			}
			if len(stub.v2) != before+1 {
				t.Fatalf("%d V2 creates reached the control plane, want 1", len(stub.v2)-before)
			}
			got := wireRoutes(t, stub.v2[len(stub.v2)-1].GetDefinition().GetOutboundPolicy())
			if !slices.EqualFunc(got, c.want, func(a, b wireRoute) bool { return a.kind == b.kind && slices.Equal(a.items, b.items) }) {
				t.Errorf("routes = %v, want %v", got, c.want)
			}
		})
	}
	if stub.v1 != 0 {
		t.Errorf("%d creates went to the V1 backend", stub.v1)
	}
}

// The deprecated allowlists are never sent beside the policy: Modal
// refuses the two together, and sending either would mean the old
// semantics.
//
// @decision(DL-259)
func TestCreateParamsSendOnlyTheOutboundPolicy(t *testing.T) {
	p := newTestProvider()
	for _, e := range []EgressPolicy{EgressOpen(), EgressAgent()} {
		spec := validSpec()
		spec.Egress = e
		params, err := p.createParams(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if params.OutboundPolicy == nil {
			t.Errorf("%s: no outbound policy; a nil one leaves the sandbox open", e.Preset)
		}
		//nolint:staticcheck // the deprecated settings are read to check none is sent
		if params.OutboundCIDRAllowlist != nil || params.OutboundDomainAllowlist != nil || params.ExperimentalOutboundPolicy != nil || params.BlockNetwork {
			t.Errorf("%s: a deprecated network setting was sent beside the policy", e.Preset)
		}
		if params.OutboundPolicy.AllowTLSDecryption {
			t.Errorf("%s: the policy allows Modal to decrypt", e.Preset)
		}
	}
}

// A profile that turns the V2 backend off, in the file or the
// environment, does not move spov's sandboxes to V1, and the variable is
// left as the user set it.
//
// @decision(DL-259)
func TestTheClientStaysOnV2WhateverTheProfileSays(t *testing.T) {
	const offInFile = "[mine]\nactive = true\nsandbox_v2 = false\n"
	for name, env := range map[string]string{"the file": "", "the environment": "0"} {
		t.Run(name, func(t *testing.T) {
			if env != "" {
				t.Setenv(modalSandboxV2, env)
			} else {
				t.Setenv(modalSandboxV2, "")
				if err := os.Unsetenv(modalSandboxV2); err != nil {
					t.Fatal(err)
				}
			}
			p, stub := stubProvider(t, offInFile)
			if err := createThroughSDK(t, p, validSpec()); err != nil {
				t.Fatal(err)
			}
			if stub.v1 != 0 || len(stub.v2) != 1 {
				t.Errorf("creates: %d on V1, %d on V2; want all on V2", stub.v1, len(stub.v2))
			}
			got, had := os.LookupEnv(modalSandboxV2)
			if env == "" && had {
				t.Errorf("%s was left set to %q", modalSandboxV2, got)
			}
			if env != "" && got != env {
				t.Errorf("%s = %q, want the user's %q back", modalSandboxV2, got, env)
			}
		})
	}
}

// SetEgress replaces a running sandbox's policy with the same
// translation a create sends, and an invalid policy never reaches Modal.
//
// @decision(DL-259) @decision(DL-031)
func TestSetEgressSendsTheTranslatedPolicy(t *testing.T) {
	p, stub := stubProvider(t, "")
	sb, err := p.client.Sandboxes.FromID(context.Background(), "sb-stubv2", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &modalHandle{sb: sb, p: p}
	if err := h.SetEgress(context.Background(), EgressAgent()); err != nil {
		t.Fatal(err)
	}
	if len(stub.updates) != 1 {
		t.Fatalf("%d policy updates, want 1", len(stub.updates))
	}
	got := wireRoutes(t, stub.updates[0].GetOutboundPolicy())
	if len(got) != 2 || got[0].kind != "tls" || !slices.Equal(got[0].items, EgressAgent().Domains) || got[1].kind != "block" {
		t.Errorf("routes = %v", got)
	}
	if err := h.SetEgress(context.Background(), EgressPolicy{Preset: PresetCustom, Domains: []string{"*.com"}}); err == nil ||
		!strings.Contains(err.Error(), "top-level domain") {
		t.Errorf("a policy Modal would refuse: %v", err)
	}
	if len(stub.updates) != 1 {
		t.Error("an invalid policy reached the control plane")
	}
}

// The stub path does reach the SDK's checks: a policy that skips spov's
// validation and names a domain Modal refuses is refused before the
// control plane is asked.
//
// @decision(DL-259)
func TestTheSDKStillRefusesWhatValidateRefuses(t *testing.T) {
	p, stub := stubProvider(t, "")
	for _, d := range []string{"münchen.de", "*.com", "exa_mple.com", "example.com."} {
		spec := validSpec()
		spec.Egress = EgressPolicy{Preset: PresetCustom, Domains: []string{d}}
		var invalid modal.InvalidError
		if err := createThroughSDK(t, p, spec); !errors.As(err, &invalid) {
			t.Errorf("%q: the SDK answered %v, want its own refusal", d, err)
		}
	}
	if len(stub.v2) != 0 {
		t.Errorf("%d refused policies reached the control plane", len(stub.v2))
	}
}

// Whatever spov's validation passes, Modal's takes: no domain is
// accepted at launch and then refused at create.
//
// @decision(DL-259)
func TestADomainValidateAcceptsIsOneModalAccepts(t *testing.T) {
	p, _ := stubProvider(t, "")
	domains := []string{
		"example.com", "EXAMPLE.com", "example.com.", ".example.com", "*.example.com", "*.*.example.com",
		"a.*.example.com", "*example.com", "*.com", "*", "**.example.com", "123.example.com", "1.2.3.4",
		"0.0.0.0", "xn--mnchen-3ya.de", "münchen.de", "a-b.example.com", "-a.example.com", "a-.example.com",
		strings.Repeat("a", 63) + ".com", strings.Repeat("a", 64) + ".com", "exa mple.com", "example.com\n",
		"example.com:443", "https://example.com", "exa_mple.com", "localhost", "a.b", "a..b", "\u200bexample.com",
		strings.Repeat("a.", 120) + "com",
	}
	for _, d := range domains {
		policy := EgressPolicy{Preset: PresetCustom, Domains: []string{d}}
		if policy.Validate() != nil {
			continue
		}
		spec := validSpec()
		spec.Egress = policy
		if err := createThroughSDK(t, p, spec); err != nil {
			t.Errorf("%q passes Validate but Modal refuses it: %v", d, err)
		}
	}
}

// Only the provider makes a Modal client, through v2Client, so no
// client of shipped code follows the profile onto the V1 backend.
//
// @decision(DL-259)
func TestOnlyV2ClientMakesAModalClient(t *testing.T) {
	for _, root := range []string{filepath.Join("..", "..", "cmd"), filepath.Join("..", "..", "internal")} {
		walkShippedGo(t, root)
	}
}

func walkShippedGo(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(src), "modal.NewClient") && filepath.Base(path) != "outbound.go" {
			t.Errorf("%s makes a Modal client; use v2Client", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
