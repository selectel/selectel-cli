package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selectel/selectel-cli/pkg/cmdutil"
)

// runLive runs the CLI against the real API with the credentials of the
// environment or of the active profile.
func runLive(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()

	var out, errOut bytes.Buffer
	root := NewRootCommand("test", &cmdutil.IOStreams{In: strings.NewReader(stdin), Out: &out, ErrOut: &errOut})
	root.SetArgs(args)
	err := root.ExecuteContext(t.Context())

	return out.String(), err
}

// TestLiveSecrets walks through the life of a temporary secret in the real
// Secrets Manager. Run it with `make test-live`.
//
//nolint:gocognit // One linear scenario.
func TestLiveSecrets(t *testing.T) {
	if os.Getenv("SELECTEL_LIVE_TESTS") == "" {
		t.Skip("set SELECTEL_LIVE_TESTS=1 to run against the real API")
	}

	name := fmt.Sprintf("cli-live-test-%d", time.Now().UnixNano())
	first, second, third := "first\n", "вторая \x00\xff", "third"
	deleted := false
	t.Cleanup(func() {
		if deleted {
			return
		}
		// t.Context is already canceled here.
		root := NewRootCommand("test", &cmdutil.IOStreams{In: strings.NewReader(""), Out: &bytes.Buffer{}, ErrOut: &bytes.Buffer{}})
		root.SetArgs([]string{"secrets", "secret", "delete", name, "--yes"})
		if err := root.Execute(); err != nil {
			t.Logf("delete %s by hand if it exists: %v", name, err)
		}
	})

	must := func(t *testing.T, stdin string, args ...string) string {
		t.Helper()
		out, err := runLive(t, stdin, args...)
		if err != nil {
			t.Fatalf("%s: %v", strings.Join(args, " "), err)
		}

		return out
	}
	wantValue := func(t *testing.T, want string, args ...string) {
		t.Helper()
		if got := must(t, "", append([]string{"secrets", "secret", "access", name}, args...)...); got != want {
			t.Fatalf("access %v: got %q, want %q", args, got, want)
		}
	}
	wantError := func(t *testing.T, want, stdin string, args ...string) {
		t.Helper()
		if _, err := runLive(t, stdin, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: want an error with %q, got %v", strings.Join(args, " "), want, err)
		}
	}
	description := func(t *testing.T) string {
		t.Helper()
		var s struct {
			Description string `json:"description"`
		}
		if err := json.Unmarshal([]byte(must(t, "", "-o", "json", "secrets", "secret", "get", name)), &s); err != nil {
			t.Fatal(err)
		}

		return s.Description
	}

	// Each step depends on the previous ones.
	for _, step := range []struct {
		name string
		run  func(t *testing.T)
	}{
		{"secret create", func(t *testing.T) {
			out := must(t, first, "secrets", "secret", "create", "--name", name, "--description", "temporary", "--value-file", "-")
			if !strings.Contains(out, name) || strings.Contains(out, "first") {
				t.Fatalf("want metadata without the value:\n%s", out)
			}
		}},
		{"secret create: name is taken", func(t *testing.T) {
			wantError(t, "already exists", "x", "secrets", "secret", "create", "--name", name, "--value-file", "-")
			wantValue(t, first)
			if got := description(t); got != "temporary" {
				t.Fatalf("the description changed to %q", got)
			}
		}},
		{"secret list", func(t *testing.T) {
			// The output is not logged: it has names of other secrets.
			if !strings.Contains(must(t, "", "secrets", "secret", "list"), name) {
				t.Fatal("the new secret is not in the list")
			}
		}},
		{"secret get", func(t *testing.T) {
			if got := description(t); got != "temporary" {
				t.Fatalf("got description %q", got)
			}
		}},
		{"secret access", func(t *testing.T) { wantValue(t, first) }},
		{"secret access --file", func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "value")
			wantValue(t, "", "--file", file)
			if data, err := os.ReadFile(file); err != nil || string(data) != first {
				t.Fatalf("got %q, %v", data, err)
			}
		}},
		{"secret update", func(t *testing.T) {
			must(t, "", "secrets", "secret", "update", name, "--description", "changed")
			if got := description(t); got != "changed" {
				t.Fatalf("got description %q", got)
			}
			wantValue(t, first)
		}},
		{"secret update: clear the description", func(t *testing.T) {
			must(t, "", "secrets", "secret", "update", name, "--description", "")
			if got := description(t); got != "" {
				t.Fatalf("got description %q", got)
			}
		}},
		{"version create", func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "value")
			if err := os.WriteFile(file, []byte(second), 0o600); err != nil {
				t.Fatal(err)
			}
			must(t, "", "secrets", "version", "create", "-s", name, "--value-file", file)
			wantValue(t, second)
		}},
		{"version create --no-activate", func(t *testing.T) {
			must(t, third, "secrets", "version", "create", "-s", name, "--value-file", "-", "--no-activate")
			wantValue(t, second)
		}},
		{"version list, access --version, activate", func(t *testing.T) {
			var versions []struct {
				ID      uint64 `json:"version_id"`
				Current bool   `json:"is_current"`
			}
			if err := json.Unmarshal([]byte(must(t, "", "-o", "json", "secrets", "version", "list", "-s", name)), &versions); err != nil {
				t.Fatal(err)
			}
			if len(versions) != 3 || versions[0].Current || !versions[1].Current || versions[2].Current {
				t.Fatalf("want 3 versions, the second is current: %+v", versions)
			}
			for i, want := range []string{third, second, first} {
				wantValue(t, want, "--version", fmt.Sprint(versions[i].ID))
			}
			must(t, "", "secrets", "version", "activate", "-s", name, fmt.Sprint(versions[2].ID))
			wantValue(t, first)
		}},
		{"secret delete: needs confirmation", func(t *testing.T) {
			wantError(t, "--yes", "", "secrets", "secret", "delete", name)
			wantValue(t, first)
		}},
		{"secret delete", func(t *testing.T) {
			must(t, "", "secrets", "secret", "delete", name, "--yes")
			deleted = true
			wantError(t, "(NOT_FOUND)", "", "secrets", "secret", "get", name)
			wantError(t, "(NOT_FOUND)", "", "secrets", "secret", "access", name)
		}},
	} {
		if !t.Run(step.name, step.run) {
			break
		}
	}
}
