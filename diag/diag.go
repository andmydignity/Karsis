package diag

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var clauseRefRe = regexp.MustCompile(`\s*\(Clause [^)]*\)`)

// StripClause removes trailing/inline "(Clause ...)" spec references from diagnostic messages.
func StripClause(msg string) string {
	return strings.TrimSpace(clauseRefRe.ReplaceAllString(msg, ""))
}

// Pos represents a single source location.
type Pos struct {
	File   string
	Line   int
	Column int
	Offset int
}

// String formats a Pos as file:line:col.
func (p Pos) String() string {
	if p.File == "" {
		return fmt.Sprintf("%d:%d", p.Line, p.Column)
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
}

// Span represents a half-open source range [Start, End).
type Span struct {
	Start Pos
	End   Pos
}

// IsValid reports whether the span has a starting position.
func (s Span) IsValid() bool {
	return s.Start.Line > 0
}

// Severity indicates the importance level of a diagnostic.
type Severity uint8

const (
	Error Severity = iota
	Warning
	Info
	Hint
)

func (s Severity) String() string {
	switch s {
	case Error:
		return "error"
	case Warning:
		return "warning"
	case Info:
		return "info"
	case Hint:
		return "hint"
	default:
		return "unknown"
	}
}

// Diagnostic is a structured compiler or linter diagnostic.
type Diagnostic struct {
	Code     string // e.g. "KRS-VRA001", "LINT-NAMING01"
	Category string // e.g. "lexer", "syntax", "type", "vra", "style"
	Severity Severity
	Pos      Pos
	Span     Span
	Message  string
	Clause   string // optional spec clause reference, e.g. ""
}

// Sort orders diagnostics deterministically by file, line, column, and message.
func Sort(diags []Diagnostic) {
	sort.Slice(diags, func(i, j int) bool {
		if diags[i].Pos.File != diags[j].Pos.File {
			return diags[i].Pos.File < diags[j].Pos.File
		}
		if diags[i].Pos.Line != diags[j].Pos.Line {
			return diags[i].Pos.Line < diags[j].Pos.Line
		}
		if diags[i].Pos.Column != diags[j].Pos.Column {
			return diags[i].Pos.Column < diags[j].Pos.Column
		}
		return diags[i].Message < diags[j].Message
	})
}

// Error implements the error interface using the standard file:line:col format.
func (d Diagnostic) Error() string {
	var b strings.Builder
	b.WriteString(d.Pos.String())
	b.WriteString(": ")
	if d.Category != "" && d.Severity == Error {
		b.WriteString(d.Category)
		b.WriteByte(' ')
	}
	b.WriteString(d.Severity.String())
	if d.Code != "" {
		fmt.Fprintf(&b, " [%s]", d.Code)
	}
	b.WriteString(": ")
	b.WriteString(StripClause(d.Message))
	return b.String()
}

// Bag collects diagnostics across passes.
type Bag struct {
	Items []Diagnostic
}

// Add appends a diagnostic to the bag.
func (b *Bag) Add(d Diagnostic) {
	b.Items = append(b.Items, d)
}

// HasErrors reports whether any diagnostic in the bag has Error severity.
func (b *Bag) HasErrors() bool {
	for _, d := range b.Items {
		if d.Severity == Error {
			return true
		}
	}
	return false
}
