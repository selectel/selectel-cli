// Package craas implements the `craas` product: container registry.
package craas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/selectel/craas-go/pkg/svc"
	clientv1 "github.com/selectel/craas-go/pkg/v1/client"
	clientv2 "github.com/selectel/craas-go/pkg/v2/client"
	"github.com/selectel/selectel-cli/internal/build"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/product"
	"github.com/spf13/cobra"
)

// Identity catalog types of the container registry API.
const (
	ServiceTypeV1 = "container-registry"
	ServiceTypeV2 = "container-registry-v2"
)

// tokenUsername is the docker login user name for registry tokens.
const tokenUsername = "token"

// httpTimeout bounds one API request; the SDK default client has the same.
const httpTimeout = 120 * time.Second

func init() {
	product.Register(product.Product{
		Name:    "craas",
		Aliases: []string{"cr"},
		Short:   "Container registry: registries, repositories, images, tokens",
		New:     newCommand,
	})
}

func newCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Long: `Manage the container registry (CRaaS): registries, repositories, images,
garbage collection and registry tokens for docker.

The registry is not regional: --region is not needed.`,
	}
	cmd.AddCommand(
		newRegistryCommand(f),
		newRepositoryCommand(f),
		newImageCommand(f),
		newGCCommand(f),
		newTokenCommand(f),
		newDockerLoginCommand(f),
	)

	return cmd
}

// endpoint resolves the API endpoint of version ("v1" or "v2") and a
// project token for it. A URL baked into the build takes precedence over
// the service catalog.
func endpoint(ctx context.Context, f *cmdutil.Factory, version, serviceType string) (url, token string, err error) {
	s, err := f.Session()
	if err != nil {
		return "", "", err
	}
	if root := strings.TrimSuffix(build.CRaaSAPIURL, "/"); root != "" {
		root = strings.TrimSuffix(strings.TrimSuffix(root, "/v1"), "/v2")
		token, err := s.ProjectToken(ctx)
		if err != nil {
			return "", "", err
		}

		return root + "/" + version, token, nil
	}
	ep, err := s.GlobalServiceEndpoint(ctx, serviceType)
	if err != nil {
		return "", "", fmt.Errorf("container registry endpoint: %w", err)
	}

	return strings.TrimSuffix(ep.URL, "/"), ep.Token, nil
}

// httpClient goes through http.DefaultTransport, where the CLI adds its
// User-Agent prefix; the SDK default client has a transport of its own.
func httpClient() *http.Client {
	return &http.Client{Timeout: httpTimeout}
}

func newClient(ctx context.Context, f *cmdutil.Factory) (*clientv1.ServiceClient, error) {
	u, token, err := endpoint(ctx, f, "v1", ServiceTypeV1)
	if err != nil {
		return nil, err
	}

	return clientv1.NewCRaaSClientV1WithCustomHTTP(httpClient(), token, u)
}

func newClientV2(ctx context.Context, f *cmdutil.Factory) (*clientv2.ServiceClient, error) {
	u, token, err := endpoint(ctx, f, "v2", ServiceTypeV2)
	if err != nil {
		return nil, err
	}

	return clientv2.NewCRaaSClientV2WithCustomHTTP(httpClient(), token, u)
}

// registryHost returns the host for docker: https://cr.example.com/api/v1 -> cr.example.com.
func registryHost(apiEndpoint string) (string, error) {
	u, err := url.Parse(apiEndpoint)
	if err != nil {
		return "", fmt.Errorf("parse registry endpoint: %w", err)
	}
	if u.Host == "" {
		return "", fmt.Errorf("registry endpoint %q has no host", apiEndpoint)
	}

	return u.Host, nil
}

// apiError is an error response of the registry API.
type apiError struct {
	StatusCode int
	Message    string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s (HTTP %d)", e.Message, e.StatusCode)
}

// apiErr turns an SDK error into a readable one. The SDK reports HTTP errors
// as "craas-go: got the N status code from the server: <body>".
func apiErr(rr *svc.ResponseResult, err error) error {
	if err == nil {
		return nil
	}
	if rr == nil || rr.Response == nil || rr.StatusCode < http.StatusBadRequest {
		return err
	}
	msg := ""
	switch {
	case rr.ErrNotFound != nil && rr.ErrNotFound.Error.Message != "":
		msg = rr.ErrNotFound.Error.Message
	case rr.ErrGeneric != nil && rr.ErrGeneric.Error != "":
		msg = rr.ErrGeneric.Error
	default:
		msg = messageFromBody(err.Error())
	}
	if msg == "" {
		msg = http.StatusText(rr.StatusCode)
	}

	return &apiError{StatusCode: rr.StatusCode, Message: msg}
}

// messageFromBody extracts the message of a JSON error body from the SDK
// error text; it returns the body as is when it is not JSON.
func messageFromBody(text string) string {
	_, body, ok := strings.Cut(text, "from the server: ")
	if !ok {
		return ""
	}
	var e struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal([]byte(body), &e) != nil {
		return strings.TrimSpace(body)
	}
	var s string
	if json.Unmarshal(e.Error, &s) == nil && s != "" {
		return s
	}
	var o struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(e.Error, &o) == nil && o.Message != "" {
		return o.Message
	}
	if e.Message != "" {
		return e.Message
	}

	return strings.TrimSpace(body)
}

func isNotFound(err error) bool {
	var e *apiError

	return errors.As(err, &e) && e.StatusCode == http.StatusNotFound
}

// guard converts a panic inside an SDK call into an error: a few SDK
// functions dereference a nil response when the request itself fails.
func guard(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("container registry request failed: %v", r)
	}
}

// waitFlags are the common flags of asynchronous commands.
type waitFlags struct {
	wait     bool
	timeout  time.Duration
	interval time.Duration
}

func (w *waitFlags) register(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&w.wait, "wait", false, "Wait until the operation completes")
	cmd.Flags().DurationVar(&w.timeout, "wait-timeout", 30*time.Minute, "Maximum time to wait with --wait")
	cmd.Flags().DurationVar(&w.interval, "wait-interval", 5*time.Second, "Polling interval with --wait")
}

func registryFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "registry", "r", "", "Registry ID (required)")
	_ = cmd.MarkFlagRequired("registry")
}

func repositoryFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVar(target, "repository", "", "Repository name (required)")
	_ = cmd.MarkFlagRequired("repository")
}
