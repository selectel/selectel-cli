// Package build holds values injected at link time with -ldflags -X.
//
// Nothing provider-specific is hardcoded in the source: a branded build
// sets its defaults when it is linked, for example:
//
//	go build -ldflags "\
//	  -X github.com/selectel/selectel-cli/internal/build.Version=1.2.3 \
//	  -X github.com/selectel/selectel-cli/internal/build.DefaultAuthURL=https://identity.example.com/v3/ \
//	  -X github.com/selectel/selectel-cli/internal/build.DefaultAuthRegion=region-1 \
//	  -X github.com/selectel/selectel-cli/internal/build.CRaaSAPIURL=https://cr.example.com/api \
//	  -X github.com/selectel/selectel-cli/internal/build.ClientName=my-cli" ./cmd/selectel
//
// The Makefile and the GoReleaser configuration pass them from the
// DEFAULT_AUTH_URL, DEFAULT_AUTH_REGION, CRAAS_API_URL and CLIENT_NAME
// environment variables.
package build

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

// Version information, set by the release pipeline.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// Branding defaults. When empty, the user must configure the values
// (profile, OS_AUTH_URL and OS_REGION_NAME).
var (
	// DefaultAuthURL is the identity (Keystone v3) endpoint used when none is configured.
	DefaultAuthURL = ""

	// DefaultAuthRegion is the pool of the identity endpoint used when none is configured.
	DefaultAuthRegion = ""
)

// CRaaSAPIURL is the root of the container registry API without the version,
// e.g. https://cr.example.com/api; /v1 and /v2 are appended to it. When empty,
// the endpoints are looked up in the service catalog of the project token.
var CRaaSAPIURL = ""

// ClientName is the product token that identifies the CLI in the
// User-Agent header of every API request. Empty means "selectel-cli".
var ClientName = ""

// sdkModules are the SDK modules reported in the User-Agent header and by
// `version`.
var sdkModules = []string{
	"github.com/selectel/mks-go/v2",
	"github.com/selectel/craas-go",
	"github.com/selectel/secretsmanager-go",
	"github.com/selectel/go-selvpcclient/v5",
}

// Name returns the effective client name.
func Name() string {
	if ClientName == "" {
		return "selectel-cli"
	}

	return ClientName
}

// UserAgent returns the client product token followed by the platform, e.g.
//
//	selectel-cli/0.1.0 (darwin; arm64; go1.26.0)
//
// Each SDK appends its own product token with its version.
func UserAgent(version string) string {
	return fmt.Sprintf("%s/%s (%s; %s; %s)", Name(), version, runtime.GOOS, runtime.GOARCH, runtime.Version())
}

// Module is a dependency and its version.
type Module struct {
	Path    string
	Version string
}

// SDKs returns the versions of the SDK modules linked into the binary.
func SDKs() []Module {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil
	}
	var out []Module
	for _, path := range sdkModules {
		for _, dep := range info.Deps {
			if dep.Path != path {
				continue
			}
			if dep.Replace != nil {
				dep = dep.Replace
			}
			out = append(out, Module{Path: path, Version: dep.Version})
		}
	}

	return out
}
