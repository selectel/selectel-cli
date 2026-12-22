package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/selectel/selectel-cli/pkg/cmdutil"
)

// fakeCloud emulates the identity service and the MKS v2 API in two regions.
type fakeCloud struct {
	t   *testing.T
	srv *httptest.Server

	mu         sync.Mutex
	authBodies []string
	registries map[string]string // registry id -> status
	tokenBody  string
	userAgents map[string]string // "METHOD path" -> User-Agent
	nodegroups []string
	tasks      []string
	secrets    map[string]*fakeSecret
}

func newFakeCloud(t *testing.T) *fakeCloud {
	fc := &fakeCloud{t: t}
	fc.srv = httptest.NewServer(http.HandlerFunc(fc.handle))
	t.Cleanup(fc.srv.Close)

	return fc
}

// handle serves canned JSON to the CLI under test; echoing request data
// back is fine in this fake.
//
//nolint:gosec // G705: test server, not a web page.
func (fc *fakeCloud) handle(w http.ResponseWriter, r *http.Request) {
	fc.mu.Lock()
	defer fc.mu.Unlock()

	u := fc.srv.URL
	path := r.URL.Path
	if fc.userAgents == nil {
		fc.userAgents = map[string]string{}
	}
	fc.userAgents[r.Method+" "+path] = r.UserAgent()

	// POST issues a token, GET returns its catalog (used by the identity client).
	if path == "/identity/v3/auth/tokens" {
		status := http.StatusOK
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			fc.authBodies = append(fc.authBodies, string(body))
			status = http.StatusCreated
		}
		w.Header().Set("X-Subject-Token", "tok-project")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"token":{"expires_at":"2099-01-01T00:00:00.000000Z","catalog":[
			{"type":"identity","endpoints":[{"interface":"public","region":"uz-1","region_id":"uz-1","url":"%[1]s/identity/v3/"}]},
			{"type":"managed-kubernetes-v2","endpoints":[
				{"interface":"public","region":"uz-1","region_id":"uz-1","url":"%[1]s/uz-1/v2"},
				{"interface":"public","region":"uz-2","region_id":"uz-2","url":"%[1]s/uz-2/v2"}]},
			{"type":"container-registry","endpoints":[{"interface":"public","region":"ru-1","region_id":"ru-1","url":"%[1]s/cr/api/v1"}]},
			{"type":"container-registry-v2","endpoints":[{"interface":"public","region":"ru-1","region_id":"ru-1","url":"%[1]s/cr/api/v2"}]},
			{"type":"secrets-manager","endpoints":[{"interface":"public","region":"ru-1","region_id":"ru-1","url":"%[1]s/sm/"}]}]}}`, u)

		return
	}

	if got := r.Header.Get("X-Auth-Token"); got != "tok-project" {
		http.Error(w, `{"error":{"message":"bad token"}}`, http.StatusUnauthorized)

		return
	}
	w.Header().Set("Content-Type", "application/json")

	if fc.handleProducts(w, r) {
		return
	}

	switch {
	case r.Method == http.MethodGet && path == "/uz-1/v2/clusters":
		fmt.Fprint(w, `{"clusters":[{"id":"c1","name":"alpha","pool":"uz-1","status":"ACTIVE","kube_version":"1.31.4","cluster_type":"BASIC"}]}`)
	case r.Method == http.MethodGet && path == "/uz-2/v2/clusters":
		fmt.Fprint(w, `{"clusters":[{"id":"c2","name":"beta","pool":"uz-2","status":"PENDING_CREATE","kube_version":"1.32.1","cluster_type":"HIGH_AVAILABILITY"}]}`)
	case r.Method == http.MethodGet && path == "/uz-1/v2/clusters/c1":
		fmt.Fprint(w, `{"cluster":{"id":"c1","name":"alpha","pool":"uz-1","status":"ACTIVE","kube_version":"1.31.4"}}`)
	case r.Method == http.MethodGet && path == "/uz-1/v2/clusters/missing":
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":{"message":"cluster not found"}}`)
	case r.Method == http.MethodGet && path == "/uz-1/v2/clusters/c1/tasks":
		items := make([]string, 0, len(fc.tasks))
		for _, id := range fc.tasks {
			items = append(items, fmt.Sprintf(`{"id":%q,"cluster_id":"c1","status":"DONE","type":"CREATE_NODEGROUP"}`, id))
		}
		fmt.Fprintf(w, `{"count":%d,"tasks":[%s]}`, len(items), strings.Join(items, ","))
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/uz-1/v2/clusters/c1/tasks/"):
		id := strings.TrimPrefix(path, "/uz-1/v2/clusters/c1/tasks/")
		fmt.Fprintf(w, `{"task":{"id":%q,"cluster_id":"c1","status":"DONE","type":"CREATE_NODEGROUP"}}`, id)
	case r.Method == http.MethodGet && path == "/uz-1/v2/clusters/c1/nodegroups":
		items := make([]string, 0, len(fc.nodegroups))
		for _, id := range fc.nodegroups {
			items = append(items, fmt.Sprintf(`{"id":%q,"cluster_id":"c1","status":"ACTIVE","segment":"uz-1a","nodes":[]}`, id))
		}
		fmt.Fprintf(w, `{"nodegroups":[%s]}`, strings.Join(items, ","))
	case r.Method == http.MethodPost && path == "/uz-1/v2/clusters/c1/nodegroups":
		var body struct {
			Nodegroups []map[string]any `json:"nodegroups"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Nodegroups) != 1 {
			http.Error(w, `{"error":{"message":"bad body"}}`, http.StatusBadRequest)

			return
		}
		ng := body.Nodegroups[0]
		if ng["segment"] != "uz-1a" || ng["count"] != float64(2) {
			http.Error(w, `{"error":{"message":"unexpected nodegroup"}}`, http.StatusBadRequest)

			return
		}
		fc.nodegroups = append(fc.nodegroups, "ng1")
		fc.tasks = append(fc.tasks, "t1")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && path == "/uz-1/v2/clusters/c1/nodegroups/ng1":
		fmt.Fprint(w, `{"nodegroup":{"id":"ng1","cluster_id":"c1","status":"ACTIVE","segment":"uz-1a","nodes":[]}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"error":{"message":"no route %s %s"}}`, r.Method, path)
	}
}

// handleProducts passes the request to the fakes of the products other than
// MKS and reports whether one of them handled it.
func (fc *fakeCloud) handleProducts(w http.ResponseWriter, r *http.Request) bool {
	return fc.handleCRaaS(w, r) || fc.handleSecrets(w, r)
}

func run(t *testing.T, fc *fakeCloud, args ...string) (string, string, error) {
	t.Helper()

	return runInput(t, fc, "", args...)
}

func runInput(t *testing.T, fc *fakeCloud, stdin string, args ...string) (string, string, error) {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("SELECTEL_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("SELECTEL_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("OS_AUTH_URL", fc.srv.URL+"/identity/v3/")
	t.Setenv("OS_REGION_NAME", "uz-1")
	t.Setenv("OS_DOMAIN_NAME", "123456")
	t.Setenv("OS_USERNAME", "svc")
	t.Setenv("OS_PASSWORD", "pass")
	t.Setenv("INFRA_PROJECT_ID", "proj-1")

	var out, errOut bytes.Buffer
	ios := &cmdutil.IOStreams{In: strings.NewReader(stdin), Out: &out, ErrOut: &errOut}
	root := NewRootCommand("test", ios)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())

	return out.String(), errOut.String(), err
}

func TestClusterListAllRegions(t *testing.T) {
	fc := newFakeCloud(t)
	t.Setenv("INFRA_REGION", "")

	out, _, err := run(t, fc, "mks", "cluster", "list")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + out)
	for _, want := range []string{"c1", "alpha", "uz-1", "c2", "beta", "uz-2", "PENDING_CREATE"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
	if len(fc.authBodies) != 1 {
		t.Errorf("want one authentication per invocation, got %d", len(fc.authBodies))
	}
	if !strings.Contains(fc.authBodies[0], `"proj-1"`) {
		t.Errorf("token is not project-scoped: %s", fc.authBodies[0])
	}
}

func TestClusterGetJSON(t *testing.T) {
	fc := newFakeCloud(t)

	out, _, err := run(t, fc, "--region", "uz-1", "-o", "json", "mks", "cluster", "get", "c1")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got["id"] != "c1" || got["kube_version"] != "1.31.4" {
		t.Errorf("unexpected cluster: %v", got)
	}
}

func TestClusterGetYAML(t *testing.T) {
	fc := newFakeCloud(t)

	out, _, err := run(t, fc, "--region", "uz-1", "-o", "yaml", "mks", "cluster", "get", "c1")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + out)
	if !strings.Contains(out, "id: c1\n") || !strings.Contains(out, "kube_version: 1.31.4\n") {
		t.Errorf("unexpected YAML:\n%s", out)
	}
}

func TestClusterNotFound(t *testing.T) {
	fc := newFakeCloud(t)

	_, _, err := run(t, fc, "--region", "uz-1", "mks", "cluster", "get", "missing")
	if err == nil || !strings.Contains(err.Error(), "cluster not found") {
		t.Fatalf("want not found error, got %v", err)
	}
}

func TestUnknownRegion(t *testing.T) {
	fc := newFakeCloud(t)

	_, _, err := run(t, fc, "--region", "uz-9", "mks", "cluster", "get", "c1")
	if err == nil || !strings.Contains(err.Error(), "available: uz-1, uz-2") {
		t.Fatalf("want a list of available regions, got %v", err)
	}
}

func TestNodegroupCreateWait(t *testing.T) {
	fc := newFakeCloud(t)

	out, stderr, err := run(t, fc, "--region", "uz-1", "mks", "nodegroup", "create",
		"-c", "c1", "--segment", "uz-1a", "--count", "2", "--cpus", "2", "--ram-mb", "4096",
		"--volume-gb", "30", "--volume-type", "fast.uz-1a", "--label", "role=worker",
		"--taint", "dedicated=gpu:NoSchedule", "--wait", "--wait-interval", "10ms")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "Node group ng1 is being created") || !strings.Contains(stderr, "all tasks are done") {
		t.Errorf("unexpected progress:\n%s", stderr)
	}
	if !strings.Contains(out, "ng1") {
		t.Errorf("output misses the new node group:\n%s", out)
	}
}

func TestDeleteRequiresConfirmation(t *testing.T) {
	fc := newFakeCloud(t)

	_, _, err := run(t, fc, "--region", "uz-1", "mks", "cluster", "delete", "c1")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("want a refusal without --yes, got %v", err)
	}
}

func TestUserAgent(t *testing.T) {
	fc := newFakeCloud(t)

	if _, _, err := run(t, fc, "--region", "uz-1", "mks", "cluster", "get", "c1"); err != nil {
		t.Fatal(err)
	}
	// Request paths, not credentials.
	want := map[string]string{ //nolint:gosec // G101
		"POST /identity/v3/auth/tokens": "gophercloud/",
		"GET /identity/v3/auth/tokens":  "go-selvpcclient/",
		"GET /uz-1/v2/clusters/c1":      "mks-go/v2/",
	}
	for req, sdk := range want {
		ua, ok := fc.userAgents[req]
		if !ok {
			t.Errorf("%s was not sent", req)

			continue
		}
		if !strings.HasPrefix(ua, "selectel-cli/test (") {
			t.Errorf("%s: User-Agent %q does not start with the client token", req, ua)
		}
		if !strings.Contains(ua, sdk) {
			t.Errorf("%s: User-Agent %q misses the SDK token %q", req, ua, sdk)
		}
	}
}
