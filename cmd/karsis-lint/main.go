package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"karsis/analysis"
	"karsis/compiler"
	"karsis/diag"
	"karsis/ir"
	"karsis/target"
	_ "karsis/targets/c17"
	_ "karsis/targets/ts"
)

type jsonDiag struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity string `json:"severity"`
	Code     string `json:"code,omitempty"`
	Category string `json:"category,omitempty"`
	Message  string `json:"message"`
}

func hasErrors(diags []diag.Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == diag.Error {
			return true
		}
	}
	return false
}

func emitDiags(diags []diag.Diagnostic, asJSON, failOnWarning bool) int {
	diag.Sort(diags)

	exitCode := 0
	for _, d := range diags {
		if d.Severity == diag.Error || (failOnWarning && d.Severity == diag.Warning) {
			exitCode = 1
		}
	}

	if asJSON {
		out := make([]jsonDiag, 0, len(diags))
		for _, d := range diags {
			out = append(out, jsonDiag{
				File:     d.Pos.File,
				Line:     d.Pos.Line,
				Col:      d.Pos.Column,
				Severity: d.Severity.String(),
				Code:     d.Code,
				Category: d.Category,
				Message:  diag.StripClause(d.Message),
			})
		}
		enc := json.NewEncoder(os.Stdout)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(os.Stderr, "error encoding JSON diagnostics: %v\n", err)
			return 1
		}
		return exitCode
	}

	for _, d := range diags {
		fmt.Println(d)
	}
	return exitCode
}

func main() {
	backendName := flag.String("backend", "c17", "target backend for target-aware lints ("+strings.Join(target.List(), ", ")+")")
	triple := flag.String("target", "x86_64-linux-gnu", "target triple for backend validation")
	metal := flag.Bool("metal", false, "enable bare-metal mode")
	asJSON := flag.Bool("json", false, "emit diagnostics as a JSON array (for editors/Neovim)")
	failOnWarning := flag.Bool("fail-on-warning", false, "exit non-zero if any warnings are emitted")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: karsis-lint [flags] <file.krs|file.krx|dir> [...]")
		os.Exit(2)
	}

	b, err := target.Get(*backendName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	var allDiags []diag.Diagnostic
	for _, p := range args {
		res, err := compiler.CheckPath(p, *metal)
		if res == nil && err != nil {
			allDiags = append(allDiags, diag.Diagnostic{
				Severity: diag.Error,
				Message:  err.Error(),
			})
			continue
		}

		for _, d := range res.Diags {
			if strings.HasPrefix(d.Message, "VRA:") {
				d.Category = "vra"
			}
			allDiags = append(allDiags, d)
		}
		if err != nil && len(res.Diags) == 0 {
			allDiags = append(allDiags, diag.Diagnostic{
				Severity: diag.Error,
				Message:  err.Error(),
			})
		}

		if res.Pkg != nil && !hasErrors(res.Diags) {
			irProg := ir.Lower(res.Pkg)
			allDiags = append(allDiags, b.Validate(irProg, target.EmitOptions{Metal: *metal, Target: *triple})...)
		}
		if len(res.Files) > 0 {
			allDiags = append(allDiags, analysis.RunAll(res.Pkg, res.Files)...)
		}
	}
	os.Exit(emitDiags(allDiags, *asJSON, *failOnWarning))
}
