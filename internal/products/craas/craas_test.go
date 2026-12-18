package craas

import (
	"errors"
	"testing"
	"time"
)

func TestMessageFromBody(t *testing.T) {
	for text, want := range map[string]string{
		`craas-go: got the 404 status code from the server: {"error":{"id":"x","message":"registry not found"}}`: "registry not found",
		`craas-go: got the 400 status code from the server: {"error":"name is reserved"}`:                        "name is reserved",
		`craas-go: got the 400 status code from the server: {"message":"bad scope"}`:                             "bad scope",
		`craas-go: got the 502 status code from the server: <html>Bad Gateway</html>`:                            "<html>Bad Gateway</html>",
		`craas-go: got the 500 status code from the server`:                                                      "",
	} {
		if got := messageFromBody(text); got != want {
			t.Errorf("%s: got %q, want %q", text, got, want)
		}
	}
}

func TestAPIErrPassesNonHTTPErrors(t *testing.T) {
	err := errors.New("dial tcp: connection refused")
	if got := apiErr(nil, err); !errors.Is(got, err) {
		t.Errorf("got %v", got)
	}
	if apiErr(nil, nil) != nil {
		t.Error("nil error must stay nil")
	}
}

func TestRegistryHost(t *testing.T) {
	got, err := registryHost("https://cr.example.com/api/v1")
	if err != nil || got != "cr.example.com" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := registryHost("/api/v1"); err == nil {
		t.Error("want an error for an endpoint without a host")
	}
}

func TestHumanBytes(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 2048: "2.0 KiB", 10 << 30: "10.0 GiB"} {
		if got := humanBytes(n); got != want {
			t.Errorf("%d: got %q, want %q", n, got, want)
		}
	}
}

func TestExpiration(t *testing.T) {
	if e := expiration(0); e.IsSet {
		t.Error("0 must mean no expiration")
	}
	e := expiration(time.Hour)
	if !e.IsSet || time.Until(e.ExpiresAt) < 59*time.Minute || time.Until(e.ExpiresAt) > time.Hour {
		t.Errorf("unexpected expiration %+v", e)
	}
}
