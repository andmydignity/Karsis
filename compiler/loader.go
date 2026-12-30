package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"karsis/diag"
	"karsis/sema"
	"karsis/syntax"
)

type parserTok struct {
	path     string
	toks     []syntax.Token
	comments []syntax.Comment
}

// PkgLoader loads and checks a package DAG (reusable by karsis, linters, and LSP).
type PkgLoader struct {
	ProjectRoot string
	LocalRoot   string // optional secondary local import root (e.g. legacy karsis/code subdir)
	Mode        string
	LibPref     string
	Metal       bool
	MaxStreams  int
	Hardened    bool
	VRACheck    bool

	visiting map[string]bool
	dirToKey map[string]string // canonical abs dir -> canonical impKey
	Checked  map[string]*sema.CheckedProgram
	Files    map[string][]*syntax.File // cached parsed ASTs keyed by import key
	Order    []*sema.CheckedProgram    // topological order (deps first)
	DiagBag  *diag.Bag
}

// NewPkgLoader constructs a new package DAG loader.
func NewPkgLoader(projectRoot, mode, libPref string, metal bool, maxStreams int, hardened, vraCheck bool) *PkgLoader {
	return &PkgLoader{
		ProjectRoot: projectRoot,
		Mode:        mode,
		LibPref:     libPref,
		Metal:       metal,
		MaxStreams:  maxStreams,
		Hardened:    hardened,
		VRACheck:    vraCheck,
		visiting:    make(map[string]bool),
		dirToKey:    make(map[string]string),
		Checked:     make(map[string]*sema.CheckedProgram),
		Files:       make(map[string][]*syntax.File),
	}
}

// CheckResult holds the parsed ASTs, checked program, and diagnostics for a path.
type CheckResult struct {
	Pkg     *sema.CheckedProgram
	PkgName string
	Files   []*syntax.File
	Diags   []diag.Diagnostic
	Errs    []sema.Error
}

func reportErr(bag *diag.Bag, category string, pos syntax.Pos, msg string) {
	if bag == nil {
		return
	}
	bag.Add(diag.Diagnostic{
		Category: category,
		Severity: diag.Error,
		Pos:      diag.Pos{File: pos.File, Line: pos.Line, Column: pos.Column, Offset: pos.Offset},
		Message:  msg,
	})
}

func isStrictlyInside(root, target string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		if os.IsNotExist(err) {
			return true
		}
		return false
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return false
	}
	realRel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || realRel == "." || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func (l *PkgLoader) resolveImportDir(impPath string) (string, error) {
	if sema.IsStdModuleName(impPath) {
		return "", nil
	}
	if !isValidModulePath(impPath) {
		return "", fmt.Errorf("error: invalid import path %q", impPath)
	}
	if impPath == "deps" || strings.HasPrefix(impPath, "deps/") {
		return "", fmt.Errorf("error: import path %q must not start with \"deps/\" (import the module path directly)", impPath)
	}
	rel := filepath.FromSlash(impPath)
	localCand := filepath.Join(l.ProjectRoot, rel)
	depsCand := filepath.Join(l.ProjectRoot, "deps", rel)
	if !isStrictlyInside(l.ProjectRoot, localCand) || !isStrictlyInside(l.ProjectRoot, depsCand) || !isStrictlyInside(filepath.Join(l.ProjectRoot, "deps"), depsCand) {
		return "", fmt.Errorf("error: import path %q escapes project root", impPath)
	}

	localOK := isDir(localCand)
	depsOK := isDir(depsCand)
	if localOK && depsOK {
		return "", fmt.Errorf("error: ambiguous import %q exists in both project root and deps/", impPath)
	}
	if localOK {
		return localCand, nil
	}
	if depsOK {
		return depsCand, nil
	}
	if l.LocalRoot != "" && l.LocalRoot != l.ProjectRoot {
		altCand := filepath.Join(l.LocalRoot, rel)
		if isStrictlyInside(l.ProjectRoot, altCand) && isDir(altCand) {
			return altCand, nil
		}
	}
	return "", fmt.Errorf("error: cannot locate imported package %q under %s", impPath, l.ProjectRoot)
}

// LoadDir loads, parses, and checks dir and all its transitive dependencies.
func (l *PkgLoader) LoadDir(dir, impKey, defaultPkgName string) error {
	if _, done := l.Checked[impKey]; done {
		return nil
	}
	if l.visiting[impKey] {
		return fmt.Errorf("error: circular package import involving %q", impKey)
	}
	if l.dirToKey == nil {
		l.dirToKey = make(map[string]string)
	}
	canonDir := filepath.Clean(dir)
	if absDir, err := filepath.Abs(dir); err == nil {
		canonDir = filepath.Clean(absDir)
	}
	if realDir, err := filepath.EvalSymlinks(canonDir); err == nil {
		canonDir = filepath.Clean(realDir)
	}
	if prevKey, exists := l.dirToKey[canonDir]; exists && prevKey != impKey {
		if l.visiting[prevKey] {
			return fmt.Errorf("error: circular package import involving %q (alias of %q)", impKey, prevKey)
		}
		if prog, ok := l.Checked[prevKey]; ok {
			l.Checked[impKey] = prog
			if l.Files == nil {
				l.Files = make(map[string][]*syntax.File)
			}
			l.Files[impKey] = l.Files[prevKey]
			return nil
		}
	}
	l.dirToKey[canonDir] = impKey
	l.visiting[impKey] = true
	defer func() {
		delete(l.visiting, impKey)
		if _, ok := l.Checked[impKey]; !ok {
			delete(l.dirToKey, canonDir)
		}
	}()

	if l.Files == nil {
		l.Files = make(map[string][]*syntax.File)
	}
	bag := l.DiagBag
	if bag == nil {
		bag = &diag.Bag{}
	}

	files, hasKrx, err := ListPackageFiles(dir, l.Metal)
	if err != nil {
		return err
	}
	astFiles, err := parseFilesDiag(files, bag)
	if err != nil {
		return err
	}
	l.Files[impKey] = astFiles

	pkgName := defaultPkgName
	declaredName := ""
	for _, af := range astFiles {
		if af.Package != "" {
			if declaredName == "" {
				declaredName = af.Package
			} else if declaredName != af.Package {
				return fmt.Errorf("error: mismatched package names %q and %q in %s", declaredName, af.Package, dir)
			}
		}
	}
	if declaredName != "" {
		pkgName = declaredName
	}

	deps := make(map[string]*sema.CheckedProgram)
	for _, af := range astFiles {
		for _, imp := range af.Imports {
			if sema.IsStdModuleName(imp.Path) {
				continue
			}
			depDir, err := l.resolveImportDir(imp.Path)
			if err != nil {
				return err
			}
			depDefault := filepath.Base(filepath.FromSlash(imp.Path))
			if err := l.LoadDir(depDir, imp.Path, depDefault); err != nil {
				return err
			}
			dep := l.Checked[imp.Path]
			if !hasKrx && dep != nil && dep.Opts.IsKarex {
				return fmt.Errorf("error: standard mode (.krs) package %q cannot import karex (.krx) package %q", impKey, imp.Path)
			}
			deps[imp.Path] = dep
		}
	}

	chkOpts := sema.Options{
		Mode:         l.Mode,
		LibPrefix:    l.LibPref,
		PkgName:      pkgName,
		PkgImport:    impKey,
		Metal:        l.Metal,
		IsKarex:      hasKrx,
		MaxStreams:   l.MaxStreams,
		Hardened:     l.Hardened,
		VRACheck:     l.VRACheck,
		ImportedPkgs: deps,
	}
	prog, cerrs := sema.Check(astFiles, chkOpts)
	if len(cerrs) > 0 {
		for _, ce := range cerrs {
			cat := "type"
			if strings.HasPrefix(ce.Msg, "VRA:") {
				cat = "vra"
			}
			reportErr(bag, cat, ce.Pos, ce.Msg)
		}
		return fmt.Errorf("error: package %q failed semantic checking", impKey)
	}
	l.Checked[impKey] = prog
	l.Order = append(l.Order, prog)
	return nil
}

// ListPackageFiles discovers .krs/.krx files in input and enforces mode isolation.
func ListPackageFiles(input string, metal bool) ([]string, bool, error) {
	info, err := os.Stat(input)
	if err != nil {
		return nil, false, fmt.Errorf("error: %v", err)
	}
	var files []string
	if info.IsDir() {
		entries, err := os.ReadDir(input)
		if err != nil {
			return nil, false, fmt.Errorf("error: %v", err)
		}
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if !e.IsDir() && (ext == ".krs" || ext == ".krx") {
				files = append(files, filepath.Join(input, e.Name()))
			}
		}
		sort.Strings(files)
	} else {
		files = append(files, input)
	}
	if len(files) == 0 {
		return nil, false, fmt.Errorf("error: no .krs or .krx source files found in %s", input)
	}
	hasKrs, hasKrx := false, false
	for _, f := range files {
		switch filepath.Ext(f) {
		case ".krs":
			hasKrs = true
		case ".krx":
			hasKrx = true
		}
	}
	if hasKrs && hasKrx {
		return nil, false, fmt.Errorf("error: cannot mix .krs and .krx files in the same package %s", input)
	}
	if hasKrx && metal {
		return nil, false, fmt.Errorf("error: .krx Karex files are ill-formed in --metal mode")
	}
	return files, hasKrx, nil
}

// ParseFiles lexes, pre-scans package-wide type names, and parses all given files.
func ParseFiles(files []string) ([]*syntax.File, error) {
	var bag diag.Bag
	astFiles, err := parseFilesDiag(files, &bag)
	if err != nil {
		if len(bag.Items) > 0 {
			d := bag.Items[0]
			if d.Pos.File != "" && d.Pos.Line > 0 {
				return nil, fmt.Errorf("%s:%d:%d: %s", d.Pos.File, d.Pos.Line, d.Pos.Column, d.Message)
			}
			return nil, fmt.Errorf("%s: %s", err, d.Message)
		}
		return nil, err
	}
	return astFiles, nil
}

func parseFilesDiag(files []string, bag *diag.Bag) ([]*syntax.File, error) {
	var allToks []parserTok
	var pkgTypeNames []string
	hadErr := false

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("error reading %s: %v", f, err)
		}
		lx := syntax.NewLexer(f, string(data))
		toks, lerrs := lx.Tokenize()
		for _, le := range lerrs {
			reportErr(bag, "lexer", le.Pos, le.Msg)
			hadErr = true
		}
		ts, _ := syntax.PrescanFile(toks)
		pkgTypeNames = append(pkgTypeNames, ts...)
		allToks = append(allToks, parserTok{path: f, toks: toks, comments: lx.Comments})
	}
	if hadErr {
		return nil, fmt.Errorf("error: lexing failed")
	}

	var astFiles []*syntax.File
	for _, pt := range allToks {
		p := syntax.NewParser(pt.path, pt.toks, pkgTypeNames...)
		af, perrs := p.ParseFile()
		af.Comments = append(af.Comments, pt.comments...)
		for _, pe := range perrs {
			reportErr(bag, "syntax", pe.Pos, pe.Msg)
			hadErr = true
		}
		astFiles = append(astFiles, af)
	}
	if hadErr {
		return nil, fmt.Errorf("error: parsing failed")
	}
	return astFiles, nil
}

// FindProjectRoot walks upward from path looking for a Karsis project root containing karsis.mod.
func FindProjectRoot(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	dir := abs
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "karsis.mod")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// CheckPath performs unified single-file or multi-package project checking,
// returning cached ASTs, checked program, and diagnostics without double-parsing.
func CheckPath(path string, metal bool) (*CheckResult, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	pkgDir := path
	if !info.IsDir() {
		pkgDir = filepath.Dir(path)
	}

	res := &CheckResult{}
	if projRoot, ok := FindProjectRoot(pkgDir); ok {
		loader := NewPkgLoader(projRoot, "app", "", metal, 0, false, true)
		if pkgDir != projRoot {
			loader.LocalRoot = pkgDir
		}
		bag := &diag.Bag{}
		loader.DiagBag = bag

		codeRoot := projRoot
		absPkg, _ := filepath.Abs(pkgDir)
		rel, rErr := filepath.Rel(codeRoot, absPkg)
		pkgKey := "main"
		pkgDefault := "main"
		if rErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			pkgKey = filepath.ToSlash(rel)
			pkgDefault = filepath.Base(absPkg)
		} else if isDir(filepath.Join(projRoot, "main")) {
			pkgKey = "__root__"
		}

		loadErr := loader.LoadDir(pkgDir, pkgKey, pkgDefault)
		res.Files = loader.Files[pkgKey]
		res.Diags = append(res.Diags, bag.Items...)
		if cp := loader.Checked[pkgKey]; cp != nil {
			res.Pkg = cp
			res.PkgName = cp.PkgName
		}
		if loadErr != nil && len(res.Diags) == 0 {
			return res, loadErr
		}
		return res, nil
	}

	files, hasKrx, err := ListPackageFiles(path, metal)
	if err != nil {
		return nil, err
	}
	var bag diag.Bag
	astFiles, err := parseFilesDiag(files, &bag)
	res.Diags = append(res.Diags, bag.Items...)
	if err != nil {
		return res, err
	}
	res.Files = astFiles

	prog, semaErrs := sema.Check(astFiles, sema.Options{
		Mode: "single",
		Metal:    metal,
		IsKarex:  hasKrx,
		VRACheck: true,
	})
	res.Pkg = prog
	if prog != nil {
		res.PkgName = prog.PkgName
	}
	res.Errs = semaErrs
	for _, se := range semaErrs {
		cat := "type"
		if strings.HasPrefix(se.Msg, "VRA:") {
			cat = "vra"
		}
		res.Diags = append(res.Diags, diag.Diagnostic{
			Category: cat,
			Severity: diag.Error,
			Pos:      diag.Pos{File: se.Pos.File, Line: se.Pos.Line, Column: se.Pos.Column, Offset: se.Pos.Offset},
			Message:  se.Msg,
		})
	}
	return res, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
