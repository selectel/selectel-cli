package auth

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
)

// The identity SDK authenticates before it applies its UserAgent option, so
// the initial token request goes out through http.DefaultTransport with only
// the token of the underlying OpenStack library. userAgentTransport prefixes
// such requests with the CLI user agent; requests that already carry it are
// left untouched.

var (
	userAgentOnce  sync.Once
	userAgentValue atomic.Value // string
)

// installUserAgent makes every request sent through http.DefaultTransport
// start with ua. It is safe to call repeatedly; the last value wins.
func installUserAgent(ua string) {
	if ua == "" {
		return
	}
	userAgentValue.Store(ua)
	userAgentOnce.Do(func() {
		http.DefaultTransport = &userAgentTransport{base: http.DefaultTransport}
	})
}

type userAgentTransport struct {
	base http.RoundTripper
}

func (t *userAgentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ua, _ := userAgentValue.Load().(string)
	current := r.UserAgent()
	if ua == "" || strings.HasPrefix(current, ua) {
		return t.base.RoundTrip(r)
	}
	if current != "" {
		ua += " " + current
	}
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", ua)

	return t.base.RoundTrip(r)
}
