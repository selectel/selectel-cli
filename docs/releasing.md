# Releasing

## CI

| Workflow      | Trigger           | Jobs                                                                     |
|---------------|-------------------|--------------------------------------------------------------------------|
| `verify.yml`  | push to main, PRs | tests, golangci-lint, `go mod tidy` check, `go fix` check, snapshot build |
| `secure.yml`  | push to main, PRs | semgrep, trivy, govulncheck                                              |
| `release.yml` | tag `v*`          | tests, then GoReleaser: binaries, archives, checksums, release, Homebrew cask |

Action versions are pinned to commit SHAs; update them with `make pin-sha-tags`.

## Cutting a release

```bash
git tag v0.1.0
git push origin v0.1.0
```

GoReleaser publishes the release immediately. Tags with a suffix
(`v0.2.0-rc1`) are marked as pre-releases and do not update the Homebrew tap.

Targets: linux, darwin, windows and freebsd on amd64, arm64, 386 and armv7
(where supported). Archives are `tar.gz` (`zip` on Windows), with a
`SHA256SUMS` file per release and its detached GPG signature `SHA256SUMS.sig`.

## Signing key

The release workflow signs the checksum file. It needs two repository
**secrets** (Settings → Secrets and variables → Actions → Secrets):

| Secret            | Value                                             |
|-------------------|---------------------------------------------------|
| `GPG_PRIVATE_KEY` | ASCII-armored private key (`gpg --armor --export-secret-keys <ID>`) |
| `GPG_PASSPHRASE`  | Passphrase of that key                            |

Publish the public key (`gpg --armor --export <ID>`) where users can get it,
for example as `KEYS` in the repository or on a key server.

Snapshot builds (`make release-snapshot`, the `verify.yml` workflow) skip signing.

## Homebrew tap

Each release updates the cask `Casks/selectel-cli.rb` in the
`selectel/homebrew-tap` repository (macOS only). The workflow needs a
repository **secret** `HOMEBREW_TAP_GITHUB_TOKEN`: a fine-grained personal
access token (or GitHub App token) with *Contents: read and write* on the tap
repository only. The built-in `GITHUB_TOKEN` cannot push to another repository.

`make release-snapshot` writes the cask to `dist/homebrew/` without publishing it.

## Branded builds

The source code contains no provider-specific endpoints. A build bakes its
defaults in with `-ldflags -X` (see `internal/build`); the Makefile and
GoReleaser read them from the environment:

| Variable              | Meaning                                                       |
|-----------------------|---------------------------------------------------------------|
| `DEFAULT_AUTH_URL`    | Identity (Keystone v3) endpoint used when none is configured  |
| `DEFAULT_AUTH_REGION` | Pool of that identity endpoint                                |
| `CRAAS_API_URL`       | Container registry API root without the version, e.g. `https://cr.example.com/api`; empty means "look it up in the service catalog" |
| `CLIENT_NAME`         | Client name in the User-Agent header (default `selectel-cli`) |

```bash
make build DEFAULT_AUTH_URL=https://identity.example.com/v3/ DEFAULT_AUTH_REGION=region-1 \
  CRAAS_API_URL=https://cr.example.com/api CLIENT_NAME=my-cli
```

For release builds, set the same names as repository **variables**
(Settings → Secrets and variables → Actions → Variables). All of them are
optional. Without the defaults, users configure the
identity endpoint themselves.
