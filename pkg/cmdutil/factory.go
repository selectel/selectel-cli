// Package cmdutil is the contract between the CLI core and product commands.
//
// A product receives a *Factory and pulls what it needs lazily: the session
// (authentication + endpoint discovery), the printer, IO streams. Nothing is
// resolved until a command actually runs, so `--help` and completion work
// without credentials.
package cmdutil

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/selectel/selectel-cli/pkg/auth"
	"github.com/selectel/selectel-cli/pkg/output"
	"golang.org/x/term"
)

// IOStreams groups the standard streams.
type IOStreams struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer
}

// System returns the process streams.
func System() *IOStreams {
	return &IOStreams{In: os.Stdin, Out: os.Stdout, ErrOut: os.Stderr}
}

// IsInteractive reports whether stdin is a terminal.
func (s *IOStreams) IsInteractive() bool {
	f, ok := s.In.(*os.File)

	return ok && term.IsTerminal(int(f.Fd()))
}

// Factory provides shared dependencies to commands.
type Factory struct {
	IO        *IOStreams
	Version   string
	UserAgent string

	// Session returns the authenticated session for the current invocation.
	Session func() (*auth.Session, error)

	// Printer returns the printer configured by --output.
	Printer func() (*output.Printer, error)
}

// Progressf prints a progress message to stderr, so stdout stays parseable.
func (f *Factory) Progressf(format string, args ...any) {
	fmt.Fprintf(f.IO.ErrOut, format+"\n", args...)
}

// WriteRaw writes data as is, bypassing the printer: to stdout, or to file
// (created with mode 0600) if it is set. It is for results that are a document
// or a value of their own, such as a kubeconfig.
func (f *Factory) WriteRaw(file string, data []byte) error {
	if file == "" {
		_, err := f.IO.Out.Write(data)

		return err
	}
	// Directories need the x bit; 0700 is owner-only.
	// nosemgrep: go.lang.correctness.permissions.file_permission.incorrect-default-permission
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}

	return os.WriteFile(file, data, 0o600)
}

// Confirm asks a yes/no question. With assumeYes it returns true at once.
// In a non-interactive session without assumeYes it fails, never guesses.
func (f *Factory) Confirm(assumeYes bool, format string, args ...any) error {
	if assumeYes {
		return nil
	}
	if !f.IO.IsInteractive() {
		return fmt.Errorf("refusing to proceed without confirmation in a non-interactive session; pass --yes")
	}
	fmt.Fprintf(f.IO.ErrOut, format+" [y/N]: ", args...)

	answer, err := bufio.NewReader(f.IO.In).ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	default:
		return fmt.Errorf("aborted")
	}
}
