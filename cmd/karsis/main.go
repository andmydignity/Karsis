package main

import (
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

	var (
		libFlag     = flag.Bool("lib", false, "build as an exported library even if main is present")
		backend     = flag.String("backend", "c17", "target backend ("+strings.Join(target.List(), "|")+")")
		outDir      = flag.String("out-dir", "", "output directory for generated artifacts")
		triple      = flag.String("target", "x86_64-linux-gnu", "target triple")
		metal       = flag.Bool("metal", false, "enable bare-metal mode")
		maxStreams  = flag.Int("max-streams", 64, "max simultaneously live stream producers")
		maxCPUs     = flag.Int("max-cpus", 1, "static core count for <metal> (1..UINT32_MAX-1)")
		maxFDs      = flag.Int("max-fds", 256, "static descriptor table size for <fs>/<net>")
		maxStack    = flag.Int("max-stack", 0, "fail build if worst-case static stack exceeds N bytes (0 = disabled)")
		hardened    = flag.Bool("hardened-checks", false, "enable hardened runtime checks")
		selfTest    = flag.String("self-test", "off", "emit compile-time/runtime self-test: on|off")
		pointerTags = flag.String("pointer-tags", "none", "pointer tag stripping mode: none|tbi|lam48|lam57|uai")
		libName     = flag.String("lib-name", "", "library name prefix for --lib")
		buildBin    = flag.String("o", "", "optional path to compile generated output via target toolchain")
		emitOnly    = flag.Bool("emit-c", false, "only emit artifacts without invoking native toolchain")
	)
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: karsis [flags] <file.krs|file.krx|dir>")
		fmt.Fprintln(os.Stderr, "       karsis get <module>[@<version>]")
		fmt.Fprintln(os.Stderr, "       karsis tidy")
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
