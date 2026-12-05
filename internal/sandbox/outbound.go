package sandbox

import (
	"os"
	"slices"
	"sync"

	modal "github.com/modal-labs/modal-client/go"
)

// outboundPolicy is an egress policy in Modal's terms. An open policy is
// sent as an explicit allow-all route, never as a nil policy; any other
// is its addresses, then its domains by SNI, then a block of the rest.
// No route decrypts.
//
// @decision(DL-259) @decision(DL-031)
func outboundPolicy(p EgressPolicy) *modal.OutboundPolicy {
	if p.Open() {
		return &modal.OutboundPolicy{Routes: []modal.OutboundRoute{modal.OutboundRouteAny{}}}
	}
	var routes []modal.OutboundRoute
	if len(p.CIDRs) > 0 {
		routes = append(routes, modal.OutboundRouteIP{CIDRs: slices.Clone(p.CIDRs)})
	}
	if len(p.Domains) > 0 {
		routes = append(routes, modal.OutboundRouteTLS{Domains: slices.Clone(p.Domains)})
	}
	routes = append(routes, modal.OutboundRouteAny{Redirect: modal.OutboundBlock{}})
	return &modal.OutboundPolicy{Routes: routes}
}

// modalSandboxV2 is the variable the SDK reads, when a client is made,
// to choose the sandbox backend over the profile's sandbox_v2 key.
const modalSandboxV2 = "MODAL_SANDBOX_V2"

// sandboxV2Env serialises v2Client's change to the process environment.
var sandboxV2Env sync.Mutex

// v2Client makes a Modal client on the V2 sandbox backend whatever the
// profile says. The variable is set only while the client is made, and
// its earlier value, or its absence, is put back.
//
// @decision(DL-259)
func v2Client(params *modal.ClientParams) (*modal.Client, error) {
	sandboxV2Env.Lock()
	defer sandboxV2Env.Unlock()
	prev, had := os.LookupEnv(modalSandboxV2)
	if err := os.Setenv(modalSandboxV2, "1"); err != nil {
		return nil, err
	}
	defer func() {
		if had {
			_ = os.Setenv(modalSandboxV2, prev)
		} else {
			_ = os.Unsetenv(modalSandboxV2)
		}
	}()
	return modal.NewClientWithOptions(params)
}
