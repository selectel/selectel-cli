// Package product is the extension point of the CLI.
//
// Every cloud product (managed Kubernetes, DBaaS, S3, ...) is a separate
// package that registers itself from init():
//
//	func init() {
//		product.Register(product.Product{
//			Name:  "mks",
//			Short: "Managed Kubernetes",
//			New:   newCommand,
//		})
//	}
//
// and is linked in with a blank import in internal/products/all. The core
// adds each product as a top-level command, like services in the AWS CLI:
// `selectel <product> <resource> <action>`.
package product

import (
	"fmt"
	"sort"
	"sync"

	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/spf13/cobra"
)

// Product describes one top-level product command.
type Product struct {
	// Name is the command name, e.g. "mks".
	Name string
	// Aliases are alternative command names, e.g. "kubernetes".
	Aliases []string
	// Short is the one-line help text.
	Short string
	// New builds the product command tree.
	New func(f *cmdutil.Factory) *cobra.Command
}

var (
	mu       sync.Mutex
	registry = map[string]Product{}
)

// Register adds a product. It panics on duplicates, as that is a build bug.
func Register(p Product) {
	mu.Lock()
	defer mu.Unlock()

	if p.Name == "" || p.New == nil {
		panic("product: Name and New are required")
	}
	if _, dup := registry[p.Name]; dup {
		panic(fmt.Sprintf("product: %q registered twice", p.Name))
	}
	registry[p.Name] = p
}

// All returns the registered products sorted by name.
func All() []Product {
	mu.Lock()
	defer mu.Unlock()

	out := make([]Product, 0, len(registry))
	for _, p := range registry {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}
