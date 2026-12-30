package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"karsis/compiler"
	"karsis/target"
	_ "karsis/targets/c17"
	_ "karsis/targets/ts"
)

func main() {
	if len(os.Args) >= 2 && (os.Args[1] == "get" || os.Args[1] == "tidy") {
		runModCmd(os.Args[1], os.Args[2:])
		return
	}

	fs := flag.NewFlagSet("karsis", flag.ContinueOnError)
	var (
		libFlag     = fs.Bool("lib", false, "build as an exported library even if main is present")
		backend     = fs.String("backend", "c17", "target backend ("+strings.Join(target.List(), "|")+")")
		outDir      = fs.String("out-dir", "", "output directory for generated artifacts")
		triple      = fs.String("target", "x86_64-linux-gnu", "target triple")
		metal       = fs.Bool("metal", false, "enable bare-metal mode")
		maxStreams  = fs.Int("max-streams", 64, "max simultaneously live stream producers")
		maxCPUs     = fs.Int("max-cpus", 1, "static core count for <metal> (1..UINT32_MAX-1)")
		maxFDs      = fs.Int("max-fds", 256, "static descriptor table size for <fs>/<net>")
		maxStack    = fs.Int("max-stack", 0, "fail build if worst-case static stack exceeds N bytes (0 = disabled)")
		hardened    = fs.Bool("hardened-checks", false, "enable hardened runtime checks")
		selfTest    = fs.String("self-test", "off", "emit compile-time/runtime self-test: on|off")
		pointerTags = fs.String("pointer-tags", "none", "pointer tag stripping mode: none|tbi|lam48|lam57|uai")
		libName     = fs.String("lib-name", "", "library name prefix for --lib")
		buildBin    = fs.String("o", "", "optional path to compile generated output via target toolchain")
		emitOnly    = fs.Bool("emit-c", false, "only emit artifacts without invoking native toolchain")
	)
	fs.Usage = func() {
		printUsage(fs)
	}
	args, err := parseArgs(fs, os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		os.Exit(2)
	}

	if len(args) == 0 {
		printUsage(fs)
		os.Exit(2)
	}
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "error: expected exactly 1 input file or directory, got %d\n", len(args))
		printUsage(fs)
		os.Exit(2)
	}
	if *selfTest != "on" && *selfTest != "off" {
		fmt.Fprintf(os.Stderr, "error: invalid --self-test=%q (expected on or off)\n", *selfTest)
		os.Exit(1)
	}

	effMode := ""
	if *libFlag {
		effMode = "lib"
	}
	res, err := compiler.Run(compiler.Options{
		Input:       args[0],
		Mode:        effMode,
		BackendName: *backend,
		OutDir:      *outDir,
		Target:      *triple,
		Metal:       *metal,
		MaxStreams:  *maxStreams,
		MaxCPUs:     *maxCPUs,
		MaxFDs:      *maxFDs,
		MaxStack:    *maxStack,
		Hardened:    *hardened,
		SelfTest:    *selfTest == "on",
		PointerTags: *pointerTags,
		LibName:     *libName,
		BuildBin:    *buildBin,
		EmitOnly:    *emitOnly,
	})
	if res != nil {
		for _, d := range res.DiagBag.Items {
			fmt.Fprintln(os.Stderr, d)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	if res.PkgCount > 0 {
		fmt.Printf("transpiled %d package(s) -> %s (mode=%s, backend=%s, target=%s)\n", res.PkgCount, res.OutDir, res.Mode, *backend, *triple)
	} else {
		fmt.Printf("transpiled %d file(s) -> %s (backend=%s, target=%s)\n", res.FileCount, res.OutDir, *backend, *triple)
	}
	if *buildBin != "" && !*emitOnly {
		fmt.Printf("built %s\n", *buildBin)
	}
}

func printUsage(fs *flag.FlagSet) {
	fmt.Fprintln(fs.Output(), "usage: karsis [flags] <file.krs|file.krx|dir>")
	fmt.Fprintln(fs.Output(), "       karsis get <module>[@<version>]")
	fmt.Fprintln(fs.Output(), "       karsis tidy")
	fs.PrintDefaults()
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

func runModCmd(sub string, args []string) {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	root, ok := compiler.FindProjectRoot(cwd)
	if !ok {
		fmt.Fprintf(os.Stderr, "error: no karsis.mod found in %s or any parent directory\n", cwd)
		os.Exit(1)
	}
	switch sub {
	case "get":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "usage: karsis get <module>[@<version>]")
			os.Exit(2)
		}
		entry, err := compiler.GetPackage(root, args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(1)
		}
		fmt.Printf("fetched %s@%s -> deps/%s (sha256:%s)\n", entry.Module, entry.Version, entry.Module, entry.Hash[:12])
	case "tidy":
		if len(args) != 0 {
			fmt.Fprintln(os.Stderr, "usage: karsis tidy")
			os.Exit(2)
		}
		entries, err := compiler.Tidy(root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(1)
		}
		fmt.Printf("updated karsis.lock (%d module(s))\n", len(entries))
	}
}
