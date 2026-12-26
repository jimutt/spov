package cli

import (
	"context"
	"fmt"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
)

// repoListing is the repositories a launch from here can reach, with
// what each platform could not list (Warnings) and what was left out as
// unreachable (hidden).
//
// @decision(DL-289) @decision(DL-042)
type repoListing struct {
	Repos     []server.RepoView     `json:"repos"`
	Warnings  []string              `json:"warnings,omitempty"`
	Platforms []server.PlatformTier `json:"platforms,omitempty"`
	// @decision(DL-296)
	Incomplete bool `json:"incomplete,omitempty"`

	hidden []string
}

// reachableRepos lists the server's repositories as a launch under cfg
// would reach them. With stale the server may answer at once with an older
// listing.
//
// @decision(DL-289) @decision(DL-042) @decision(DL-296)
func reachableRepos(ctx context.Context, c *client.Client, cfg config.Config, stale bool) (repoListing, error) {
	var shared []string
	for _, p := range cfg.Platforms {
		if p.Prefer == config.PreferShared {
			shared = append(shared, p.Name)
		}
	}
	list, err := c.ListReposFor(ctx, client.ReposQuery{PreferShared: shared, Stale: stale})
	if err != nil {
		return repoListing{}, err
	}
	kept, hidden := reachableFromHere(list.Repos, list.Platforms)
	// A local server lists one platform after another.
	slices.SortStableFunc(kept, func(a, b server.RepoView) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return repoListing{Repos: orEmpty(kept), Warnings: list.Warnings, Platforms: list.Platforms, Incomplete: list.Incomplete, hidden: hidden}, nil
}

// choice is a listed repository as the picker holds it.
func choice(r server.RepoView) RepoChoice {
	return RepoChoice{Platform: r.Platform, Repo: git.Repo{
		Owner: r.Owner, Name: r.Name, Private: r.Private, Archived: r.Archived, UpdatedAt: r.UpdatedAt,
	}, MaybeReadOnly: r.MaybeReadOnly}
}

// newReposCmd builds `spov repos`. The desktop plugin reads its --json.
//
// @decision(DL-289)
func newReposCmd(env *Env) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "repos",
		Short: "List the repositories you can launch on",
		Long: "Lists the repositories a launch from here can reach, the most recently updated first." +
			" Pass one or more to `spov fly --repo`.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := env.config()
			if err != nil {
				return err
			}
			c, err := env.client(cmd.Context())
			if err != nil {
				return err
			}
			list, err := reachableRepos(cmd.Context(), c, res.Config, false)
			if err != nil {
				return fmt.Errorf("listing repositories: %w", err)
			}
			list.Warnings = append(list.Warnings, list.hidden...)
			if asJSON {
				return writeJSON(env.Out, list)
			}
			for _, w := range list.Warnings {
				_, _ = fmt.Fprintf(env.Err, "spov: warning: %s\n", printableLine(w))
			}
			if len(list.Repos) == 0 {
				_, err := fmt.Fprintln(env.Out, "No repositories.")
				return err
			}
			w := tabwriter.NewWriter(env.Out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(w, "REPOSITORY\tPLATFORM\tDETAILS")
			for _, r := range list.Repos {
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", printableLine(r.Owner+"/"+r.Name), r.Platform, repoDetail(choice(r), time.Now()))
			}
			return w.Flush()
		},
	}
	jsonFlag(cmd, &asJSON)
	return cmd
}
