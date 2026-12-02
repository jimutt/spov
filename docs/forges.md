# Forges

spov clones from, pushes to, and opens pull/merge requests on four forge types: GitHub, Forgejo, Gitea, and GitLab. For GitHub App setup and personal vs. organization credential tiers, see [GitHub access](github-access.md).

## Supported forge kinds

| Kind | Where | `base_url` | Token type | Sandbox CLI |
|---|---|---|---|---|
| `github` | `github.com`, GitHub Enterprise | Optional (`https://github.com`) | Fine-grained PAT (classic PATs also work), `gh` login (local), or GitHub App | `gh` |
| `forgejo` | Codefloe, Codeberg, self-hosted Forgejo | Required | Access token | `tea` |
| `gitea` | `gitea.com`, self-hosted Gitea | Required | Access token | `tea` |
| `gitlab` | `gitlab.com`, self-managed GitLab | Optional (`https://gitlab.com`) | Personal access token | `glab` |

```yaml
platforms:
  - name: codefloe
    kind: forgejo
    base_url: https://codefloe.com
    account: alice             # git username for a Forgejo or Gitea token
  - name: gitlab
    kind: gitlab               # base_url defaults to https://gitlab.com
```

Forgejo and Gitea share the same implementation in spov while keeping their own kind names.

## Repository paths

Repositories are written `owner/name`. On GitLab, the owner may be a nested group path (`--repo gitlab:group/subgroup/project`); all other forges take a single owner segment. Every path segment may use letters, digits, `.`, `_`, and `-`, cannot start with `-`, and cannot be `.` or `..`.

## Storing a token

On a hosted server, credentials are keyed as `github` or `<kind>:<host>` (e.g. `forgejo:codefloe.com`, `gitea:gitea.com`, `gitlab:gitlab.com`). Store them via `spov credentials add <name>` or **Settings → Credentials**. Locally, use the platform `name` from your config file.

Before saving a token, spov verifies it against the forge:
- Checks token identity (and on GitLab, verifies scopes and expiry — refusing tokens without the `api` scope).
- Distinguishes invalid tokens (`401`), missing permissions (`403`), and unsupported servers (`404`), and refuses tokens that can see zero repositories.
- Displays token scopes and expiration dates in Settings and `spov credentials`. spov never renews or narrows stored tokens, so replace them before they expire.

Hosted deployments can also configure a shared organization token per platform via `SPOV_PLATFORM_TOKEN_<NAME>`. Launches prefer your personal token first and fall back to the organization's ([github-access.md](github-access.md)).

At launch, spov checks that any stored token (not GitHub App tokens) can see every selected repository and fails before creating a sandbox if the forge returns `404` (or `403` on Forgejo/Gitea). This checks read visibility, not push permission.

### Recommended token scopes

- **Forgejo:** Scoped to **Specific repositories**, with `write:repository` and `write:issue` (`tea` reads repository labels when opening PRs, which requires the issue scope).
- **Gitea:** `write:repository` and `write:issue` for the same reason.
- **GitLab:** Personal access token with `api` scope and a short expiry. Prefer a dedicated bot/service account that is only a member of the projects spov should access, since GitLab PATs inherit the account's full project visibility.
- **GitHub:** See [github-access.md](github-access.md).

A single session can hold only one credential per forge host (you cannot mix two accounts on the same forge in one session).

## What the credential proxy allows

When running with the credential proxy (all official releases and hosted servers), tokens live in the sidecar container and the sandbox CLIs hold placeholders. If the sidecar crashes, spov recreates it once using the original CA so the running agent keeps trusting it; a second crash terminates the sandbox.

### Stored tokens (GitHub PAT, Forgejo, Gitea, GitLab)

The proxy injects stored tokens only for allowed requests on the session's repositories:
- **Git:** `clone`, `fetch`, `push`, and LFS. **Protect your default branch on the forge** — git push reaches any unprotected branch.
- **REST API:** Reading repo contents, branches, commits, labels, milestones, statuses/checks (and pipelines/jobs on GitLab); pushing commits/files; creating, editing, and commenting on PRs/MRs and issues. Reviews are allowed on GitHub, Forgejo, and Gitea (so a token can approve a PR there); GitLab MR approvals are blocked.
- **GitHub PAT extras:** Read-only access to Actions (runs, jobs, logs, workflows, artifacts), releases, and search — cannot rerun, cancel, or dispatch workflows.
- **GitLab project IDs:** Requests by full project path or the numeric project ID looked up at launch.

**Blocked on stored tokens:** REST merge endpoints, deleting or modifying repository settings/members/collaborators/hooks/keys/secrets/variables/branch protection, and (on GitLab) deleting, moving, or cloning MRs and issues. Deleting files/comments via API and deleting branches via `git push --delete` remain allowed wherever writes are allowed.

With `git_access: all`, the same endpoint rules apply across every repository the token can reach instead of just the session's repos.

> **GraphQL and search caveat:** GraphQL endpoints don't encode repository names in the URL, so a GitHub or GitLab PAT can reach whatever repositories the token itself has access to over GraphQL — including merging. GitHub search likewise searches everything the token can read. Protect branches on the forge.

### GitHub App tokens

GitHub itself scopes installation tokens to the session's repositories, so the proxy forwards App tokens on all paths except REST PR merges, which are stripped just like stored tokens (GraphQL merges remain possible — see [github-access.md](github-access.md#4-a-sandboxs-git-access)).

### Network access

Under `install` and `agent` egress presets, a session automatically allows its configured forge hostnames (forges addressed by raw IP or single-label hostnames require `open`). The proxy only dials public IP addresses, so private-network forges are not reachable through it.

## Forge package registries

Your forge token also gets **read-only** access to its forge's package registry for the session's namespaces (never publishing):

- **GitLab:** Packages for the session's projects and parent groups (`/api/v4/projects/<project>/packages/` and `/api/v4/groups/<group>/-/packages/`). Instance-level `/api/v4/packages/` gets no token.
- **Forgejo / Gitea:** `/api/packages/<owner>/...` for owners of the session's repos.
- **GitHub:** GitHub Packages requires a classic PAT (App tokens and fine-grained PATs aren't accepted by GitHub Packages). A classic PAT reads `npm.pkg.github.com`, `maven.pkg.github.com`, and `nuget.pkg.github.com` for the session's owners; otherwise store a classic PAT with `read:packages` as a routed credential (`spov credentials add gh-npm --preset npm --url https://npm.pkg.github.com/ --scope @your-org`). Container images (`ghcr.io`) are not included.

With `git_access: all`, the namespace restriction is lifted while remaining read-only.

## Pull requests and merge requests

A `pr` job opens a pull request (or merge request on GitLab) using the forge CLI and records it. Gate 2 verifies an open or merged request from the job's branch (excluding forks on GitLab). Deliverables use the forge's terminology (e.g., *"Merge request !12"* on GitLab), while the job kind stays `pr`.

## Tested forges

spov is tested end to end against `github.com`, Forgejo, and `gitlab.com` (token checks, repo listing, clone/push, forge CLI change requests, Gate 2 verification, and proxy refusals in real sandboxes), with Forgejo and Gitea also exercised in CI:

| Forge | Verified coverage |
|---|---|
| `github.com` | Real sandboxes (2026-11-01): org App & fine-grained PAT, tier selection, clone/push, PR job + Gate 2, token renewal, sidecar recovery (proxy refusals tested separately) |
| Codefloe (Forgejo) | Integration tests for repo listing and clone with a stored token (no full sandbox round on Codefloe itself) |
| Forgejo `17.0.1` | Full sandbox round (2026-11-03): token check, clone/push, `tea` PR + Gate 2, proxy blocking merges and cross-repo access; `TestScenario4` in CI |
| Gitea `28.3.0` | `TestScenario4` in CI: token check, listing, unreachable-repo refusal, Gate 2 (no full sandbox round) |
| `gitlab.com` | Full sandbox round (2026-10-24 & 2026-11-03): subgroup project token check, clone/push, `glab 1.120.0` MR + Gate 2, proxy blocking merges and cross-project push |

Expected to work (untested): Codeberg, `gitea.com`, self-hosted Forgejo/Gitea, and self-managed GitLab (including subpath installs like `/gitlab`).
