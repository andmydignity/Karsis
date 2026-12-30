package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"karsis/diag"
	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/target"
)

// Options configures a compilation run.
type Options struct {
	Input       string
	Mode        string // "single", "app", "lib"
	BackendName string // e.g. "c17"
	OutDir      string
	Target      string
	Metal       bool
	MaxStreams  int
	MaxCPUs     int
	MaxFDs      int
	MaxStack    int
	Hardened    bool
	SelfTest    bool
	PointerTags string // "none", "tbi", "lam48", "lam57", "uai"
	LibName     string
	BuildBin    string
	EmitOnly    bool
}

// Result holds the outcome of a compilation run.
type Result struct {
	OutDir     string
	Mode       string
	Artifacts  *target.ArtifactSet
	HasSecret  bool
	PkgCount   int
	FileCount  int
	DiagBag    diag.Bag
	IRPrograms []*ir.Program
}

func mangleLibPrefix(name string) string {
	return fmt.Sprintf("%d%s", len(name), name)
}

func validateOptions(opts Options) error {
	if opts.Mode != "" && opts.Mode != "single" && opts.Mode != "app" && opts.Mode != "lib" {
		return fmt.Errorf("invalid --mode=%q (expected empty/auto, single, app, or lib)", opts.Mode)
	}
	switch opts.PointerTags {
	case "none", "tbi", "lam48", "lam57", "uai":
	default:
		return fmt.Errorf("invalid --pointer-tags=%q (expected none, tbi, lam48, lam57, or uai)", opts.PointerTags)
	}
	if opts.MaxStreams < 1 {
		return fmt.Errorf("--max-streams must be >= 1")
	}
	if opts.MaxCPUs < 1 || uint64(opts.MaxCPUs) >= 0xFFFFFFFF {
		return fmt.Errorf("--max-cpus must be in range [1, UINT32_MAX-1]")
	}
	if opts.MaxFDs < 1 {
		return fmt.Errorf("--max-fds must be >= 1")
	}
	return nil
}

func validateAndEmit(backend target.Backend, res *Result, prog *sema.CheckedProgram, emitOpts target.EmitOptions, single bool) error {
	if prog.HasSecret {
		res.HasSecret = true
	}
	irProg := ir.Lower(prog, res.IRPrograms...)
	res.IRPrograms = append(res.IRPrograms, irProg)
	for _, d := range backend.Validate(irProg, emitOpts) {
		res.DiagBag.Add(d)
	}
	if res.DiagBag.HasErrors() {
		return fmt.Errorf("target validation failed")
	}
	if single {
		as, err := backend.EmitSingle(irProg, emitOpts)
		if err != nil {
			return err
		}
		res.Artifacts = as
		return nil
	}
	po, err := backend.EmitPackage(irProg, emitOpts)
	if err != nil {
		return err
	}
	res.Artifacts.Files = append(res.Artifacts.Files, po.Files...)
	return nil
}

func buildIfRequested(backend target.Backend, res *Result, dir string, opts Options, emitOpts target.EmitOptions) error {
	res.OutDir = dir
	if err := WriteArtifacts(dir, res.Artifacts); err != nil {
		return err
	}
	if opts.BuildBin != "" && !opts.EmitOnly {
		tc, ok := backend.(target.Toolchain)
		if !ok {
			return fmt.Errorf("target backend %q does not support building a native binary", backend.Profile().Name)
		}
		if err := tc.Build(res.Artifacts, dir, opts.BuildBin, emitOpts, res.HasSecret); err != nil {
			return err
		}
	}
	return nil
}

// Run executes the full compile pipeline: parse -> check -> IR lower -> target validate/emit -> optional build.
func Run(opts Options) (*Result, error) {
	info, err := os.Stat(opts.Input)
	if err != nil {
		return nil, err
	}
	if err := validateOptions(opts); err != nil {
		return nil, err
	}

	backendName := opts.BackendName
	if backendName == "" {
		backendName = "c17"
	}
	backend, err := target.Get(backendName)
	if err != nil {
		return nil, err
	}

	var libPref string
	if opts.LibName != "" {
		if !syntax.IsValidIdent(opts.LibName) {
			return nil, fmt.Errorf("invalid --lib-name %q", opts.LibName)
		}
		libPref = mangleLibPrefix(opts.LibName)
	}

	effectiveMode := opts.Mode
	if effectiveMode == "" {
		if info.IsDir() {
			effectiveMode = "app"
		} else {
			effectiveMode = "single"
		}
	} else if effectiveMode == "single" && info.IsDir() {
		effectiveMode = "app"
	}

	emitOpts := target.EmitOptions{
		Mode:        effectiveMode,
		Target:      opts.Target,
		LibName:     opts.LibName,
		MaxStreams:  opts.MaxStreams,
		MaxCPUs:     opts.MaxCPUs,
		MaxFDs:      opts.MaxFDs,
		MaxStack:    opts.MaxStack,
		Hardened:    opts.Hardened,
		SelfTest:    opts.SelfTest,
		Metal:       opts.Metal,
		PointerTags: opts.PointerTags,
	}

	res := &Result{Artifacts: &target.ArtifactSet{}}
	diagErr := func(err error) (*Result, error) {
		if res.DiagBag.HasErrors() {
			return res, err
		}
		return nil, err
	}

	res.Mode = effectiveMode
	// ---- Multi-package project mode (--mode=app|lib) -----------------------
	if effectiveMode == "app" || effectiveMode == "lib" {
		rootPkgDir := opts.Input
		if !info.IsDir() {
			rootPkgDir = filepath.Dir(opts.Input)
		}
		projectRoot := rootPkgDir
		if foundRoot, ok := FindProjectRoot(rootPkgDir); ok {
			projectRoot = foundRoot
		}

		modInfo, modFound, err := ParseKarsisMod(projectRoot)
		if err != nil {
			return nil, err
		}
		if effectiveMode == "lib" {
			if !modFound || modInfo.Name == "" {
				return nil, fmt.Errorf("--mode=lib requires karsis.mod with a valid 'name' directive")
			}
			if libPref == "" {
				libPref = mangleLibPrefix(modInfo.Name)
			}
		} else if modFound && modInfo.Name != "" && libPref == "" {
			libPref = mangleLibPrefix(modInfo.Name)
		}

		if err := VerifyLockfile(projectRoot, modInfo.Requires); err != nil {
			return nil, err
		}

		loader := NewPkgLoader(projectRoot, effectiveMode, libPref, opts.Metal, opts.MaxStreams, opts.Hardened, true)
		if rootPkgDir != projectRoot {
			loader.LocalRoot = rootPkgDir
		}
		loader.DiagBag = &res.DiagBag
		absRoot, _ := filepath.Abs(projectRoot)
		absPkg, _ := filepath.Abs(rootPkgDir)
		rel, rErr := filepath.Rel(absRoot, absPkg)
		rootImpKey := "main"
		rootPkgName := "main"
		if rErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			rootImpKey = filepath.ToSlash(rel)
			rootPkgName = filepath.Base(absPkg)
		} else if modFound && modInfo.Name != "" && effectiveMode == "lib" {
			rootPkgName = modInfo.Name
			rootImpKey = modInfo.Name
			if isDir(filepath.Join(rootPkgDir, modInfo.Name)) {
				rootImpKey = "__root__"
			}
		} else if isDir(filepath.Join(projectRoot, "main")) {
			rootImpKey = "__root__"
		}
		if err := loader.LoadDir(rootPkgDir, rootImpKey, rootPkgName); err != nil {
			return diagErr(err)
		}

		dir := opts.OutDir
		if dir == "" {
			dir = filepath.Join(projectRoot, "build")
		}
		res.PkgCount = len(loader.Order)

		// Emit core runtime artifacts
		res.Artifacts.Files = append(res.Artifacts.Files, backend.CoreDefs().RuntimeArtifacts(emitOpts)...)

		for _, prog := range loader.Order {
			if err := validateAndEmit(backend, res, prog, emitOpts, false); err != nil {
				return diagErr(err)
			}
		}

		if err := buildIfRequested(backend, res, dir, opts, emitOpts); err != nil {
			return nil, err
		}
		return res, nil
	}

	// ---- Single-file / single-dir mode (--mode=single) ---------------------
	files, hasKrx, err := ListPackageFiles(opts.Input, opts.Metal)
	if err != nil {
		return nil, err
	}
	res.FileCount = len(files)

	astFiles, err := parseFilesDiag(files, &res.DiagBag)
	if err != nil {
		return diagErr(err)
	}

	chkOpts := sema.Options{
		Mode:       effectiveMode,
		LibPrefix:  libPref,
		Metal:      opts.Metal,
		IsKarex:    hasKrx,
		MaxStreams: opts.MaxStreams,
		Hardened:   opts.Hardened,
		VRACheck:   true,
	}
	prog, cerrs := sema.Check(astFiles, chkOpts)
	if len(cerrs) > 0 {
		for _, ce := range cerrs {
			cat := "type"
			if strings.HasPrefix(ce.Msg, "VRA:") {
				cat = "vra"
			}
			reportErr(&res.DiagBag, cat, ce.Pos, ce.Msg)
		}
		return res, fmt.Errorf("semantic checking failed")
	}

	emitOpts.BaseName = strings.TrimSuffix(filepath.Base(files[0]), filepath.Ext(files[0]))
	if err := validateAndEmit(backend, res, prog, emitOpts, true); err != nil {
		return diagErr(err)
	}

	dir := opts.OutDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(files[0]), "build_"+emitOpts.BaseName)
	}
	if err := buildIfRequested(backend, res, dir, opts, emitOpts); err != nil {
		return nil, err
	}
	return res, nil
}

// WriteArtifacts persists an in-memory ArtifactSet under outDir.
func WriteArtifacts(outDir string, as *target.ArtifactSet) error {
	for _, f := range as.Files {
		full := filepath.Join(outDir, filepath.FromSlash(f.RelPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return fmt.Errorf("error creating %s: %w", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			return fmt.Errorf("error writing %s: %w", full, err)
		}
	}
	return nil
}
