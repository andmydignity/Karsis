package main

import (
	"encoding/json"
	"errors"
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

func isBoolFlag(fs *flag.FlagSet, name string) bool {
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag()
}

func parseArgs(fs *flag.FlagSet, raw []string) ([]string, error) {
	var pos []string
	i := 0
	for i < len(raw) {
		arg := raw[i]
		if arg == "--" {
			pos = append(pos, raw[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			pos = append(pos, arg)
			i++
			continue
		}
		trimmed := strings.TrimPrefix(arg, "--")
		if len(trimmed) == len(arg) {
			trimmed = strings.TrimPrefix(arg, "-")
		}
		name, _, hasEq := strings.Cut(trimmed, "=")
		n := 1
		if !hasEq && fs.Lookup(name) != nil && !isBoolFlag(fs, name) && i+1 < len(raw) {
			n = 2
		}
		if err := fs.Parse(raw[i : i+n]); err != nil {
			return nil, err
		}
		i += n
	}
	return pos, nil
}

func main() {
	fs := flag.NewFlagSet("karsis-lint", flag.ContinueOnError)
	backendName := fs.String("backend", "c17", "target backend for target-aware lints ("+strings.Join(target.List(), ", ")+")")
	triple := fs.String("target", "x86_64-linux-gnu", "target triple for backend validation")
	metal := fs.Bool("metal", false, "enable bare-metal mode")
	asJSON := fs.Bool("json", false, "emit diagnostics as a JSON array (for editors/Neovim)")
	failOnWarning := fs.Bool("fail-on-warning", false, "exit non-zero if any warnings are emitted")
	args, err := parseArgs(fs, os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		os.Exit(2)
	}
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
