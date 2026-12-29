package c17

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"karsis/diag"
	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/target"
	"karsis/targets/shared"
)

func init() {
	target.Register(&Backend{})
}

// Backend implements target.Backend and target.Toolchain for ISO C17.
type Backend struct{}

func (b *Backend) Profile() target.Profile {
	return target.Profile{
		Name:                     "c17",
		Aliases:                  []string{"c", "c23"},
		IsLowLevel:               true,
		SupportsMetal:            true,
		SupportsSecretCT:         true,
		SupportsKarex:            true,
		SupportsStreams:          true,
		SupportsLibExport:        true,
		HasGarbageCollector:      false,
		RequiresMonomorphization: true,
		Metrics:                  sema.DefaultAMD64Metrics,
		ReservedKeywords:         syntax.ReservedCCPP,
		ReservedPrefixes:         []string{"KARSIS", "_"},
	}
}

func (b *Backend) CoreDefs() target.CoreDefs     { return coreDefs{} }
func (b *Backend) Stdlib() target.StdlibProvider { return stdlibProvider{} }

func (b *Backend) Validate(prog *ir.Program, opts target.EmitOptions) []diag.Diagnostic {
	_ = prog
	if opts.Target != "" {
		t := strings.ToLower(opts.Target)
		supported := strings.Contains(t, "x86_64") || strings.Contains(t, "amd64") ||
			strings.Contains(t, "aarch64") || strings.Contains(t, "arm64") ||
			strings.Contains(t, "riscv64") || strings.Contains(t, "riscv")
		if !supported {
			return []diag.Diagnostic{{
				Severity: diag.Error,
				Category: "target",
				Message:  fmt.Sprintf("unsupported target triple %q for c17 backend (supported: x86_64/amd64, aarch64/arm64, riscv64/riscv)", opts.Target),
			}}
		}
	}
	return nil
}

func toOptions(opts target.EmitOptions) Options {
	return Options{
		Mode:        opts.Mode,
		MaxStreams:  opts.MaxStreams,
		MaxCPUs:     opts.MaxCPUs,
		MaxFDs:      opts.MaxFDs,
		Hardened:    opts.Hardened,
		SelfTest:    opts.SelfTest,
		Metal:       opts.Metal,
		Target:      opts.Target,
		PointerTags: opts.PointerTags,
	}
}

func (b *Backend) EmitSingle(prog *ir.Program, opts target.EmitOptions) (*target.ArtifactSet, error) {
	if prog == nil || prog.Checked == nil {
		return nil, fmt.Errorf("c17: nil checked program")
	}
	out := GenerateIR(prog, toOptions(opts))
	as := &target.ArtifactSet{}
	srcName := "main.c"
	if opts.Mode == "lib" && opts.LibName != "" {
		srcName = opts.LibName + ".c"
	}
	as.Add(srcName, "source", out.MainC)
	as.Add("karsis_runtime.h", "runtime", out.RuntimeH)
	as.Add("karsis_runtime.c", "runtime", out.RuntimeC)
	ctAsmName, _ := RuntimeCTForTarget(opts.Target)
	as.Add(ctAsmName, "asm", out.CTAsmS)
	if out.SecretC != "" {
		as.Add("secret.c", "secret", out.SecretC)
	}
	if out.ExportH != "" {
		hdrName := opts.BaseName + ".h"
		if opts.LibName != "" {
			hdrName = opts.LibName + ".h"
		}
		as.Add(hdrName, "header", out.ExportH)
	}
	return as, nil
}

func (b *Backend) EmitPackage(prog *ir.Program, opts target.EmitOptions) (*target.ArtifactSet, error) {
	if prog == nil || prog.Checked == nil {
		return nil, fmt.Errorf("c17: nil checked program")
	}
	po := GeneratePackageIR(prog, toOptions(opts))
	as := &target.ArtifactSet{}
	rel := shared.DecodePkgRelPath(prog.Checked.PkgPath, prog.PkgName)
	as.Add("include/karsis/"+rel+".h", "header", po.HeaderH)
	as.Add("src/karsis/"+rel+".c", "source", po.SourceC)
	if po.SecretC != "" {
		as.Add("src/karsis/"+rel+"_secret.c", "secret", po.SecretC)
	}
	return as, nil
}

// Build compiles emitted C17 artifacts into a native binary using gcc.
func (b *Backend) Build(artifacts *target.ArtifactSet, outDir, outBin string, opts target.EmitOptions, hasSecret bool) error {
	var cFiles []string
	var rtC, asmFile string
	incDir := outDir
	if opts.Mode == "app" || opts.Mode == "lib" {
		incDir = filepath.Join(outDir, "include", "karsis")
	}
	for _, f := range artifacts.Files {
		full := filepath.Join(outDir, filepath.FromSlash(f.RelPath))
		switch f.Kind {
		case "source", "secret":
			cFiles = append(cFiles, full)
		case "runtime":
			if strings.HasSuffix(f.RelPath, ".c") {
				rtC = full
			}
		case "asm":
			asmFile = full
		}
	}

	gccArgs := []string{
		pickC23StdFlag(), "-O3",
		"-fno-delete-null-pointer-checks",
		fmt.Sprintf("-DKARSIS_MAX_CPUS=%d", opts.MaxCPUs),
		fmt.Sprintf("-DKARSIS_MAX_FDS=%d", opts.MaxFDs),
		"-I" + incDir,
	}
	if gccSupportsFlag("-fno-shrink-wrap") {
		gccArgs = append(gccArgs, "-fno-shrink-wrap")
	}
	if opts.Metal {
		metalFlags := []string{"-DKARSIS_METAL", "-ffreestanding"}
		if isX86Target(opts.Target) {
			metalFlags = append(metalFlags, "-mno-red-zone")
		}
		gccArgs = append(metalFlags, gccArgs...)
	}
	if hasSecret {
		candidates := []string{"-fno-builtin", "-fno-tree-loop-distribute-patterns", "-fno-lto", "-fzero-call-used-regs=all", "-ftrivial-auto-var-init=zero"}
		if isX86Target(opts.Target) {
			candidates = append(candidates, "-mno-red-zone", "-fcf-protection=none", "-mindirect-branch=thunk", "-mfunction-return=thunk")
		}
		if opts.Mode == "lib" {
			candidates = append(candidates, "-ftls-model=initial-exec")
		}
		var secFlags []string
		for _, f := range candidates {
			if gccSupportsFlag(f) {
				secFlags = append(secFlags, f)
			}
		}
		gccArgs = append(secFlags, gccArgs...)
	}

	if opts.MaxStack > 0 {
		// Compile each translation unit separately so Clang (which writes a single
		// <out>.su per invocation) does not overwrite earlier TUs' .su files.
		suDir, err := os.MkdirTemp(outDir, ".karsis-su-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(suDir)

		allC := append([]string(nil), cFiles...)
		if rtC != "" {
			allC = append(allC, rtC)
		}
		var objs []string
		for i, cf := range allC {
			obj := filepath.Join(suDir, fmt.Sprintf("%d_%s.o", i, filepath.Base(cf)))
			cArgs := append([]string{"-fstack-usage"}, gccArgs...)
			cArgs = append(cArgs, "-c", cf, "-o", obj)
			cmd := exec.Command("gcc", cArgs...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("gcc failed: %w", err)
			}
			objs = append(objs, obj)
		}
		linkArgs := append([]string(nil), objs...)
		if asmFile != "" {
			linkArgs = append(linkArgs, asmFile)
		}
		if !opts.Metal {
			linkArgs = append(linkArgs, "-pthread", "-lm")
		}
		linkArgs = append(linkArgs, "-o", outBin)
		cmd := exec.Command("gcc", linkArgs...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("gcc failed: %w", err)
		}
		if err := checkStackBudget(suDir, outBin, allC, opts.MaxStack); err != nil {
			return err
		}
		return nil
	}

	gccArgs = append(gccArgs, cFiles...)
	if rtC != "" {
		gccArgs = append(gccArgs, rtC)
	}
	if asmFile != "" {
		gccArgs = append(gccArgs, asmFile)
	}
	if !opts.Metal {
		gccArgs = append(gccArgs, "-pthread", "-lm")
	}
	gccArgs = append(gccArgs, "-o", outBin)

	cmd := exec.Command("gcc", gccArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gcc failed: %w", err)
	}
	return nil
}

func pickC23StdFlag() string {
	for _, flag := range []string{"-std=gnu17", "-std=gnu11"} {
		cmd := exec.Command("gcc", flag, "-x", "c", "-E", "-")
		cmd.Stdin = strings.NewReader("")
		if err := cmd.Run(); err == nil {
			return flag
		}
	}
	return "-std=gnu11"
}

func gccSupportsFlag(flag string) bool {
	cmd := exec.Command("gcc", flag, "-Werror", "-x", "c", "-c", "-", "-o", os.DevNull)
	cmd.Stdin = strings.NewReader("int karsis_flag_probe(void){return 0;}\n")
	return cmd.Run() == nil
}

type coreDefs struct{}

func (coreDefs) TypeName(t *sema.Type) string {
	if t == nil {
		return "void"
	}
	g := &generator{typeDefs: make(map[string]bool)}
	return g.cType(t)
}

func (coreDefs) RuntimeArtifacts(opts target.EmitOptions) []target.Artifact {
	if opts.Mode == "app" || opts.Mode == "lib" {
		ctAsmName, ctAsmContent := RuntimeCTForTarget(opts.Target)
		return []target.Artifact{
			{RelPath: "include/karsis/karsis_runtime.h", Kind: "runtime", Content: RuntimeHeader},
			{RelPath: "src/karsis/karsis_runtime.c", Kind: "runtime", Content: RuntimeSource},
			{RelPath: "src/karsis/" + ctAsmName, Kind: "asm", Content: ctAsmContent},
		}
	}
	return nil
}

type stdlibProvider struct{}

func (stdlibProvider) SupportsModule(mod string) bool {
	return sema.IsStdModuleName(mod)
}

func (stdlibProvider) BridgeArtifacts(usedModules []string, opts target.EmitOptions) []target.Artifact {
	_ = usedModules
	_ = opts
	return nil
}
