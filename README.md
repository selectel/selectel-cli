# selectel-cli (MVP)

A unified command-line interface for cloud products, modeled after the AWS CLI:

```
selectel <product> <resource> <action> [flags]
```

The first product is **Managed Kubernetes** (`selectel mks`), built on the
Managed Kubernetes Go SDK v2 (`mks-go/v2`).

## Installation

Download an archive for your platform from the Releases page, verify it
against the `SHA256SUMS` file and put the
`selectel` binary on your `PATH`.

## Building from source

Requires Go 1.26 or newer (see `go.mod`).

```bash
make build                 # ./bin/selectel
make test
make golangci-lint         # runs golangci-lint in Docker
make release-snapshot      # builds every release artifact into ./dist
```

### Branding defaults (link time)

The source code contains no provider-specific endpoints. A build bakes its
defaults in with `-ldflags -X`; the Makefile and GoReleaser read them from
the environment:

| Variable              | Meaning                                              |
|-----------------------|------------------------------------------------------|
| `DEFAULT_AUTH_URL`    | Identity (Keystone v3) endpoint used when none is configured |
| `DEFAULT_AUTH_REGION` | Pool of that identity endpoint                       |
| `CLIENT_NAME`         | Client name in the User-Agent header (default `selectel-cli`) |

```bash
make build DEFAULT_AUTH_URL=https://identity.example.com/v3/ DEFAULT_AUTH_REGION=region-1 CLIENT_NAME=my-cli
```

When a value is not baked in, users must configure it (`selectel configure`
or `OS_AUTH_URL` / `OS_REGION_NAME`). The injected variables live in
`internal/build`.

### User-Agent

Every API request, including the initial token request, identifies the client
and the SDK that sent it:

```
selectel-cli/0.1.0 (darwin; arm64; go1.26.0) mks-go/v2/2.1.1
selectel-cli/0.1.0 (darwin; arm64; go1.26.0) go-selvpcclient/v5.0.0 gophercloud/v1.14.1
```

The first token is `CLIENT_NAME/<version>` plus the platform; each SDK appends
its own name and version. `selectel version` prints the SDK versions and the
User-Agent of the build.

## Authentication

The CLI authenticates as a service user of the cloud provider. It obtains a
project-scoped token from the identity service (Keystone) and discovers each
product's API endpoint from the token's catalog by service type and region
(pool). For managed Kubernetes the service type is `managed-kubernetes-v2`.

### Profiles (like `aws configure`)

```bash
selectel configure                       # interactive, profile "default"
selectel --profile prod configure
selectel configure set region uz-1
selectel configure list                  # effective values and their sources
selectel configure list-profiles
```

| File                      | Contents                                                   |
|---------------------------|------------------------------------------------------------|
| `~/.selectel/config`      | project_id, region, auth_url, auth_region, output          |
| `~/.selectel/credentials` | domain_name, username, password, user_domain_name (0600)   |

### Precedence

flag → environment variable → profile → build default.

The environment variables are the ones used by the provider's other tooling
and by OpenStack rc files, so an existing rc file works unchanged:

| Setting            | Flag           | Environment variable  | Default              |
|--------------------|----------------|-----------------------|----------------------|
| profile            | `--profile`    | `SELECTEL_PROFILE`    | `default`            |
| project            | `--project-id` | `INFRA_PROJECT_ID`    | —                    |
| region (pool)      | `--region`     | `INFRA_REGION`        | —                    |
| output format      | `-o/--output`  | `SELECTEL_OUTPUT`     | `table`              |
| account ID         |                | `OS_DOMAIN_NAME`      | —                    |
| user name          |                | `OS_USERNAME`         | —                    |
| password           |                | `OS_PASSWORD`         | —                    |
| user domain        |                | `OS_USER_DOMAIN_NAME` | = account ID         |
| identity URL       |                | `OS_AUTH_URL`         | build default        |
| identity pool      |                | `OS_REGION_NAME`      | build default        |

`SELECTEL_CONFIG_FILE` and `SELECTEL_CREDENTIALS_FILE` override the file locations.

```bash
selectel auth check        # verify access and list regions of managed Kubernetes
selectel auth token        # print an X-Auth-Token for direct API calls
```

## Managed Kubernetes

```bash
# Clusters
selectel mks cluster list                         # no --region: all regions
selectel mks kube-version list --region uz-1
selectel mks cluster create --region uz-1 --name dev --wait
selectel mks cluster get      --region uz-1 $CLUSTER
selectel mks cluster kubeconfig --region uz-1 $CLUSTER -f ~/.kube/dev.yaml
selectel mks cluster upgrade  --region uz-1 $CLUSTER [--minor] --wait
selectel mks cluster rotate-certs --region uz-1 $CLUSTER
selectel mks cluster wait     --region uz-1 $CLUSTER
selectel mks cluster delete   --region uz-1 $CLUSTER --yes --wait

# Node groups
selectel mks nodegroup create -c $CLUSTER --region uz-1 --segment uz-1a --count 3 \
  --cpus 2 --ram-mb 4096 --volume-gb 30 --volume-type fast.uz-1a \
  --label role=worker --taint dedicated=gpu:NoSchedule --wait
selectel mks nodegroup list   -c $CLUSTER --region uz-1
selectel mks nodegroup resize -c $CLUSTER --region uz-1 $NG --count 5 --wait
selectel mks nodegroup delete -c $CLUSTER --region uz-1 $NG --yes

# Nodes and tasks
selectel mks node list      -c $CLUSTER -n $NG --region uz-1
selectel mks node reinstall -c $CLUSTER -n $NG --region uz-1 $NODE --yes --wait
selectel mks task list      -c $CLUSTER --region uz-1
```

* `-o json|yaml` prints the full API object with its original field names, handy for `jq`.
* Progress messages go to stderr, results go to stdout.
* Destructive commands ask for confirmation; in a non-interactive session they fail without `--yes`.
* `--wait` tracks the tasks created by the operation until they finish.

## Architecture

```
cmd/selectel/            main: signals, exit code
internal/build/          values injected at link time (version, branding defaults)
internal/cli/            root command, configure, auth, version
internal/config/         profiles, credentials, precedence resolution
internal/products/all/   blank imports of all products
internal/products/mks/   the managed Kubernetes product
pkg/product/             product registry: the extension point
pkg/cmdutil/             Factory: the contract between the core and products
pkg/auth/                Session: identity token and catalog endpoint lookup
pkg/output/              table / json / yaml
pkg/waiter/              shared polling of asynchronous operations
```

The core knows nothing about individual products. A product receives a
`*cmdutil.Factory` and lazily pulls what it needs:

* `f.Session()` — the authenticated session: `ServiceEndpoint(ctx, serviceType, region)`
  returns the URL and a token, `ServiceRegions` lists the regions where a service is available;
* `f.Printer()` — output in the format selected with `--output`;
* `f.Confirm`, `f.Progressf`, `f.IO` — user interaction.

Nothing is resolved until a command runs, so `--help` and shell completion
work without credentials.

### Adding a product

1. Create a package `internal/products/<name>`:

   ```go
   package dbaas

   func init() {
       product.Register(product.Product{
           Name:  "dbaas",
           Short: "Managed databases",
           New:   newCommand, // func(*cmdutil.Factory) *cobra.Command
       })
   }

   func newClient(ctx context.Context, f *cmdutil.Factory) (*dbaas.API, error) {
       s, err := f.Session()
       if err != nil {
           return nil, err
       }
       ep, err := s.ServiceEndpoint(ctx, "dbaas", s.Region())
       if err != nil {
           return nil, err
       }
       return dbaas.NewClient(ep.Token, ep.URL)
   }
   ```

2. Add `_ "github.com/selectel/selectel-cli/internal/products/dbaas"` to
   `internal/products/all/all.go`.

The product immediately gets the global flags (`--profile`, `--region`,
`--project-id`, `-o`), authentication, output formats and a place in the
"Products" section of `--help`.

## CI and releases

| Workflow      | Trigger                | Jobs                                                                 |
|---------------|------------------------|----------------------------------------------------------------------|
| `verify.yml`  | push to main, PRs      | tests, golangci-lint, `go mod tidy` check, `go fix` check, GoReleaser snapshot build |
| `secure.yml`  | push to main, PRs      | semgrep, trivy, govulncheck                                          |
| `release.yml` | tag `v*`               | tests, then GoReleaser: builds, archives, checksums, drafts a GitHub release |

To cut a release:

```bash
git tag v0.1.0
git push origin v0.1.0
```

then review and publish the draft on the Releases page.

Required repository settings:

| Kind     | Name                  | Purpose                                     |
|----------|-----------------------|---------------------------------------------|
| variable | `DEFAULT_AUTH_URL`    | branding default baked into release builds  |
| variable | `DEFAULT_AUTH_REGION` | branding default baked into release builds  |
| variable | `CLIENT_NAME`         | client name in the User-Agent header (optional) |

Release targets: linux, darwin, windows and freebsd on amd64, arm64, 386 and
armv7 (where supported). Archives are `tar.gz` (`zip` on Windows).

Action versions are pinned to commit SHAs; update them with `make pin-sha-tags`.

## MVP limitations and next steps

* Tokens are not cached between invocations: every command authenticates again.
  Next step: a cache in `~/.selectel/cache` (0600) that honors `expires_at`.
* No `--query` (JMESPath, as in the AWS CLI) yet; use `-o json | jq`.
* `cluster kubeconfig` writes a separate file and does not merge it into
  `~/.kube/config` (an `update-kubeconfig` command is a candidate for the next iteration).
* Not covered in MKS yet: `cluster update/patch`, `nodegroup update`, dedicated
  node groups, registries, control plane logs, kube-options.
* Service user (login + password) authentication only; no browser or SSO flow.
