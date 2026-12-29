package diag_test

import (
	"testing"

	"karsis/diag"
)

func TestSortDiagnostics(t *testing.T) {
	diags := []diag.Diagnostic{
		{Pos: diag.Pos{File: "b.krs", Line: 1, Column: 1}, Message: "z"},
		{Pos: diag.Pos{File: "a.krs", Line: 2, Column: 1}, Message: "b"},
		{Pos: diag.Pos{File: "a.krs", Line: 1, Column: 5}, Message: "c"},
		{Pos: diag.Pos{File: "a.krs", Line: 1, Column: 2}, Message: "b"},
		{Pos: diag.Pos{File: "a.krs", Line: 1, Column: 2}, Message: "a"},
	}
	diag.Sort(diags)
	want := []string{
		"a.krs:1:2: error: a",
		"a.krs:1:2: error: b",
		"a.krs:1:5: error: c",
		"a.krs:2:1: error: b",
		"b.krs:1:1: error: z",
	}
	for i, w := range want {
		if got := diags[i].Error(); got != w {
			t.Fatalf("diags[%d] = %q, want %q", i, got, w)
		}
	}
}

func TestPosAndSpan(t *testing.T) {
	noFile := diag.Pos{Line: 3, Column: 7}
	if got := noFile.String(); got != "3:7" {
		t.Fatalf("Pos.String() = %q, want %q", got, "3:7")
	}
	withFile := diag.Pos{File: "main.krs", Line: 10, Column: 2}
	if got := withFile.String(); got != "main.krs:10:2" {
		t.Fatalf("Pos.String() = %q, want %q", got, "main.krs:10:2")
	}

	if (diag.Span{}).IsValid() {
		t.Fatal("expected zero Span to be invalid")
	}
	if !(diag.Span{Start: withFile}).IsValid() {
		t.Fatal("expected Span with Start.Line > 0 to be valid")
	}
}

func TestSeverityString(t *testing.T) {
	cases := []struct {
		sev  diag.Severity
		want string
	}{
		{diag.Error, "error"},
		{diag.Warning, "warning"},
		{diag.Info, "info"},
		{diag.Hint, "hint"},
		{diag.Severity(99), "unknown"},
	}
	for _, tc := range cases {
		if got := tc.sev.String(); got != tc.want {
			t.Fatalf("Severity(%d).String() = %q, want %q", tc.sev, got, tc.want)
		}
	}
}

func TestDiagnosticErrorAndBag(t *testing.T) {
	dErr := diag.Diagnostic{
		Category: "type",
		Severity: diag.Error,
		Code:     "KRS-001",
		Pos:      diag.Pos{File: "f.krs", Line: 4, Column: 9},
		Message:  "mismatch",
	}
	wantErr := "f.krs:4:9: type error [KRS-001]: mismatch"
	if got := dErr.Error(); got != wantErr {
		t.Fatalf("Error() = %q, want %q", got, wantErr)
	}

	dWarn := diag.Diagnostic{
		Category: "lint",
		Severity: diag.Warning,
		Pos:      diag.Pos{Line: 1, Column: 1},
		Message:  "unused",
	}
	wantWarn := "1:1: warning: unused"
	if got := dWarn.Error(); got != wantWarn {
		t.Fatalf("Error() = %q, want %q", got, wantWarn)
	}

	var bag diag.Bag
	if bag.HasErrors() {
		t.Fatal("empty bag should not have errors")
	}
	bag.Add(dWarn)
	if bag.HasErrors() {
		t.Fatal("bag with only warning should not have errors")
	}
	bag.Add(dErr)
	if !bag.HasErrors() {
		t.Fatal("bag with error diagnostic should report HasErrors() == true")
	}
}
