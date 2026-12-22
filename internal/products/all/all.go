// Package all links every product into the binary.
//
// To add a product, create internal/products/<name> that calls
// product.Register from init(), and add a blank import here.
package all

import (
	// Registers the container registry product.
	_ "github.com/selectel/selectel-cli/internal/products/craas"
	// Registers the managed Kubernetes product.
	_ "github.com/selectel/selectel-cli/internal/products/mks"
	// Registers the Secrets Manager product.
	_ "github.com/selectel/selectel-cli/internal/products/secrets"
)
