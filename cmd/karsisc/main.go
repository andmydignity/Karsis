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
	var (
		mode        = flag.String("mode", "", "legacy override: single|app|lib (default: auto-detect)")
		libFlag     = flag.Bool("lib", false, "build as an exported library even if main is present")
		backend     = flag.String("backend", "c17", "target backend ("+strings.Join(target.List(), "|")+")")
		outDir      = flag.String("out-dir", "", "output directory for generated artifacts")
		triple      = flag.String("target", "x86_64-linux-gnu", "target triple")
		metal       = flag.Bool("metal", false, "enable bare-metal mode")
		maxStreams  = flag.Int("max-streams", 64, "max simultaneously live stream producers")
		maxCPUs     = flag.Int("max-cpus", 1, "static core count for <metal> (1..UINT32_MAX-1)")
		maxFDs      = flag.Int("max-fds", 256, "static descriptor table size for <fs>/<net>")
		maxStack    = flag.Int("max-stack", 0, "fail build if worst-case static stack exceeds N bytes (0 = disabled)")
		hardened    = flag.String("hardened-checks", "off", "enable hardened runtime checks: on|off")
		selfTest    = flag.String("self-test", "off", "emit compile-time/runtime self-test: on|off")
		verifier    = flag.String("verifier", "vra", "static verifier: vra|smt")
		pointerTags = flag.String("pointer-tags", "none", "pointer tag stripping mode: none|tbi|lam48|lam57|uai")
		libName     = flag.String("lib-name", "", "library name prefix for --mode=lib")
		buildBin    = flag.String("o", "", "optional path to compile generated output via target toolchain")
		emitOnly    = flag.Bool("emit-c", false, "only emit artifacts without invoking native toolchain")
	)
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: karsisc [flags] <file.krs|file.krx|dir>")
		os.Exit(2)
	}
	if *hardened != "on" && *hardened != "off" {
		fmt.Fprintf(os.Stderr, "error: invalid --hardened-checks=%q (expected on or off)\n", *hardened)
		os.Exit(1)
	}
	if *selfTest != "on" && *selfTest != "off" {
		fmt.Fprintf(os.Stderr, "error: invalid --self-test=%q (expected on or off)\n", *selfTest)
		os.Exit(1)
	}

	effMode := *mode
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
		Hardened:    *hardened == "on",
		SelfTest:    *selfTest == "on",
		Verifier:    *verifier,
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
