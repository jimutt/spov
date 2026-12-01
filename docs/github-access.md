# GitHub access on a hosted spov

Four separate layers control what a sandbox can do with GitHub. They are easy to mix up, so here is each one clearly separated.

## 1. Signing in to spov

Browser login (GitHub OAuth) and `spov login` (device flow) only prove **who you are to spov**. They grant zero repository access on their own — they simply determine which user's credentials and quotas apply.

## 2. The organization's GitHub App

A single GitHub App can serve everyone on a hosted deployment. Install it on the GitHub account or organization whose repositories users should access, then configure it in one of two ways:

- **In the dashboard (as an admin):** Open **Settings → GitHub App** and enter the App ID, private key, and (optionally) installation account. spov validates the App first (locates the installation, checks permissions, mints a test token, and lists reachable repos), encrypts it with `SPOV_CREDENTIAL_KEY`, never displays the key again, and audits every change.
- **In server environment variables:** Set both `SPOV_GITHUB_APP_ID` and `SPOV_GITHUB_APP_PRIVATE_KEY` (or `SPOV_PLATFORM_TOKEN_<NAME>`).

**Environment variables take precedence.** When set, **Settings → GitHub App** displays the App's status as environment-managed and disables editing. To manage it in Settings instead, remove those variables, redeploy, and add it in the UI.

The status panel shows where the App is installed, how many repositories it reaches, and whether any recommended permissions (`Contents`, `Pull requests`, `Issues` read/write; `Metadata` read-only) are missing.

**Updating, removing, or rotating keys:**
- Replacing or removing the App takes effect at the next token renewal (running sessions keep their current installation token for up to 1 hour). If the new App can't reach a running session's repos, the renewal failure adds a quiet note to the session transcript once activity triggers a renewal.
- If `SPOV_CREDENTIAL_KEY` changes and the stored App can no longer be decrypted, launches tell users to contact an admin and **Settings → GitHub App** offers to replace or remove it.

## 3. Being on the allowlist

The allowlist (**Settings → People** or `/api/v1/allowlist`) controls who can sign in. **Every allowlisted user can access every repository the organization's GitHub App is installed on.** There are no per-repository ACLs — the allowlist and the App's installation scope together form the access boundary.

## 4. A sandbox's git access

Each launch uses one of two git access scopes:
- `repos` (default) — credentials work only for the session's selected repositories.
- `all` — credentials work for every repository the token can reach (`--git-access all`, job form, or Settings defaults).

Using `all` with the **organization's** credential requires the operator to enable `git.allow_all` (`SPOV_GIT_ALLOW_ALL=true`). When disabled, explicit `all` requests fail, while saved defaults/preferences fall back to `repos` with a notice. Personal tokens do not require `git.allow_all`.

**REST merge guardrail:** The credential proxy strips credentials from REST pull-request merge endpoints (`PUT /repos/<owner>/<name>/pulls/<n>/merge` and `/repositories/<id>/pulls/<n>/merge`, plus GitHub Enterprise `/api/v3` and `/api/uploads` equivalents, and non-origin-form request lines) for both App tokens and personal access tokens — returning `401 Requires authentication` to the agent. Because `POST /graphql` is allowed (including `mergePullRequest`) and unprotected branches can still be pushed to directly, **treat this as a guardrail and configure branch protection or rulesets on GitHub**.

## Personal vs. organization credentials

If you also store your own GitHub token (`spov credentials add github`), you have two credential tiers available:

- **Default order:** Launches use your **personal token first**, falling back to the organization's credential only when you have none.
- **Prefer shared (CLI):** Set `prefer: shared` on the platform in `~/.config/spov/config.yaml` to try the organization's credential first:

```yaml
platforms:
  - name: github
    kind: github
    prefer: shared   # personal (default) | shared
```

- **No silent fallback on errors:** If the preferred tier's credential exists but cannot be read, the launch fails rather than switching tiers.
- **Pre-launch visibility check:** Before creating a sandbox with a personal token, spov checks that the token can see each selected repo and refuses immediately on `404` (read reachability only, not write access). App tokens skip this check since minting already fails for unreachable repos.
- **Tier is locked for the session's lifetime:** Token renewals, recreated proxy sidecars, restarted job supervision, and Gate 2 PR checks all use the exact tier recorded at launch.
- **Repository pickers:** In the web dashboard, repos reachable only by the other tier appear disabled with an explanation. In the CLI picker, unreachable repos are hidden with a note showing how many would appear under `prefer: shared` (or `personal`). For fine-grained PATs (which can read all public repos), the **CLI** picker notes that public repos may be read-only; the browser picker omits that note. The session page always shows which tier each platform used.
