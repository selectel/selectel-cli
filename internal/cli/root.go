// Package cli assembles the root command from the core commands and all
// registered products.
package cli

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/selectel/selectel-cli/internal/build"
	"github.com/selectel/selectel-cli/internal/config"
	"github.com/selectel/selectel-cli/pkg/auth"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/selectel/selectel-cli/pkg/product"
	"github.com/spf13/cobra"
)

const (
	groupCore     = "core"
	groupProducts = "products"
)

// globalOptions are the persistent flags shared by every command.
type globalOptions struct {
	overrides config.Overrides
}

// app holds lazily-initialized shared state of one invocation.
type app struct {
	opts    globalOptions
	version string

	resolveOnce sync.Once
	resolved    *config.Resolved
	resolveErr  error
}

func (a *app) store() (*config.Store, error) {
	return config.DefaultStore()
}

func (a *app) config() (*config.Resolved, error) {
	a.resolveOnce.Do(func() {
		store, err := a.store()
		if err != nil {
			a.resolveErr = err

			return
		}
		a.resolved, a.resolveErr = config.Resolve(store, a.opts.overrides)
	})

	return a.resolved, a.resolveErr
}

// NewRootCommand builds the whole command tree.
func NewRootCommand(version string, ios *cmdutil.IOStreams) *cobra.Command {
	a := &app{version: version}

	f := &cmdutil.Factory{
		IO:        ios,
		Version:   version,
		UserAgent: build.UserAgent(version),
	}

	var (
		sessionOnce sync.Once
		session     *auth.Session
		sessionErr  error
	)
	f.Session = func() (*auth.Session, error) {
		sessionOnce.Do(func() {
			cfg, err := a.config()
			if err != nil {
				sessionErr = err

				return
			}
			session, sessionErr = auth.NewSession(cfg, f.UserAgent)
		})

		return session, sessionErr
	}
	f.Printer = func() (*output.Printer, error) {
		cfg, err := a.config()
		if err != nil {
			return nil, err
		}
		format, err := output.ParseFormat(cfg.Output.Value)
		if err != nil {
			return nil, err
		}

		return &output.Printer{Out: f.IO.Out, Format: format}, nil
	}

	root := &cobra.Command{
		Use:   "selectel",
		Short: "Cloud provider command-line interface",
		Long: `selectel is a unified tool to manage cloud products.

Commands follow the pattern:

  selectel <product> <resource> <action> [flags]

Authentication uses a service user of the cloud provider. Configure it once
with 'selectel configure', or export the same variables the provider's other
tooling uses (OS_DOMAIN_NAME, OS_USERNAME, OS_PASSWORD, INFRA_PROJECT_ID, ...).`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetIn(f.IO.In)
	root.SetOut(f.IO.Out)
	root.SetErr(f.IO.ErrOut)

	pf := root.PersistentFlags()
	pf.StringVar(&a.opts.overrides.Profile, "profile", "", "Profile to use from ~/.selectel/config (env "+config.EnvProfile+")")
	pf.StringVar(&a.opts.overrides.ProjectID, "project-id", "", "Cloud project ID (env "+config.EnvProjectID+")")
	pf.StringVar(&a.opts.overrides.Region, "region", "", "Region (pool), e.g. uz-1 (env "+config.EnvRegion+")")
	pf.StringVarP(&a.opts.overrides.Output, "output", "o", "", "Output format: table, json, yaml (env "+config.EnvOutput+")")

	root.AddGroup(
		&cobra.Group{ID: groupProducts, Title: "Products:"},
		&cobra.Group{ID: groupCore, Title: "Configuration and tools:"},
	)

	for _, c := range []*cobra.Command{
		newConfigureCommand(a, f),
		newAuthCommand(f),
		newVersionCommand(f),
	} {
		c.GroupID = groupCore
		root.AddCommand(c)
	}
	root.SetHelpCommandGroupID(groupCore)
	root.SetCompletionCommandGroupID(groupCore)

	for _, p := range product.All() {
		c := p.New(f)
		c.Use = p.Name
		c.Aliases = append(c.Aliases, p.Aliases...)
		if c.Short == "" {
			c.Short = p.Short
		}
		c.GroupID = groupProducts
		root.AddCommand(c)
	}

	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute(ctx context.Context, version string) int {
	root := NewRootCommand(version, cmdutil.System())
	if err := root.ExecuteContext(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(root.ErrOrStderr(), "Interrupted")

			return 130
		}
		fmt.Fprintln(root.ErrOrStderr(), "Error:", err)

		return 1
	}

	return 0
}
