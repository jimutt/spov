# Releasing spov

Pushing a version tag triggers `.github/workflows/release.yml`, which builds a **draft** GitHub release for a maintainer to review and publish:

```sh
git tag v0.1.0 && git push origin v0.1.0
```

## Before tagging

1. **Refresh the embedded model catalog snapshot.** Hosted servers fetch live updates from `models.dev` hourly, but fall back to the embedded snapshot at startup or if `models.dev` is unreachable:

   ```sh
   scripts/model-snapshot.sh
   ```

   Review the diff in `internal/modelcat/snapshot.json` and merge it before tagging (`TestTheSnapshotHoldsEveryRung` catches any prep-pass model family missing from the snapshot).
2. **Write human release notes.** Replace GoReleaser's auto-generated commit changelog in the draft release before publishing.

## What the release workflow does

1. Builds a release binary and runs `scripts/release-check.sh` — failing if the binary is missing the embedded web app or credential proxy (`spov version --embedded`), or reports the wrong version.
2. Runs GoReleaser to publish `spov_<version>_<os>_<arch>.tar.gz` (Linux & macOS, `amd64` & `arm64`), `checksums.txt`, and its keyless Sigstore signature bundle `checksums.txt.sigstore.json`.
3. Generates build provenance attestations for every archive (`gh attestation verify`).
4. Publishes the signed multi-arch server container image to `ghcr.io/jimutt/spov`.
5. Updates the Homebrew cask in `jimutt/homebrew-tap` if `HOMEBREW_TAP_TOKEN` is configured (skipped for prerelease tags like `v0.2.0-rc.1`).

**One-time tap setup:** Create public repo `jimutt/homebrew-tap` and store a fine-grained PAT with `Contents` read/write access to that repo as repository secret `HOMEBREW_TAP_TOKEN`.

## Checking a release

Requires `cosign` v3 (or v2.4.2+, since the bundle uses the v3 format):

```sh
gh attestation verify spov_0.1.0_linux_amd64.tar.gz --repo jimutt/spov
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/jimutt/spov/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --ignore-missing -c checksums.txt
```

## Rehearsing locally

```sh
goreleaser release --snapshot --skip=publish,sign --clean
bash scripts/release-check.sh dist/spov_linux_amd64_v1/spov v<snapshot-version>
```
