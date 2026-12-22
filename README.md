# selectel-cli

[![Verify](https://github.com/selectel/selectel-cli/actions/workflows/verify.yml/badge.svg)](https://github.com/selectel/selectel-cli/actions/workflows/verify.yml)
[![Secure](https://github.com/selectel/selectel-cli/actions/workflows/secure.yml/badge.svg)](https://github.com/selectel/selectel-cli/actions/workflows/secure.yml)
[![Release](https://github.com/selectel/selectel-cli/actions/workflows/release.yml/badge.svg)](https://github.com/selectel/selectel-cli/actions/workflows/release.yml)
[![Go](https://img.shields.io/badge/go-1.26.12-00ADD8?logo=go&logoColor=white)](go.mod)
[![Status](https://img.shields.io/badge/status-MVP-orange)](#)


![alt text](image-1.png)

A command-line interface for cloud provider products.
```
selectel <product> <resource> <action> [flags]
```

Supported products: **Managed Kubernetes** (`selectel mks`), **Container Registry** (`selectel craas`),
**Secrets Manager** (`selectel secrets`).

## Quick start

macOS:

```bash
brew install --cask selectel/tap/selectel-cli
```

Other platforms: download an archive from the
[Releases](https://github.com/selectel/selectel-cli/releases) page and put the
`selectel` binary on your `PATH`. See the [installation guide](docs/installation.md).

Then:

```bash
selectel configure                 # credentials and defaults
selectel auth check                # verify access
selectel mks cluster list
```

## Documentation

* [Installation](docs/installation.md): Homebrew, binaries, checksums, shell completion
* [Configuration](docs/configuration.md): authentication, profiles, environment variables
* [Managed Kubernetes](docs/mks.md): clusters, node groups, nodes
* [Container Registry](docs/craas.md): registries, images, docker tokens
* [Secrets Manager](docs/secrets.md): secrets, versions, reading values in scripts
* [Contributing](CONTRIBUTING.md): building, architecture, adding a product
* [Releasing](docs/releasing.md): CI, release process, branded builds
