// Package secrets implements the `secrets` product: Secrets Manager.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/selectel/secretsmanager-go"
	"github.com/selectel/secretsmanager-go/secretsmanagererrors"
	sdk "github.com/selectel/secretsmanager-go/service/secrets"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/product"
	"github.com/spf13/cobra"
)

// ServiceType is the identity catalog type of the Secrets Manager API.
const ServiceType = "secrets-manager"

// httpTimeout bounds one API request; the SDK default client has the same.
const httpTimeout = 120 * time.Second

func init() {
	product.Register(product.Product{
		Name:    "secrets",
		Aliases: []string{"sm"},
		Short:   "Secrets Manager: secrets and their versions",
		New:     newCommand,
	})
}

func newCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Long: `Manage secrets and their versions in Secrets Manager.

Only 'selectel secrets secret access' prints the value of a secret; all other
commands work with metadata.`,
	}
	cmd.AddCommand(
		newSecretCommand(f),
		newVersionCommand(f),
	)

	return cmd
}

func newClient(ctx context.Context, f *cmdutil.Factory) (*sdk.Service, error) {
	s, err := f.Session()
	if err != nil {
		return nil, err
	}
	ep, err := s.GlobalServiceEndpoint(ctx, ServiceType)
	if err != nil {
		return nil, fmt.Errorf("secrets manager endpoint: %w", err)
	}
	c, err := secretsmanager.New(
		secretsmanager.WithAuthOpts(&secretsmanager.AuthOpts{KeystoneToken: ep.Token}),
		secretsmanager.WithCustomURLSecrets(ep.URL),
		// Goes through http.DefaultTransport, where the CLI adds its
		// User-Agent prefix; the SDK default client has a transport of its own.
		secretsmanager.WithCustomHTTPClient(&http.Client{Timeout: httpTimeout}),
	)
	if err != nil {
		return nil, err
	}

	return c.Secrets, nil
}

// apiErr turns an SDK error into a readable one: the API message followed by
// the error code. The SDK keeps only the text of a transport error, so an
// interrupted request is recognized by its context.
func apiErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var e secretsmanagererrors.Error
	if !errors.As(err, &e) {
		return err
	}
	if e.Desc == "" {
		return e.Err
	}
	if errors.Is(e.Err, secretsmanagererrors.ErrInternalAppError) {
		return errors.New(e.Desc)
	}

	return fmt.Errorf("%s (%w)", e.Desc, e.Err)
}

func secretFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "secret", "s", "", "Secret name (required)")
	_ = cmd.MarkFlagRequired("secret")
}

// valueFlag is the only way to pass a value: an argument would end up in the
// shell history and in the process list.
func valueFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVar(target, "value-file", "", "File with the value, stored as is; - reads stdin (required)")
	_ = cmd.MarkFlagRequired("value-file")
}

func readValue(f *cmdutil.Factory, file string) (string, error) {
	var (
		data []byte
		err  error
	)
	if file == "-" {
		data, err = io.ReadAll(f.IO.In)
	} else {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return "", fmt.Errorf("read the secret value: %w", err)
	}
	if len(data) == 0 {
		return "", errors.New("the secret value is empty")
	}

	return string(data), nil
}
