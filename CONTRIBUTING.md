# Contributing

## Principles

These rules are architectural constraints, not style preferences. A pull request
that violates them will not be accepted.

**No raw API clients.** This repository is not a place to implement API clients
from scratch. Every product must be added through its official SDK
(`github.com/selectel/<product>-go`). If an SDK does not exist, create it first
in a separate repository, then integrate it here.

**User-Agent is mandatory.** Every SDK client must propagate the CLI's
User-Agent so that API requests can be attributed to `selectel-cli` and its
version. See the [User-Agent](#user-agent) section for the exact mechanism.

**No hardcoded product URLs.** Product-specific endpoints must never be
hardcoded in source. They are injected at link time via `-ldflags -X` into
`internal/build` (see `DEFAULT_AUTH_URL`, `CRAAS_API_URL`, etc.) or resolved
at runtime from the service catalog. The same applies to CI/CD: use repository
variables, not literal values in workflow files.

## When to open an issue vs a pull request

**Open an issue** when:

- You found a bug or unexpected behavior.
- You want to propose a new feature or enhancement.
- You have a question about how to use the CLI.
- You want to improve documentation.

**Open a pull request** when:

- You have a working fix for an existing issue (link it with `Fixes #123`).
- You are implementing a feature that was discussed and approved in an issue.
- You are improving documentation, tests, or CI.

Do not open a pull request for a large change without a prior issue. Start with
an issue to agree on the approach, then submit the PR.

## Building

Requires Go 1.26.12 or newer (see `go.mod`). With the default
`GOTOOLCHAIN=auto`, an older Go downloads the required version automatically.

```bash
make build                 # ./bin/selectel
make test                  # unit and end-to-end tests with -race
make test-live             # tests against the real API, with your credentials
make golangci-lint         # runs golangci-lint in Docker
make go-fix                # applies go fix
make release-snapshot      # builds every release artifact into ./dist
```

Before opening a pull request, make sure `make test` and `make golangci-lint`
pass and `go mod tidy` leaves no changes. CI runs the same checks.

A new command needs a live test (`TestLive...`, see
`internal/cli/secrets_live_test.go`): a fake API does not show how the real one
behaves.

## Project layout

```
cmd/selectel/            main: signals, exit code
internal/build/          values injected at link time (version, branding defaults)
internal/cli/            root command, configure, auth, version
internal/config/         profiles, credentials, precedence resolution
internal/products/all/   blank imports of all products
internal/products/mks/   the Managed Kubernetes product
internal/products/craas/ the Container Registry product
internal/products/secrets/ the Secrets Manager product
pkg/product/             product registry: the extension point
pkg/cmdutil/             Factory: the contract between the core and products
pkg/auth/                Session: identity token and catalog endpoint lookup
pkg/output/              table / json / yaml
pkg/waiter/              shared polling of asynchronous operations
```

The core knows nothing about individual products. A product receives a
`*cmdutil.Factory` and lazily pulls what it needs:

* `f.Session()`: the authenticated session. `ServiceEndpoint(ctx, serviceType, region)`
  returns the URL and a token; `ServiceRegions` lists the regions where a service is available;
  `GlobalServiceEndpoint(ctx, serviceType)` does the same for a service that is not
  regional (see `craas`).
* `f.Printer()`: output in the format selected with `--output`.
* `f.WriteRaw(file, data)`: a document or a value as is, to stdout or a file.
* `f.Confirm`, `f.Progressf`, `f.IO`: user interaction.

Nothing is resolved until a command runs, so `--help` and shell completion
work without credentials.

## Adding a product

1. **Use the official SDK.** Add the SDK module to `go.mod`. Do not write raw
   HTTP calls or generate clients inline.

2. Create a package `internal/products/<name>`:

   ```go
   package dbaas

   func init() {
       product.Register(product.Product{
           Name:  "dbaas",
           Short: "Managed databases",
           New:   newCommand, // func(*cmdutil.Factory) *cobra.Command
       })
   }

   // ServiceType is the identity catalog type of the API.
   const ServiceType = "dbaas"

   func newClient(ctx context.Context, f *cmdutil.Factory) (*dbaas.API, error) {
       s, err := f.Session()
       if err != nil {
           return nil, err
       }
       ep, err := s.ServiceEndpoint(ctx, ServiceType, s.Region())
       if err != nil {
           return nil, err
       }
       // Wire f.UserAgent into the client — see the User-Agent section.
       return dbaas.NewClient(ep.Token, ep.URL)
   }
   ```

3. Add `_ "github.com/selectel/selectel-cli/internal/products/dbaas"` to
   `internal/products/all/all.go`.

4. If the product has a non-catalog endpoint or a build-time default, add a
   variable to `internal/build` and wire it in `Makefile` and `.goreleaser.yml`
   (see `CRaaSAPIURL` as an example).

The product gets the global flags (`--profile`, `--region`, `--project-id`,
`-o`), authentication, output formats and a place in the "Products" section
of `--help`. Declare the identity catalog type as a package constant (like
`ServiceType` above), not a literal at call sites.

## Command conventions

Users should be able to guess a command of one product from another.

1. Commands are `selectel <product> <resource> <action>`. The usual actions
   are `list`, `get`, `create`, `update` and `delete`; add another verb only
   when none of them fits.
2. The argument is the object, its parent and options are flags:
   `mks nodegroup get <nodegroup-id> -c <cluster-id>`. `create` takes `--name`.
3. Results go to stdout through `f.Printer()`, messages to stderr through
   `f.Progressf`. JSON and YAML keep the field names of the API.
4. Actions that cannot be undone ask for confirmation and accept `--yes`.
5. Asynchronous actions have `--wait`.
6. Errors show the message of the API.

## User-Agent

Every API request, including the token request, identifies the client and the
SDK that sent it:

```
selectel-cli/0.1.0 (darwin; arm64; go1.26.12) mks-go/v2/2.1.1
selectel-cli/0.1.0 (darwin; arm64; go1.26.12) go-selvpcclient/v5.0.0 gophercloud/v1.14.1
```

The first token is `<client name>/<version>` plus the platform; each SDK
appends its own name and version. `selectel version` prints both.

**How to wire it in a new product:**

- If the SDK exposes a `UserAgent` field (like `mks-go`): prepend `f.UserAgent`
  to it when constructing the client.
- If the SDK does not: pass it an `http.Client` backed by `http.DefaultTransport`.
  The CLI installs a transport wrapper that prefixes every request with
  `f.UserAgent` (see `craas` and `pkg/auth/useragent.go`).

Add the SDK module to `sdkModules` in `internal/build` so that
`selectel version` reports it.
