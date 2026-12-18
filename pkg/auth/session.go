// Package auth authenticates the CLI against the identity service (Keystone)
// of the cloud provider.
//
// A service user (account id + username + password) gets a project-scoped
// token through the provider's identity client library, and service
// endpoints are discovered from the catalog of that token by service type
// and region (pool).
package auth

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/selectel/go-selvpcclient/v5/selvpcclient"
	"github.com/selectel/selectel-cli/internal/config"
)

// ErrNoProject is returned when a project-scoped operation has no project.
var ErrNoProject = errors.New("project is not set: use --project-id, INFRA_PROJECT_ID or `selectel configure`")

// ErrNoRegion is returned when a regional operation has no region.
var ErrNoRegion = errors.New("region is not set: use --region, INFRA_REGION or `selectel configure`")

// Session lazily authenticates and caches clients per project for the
// lifetime of one CLI invocation.
type Session struct {
	cfg       *config.Resolved
	userAgent string

	mu      sync.Mutex
	clients map[string]*selvpcclient.Client
}

// NewSession validates the credentials and returns a session.
// No network calls are made until a client is requested.
func NewSession(cfg *config.Resolved, userAgent string) (*Session, error) {
	var missing []string
	if cfg.DomainName.Value == "" {
		missing = append(missing, "domain_name ("+config.EnvDomainName+")")
	}
	if cfg.Username.Value == "" {
		missing = append(missing, "username ("+config.EnvUsername+")")
	}
	if cfg.Password.Value == "" {
		missing = append(missing, "password ("+config.EnvPassword+")")
	}
	if cfg.AuthURL.Value == "" {
		missing = append(missing, "auth_url ("+config.EnvAuthURL+")")
	}
	if cfg.AuthRegion.Value == "" {
		missing = append(missing, "auth_region ("+config.EnvAuthRegion+")")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("configuration is incomplete for profile %q, missing: %s; run `selectel configure`",
			cfg.Profile.Value, strings.Join(missing, ", "))
	}

	installUserAgent(userAgent)

	return &Session{cfg: cfg, userAgent: userAgent, clients: map[string]*selvpcclient.Client{}}, nil
}

// ProjectID returns the effective project id.
func (s *Session) ProjectID() string { return s.cfg.ProjectID.Value }

// Region returns the effective region (pool), may be empty.
func (s *Session) Region() string { return s.cfg.Region.Value }

// Client returns an authenticated identity client scoped to the project.
// An empty projectID yields a domain-scoped client.
func (s *Session) Client(ctx context.Context, projectID string) (*selvpcclient.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if c, ok := s.clients[projectID]; ok {
		return c, nil
	}

	c, err := selvpcclient.NewClient(&selvpcclient.ClientOptions{
		Context:        ctx,
		DomainName:     s.cfg.DomainName.Value,
		Username:       s.cfg.Username.Value,
		Password:       s.cfg.Password.Value,
		UserDomainName: s.cfg.UserDomainName.Value,
		ProjectID:      projectID,
		AuthURL:        s.cfg.AuthURL.Value,
		AuthRegion:     s.cfg.AuthRegion.Value,
		UserAgent:      s.userAgent,
	})
	if err != nil {
		scope := "domain " + s.cfg.DomainName.Value
		if projectID != "" {
			scope = "project " + projectID
		}

		return nil, fmt.Errorf("authenticate in %s: %w", scope, err)
	}
	s.clients[projectID] = c

	return c, nil
}

// ProjectClient returns a client scoped to the effective project.
func (s *Session) ProjectClient(ctx context.Context) (*selvpcclient.Client, error) {
	if s.ProjectID() == "" {
		return nil, ErrNoProject
	}

	return s.Client(ctx, s.ProjectID())
}

// Endpoint is a resolved regional service endpoint together with a token
// that is valid for it.
type Endpoint struct {
	URL    string
	Region string
	Token  string
}

// ServiceEndpoint resolves the public endpoint of serviceType in region from
// the catalog of the project token.
func (s *Session) ServiceEndpoint(ctx context.Context, serviceType, region string) (*Endpoint, error) {
	if region == "" {
		return nil, ErrNoRegion
	}
	c, err := s.ProjectClient(ctx)
	if err != nil {
		return nil, err
	}

	ep, err := c.Catalog.GetEndpoint(serviceType, region)
	if err != nil {
		regions, rerr := s.ServiceRegions(ctx, serviceType)
		if rerr == nil && len(regions) > 0 {
			return nil, fmt.Errorf("region %q is not available for %s, available: %s",
				region, serviceType, strings.Join(regions, ", "))
		}

		return nil, err
	}

	return &Endpoint{URL: ep.URL, Region: region, Token: c.GetXAuthToken()}, nil
}

// GlobalServiceEndpoint resolves the public endpoint of a service that is not
// regional: the catalog has one URL for it, whatever region it is listed in.
// If the catalog has several URLs, the one of the session region is used.
func (s *Session) GlobalServiceEndpoint(ctx context.Context, serviceType string) (*Endpoint, error) {
	c, err := s.ProjectClient(ctx)
	if err != nil {
		return nil, err
	}
	eps, err := c.Catalog.GetEndpoints(serviceType)
	if err != nil {
		return nil, err
	}

	urls := map[string]string{} // URL -> region
	for _, ep := range eps {
		urls[ep.URL] = ep.RegionID
	}
	if len(urls) == 1 {
		for url, region := range urls {
			return &Endpoint{URL: url, Region: region, Token: c.GetXAuthToken()}, nil
		}
	}
	for _, ep := range eps {
		if s.Region() != "" && ep.RegionID == s.Region() {
			return &Endpoint{URL: ep.URL, Region: ep.RegionID, Token: c.GetXAuthToken()}, nil
		}
	}
	regions := make([]string, 0, len(urls))
	for _, region := range urls {
		regions = append(regions, region)
	}
	sort.Strings(regions)

	return nil, fmt.Errorf("%s has endpoints in several regions (%s), pass --region",
		serviceType, strings.Join(regions, ", "))
}

// ProjectToken returns a token scoped to the effective project, for services
// whose endpoint does not come from the catalog.
func (s *Session) ProjectToken(ctx context.Context) (string, error) {
	c, err := s.ProjectClient(ctx)
	if err != nil {
		return "", err
	}

	return c.GetXAuthToken(), nil
}

// ServiceRegions returns the sorted regions where serviceType is available.
func (s *Session) ServiceRegions(ctx context.Context, serviceType string) ([]string, error) {
	c, err := s.ProjectClient(ctx)
	if err != nil {
		return nil, err
	}
	eps, err := c.Catalog.GetEndpoints(serviceType)
	if err != nil {
		return nil, err
	}

	set := map[string]struct{}{}
	for _, ep := range eps {
		if ep.Region != "" {
			set[ep.Region] = struct{}{}
		}
	}
	regions := make([]string, 0, len(set))
	for r := range set {
		regions = append(regions, r)
	}
	sort.Strings(regions)

	return regions, nil
}

// Token returns a token scoped to the effective project, or to the domain
// when no project is configured.
func (s *Session) Token(ctx context.Context) (string, error) {
	c, err := s.Client(ctx, s.ProjectID())
	if err != nil {
		return "", err
	}

	return c.GetXAuthToken(), nil
}
