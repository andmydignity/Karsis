package main

import (
	"flag"
	"testing"
)

func TestR8ParseArgsSupportsTrailingFlags(t *testing.T) {
	fs := flag.NewFlagSet("karsis-lint", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	target := fs.String("target", "", "")
	args, err := parseArgs(fs, []string{"foo.krs", "--json", "--target", "x86_64-linux-gnu"})
	if err != nil {
		t.Fatalf("parseArgs failed: %v", err)
	}
	if !*asJSON {
		t.Fatalf("expected --json trailing flag to be parsed")
	}
	if *target != "x86_64-linux-gnu" {
		t.Fatalf("expected --target value 'x86_64-linux-gnu', got %q", *target)
	}
	if len(args) != 1 || args[0] != "foo.krs" {
		t.Fatalf("expected positional args [foo.krs], got %v", args)
	}
}
