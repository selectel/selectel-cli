# Contributing

## Building

Requires Go 1.26.12 or newer (see `go.mod`). With the default
`GOTOOLCHAIN=auto`, an older Go downloads the required version automatically.

```bash
make build                 # ./bin/selectel
make test                  # unit and end-to-end tests with -race
make golangci-lint         # runs golangci-lint in Docker
make go-fix                # applies go fix
make release-snapshot      # builds every release artifact into ./dist
```

Before opening a pull request, make sure `make test` and `make golangci-lint`
pass and `go mod tidy` leaves no changes. CI runs the same checks.

## Project layout

```
cmd/selectel/            main: signals, exit code
internal/build/          values injected at link time (version, branding defaults)
internal/cli/            root command, configure, auth, version
internal/config/         profiles, credentials, precedence resolution
internal/products/all/   blank imports of all products
internal/products/mks/   the Managed Kubernetes product
internal/products/craas/ the Container Registry product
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
* `f.Confirm`, `f.Progressf`, `f.IO`: user interaction.

Nothing is resolved until a command runs, so `--help` and shell completion
work without credentials.

## Adding a product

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

The product gets the global flags (`--profile`, `--region`, `--project-id`,
`-o`), authentication, output formats and a place in the "Products" section
of `--help`.

## User-Agent

Every API request, including the token request, identifies the client and the
SDK that sent it:

```
selectel-cli/0.1.0 (darwin; arm64; go1.26.12) mks-go/v2/2.1.1
selectel-cli/0.1.0 (darwin; arm64; go1.26.12) go-selvpcclient/v5.0.0 gophercloud/v1.14.1
```

The first token is `<client name>/<version>` plus the platform; each SDK
appends its own name and version. `selectel version` prints both. A new
product should prepend `f.UserAgent` to its SDK client's User-Agent. If the SDK
does not allow that, give it an `http.Client` that uses `http.DefaultTransport`:
the CLI prefixes every request sent through it (see `craas`). Add the SDK module
to `sdkModules` in `internal/build` so that `selectel version` reports it.
