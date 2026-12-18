package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/selectel/selectel-cli/internal/build"
)

// handleCRaaS emulates the container registry API under /cr/api (from the
// catalog) and /branded/api (baked into the build). It reports whether the
// request was handled. The caller holds fc.mu.
//
//nolint:gosec // G705: test server, not a web page.
func (fc *fakeCloud) handleCRaaS(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	var rest string
	switch {
	case strings.HasPrefix(path, "/cr/api/"):
		rest = strings.TrimPrefix(path, "/cr/api")
	case strings.HasPrefix(path, "/branded/api/"):
		rest = strings.TrimPrefix(path, "/branded/api")
	default:
		return false
	}
	if got := r.Header.Get("X-Auth-Token"); got != "tok-project" {
		http.Error(w, `{"error":"bad token"}`, http.StatusUnauthorized)

		return true
	}
	if fc.registries == nil {
		fc.registries = map[string]string{"r1": "ACTIVE"}
	}
	w.Header().Set("Content-Type", "application/json")
	reg := func(id string) string {
		return fmt.Sprintf(`{"id":%q,"name":"reg-%s","status":%q,"createdAt":"2026-01-02T03:04:05Z","size":2048,"sizeLimit":10737418240,"used":0.5}`,
			id, id, fc.registries[id])
	}

	switch {
	case r.Method == http.MethodGet && rest == "/v1/registries":
		items := []string{}
		for _, id := range []string{"r1", "r2"} {
			if _, ok := fc.registries[id]; ok {
				items = append(items, reg(id))
			}
		}
		fmt.Fprintf(w, "[%s]", strings.Join(items, ","))
	case r.Method == http.MethodPost && rest == "/v1/registries":
		fc.registries["r2"] = "CREATING"
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, reg("r2"))
	case r.Method == http.MethodGet && strings.HasPrefix(rest, "/v1/registries/") && strings.Count(rest, "/") == 3:
		id := strings.TrimPrefix(rest, "/v1/registries/")
		status, ok := fc.registries[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"id":"x","message":"registry not found"}}`)

			return true
		}
		fmt.Fprint(w, reg(id))
		if status == "CREATING" {
			fc.registries[id] = "ACTIVE"
		}
	case r.Method == http.MethodDelete && rest == "/v1/registries/r1":
		delete(fc.registries, "r1")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && rest == "/v1/registries/r1/repositories":
		fmt.Fprint(w, `[{"name":"team/app","size":1048576,"updatedAt":"2026-01-02T03:04:05Z"}]`)
	case r.Method == http.MethodGet && rest == "/v1/registries/r1/repositories/team/app/images":
		fmt.Fprint(w, `[{"digest":"sha256:aaa","tags":["1.0","latest"],"size":512,"createdAt":"2026-01-02T03:04:05Z"}]`)
	case r.Method == http.MethodPost && rest == "/v2/tokens":
		body, _ := io.ReadAll(r.Body)
		fc.tokenBody = string(body)
		if strings.Contains(fc.tokenBody, `"name":"bad"`) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"name is reserved"}`)

			return true
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"id":"t1","name":"ci","status":"active","token":"secret-value","scope":{"modeRW":true,"allRegistries":true},"expiration":{"isSet":false}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"error":"no route %s %s"}`, r.Method, path)
	}

	return true
}

func TestCRaaSRegistryList(t *testing.T) {
	fc := newFakeCloud(t)
	// The registry is not regional: no region is needed.
	t.Setenv("INFRA_REGION", "")

	out, _, err := run(t, fc, "craas", "registry", "list")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + out)
	host := strings.TrimPrefix(fc.srv.URL, "http://")
	for _, want := range []string{"r1", "reg-r1", "ACTIVE", "2.0 KiB", host + "/reg-r1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
}

func TestCRaaSRegistryGetJSON(t *testing.T) {
	fc := newFakeCloud(t)

	out, _, err := run(t, fc, "-o", "json", "cr", "registry", "get", "r1")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got["id"] != "r1" || got["status"] != "ACTIVE" || !strings.HasSuffix(got["endpoint"].(string), "/reg-r1") {
		t.Errorf("unexpected registry: %v", got)
	}
}

func TestCRaaSRegistryNotFound(t *testing.T) {
	fc := newFakeCloud(t)

	_, _, err := run(t, fc, "craas", "registry", "get", "missing")
	if err == nil || err.Error() != "registry not found (HTTP 404)" {
		t.Fatalf("want a readable not found error, got %v", err)
	}
}

func TestCRaaSRegistryCreateWait(t *testing.T) {
	fc := newFakeCloud(t)

	out, stderr, err := run(t, fc, "craas", "registry", "create", "--name", "reg-r2", "--wait", "--wait-interval", "10ms")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "registry is ACTIVE") {
		t.Errorf("unexpected progress:\n%s", stderr)
	}
	if !strings.Contains(out, "r2") || !strings.Contains(out, "ACTIVE") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestCRaaSRegistryDeleteWait(t *testing.T) {
	fc := newFakeCloud(t)

	if _, _, err := run(t, fc, "craas", "registry", "delete", "r1"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("want a refusal without --yes, got %v", err)
	}
	_, stderr, err := run(t, fc, "craas", "registry", "delete", "r1", "--yes", "--wait", "--wait-interval", "10ms")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "registry is deleted") {
		t.Errorf("unexpected progress:\n%s", stderr)
	}
}

func TestCRaaSRepositoriesAndImages(t *testing.T) {
	fc := newFakeCloud(t)

	out, _, err := run(t, fc, "craas", "repository", "list", "-r", "r1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "team/app") || !strings.Contains(out, "1.0 MiB") {
		t.Errorf("unexpected repositories:\n%s", out)
	}
	out, _, err = run(t, fc, "craas", "image", "list", "-r", "r1", "--repository", "team/app")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "sha256:aaa") || !strings.Contains(out, "1.0,latest") {
		t.Errorf("unexpected images:\n%s", out)
	}
}

func TestCRaaSTokenCreate(t *testing.T) {
	fc := newFakeCloud(t)

	out, stderr, err := run(t, fc, "craas", "token", "create", "--name", "ci", "--read-only", "--registry", "r1", "--expires-in", "0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "secret-value") || !strings.Contains(stderr, "not shown again") {
		t.Errorf("unexpected output:\n%s\n%s", out, stderr)
	}
	var body struct {
		Name  string `json:"name"`
		Scope struct {
			ModeRW        bool     `json:"modeRW"`
			AllRegistries bool     `json:"allRegistries"`
			RegistryIDs   []string `json:"registryIds"`
		} `json:"scope"`
		Expiration struct {
			IsSet bool `json:"isSet"`
		} `json:"expiration"`
	}
	if err := json.Unmarshal([]byte(fc.tokenBody), &body); err != nil {
		t.Fatal(err)
	}
	if body.Name != "ci" || body.Scope.ModeRW || body.Scope.AllRegistries ||
		len(body.Scope.RegistryIDs) != 1 || body.Expiration.IsSet {
		t.Errorf("unexpected request: %s", fc.tokenBody)
	}
}

// The SDK returns a nil token with a nil error on HTTP errors of token
// creation; the CLI must still report the error.
func TestCRaaSTokenCreateError(t *testing.T) {
	fc := newFakeCloud(t)

	_, _, err := run(t, fc, "craas", "token", "create", "--name", "bad")
	if err == nil || err.Error() != "name is reserved (HTTP 400)" {
		t.Fatalf("want the API error, got %v", err)
	}
}

func TestCRaaSBuildURL(t *testing.T) {
	fc := newFakeCloud(t)
	old := build.CRaaSAPIURL
	build.CRaaSAPIURL = fc.srv.URL + "/branded/api/"
	t.Cleanup(func() { build.CRaaSAPIURL = old })

	if _, _, err := run(t, fc, "craas", "registry", "get", "r1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := fc.userAgents["GET /branded/api/v1/registries/r1"]; !ok {
		t.Errorf("the build URL was not used, requests: %v", fc.userAgents)
	}
	if _, ok := fc.userAgents["GET /cr/api/v1/registries/r1"]; ok {
		t.Error("the catalog URL was used despite the build URL")
	}
}

func TestCRaaSUserAgent(t *testing.T) {
	fc := newFakeCloud(t)

	if _, _, err := run(t, fc, "craas", "registry", "get", "r1"); err != nil {
		t.Fatal(err)
	}
	ua := fc.userAgents["GET /cr/api/v1/registries/r1"]
	if !strings.HasPrefix(ua, "selectel-cli/test (") || !strings.Contains(ua, "craas-go/") {
		t.Errorf("unexpected User-Agent %q", ua)
	}
}

func TestCRaaSDockerLogin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as docker")
	}
	fc := newFakeCloud(t)
	dir := t.TempDir()
	record := filepath.Join(dir, "record")
	docker := filepath.Join(dir, "docker")
	script := "#!/bin/sh\necho \"$@\" > " + record + "\ncat >> " + record + "\necho Login Succeeded\n"
	if err := os.WriteFile(docker, []byte(script), 0o700); err != nil { //nolint:gosec // G306: must be executable.
		t.Fatal(err)
	}

	out, stderr, err := run(t, fc, "craas", "docker-login", "--docker", docker, "--name", "ci")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if strings.Contains(out+stderr, "secret-value") {
		t.Error("the token value was printed")
	}
	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(fc.srv.URL, "http://")
	want := "login " + host + " --username token --password-stdin\nsecret-value"
	if string(got) != want {
		t.Errorf("docker got %q, want %q", got, want)
	}
	if !strings.Contains(fc.tokenBody, `"isSet":true`) {
		t.Errorf("docker-login token must expire by default: %s", fc.tokenBody)
	}
}
