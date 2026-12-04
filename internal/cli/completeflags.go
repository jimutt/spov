package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/store"
)

// completeFlag is completeWithin for a flag's value, which completes
// whatever the command's arguments are.
//
// @decision(DL-256) @decision(DL-023)
func completeFlag(env *Env, list func(ctx context.Context, toComplete string) []cobra.Completion) cobra.CompletionFunc {
	inner := completeWithin(env, list)
	return func(cmd *cobra.Command, _ []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return inner(cmd, nil, toComplete)
	}
}

// completeModels offers provider/model references, as the server lists
// them, newest first.
//
// @decision(DL-256)
func completeModels(env *Env) cobra.CompletionFunc {
	return completeFlag(env, func(ctx context.Context, prefix string) []cobra.Completion {
		c, ok := env.existingClient(ctx)
		if !ok {
			return nil
		}
		providers, err := c.ListModels(ctx)
		if err != nil {
			return nil
		}
		var out []cobra.Completion
		for _, p := range providers {
			for _, m := range p.Models {
				if strings.HasPrefix(m, prefix) {
					out = append(out, m)
				}
			}
		}
		return out
	})
}

// completeRepos offers the repositories a launch from here reaches, as
// owner/name, prefixed with the platform when several are configured.
//
// @decision(DL-256) @decision(DL-042)
func completeRepos(env *Env) cobra.CompletionFunc {
	return completeFlag(env, func(ctx context.Context, prefix string) []cobra.Completion {
		res, err := env.config()
		if err != nil {
			return nil
		}
		c, ok := env.existingClient(ctx)
		if !ok {
			return nil
		}
		var shared []string
		for _, p := range res.Config.Platforms {
			if p.Prefer == config.PreferShared {
				shared = append(shared, p.Name)
			}
		}
		repos, _, platforms, err := c.ListReposFor(ctx, shared)
		if err != nil {
			return nil
		}
		repos, _ = reachableFromHere(repos, platforms)
		// Prefixed whenever the listing spans platforms: a hosted
		// server's often do while the CLI's file names none.
		seen := map[string]bool{}
		for _, r := range repos {
			seen[r.Platform] = true
		}
		var out []cobra.Completion
		for _, r := range repos {
			ref := r.Owner + "/" + r.Name
			if len(seen) > 1 || len(res.Config.Platforms) > 1 {
				ref = r.Platform + ":" + ref
			}
			if strings.HasPrefix(ref, prefix) {
				out = append(out, ref)
			}
		}
		return out
	})
}

// completeRoutedNames offers the caller's routed credentials for a
// comma-separated list: after a comma, the next name.
//
// @decision(DL-256) @decision(DL-075)
func completeRoutedNames(env *Env) cobra.CompletionFunc {
	list := completeFlag(env, func(ctx context.Context, prefix string) []cobra.Completion {
		c, ok := env.existingClient(ctx)
		if !ok {
			return nil
		}
		views, err := c.ListRoutedCredentials(ctx)
		if err != nil {
			return nil
		}
		names := make([]string, 0, len(views))
		for _, v := range views {
			names = append(names, v.Route.Name)
		}
		return nextInList(prefix, names)
	})
	// No space after a name, so a comma and the next can follow.
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		out, dir := list(cmd, args, toComplete)
		return out, dir | cobra.ShellCompDirectiveNoSpace
	}
}

// nextInList completes the last name of a comma-separated list typed so
// far, leaving out the names already in it.
//
// @decision(DL-256)
func nextInList(typed string, names []string) []cobra.Completion {
	done, last := "", typed
	if i := strings.LastIndex(typed, ","); i >= 0 {
		done, last = typed[:i+1], typed[i+1:]
	}
	taken := map[string]bool{}
	for _, n := range strings.Split(done, ",") {
		taken[strings.TrimSpace(n)] = true
	}
	// What is typed stays the start of every completion, space included.
	trimmed := strings.TrimLeft(last, " ")
	done, last = done+last[:len(last)-len(trimmed)], trimmed
	var out []cobra.Completion
	for _, n := range names {
		if !taken[n] && strings.HasPrefix(n, last) {
			out = append(out, done+n)
		}
	}
	return out
}

// completeCredentialTargets offers what `credentials add` takes: the
// server's targets, a forge by its key and a provider by its variable.
//
// @decision(DL-256) @decision(DL-222)
func completeCredentialTargets(env *Env) cobra.CompletionFunc {
	return completeWithin(env, func(ctx context.Context, prefix string) []cobra.Completion {
		c, ok := env.existingClient(ctx)
		if !ok {
			return nil
		}
		targets, err := c.CredentialTargets(ctx)
		if err != nil {
			return nil
		}
		var out []cobra.Completion
		for _, t := range targets {
			name := displayCredential(t.Platform)
			if t.Variable != "" {
				name = t.Variable
			}
			if strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix)) {
				out = append(out, cobra.CompletionWithDesc(name, printableLine(t.Name)))
			}
		}
		return out
	})
}

// completeChoices offers a flag's fixed values, without the server.
//
// @decision(DL-256)
func completeChoices(choices ...string) cobra.CompletionFunc {
	return func(_ *cobra.Command, _ []string, prefix string) ([]cobra.Completion, cobra.ShellCompDirective) {
		var out []cobra.Completion
		for _, c := range choices {
			if strings.HasPrefix(c, prefix) {
				out = append(out, c)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// registerJobFlagCompletions completes the job flags addJobFlags adds.
//
// @decision(DL-256)
func registerJobFlagCompletions(env *Env, cmd *cobra.Command, kinds ...store.JobKind) {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	register(cmd, "kind", completeChoices(names...))
	register(cmd, "git-access", completeChoices(string(store.GitAccessRepos), string(store.GitAccessAll)))
	register(cmd, "pr-policy", completeChoices(string(store.PRPolicySpov), string(store.PRPolicyGoal)))
	register(cmd, "model", completeModels(env))
	register(cmd, "repo", completeRepos(env))
	register(cmd, "credentials", completeRoutedNames(env))
}

// register completes a flag when the command has it.
func register(cmd *cobra.Command, flag string, f cobra.CompletionFunc) {
	if cmd.Flags().Lookup(flag) != nil {
		_ = cmd.RegisterFlagCompletionFunc(flag, f)
	}
}
