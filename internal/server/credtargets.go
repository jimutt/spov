package server

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/prep"
	"github.com/jimutt/spov/internal/redact"
)

// CredentialTarget is one key a credential can usefully be stored under
// on this server: a configured forge, or a model provider variable spov
// forwards.
//
// @decision(DL-222)
type CredentialTarget struct {
	Platform string `json:"platform" doc:"The key a store takes, as github, forgejo:codefloe.com or provider:OPENROUTER_API_KEY"`
	Kind     string `json:"kind" enum:"forge,provider"`
	Forge    string `json:"forge,omitempty" enum:"github,forgejo,gitea,gitlab" doc:"The forge's kind, for a forge"`
	Host     string `json:"host,omitempty" doc:"The forge's host, for a kind keyed per host"`
	Name     string `json:"name" doc:"What a person reads: the configured platform's name, or the providers' names"`
	Variable string `json:"variable,omitempty" doc:"The environment variable, for a provider"`
	Checked  bool   `json:"checked" doc:"Whether a store is verified against the platform first"`
	Stored   bool   `json:"stored" doc:"Whether the caller holds one"`
	// ProvidedBy says the caller already gets a credential for it
	// without storing one.
	//
	// @decision(DL-224)
	ProvidedBy string `json:"provided_by,omitempty" enum:"organisation,server,sign-in" doc:"Who already provides one, if anyone"`
}

// Target kinds.
const (
	TargetForge    = "forge"
	TargetProvider = "provider"
)

// Who provides a target's credential when the caller has stored none.
//
// @decision(DL-224)
const (
	ProvidedByOrganisation = "organisation"
	ProvidedByServer       = "server"
	ProvidedBySignIn       = "sign-in"
)

// PlatformBase is a configured platform's web address: its base URL, or
// the public forge its kind defaults to.
//
// @decision(DL-041)
func PlatformBase(p config.Platform) string {
	if base := strings.TrimRight(p.BaseURL, "/"); base != "" {
		return base
	}
	switch p.Kind {
	case config.KindGitHub:
		return "https://github.com"
	case config.KindGitLab:
		return "https://gitlab.com"
	}
	return ""
}

// CredentialPlatformOf is the user-tier credential key for a configured
// platform (`github`, `<kind>:<host>`), and whether one applies at all.
// The CLI names a platform's credential with it too.
//
// @decision(DL-042) @decision(DL-041) @decision(DL-222)
func CredentialPlatformOf(p config.Platform) (string, bool) {
	switch p.Kind {
	case config.KindGitHub:
		return PlatformGitHub, true
	case config.KindForgejo, config.KindGitea, config.KindGitLab:
		host, err := git.HostFromURL(PlatformBase(p))
		if err != nil || host == "" {
			return "", false
		}
		return HostPlatform(string(p.Kind), host), true
	}
	return "", false
}

// CredentialTargets are the keys a credential can usefully be stored
// under, in order: each configured forge, then each provider variable
// spov forwards, one target per variable whatever number of providers
// share it. checked says whether the server verifies a forge's token;
// a provider key is never verified.
//
// @decision(DL-222)
func CredentialTargets(platforms []config.Platform, checked bool) []CredentialTarget {
	var out []CredentialTarget
	forgeNames := map[string][]string{}
	for _, p := range platforms {
		key, ok := CredentialPlatformOf(p)
		if !ok {
			continue
		}
		// Two platforms on one key (GitHub and an Enterprise
		// configured as github, two names for one host) share it.
		if forgeNames[key] = append(forgeNames[key], p.Name); len(forgeNames[key]) > 1 {
			continue
		}
		t := CredentialTarget{Platform: key, Kind: TargetForge, Forge: string(p.Kind), Checked: checked}
		if _, host, ok := PlatformHost(key); ok {
			t.Host = host
		}
		out = append(out, t)
	}
	for i := range out {
		out[i].Name = joinNames(forgeNames[out[i].Platform])
	}
	names := map[string][]string{}
	for _, p := range prep.Catalogue() {
		names[p.KeyEnv] = append(names[p.KeyEnv], p.Name)
	}
	for _, v := range prep.ProviderKeyEnvs() {
		out = append(out, CredentialTarget{
			Platform: ProviderPlatform(v), Kind: TargetProvider, Variable: v, Name: joinNames(names[v]),
		})
	}
	return out
}

// joinNames joins a list the way prose does: "a, b and c".
func joinNames(all []string) string {
	if len(all) <= 1 {
		return strings.Join(all, "")
	}
	return strings.Join(all[:len(all)-1], ", ") + " and " + all[len(all)-1]
}

// IsCredentialTarget reports whether key is one of targets.
//
// @decision(DL-223)
func IsCredentialTarget(targets []CredentialTarget, key string) bool {
	return slices.ContainsFunc(targets, func(t CredentialTarget) bool { return t.Platform == key })
}

// NotATargetError is the refusal of a key no target names, listing the
// ones that are.
//
// @decision(DL-223)
func NotATargetError(key string, targets []CredentialTarget) error {
	keys := make([]string, len(targets))
	for i, t := range targets {
		keys[i] = t.Platform
	}
	return fmt.Errorf("%s is not used on this server; store one of: %s", key, strings.Join(keys, ", "))
}

// credentialTargets are the caller's targets: what this server's
// configuration and catalogue allow, marked with what the caller has
// stored and who already provides one. A server that cannot store a
// credential (local, whose CLI writes the keyring, or one without an
// encryption key) lists the targets bare: what it would say of them is
// not what a launch does.
//
// @decision(DL-222) @decision(DL-224)
func (s *Server) credentialTargets(ctx context.Context, orgID, userID string, stored []CredentialView) []CredentialTarget {
	if s.credentialsEnabled() != nil {
		return CredentialTargets(s.deps.CredentialPlatforms, false)
	}
	targets := CredentialTargets(s.deps.CredentialPlatforms, s.deps.Verifier != nil)
	held := map[string]bool{}
	for _, v := range stored {
		held[v.Platform] = v.Present
	}
	shared := s.sharedForges(ctx, orgID, userID)
	for i := range targets {
		t := &targets[i]
		t.Stored = held[t.Platform]
		switch t.Kind {
		case TargetForge:
			if shared[t.Platform] {
				t.ProvidedBy = ProvidedByOrganisation
			}
		case TargetProvider:
			// Held, even with its access token expired: a launch
			// refreshes it. @decision(DL-015)
			if t.Variable == prep.OpenCodeKeyEnv && s.svc.consoleStandingFor(ctx, orgID, userID) == consoleHeld {
				t.ProvidedBy = ProvidedBySignIn
				continue
			}
			if s.deps.ProviderKeys[t.Variable] != "" {
				t.ProvidedBy = ProvidedByServer
			}
		}
	}
	return targets
}

// sharedForges are the forge keys whose organisation tier resolves for
// the caller on every platform behind the key, read with that tier
// alone, so the caller's own credentials are never opened for it. A
// failure is logged and reads as none.
//
// @decision(DL-224) @decision(DL-042)
func (s *Server) sharedForges(ctx context.Context, orgID, userID string) map[string]bool {
	policy := TierPolicy{Only: map[string]Tier{}}
	for _, p := range s.deps.CredentialPlatforms {
		policy.Only[p.Name] = TierOrg
	}
	_, tiers, err := s.svc.forgeFor(ctx, orgID, userID, policy)
	if err != nil {
		s.deps.Warn("credential targets: the organisation's tiers: " + redact.Error(err))
		return nil
	}
	org := map[string]bool{}
	for _, t := range tiers {
		org[t.Platform] = t.Tier == TierOrg
	}
	out := map[string]bool{}
	for _, p := range s.deps.CredentialPlatforms {
		key, ok := CredentialPlatformOf(p)
		if !ok {
			continue
		}
		if seen, was := out[key]; was {
			out[key] = seen && org[p.Name]
		} else {
			out[key] = org[p.Name]
		}
	}
	return out
}
