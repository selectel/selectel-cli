# Releasing

## CI

| Workflow      | Trigger           | Jobs                                                                     |
|---------------|-------------------|--------------------------------------------------------------------------|
| `verify.yml`  | push to main, PRs | tests, golangci-lint, `go mod tidy` check, `go fix` check, snapshot build |
| `secure.yml`  | push to main, PRs | semgrep, trivy, govulncheck                                              |
| `release.yml` | tag `v*`          | tests, then GoReleaser: binaries, archives, checksums, draft release      |

Action versions are pinned to commit SHAs; update them with `make pin-sha-tags`.

## Cutting a release

```bash
git tag v0.1.0
git push origin v0.1.0
```

Then review and publish the draft on the Releases page.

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

## Branded builds

The source code contains no provider-specific endpoints. A build bakes its
defaults in with `-ldflags -X` (see `internal/build`); the Makefile and
GoReleaser read them from the environment:

| Variable              | Meaning                                                       |
|-----------------------|---------------------------------------------------------------|
| `DEFAULT_AUTH_URL`    | Identity (Keystone v3) endpoint used when none is configured  |
| `DEFAULT_AUTH_REGION` | Pool of that identity endpoint                                |
| `CLIENT_NAME`         | Client name in the User-Agent header (default `selectel-cli`) |

```bash
make build DEFAULT_AUTH_URL=https://identity.example.com/v3/ DEFAULT_AUTH_REGION=region-1 CLIENT_NAME=my-cli
```

For release builds, set the same names as repository **variables**
(Settings → Secrets and variables → Actions → Variables). All of them are
optional; no secrets are required. Without the defaults, users configure the
identity endpoint themselves.
