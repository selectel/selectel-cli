package cli

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSecret is a secret whose version N has the value values[N-1].
type fakeSecret struct {
	description string
	values      []string
	current     int
}

func (s *fakeSecret) version(id int, withValue bool) string {
	value := ""
	if withValue {
		value = fmt.Sprintf(`,"value":%q`, base64.StdEncoding.EncodeToString([]byte(s.values[id-1])))
	}

	return fmt.Sprintf(`{"version_id":%d,"is_current":%t,"created_at":"2026-01-02T03:04:05Z"%s}`, id, id == s.current, value)
}

// handleSecrets emulates the Secrets Manager API under /sm. It reports
// whether the request was handled. The caller holds fc.mu.
//
//nolint:gosec // G705: test server, not a web page.
func (fc *fakeCloud) handleSecrets(w http.ResponseWriter, r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/sm/v1/")
	if !ok {
		return false
	}
	if fc.secrets == nil {
		fc.secrets = map[string]*fakeSecret{
			"db":  {description: "database", values: []string{"old", "p@ss\n"}, current: 2},
			"api": {values: []string{"key"}, current: 1},
		}
	}
	fail := func(status int, code, text string) bool {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"status_text":%q,"error_text":%q}`, code, text)

		return true
	}
	if rest == "" {
		items := []string{}
		for _, name := range []string{"db", "api"} {
			if s, ok := fc.secrets[name]; ok {
				items = append(items, fmt.Sprintf(`{"name":%q,"type":"Secret","metadata":{"description":%q,"created_at":"2026-01-02T03:04:05Z"}}`,
					name, s.description))
			}
		}
		fmt.Fprintf(w, `{"keys":[%s]}`, strings.Join(items, ","))

		return true
	}

	var body struct {
		Description string `json:"description"`
		Value       string `json:"value"`
	}
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	value, _ := base64.StdEncoding.DecodeString(body.Value)
	name, action, _ := strings.Cut(rest, "/")
	s := fc.secrets[name]
	if s == nil {
		if r.Method != http.MethodPost || action != "" {
			return fail(http.StatusNotFound, "NOT_FOUND", "secret not found")
		}
		fc.secrets[name] = &fakeSecret{description: body.Description, values: []string{string(value)}, current: 1}
		w.WriteHeader(http.StatusCreated)

		return true
	}

	switch r.Method + " " + action {
	case "POST ":
		s.description = body.Description // The real API does this too.

		return fail(http.StatusConflict, "CONFLICT", "key already exists")
	case "GET ":
		fmt.Fprintf(w, `{"name":%q,"description":%q,"version":%s}`, name, s.description, s.version(s.current, true))
	case "PUT ":
		s.description = body.Description
		w.WriteHeader(http.StatusNoContent)
	case "DELETE ":
		delete(fc.secrets, name)
		w.WriteHeader(http.StatusNoContent)
	case "GET versions":
		items := []string{}
		for i := range s.values {
			items = append(items, s.version(i+1, false))
		}
		fmt.Fprintf(w, `{"name":%q,"description":%q,"created_at":"2026-01-02T03:04:05Z","versions":[%s]}`,
			name, s.description, strings.Join(items, ","))
	case "POST versions":
		s.values = append(s.values, string(value))
		if r.URL.Query().Get("activate") == "true" {
			s.current = len(s.values)
		}
		fmt.Fprint(w, s.version(len(s.values), true))
	case "GET versions/1":
		fmt.Fprint(w, s.version(1, true))
	case "POST versions/1/activate":
		s.current = 1
		fmt.Fprint(w, s.version(1, false))
	default:
		return fail(http.StatusNotFound, "NOT_FOUND", "version not found")
	}

	return true
}

func TestSecretsList(t *testing.T) {
	fc := newFakeCloud(t)

	out, _, err := run(t, fc, "secrets", "secret", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "database") || strings.Index(out, "api") > strings.Index(out, "db") {
		t.Errorf("want secrets sorted by name:\n%s", out)
	}
}

// Metadata commands must not even request the value.
func TestSecretsGetHasNoValue(t *testing.T) {
	fc := newFakeCloud(t)

	for _, format := range []string{"table", "json", "yaml"} {
		out, _, err := run(t, fc, "-o", format, "secrets", "secret", "get", "db")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "database") || strings.Contains(out, "value\"") {
			t.Errorf("%s: unexpected output:\n%s", format, out)
		}
	}
	if _, ok := fc.userAgents["GET /sm/v1/db"]; ok {
		t.Error("get requested the secret with its value")
	}
}

func TestSecretsAccess(t *testing.T) {
	fc := newFakeCloud(t)

	// The value is raw whatever the output format is.
	for _, format := range []string{"table", "json"} {
		out, _, err := run(t, fc, "-o", format, "secrets", "secret", "access", "db")
		if err != nil || out != "p@ss\n" {
			t.Errorf("%s: got %q, %v", format, out, err)
		}
	}
	out, _, err := run(t, fc, "secrets", "secret", "access", "db", "--version", "1")
	if err != nil || out != "old" {
		t.Errorf("version 1: got %q, %v", out, err)
	}
	if _, _, err := run(t, fc, "secrets", "secret", "access", "db", "--version", "0"); err == nil {
		t.Error("want an error for version 0")
	}

	file := filepath.Join(t.TempDir(), "sub", "value")
	out, _, err = run(t, fc, "secrets", "secret", "access", "db", "--file", file)
	if err != nil || out != "" {
		t.Fatalf("got %q, %v", out, err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "p@ss\n" {
		t.Errorf("got %q, %v", data, err)
	}
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("want mode 0600, got %v, %v", st, err)
	}
}

func TestSecretsCreate(t *testing.T) {
	fc := newFakeCloud(t)

	out, stderr, err := runInput(t, fc, "s3cret\n", "secrets", "secret", "create",
		"--name", "new", "--description", "fresh", "--value-file", "-")
	if err != nil {
		t.Fatal(err)
	}
	if got := fc.secrets["new"]; got == nil || got.values[0] != "s3cret\n" || got.description != "fresh" {
		t.Errorf("unexpected secret: %+v", got)
	}
	if !strings.Contains(out, "fresh") || strings.Contains(out+stderr, "s3cret") {
		t.Errorf("want metadata without the value:\n%s\n%s", out, stderr)
	}

	_, _, err = runInput(t, fc, "x", "secrets", "secret", "create", "--name", "db", "--value-file", "-")
	if err == nil || !strings.Contains(err.Error(), `"db" already exists`) {
		t.Errorf("want a readable conflict, got %v", err)
	}
	if got := fc.secrets["db"].description; got != "database" {
		t.Errorf("a failed create changed the description of the existing secret to %q", got)
	}
	_, _, err = runInput(t, fc, "", "secrets", "secret", "create", "--name", "empty", "--value-file", "-")
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("want an error for an empty value, got %v", err)
	}
}

func TestSecretsUpdate(t *testing.T) {
	fc := newFakeCloud(t)

	if _, _, err := run(t, fc, "secrets", "secret", "update", "db"); err == nil {
		t.Error("want an error without --description")
	}
	if _, _, err := run(t, fc, "secrets", "secret", "update", "db", "--description", ""); err != nil {
		t.Fatal(err)
	}
	if s := fc.secrets["db"]; s.description != "" || s.current != 2 {
		t.Errorf("unexpected secret: %+v", s)
	}
}

func TestSecretsDelete(t *testing.T) {
	fc := newFakeCloud(t)

	if _, _, err := run(t, fc, "secrets", "secret", "delete", "db"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("want a refusal without --yes, got %v", err)
	}
	if _, _, err := run(t, fc, "secrets", "secret", "delete", "db", "--yes"); err != nil {
		t.Fatal(err)
	}
	_, _, err := run(t, fc, "secrets", "secret", "get", "db")
	if err == nil || err.Error() != "secret not found (NOT_FOUND)" {
		t.Errorf("want a readable not found error, got %v", err)
	}
}

func TestSecretsVersions(t *testing.T) {
	fc := newFakeCloud(t)

	file := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(file, []byte("third"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, err := run(t, fc, "-o", "json", "secrets", "version", "create", "-s", "db", "--value-file", file, "--no-activate")
	if err != nil {
		t.Fatal(err)
	}
	if s := fc.secrets["db"]; s.current != 2 || s.values[2] != "third" {
		t.Errorf("unexpected secret: %+v", s)
	}
	if !strings.Contains(out, `"version_id": 3`) || strings.Contains(out, "value") || !strings.Contains(stderr, "Version 3") {
		t.Errorf("want metadata without the value:\n%s\n%s", out, stderr)
	}
	if _, _, err := run(t, fc, "secrets", "version", "create", "-s", "db", "--value-file", file); err != nil {
		t.Fatal(err)
	}
	if got := fc.secrets["db"].current; got != 4 {
		t.Errorf("a new version must become current, got %d", got)
	}
	if _, _, err := run(t, fc, "secrets", "version", "activate", "-s", "db", "1"); err != nil {
		t.Fatal(err)
	}
	if got := fc.secrets["db"].current; got != 1 {
		t.Errorf("want version 1 to be current, got %d", got)
	}
	if _, _, err := run(t, fc, "secrets", "version", "activate", "-s", "db", "latest"); err == nil {
		t.Error("want an error for a version ID that is not a number")
	}
	out, _, err = run(t, fc, "-o", "json", "secrets", "version", "list", "-s", "db")
	if err != nil {
		t.Fatal(err)
	}
	var versions []struct {
		ID      int  `json:"version_id"`
		Current bool `json:"is_current"`
	}
	if err := json.Unmarshal([]byte(out), &versions); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 4 || versions[0].ID != 4 || !versions[3].Current {
		t.Errorf("want versions from the newest, got %+v", versions)
	}
}

func TestSecretsUserAgent(t *testing.T) {
	fc := newFakeCloud(t)

	if _, _, err := run(t, fc, "secrets", "secret", "list"); err != nil {
		t.Fatal(err)
	}
	if ua := fc.userAgents["GET /sm/v1/"]; !strings.HasPrefix(ua, "selectel-cli/test (") || !strings.Contains(ua, "knox-go/") {
		t.Errorf("unexpected User-Agent %q", ua)
	}
}
