// Command selectel is the command-line interface of the cloud provider.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/selectel/selectel-cli/internal/build"
	"github.com/selectel/selectel-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, build.Version)
	stop()
	os.Exit(code)
}
