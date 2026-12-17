// Package output renders command results as table, JSON or YAML.
//
// Commands hand over the raw API object (used for json/yaml, so scripts see
// the full API payload with its field names) and a Table view for humans.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"gopkg.in/yaml.v3"
)

// Format is an output format.
type Format string

const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"
	FormatYAML  Format = "yaml"
)

// Formats lists the supported formats.
var Formats = []Format{FormatTable, FormatJSON, FormatYAML}

// ParseFormat validates a format name.
func ParseFormat(s string) (Format, error) {
	for _, f := range Formats {
		if string(f) == strings.ToLower(s) {
			return f, nil
		}
	}

	return "", fmt.Errorf("unknown output format %q, supported: table, json, yaml", s)
}

// Table is a human-oriented view of a result.
type Table struct {
	Headers []string
	Rows    [][]string
}

// AddRow appends a row, stringifying values.
func (t *Table) AddRow(values ...any) {
	row := make([]string, len(values))
	for i, v := range values {
		row[i] = Stringify(v)
	}
	t.Rows = append(t.Rows, row)
}

// KV builds a two-column "field / value" table, handy for a single object.
func KV(pairs ...any) *Table {
	t := &Table{Headers: []string{"FIELD", "VALUE"}}
	for i := 0; i+1 < len(pairs); i += 2 {
		t.AddRow(pairs[i], pairs[i+1])
	}

	return t
}

// Printer writes results in the selected format.
type Printer struct {
	Out    io.Writer
	Format Format
}

// Print writes data. table is called only for the table format; if it is
// nil, data is printed as YAML instead.
func (p *Printer) Print(data any, table func() *Table) error {
	switch p.Format {
	case FormatJSON:
		enc := json.NewEncoder(p.Out)
		enc.SetIndent("", "  ")

		return enc.Encode(data)
	case FormatYAML:
		return writeYAML(p.Out, data)
	case FormatTable:
		fallthrough
	default:
		if table == nil {
			return writeYAML(p.Out, data)
		}

		return writeTable(p.Out, table())
	}
}

func writeTable(w io.Writer, t *Table) error {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	if len(t.Headers) > 0 {
		fmt.Fprintln(tw, strings.Join(t.Headers, "\t"))
	}
	for _, r := range t.Rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}

	return tw.Flush()
}

// writeYAML goes through JSON so that YAML keys match the API (json tags)
// and keeps the field order of the structs.
func writeYAML(w io.Writer, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return err
	}
	resetStyle(&node)
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	if err := enc.Encode(&node); err != nil {
		return err
	}

	return enc.Close()
}

// resetStyle drops the flow/quoted style inherited from JSON.
func resetStyle(n *yaml.Node) {
	n.Style = 0
	for _, c := range n.Content {
		resetStyle(c)
	}
}

// Stringify renders common value kinds for tables.
func Stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		if x == "" {
			return "-"
		}

		return x
	case *string:
		if x == nil {
			return "-"
		}

		return Stringify(*x)
	case bool:
		if x {
			return "yes"
		}

		return "no"
	case *bool:
		if x == nil {
			return "-"
		}

		return Stringify(*x)
	case *int64:
		if x == nil {
			return "-"
		}

		return fmt.Sprint(*x)
	case time.Time:
		if x.IsZero() {
			return "-"
		}

		return x.UTC().Format(time.RFC3339)
	case *time.Time:
		if x == nil {
			return "-"
		}

		return Stringify(*x)
	case []string:
		if len(x) == 0 {
			return "-"
		}

		return strings.Join(x, ",")
	case fmt.Stringer:
		return x.String()
	default:
		s := fmt.Sprint(v)
		if s == "" {
			return "-"
		}

		return s
	}
}
