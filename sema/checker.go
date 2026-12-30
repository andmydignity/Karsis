package sema

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"

	"karsis/syntax"
)

// Options configures semantic checking.
type Options struct {
	Mode         string // "single", "app", "lib"
	LibPrefix    string
	PkgName      string // explicit package name override (e.g. enclosing directory name)
	PkgImport    string // canonical import path (e.g. "pack", "net/http")
	Metal        bool
	IsKarex      bool
	MaxStreams   int
	Hardened     bool
	VRACheck     bool
	ShowInferred bool
	ImportedPkgs map[string]*CheckedProgram // direct user package dependencies (import path -> checked pkg)
}

// Error represents a semantic/type/VRA diagnostic.
type Error struct {
	Pos syntax.Pos
	Msg string
}

func (e Error) Error() string {
	return fmt.Sprintf("%s:%d:%d: error: %s", e.Pos.File, e.Pos.Line, e.Pos.Column, e.Msg)
}

// CheckedProgram holds the validated AST plus side-tables and monomorphized instances for codegen.
type CheckedProgram struct {
	Files     []*syntax.File
	PkgName   string
	PkgPath   string
	LibPrefix string
	Opts      Options

	// Top-level symbols
	Enums         []*EnumInstance
	Structs       []*StructInstance // non-generic + monomorphized
	Funcs         []*FuncInstance   // non-generic + monomorphized
	Globals       []*GlobalInstance
	EnumsByName   map[string]*EnumInstance
	StructsByName map[string]*StructInstance
	FuncsByName   map[string]*FuncInstance
	GlobalsByName map[string]*GlobalInstance
	Ifaces        map[string]*syntax.InterfaceDecl
	Aliases       map[string]AliasInfo

	// Imported stdlib modules and user packages used
	UsedStd      map[string]bool
	ImportedPkgs map[string]*CheckedProgram // import path -> direct dependency

	// Side-tables indexed by AST node
	ExprTypes   map[syntax.Expr]*Type
	CallTargets map[*syntax.CallExpr]*CallTarget
	StmtTypes   map[syntax.Stmt][]*Type
	ConstVals   map[syntax.Expr]*ConstVal
	HasSecret   bool
}

// CallTarget describes what a CallExpr resolves to.
type CallTarget struct {
	Kind       CallKind
	StdFunc    *StdFunc
	FuncInst   *FuncInstance
	MethodInst *MethodInstance
	StructInst *StructInstance // for constructor calls
	TypeArgs   []GenArg
	// For implicit conversion disguised as call or builtin
	ConvType *Type
	// For built-in methods on stream/vec/slot
	MethodName string
}

type CallKind int

const (
	CallUserFunc CallKind = iota
	CallStdFunc
	CallMethod
	CallCtor
	CallBuiltinMethod // stream.close, stream.isClosed, vec.push, slot.insert, etc.
	CallConv
)

// ConstVal represents a compile-time constant value.
type ConstVal struct {
	Type     *Type
	IntVal   *big.Int
	FloatVal float64
	BoolVal  bool
	StrVal   string
	EnumMem  string
	Elems    []*ConstVal
	IsComp   bool
}

type EnumInstance struct {
	Type *Type
	Decl *syntax.EnumDecl
}

type StructInstance struct {
	Type       *Type
	Decl       *syntax.StructDecl
	Ctor       *syntax.CtorDecl
	CtorParams []ParamInfo
	Methods    []*MethodInstance
	TypeEnv    map[string]GenArg // generic bindings
	CName      string
}

type MethodInstance struct {
	Owner       *StructInstance
	Decl        *syntax.MethodDecl
	Name        string
	Params      []ParamInfo
	Returns     []ReturnInfo
	IsImmut     bool
	TypeEnv     map[string]GenArg
	CName       string
	HasSecret   bool
	InferredRet *Interval
}

type FuncInstance struct {
	Decl        *syntax.FuncDecl
	Name        string
	Params      []ParamInfo
	Returns     []ReturnInfo
	IsService   bool
	IsProducer  bool
	TypeEnv     map[string]GenArg
	CName       string
	HasSecret   bool
	InferredRet *Interval
}

type GlobalInstance struct {
	Decl    *syntax.GlobalDecl
	Name    string
	Type    *Type
	Val     *ConstVal
	IsConst bool
}

type AliasInfo struct {
	Decl *syntax.TypeAliasDecl
	Type *Type
}

type ParamInfo struct {
	Name       string
	Type       *Type
	IsVariadic bool
}

type ReturnInfo struct {
	Name string
	Type *Type
}

// scope tracks lexical variable bindings, immutability, usage, and shadowing.
type scope struct {
	parent      *scope
	vars        map[string]*varBinding
	aliases     map[string]*Type
	isLoop      bool
	loopLabel   string
	inSwitch    bool
	isDefer     bool
	isCtor      bool
	fn          *FuncInstance
	method      *MethodInstance
	inMain      bool
	inSvc       bool
	inProd      bool
	inWith      bool
	iterLock    map[string]bool
	borrows     []borrowRef
	defers      []*syntax.DeferStmt
	breakStates    *[]*State
	continueStates *[]*State
}

// borrowRef tracks an active or argument borrow for checks.
type borrowRef struct {
	root    string
	path    string
	isMut   bool
	hasSpan bool
	lo, hi  *big.Int
	segIvs  []*Interval
	holder  string
	pos     syntax.Pos
}

type varBinding struct {
	Name          string
	Type          *Type
	IsConst       bool
	IsImmut       bool
	Used          bool
	Pos           syntax.Pos
	ConstVal      *ConstVal
	Moved         bool // for affine stream move
	IsRet         bool
	Assigned      bool
	IsParam       bool
	NoEscape      bool   // true for with/tryWith element pointers and aliases
	NoEscapeScope *scope // guard scope that must not be escaped
}

// Checker performs semantic checking, VRA, and monomorphization.
type Checker struct {
	prog   *CheckedProgram
	errors []Error

	// Package-level maps
	imports  map[string]string // local alias -> module path/name
	aliases  map[string]*syntax.TypeAliasDecl
	aliasRes map[string]*Type
	aliasVis map[string]int // 0=unvisited, 1=visiting, 2=done
	enums    map[string]*syntax.EnumDecl
	structs  map[string]*syntax.StructDecl
	ifaces   map[string]*syntax.InterfaceDecl
	funcs    map[string]*syntax.FuncDecl
	globals  map[string]*syntax.GlobalDecl

	// Instantiation caches by canonical key
	structCache map[string]*StructInstance
	structVis   map[string]int // 0=unvisited, 1=visiting, 2=fields resolved
	funcCache   map[string]*FuncInstance
	enumCache   map[string]*EnumInstance
	globalCache map[string]*GlobalInstance

	// Call graph for DAG recursion check
	callEdges        map[string]map[string]bool
	callerPos        map[string]syntax.Pos
	curCaller        string
	curTypeEnv       map[string]GenArg
	curScope         *scope
	inBoxField       bool
	allowRvalueSlice *syntax.SliceExpr
	vraState         *State
	curInferredRet   *Interval
	hasInferredRet   bool
	inConstRequire   bool
	constReqPos      syntax.Pos
	inContract       bool
	noTryReason      string
	mainSvcCalls     []mainSvcCall
}

type mainSvcCall struct {
	pos      syntax.Pos
	name     string
	reported bool
}

func isSecretOrPtrSecret(t *Type) bool {
	if t == nil {
		return false
	}
	if t.IsSecret {
		return true
	}
	return t.Kind == Pointer && t.Elem != nil && t.Elem.IsSecret
}

func seedVRAParam(st *State, name string, t *Type) {
	if st == nil || t == nil {
		return
	}
	st.SetVar(name, NewVarState(t))
	if t.Kind == Array {
		v := new(big.Int).SetUint64(t.Len)
		st.SetVar(name+".len", VarState{Iv: ConstInterval(v), Cong: ConstCong(v)})
	} else if t.Kind == View {
		st.SetVar(name+".len", NewVarState(TSizeT))
	}
}

func (c *Checker) markHasSecret(sc *scope, t *Type) {
	if t == nil || !t.ContainsSecret() {
		return
	}
	c.prog.HasSecret = true
	if sc != nil {
		if sc.fn != nil {
			sc.fn.HasSecret = true
		}
		if sc.method != nil {
			sc.method.HasSecret = true
		}
	}
}

func (c *Checker) resolveQualified(pkgAlias string) (modPath string, std *StdModule, dep *CheckedProgram) {
	modPath, ok := c.imports[pkgAlias]
	if !ok {
		return "", nil, nil
	}
	if mod := GetStdModule(modPath); mod != nil {
		return modPath, mod, nil
	}
	if d, ok := c.prog.ImportedPkgs[modPath]; ok && d != nil {
		return modPath, nil, d
	}
	return modPath, nil, nil
}

func seedVRATypeEnv(st *State, typeEnv map[string]GenArg) {
	if st == nil || len(typeEnv) == 0 {
		return
	}
	for name, ga := range typeEnv {
		if ga.HasInt && ga.IntVal != nil {
			st.SetVar(name, VarState{Iv: ConstInterval(ga.IntVal), Cong: ConstCong(ga.IntVal)})
		}
	}
}

// Check runs full semantic analysis on a package's parsed files.
func Check(files []*syntax.File, opts Options) (*CheckedProgram, []Error) {
	pkgName := opts.PkgName
	if pkgName == "" {
		pkgName = "main"
	}
	for _, f := range files {
		if f.Package != "" {
			pkgName = f.Package
			break
		}
	}
	pkgPathRaw := opts.PkgImport
	if pkgPathRaw == "" {
		pkgPathRaw = pkgName
	}
	pkgPath := EncodePkgPath(pkgPathRaw)
	prog := &CheckedProgram{
		Files:         files,
		PkgName:       pkgName,
		PkgPath:       pkgPath,
		LibPrefix:     opts.LibPrefix,
		Opts:          opts,
		EnumsByName:   make(map[string]*EnumInstance),
		StructsByName: make(map[string]*StructInstance),
		FuncsByName:   make(map[string]*FuncInstance),
		GlobalsByName: make(map[string]*GlobalInstance),
		Ifaces:        make(map[string]*syntax.InterfaceDecl),
		Aliases:       make(map[string]AliasInfo),
		UsedStd:       make(map[string]bool),
		ImportedPkgs:  make(map[string]*CheckedProgram),
		ExprTypes:     make(map[syntax.Expr]*Type),
		CallTargets:   make(map[*syntax.CallExpr]*CallTarget),
		StmtTypes:     make(map[syntax.Stmt][]*Type),
		ConstVals:     make(map[syntax.Expr]*ConstVal),
	}
	c := &Checker{
		prog:        prog,
		imports:     make(map[string]string),
		aliases:     make(map[string]*syntax.TypeAliasDecl),
		aliasRes:    make(map[string]*Type),
		aliasVis:    make(map[string]int),
		enums:       make(map[string]*syntax.EnumDecl),
		structs:     make(map[string]*syntax.StructDecl),
		ifaces:      make(map[string]*syntax.InterfaceDecl),
		funcs:       make(map[string]*syntax.FuncDecl),
		globals:     make(map[string]*syntax.GlobalDecl),
		structCache: make(map[string]*StructInstance),
		structVis:   make(map[string]int),
		funcCache:   make(map[string]*FuncInstance),
		enumCache:   make(map[string]*EnumInstance),
		globalCache: make(map[string]*GlobalInstance),
		callEdges:   make(map[string]map[string]bool),
		callerPos:   make(map[string]syntax.Pos),
		vraState:    NewState(),
	}

	c.collectDecls(files)
	c.resolveAllAliases()
	c.checkEnums()
	c.checkGlobals()
	c.checkTopLevelConstRequires()
	c.instantiateNonGenericStructs()
	c.instantiateAndCheckFuncs()
	c.checkGenericTypeCycles()
	c.checkCallGraphDAG()

	return prog, c.errors
}

func (c *Checker) err(pos syntax.Pos, format string, args ...any) {
	c.errors = append(c.errors, Error{Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

func (c *Checker) collectDecls(files []*syntax.File) {
	topDecls := make(map[string]string) // name -> kind
	checkTop := func(pos syntax.Pos, name, kind string) {
		if name == "" || name == "_" {
			return
		}
		if _, isImp := c.imports[name]; isImp {
			c.err(pos, "%s %q shadows import alias", kind, name)
		}
		if prevKind, exists := topDecls[name]; exists && prevKind != kind {
			c.err(pos, "duplicate top-level declaration %q (previously declared as %s)", name, prevKind)
		} else if !exists {
			topDecls[name] = kind
		}
	}
	// First pass: collect all package imports so alias collision checks are file-order independent.
	for _, f := range files {
		if f.Package != "" && f.Package != c.prog.PkgName {
			c.err(syntax.Pos{File: f.Path}, "mismatched package name %q in directory for package %q", f.Package, c.prog.PkgName)
		}
		seenFileImports := make(map[string]bool)
		for _, imp := range f.Imports {
			alias := imp.Alias
			if alias == "" {
				alias = imp.Path
				if idx := strings.LastIndex(alias, "/"); idx >= 0 {
					alias = alias[idx+1:]
				}
			}
			cmpPath := imp.Path
			if strings.HasPrefix(imp.Path, "std/") {
				cmpPath = strings.TrimPrefix(imp.Path, "std/")
			}
			if seenFileImports[alias] {
				c.err(imp.Pos, "duplicate import alias %q in file", alias)
			} else if prevPath, dup := c.imports[alias]; dup && prevPath != cmpPath {
				c.err(imp.Pos, "import alias %q collides with existing import of %q", alias, prevPath)
			}
			seenFileImports[alias] = true
			if strings.HasPrefix(imp.Path, "std/") {
				stdName := strings.TrimPrefix(imp.Path, "std/")
				c.imports[alias] = stdName
				if mod := GetStdModule(stdName); mod != nil {
					c.prog.UsedStd[stdName] = true
				} else {
					c.err(imp.Pos, "unknown standard library module %q", imp.Path)
				}
			} else if mod := GetStdModule(imp.Path); mod != nil {
				c.imports[alias] = imp.Path
				c.err(imp.Pos, "standard library imports require the std/ prefix: use 'import std/%s'", imp.Path)
			} else if dep, ok := c.prog.Opts.ImportedPkgs[imp.Path]; ok && dep != nil {
				c.imports[alias] = imp.Path
				// Mode isolation: .krs cannot import .krx
				if !c.prog.Opts.IsKarex && dep.Opts.IsKarex {
					c.err(imp.Pos, "standard-mode (.krs) package cannot import Karex-mode (.krx) package %q", imp.Path)
				}
				c.prog.ImportedPkgs[imp.Path] = dep
			} else {
				c.err(imp.Pos, "unknown package import %q", imp.Path)
			}
		}
	}
	reg := func(pos syntax.Pos, name, kind string, dup bool, dupFmt string) {
		if dup {
			c.err(pos, dupFmt, name)
		} else {
			checkTop(pos, name, kind)
		}
	}
	for _, f := range files {
		for _, d := range f.Decls {
			switch decl := d.(type) {
			case *syntax.TypeAliasDecl:
				_, dup := c.aliases[decl.Name]
				reg(decl.Pos, decl.Name, "type alias", dup, "duplicate type alias %q")
				c.aliases[decl.Name] = decl
			case *syntax.EnumDecl:
				_, dup := c.enums[decl.Name]
				reg(decl.Pos, decl.Name, "enum", dup, "duplicate enum %q")
				c.enums[decl.Name] = decl
			case *syntax.StructDecl:
				_, dup := c.structs[decl.Name]
				reg(decl.Pos, decl.Name, "struct/box", dup, "duplicate struct/box %q")
				c.structs[decl.Name] = decl
			case *syntax.InterfaceDecl:
				_, dup := c.ifaces[decl.Name]
				reg(decl.Pos, decl.Name, "interface", dup, "duplicate interface %q")
				c.ifaces[decl.Name] = decl
				c.prog.Ifaces[decl.Name] = decl
			case *syntax.FuncDecl:
				_, dup := c.funcs[decl.Name]
				reg(decl.Pos, decl.Name, "function", dup, "duplicate function %q")
				c.funcs[decl.Name] = decl
			case *syntax.GlobalDecl:
				_, dup := c.globals[decl.Name]
				reg(decl.Pos, decl.Name, "global", dup, "duplicate global %q")
				c.globals[decl.Name] = decl
			}
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (c *Checker) resolveAllAliases() {
	for _, name := range sortedKeys(c.aliases) {
		c.resolveAlias(name)
	}
}

func (c *Checker) resolveAlias(name string) *Type {
	if c.aliasVis[name] == 2 {
		return c.aliasRes[name]
	}
	if c.aliasVis[name] == 1 {
		decl := c.aliases[name]
		c.err(decl.Pos, "cyclic type alias %q", name)
		return TInvalid
	}
	c.aliasVis[name] = 1
	decl := c.aliases[name]
	t := c.resolveType(decl.Type, nil, nil)
	c.aliasRes[name] = t
	c.aliasVis[name] = 2
	c.prog.Aliases[name] = AliasInfo{Decl: decl, Type: t}
	return t
}

func (c *Checker) checkEnums() {
	for _, name := range sortedKeys(c.enums) {
		ed := c.enums[name]
		info := &EnumType{}
		seen := make(map[int32]bool)
		var next int64 = 0
		overflowed := false
		for _, m := range ed.Members {
			if m.Value != nil {
				cv := c.evalConst(m.Value, nil, nil)
				if cv == nil || cv.IntVal == nil {
					c.err(m.Pos, "enum member %s.%s value must be a compile-time integer constant", ed.Name, m.Name)
				} else {
					if !TI32.FitsInt(cv.IntVal) {
						c.err(m.Pos, "enum member %s.%s value %s overflows i32", ed.Name, m.Name, cv.IntVal)
					}
					next = cv.IntVal.Int64()
					overflowed = false
				}
			} else if overflowed {
				c.err(m.Pos, "enum member %s.%s implicit value overflows i32.max", ed.Name, m.Name)
			}
			v32 := int32(next)
			if seen[v32] {
				c.err(m.Pos, "duplicate enumerator value %d in enum %s", v32, ed.Name)
			}
			seen[v32] = true
			info.Members = append(info.Members, EnumMemberInfo{Name: m.Name, Value: v32})
			if next == math.MaxInt32 {
				overflowed = true
			} else {
				next++
			}
		}
		t := &Type{
			Kind:      Enum,
			LibPrefix: c.prog.LibPrefix,
			PkgPath:   c.prog.PkgPath,
			PkgName:   c.prog.PkgName,
			Name:      ed.Name,
			EnumInfo:  info,
		}
		ei := &EnumInstance{Type: t, Decl: ed}
		c.enumCache[ed.Name] = ei
		c.prog.Enums = append(c.prog.Enums, ei)
		c.prog.EnumsByName[ed.Name] = ei
	}
}

func (c *Checker) checkGlobals() {
	names := make([]string, 0, len(c.globals))
	for name := range c.globals {
		names = append(names, name)
	}
	sort.Strings(names)
	vis := make(map[string]int, len(names)) // 0=unvisited, 1=visiting, 2=done
	var resolveOne func(name string)
	resolveOne = func(name string) {
		if vis[name] == 2 {
			return
		}
		gd := c.globals[name]
		if gd == nil {
			return
		}
		if vis[name] == 1 {
			c.err(gd.Pos, "cyclic dependency in global %q initializer", gd.Name)
			return
		}
		vis[name] = 1
		// First resolve any referenced package-level globals in the initializer/type.
		syntax.WalkExpr(gd.Init, func(n syntax.Expr) bool {
			if ex, ok := n.(*syntax.IdentExpr); ok {
				if _, exists := c.globals[ex.Name]; exists && ex.Name != name {
					resolveOne(ex.Name)
				}
			}
			return true
		})
		var ty *Type
		if gd.Type != nil {
			ty = c.resolveType(gd.Type, nil, nil)
			if ty != nil && ty.Kind == View && !ty.IsImmut {
				ty = MakeView(ty.Elem, true)
			}
		}
		cv := c.evalConst(gd.Init, nil, nil)
		if cv == nil {
			c.err(gd.Pos, "global %q must be initialized with a compile-time constant", gd.Name)
			vis[name] = 2
			return
		}
		if ty == nil {
			if cv.Type != nil && cv.Type.Kind == UntypedInt && cv.IntVal != nil && !TI32.FitsInt(cv.IntVal) {
				c.err(gd.Pos, "integer literal %s overflows default type i32", cv.IntVal.String())
			}
			ty = defaultLiteralType(cv.Type)
			if ty != nil && ty.Kind == View && !ty.IsImmut {
				ty = MakeView(ty.Elem, true)
			}
		} else {
			if !c.assignableConst(cv, ty) {
				c.err(gd.Pos, "cannot initialize global %q of type %s with %s", gd.Name, ty, cv.Type)
			}
			cv.Type = ty
		}
		if ty.ContainsSecret() {
			c.err(gd.Pos, "global %q shall not contain secret data", gd.Name)
		}
		gi := &GlobalInstance{Decl: gd, Name: gd.Name, Type: ty, Val: cv, IsConst: gd.IsConst}
		c.globalCache[gd.Name] = gi
		c.prog.Globals = append(c.prog.Globals, gi)
		c.prog.GlobalsByName[gd.Name] = gi
		vis[name] = 2
	}
	for _, name := range names {
		resolveOne(name)
	}
}

func (c *Checker) checkConstRequires(clauses []syntax.Expr, sc *scope, typeEnv map[string]GenArg, msg string) {
	prev := c.inConstRequire
	c.inConstRequire = true
	defer func() { c.inConstRequire = prev }()
	for _, cl := range clauses {
		cv := c.evalConst(cl, sc, typeEnv)
		if cv == nil || !cv.BoolVal {
			pos := cl.GetPos()
			if c.constReqPos.Line > 0 {
				pos = c.constReqPos
			}
			c.err(pos, "%s", msg)
		}
	}
}

func (c *Checker) checkTopLevelConstRequires() {
	for _, f := range c.prog.Files {
		for _, d := range f.Decls {
			if cr, ok := d.(*syntax.ConstRequireDecl); ok {
				c.checkConstRequires(cr.Clauses, nil, nil, "const require assertion failed")
			}
		}
	}
}

func (c *Checker) instantiateNonGenericStructs() {
	for _, name := range sortedKeys(c.structs) {
		sd := c.structs[name]
		if len(sd.TypeParams) == 0 {
			c.getOrInstantiateStruct(sd, nil, sd.Pos)
		}
	}
}

// StructCName returns a readable, collision-free C struct name: KARSIS_T_<Name> for
// non-generic main structs, KARSIS_T_<pkg>_<Name> for other packages, and KARSIS_T_<canonical>
// for generic instantiations (avoiding collisions with KARSIS_<MACRO> runtime helpers).
func StructCName(t *Type) string {
	if t == nil {
		return "KARSIS_T"
	}
	if len(t.GenArgs) == 0 && t.Name != "" {
		if t.PkgName == "" || t.PkgName == "main" {
			return "KARSIS_T_" + t.Name
		}
		return "KARSIS_T_" + t.PkgName + "_" + t.Name
	}
	return "KARSIS_T_" + t.Canonical()
}

func (c *Checker) getOrInstantiateStruct(sd *syntax.StructDecl, gargs []GenArg, pos syntax.Pos) *StructInstance {
	return c.getOrInstantiateStructInPkg(sd, gargs, pos, c.prog.PkgPath, c.prog.PkgName, c.prog.LibPrefix)
}

func (c *Checker) getOrInstantiateStructInPkg(sd *syntax.StructDecl, gargs []GenArg, pos syntax.Pos, pkgPath, pkgName, libPrefix string) *StructInstance {
	typeEnv := make(map[string]GenArg)
	if len(gargs) != len(sd.TypeParams) {
		c.err(pos, "type %s expects %d generic argument(s), got %d", sd.Name, len(sd.TypeParams), len(gargs))
		return nil
	}
	for i, tp := range sd.TypeParams {
		typeEnv[tp.Name] = gargs[i]
	}
	t := &Type{
		Kind:      Struct,
		LibPrefix: libPrefix,
		PkgPath:   pkgPath,
		PkgName:   pkgName,
		Name:      sd.Name,
		GenArgs:   gargs,
	}
	if sd.IsBox {
		t.Kind = Box
	}
	key := t.Canonical()
	if existing, ok := c.structCache[key]; ok {
		if c.structVis[key] == 1 {
			c.err(pos, "cyclic containment involving %s", t.String())
		}
		return existing
	}

	// Check const require on struct header (e.g. `const require: 0 < Z < 100`)
	prevCRP := c.constReqPos
	if len(gargs) > 0 && pos.Line > 0 {
		c.constReqPos = pos
	}
	for _, cr := range sd.ConstRequires {
		c.checkConstRequires(cr.Clauses, nil, typeEnv, "const require failed for "+t.String())
	}
	c.constReqPos = prevCRP

	info := &StructType{IsBox: sd.IsBox, HasCtor: sd.Ctor != nil}
	t.StructInfo = info
	si := &StructInstance{
		Type:    t,
		Decl:    sd,
		Ctor:    sd.Ctor,
		TypeEnv: typeEnv,
		CName:   StructCName(t),
	}
	c.structCache[key] = si
	c.structVis[key] = 1
	c.prog.Structs = append(c.prog.Structs, si)
	if len(gargs) == 0 || c.prog.StructsByName[sd.Name] == nil {
		c.prog.StructsByName[sd.Name] = si
	}

	// Resolve fields
	structKind := "struct"
	if sd.IsBox {
		structKind = "box"
	}
	prevInBox := c.inBoxField
	c.inBoxField = sd.IsBox
	seenFields := make(map[string]bool, len(sd.Fields))
	for _, f := range sd.Fields {
		if f.Name != "" && f.Name != "_" {
			if seenFields[f.Name] {
				c.err(f.Pos, "duplicate field %q in %s %s", f.Name, structKind, sd.Name)
			}
			seenFields[f.Name] = true
		}
		ft := c.resolveType(f.Type, nil, typeEnv)
		c.rejectInterfaceOutsideParam(f.Pos, ft, "struct/box field "+f.Name)
		if !sd.IsBox && ft.IsImmut {
			c.err(f.Pos, "struct %s field %q cannot be qualified with immut", sd.Name, f.Name)
		}
		if sd.IsBox && ft.IsImmut && ft.Kind != Pointer && ft.Kind != View {
			c.err(f.Pos, "box %s owned field %q cannot be qualified with immut", sd.Name, f.Name)
		}
		if !sd.IsBox && ft.IsSecondClass() {
			c.err(f.Pos, "struct %s field %q cannot have second-class type %s", sd.Name, f.Name, ft)
		}
		if !sd.IsBox && ft.ContainsSecret() {
			c.err(f.Pos, "struct %s field %q cannot contain secret data", sd.Name, f.Name)
		}
		if sd.IsBox && ft.Kind != Pointer && ft.Kind != View && ft.ContainsSecret() {
			c.err(f.Pos, "box %s field %q cannot own secret data %s; only borrowed secret T* or view[secret T] allowed", sd.Name, f.Name, ft)
		}
		if sd.IsBox && ft.Kind == Stream {
			c.err(f.Pos, "box %s field %q cannot hold stream type %s", sd.Name, f.Name, ft)
		}
		if len(f.Invariants) > 0 && f.Vis != syntax.VisPrivate {
			c.err(f.Pos, "public field %q cannot declare invariants", f.Name)
		}
		if len(f.Invariants) > 0 && !isInvariantEligibleType(ft) {
			c.err(f.Pos, "field %q of type %s cannot declare invariants", f.Name, ft)
		}
		var invs []any
		for _, inv := range f.Invariants {
			c.checkContractPurity(inv, true)
			invs = append(invs, inv)
		}
		info.Fields = append(info.Fields, StructField{
			Name:       f.Name,
			Type:       ft,
			IsPrivate:  f.Vis != syntax.VisPublic,
			Cold:       f.Cold,
			HasInv:     len(f.Invariants) > 0,
			Invariants: invs,
		})
	}
	c.inBoxField = prevInBox
	c.structVis[key] = 2

	// Build non-generic methods
	seenMethods := make(map[string]bool, len(sd.Methods))
	for i := range sd.Methods {
		md := &sd.Methods[i]
		if md.Name != "" && md.Name != "_" {
			if seenFields[md.Name] {
				c.err(md.Pos, "method %q collides with field of the same name in %s %s", md.Name, structKind, sd.Name)
			}
			if seenMethods[md.Name] {
				c.err(md.Pos, "duplicate method %q in %s %s", md.Name, structKind, sd.Name)
			}
			seenMethods[md.Name] = true
		}
		if len(md.TypeParams) > 0 {
			continue
		}
		mi := c.buildMethodInst(si, md, typeEnv)
		si.Methods = append(si.Methods, mi)
	}

	// Check constructor body
	prevCaller := c.curCaller
	defer func() { c.curCaller = prevCaller }()
	if sd.Ctor != nil {
		sc := &scope{isCtor: true, vars: make(map[string]*varBinding), aliases: make(map[string]*Type)}
		c.curCaller = si.CName + "_ctor"
		c.callerPos[c.curCaller] = sd.Ctor.Pos
		sc.vars["this"] = &varBinding{Name: "this", Type: t, IsImmut: false, Used: true, Pos: sd.Ctor.Pos}
		seenCtorParams := make(map[string]bool, len(sd.Ctor.Params))
		for _, p := range sd.Ctor.Params {
			if p.Name != "" && p.Name != "_" {
				if seenCtorParams[p.Name] {
					c.err(p.Pos, "duplicate parameter name %q in constructor of %s", p.Name, sd.Name)
				}
				seenCtorParams[p.Name] = true
			}
			if p.IsVariadic {
				c.err(p.Pos, "variadic parameter %q is prohibited in constructor of %s", p.Name, sd.Name)
			}
			pt := c.resolveType(p.Type, nil, typeEnv)
			if pt.Kind == Array && pt.ContainsSecret() {
				c.err(p.Pos, "by-value secret array parameter %q of type %s is prohibited in constructor", p.Name, pt)
			}
			si.CtorParams = append(si.CtorParams, ParamInfo{Name: p.Name, Type: pt, IsVariadic: p.IsVariadic})
			sc.vars[p.Name] = &varBinding{Name: p.Name, Type: pt, Used: false, Pos: p.Pos, IsParam: true}
		}
		c.checkFnBlock(sd.Ctor.Body, sc, nil, typeEnv)
	}

	// Check method bodies
	for _, mi := range si.Methods {
		c.checkMethodBody(mi, typeEnv)
	}

	return si
}

func (c *Checker) checkMethodBody(mi *MethodInstance, typeEnv map[string]GenArg) {
	sc := &scope{method: mi, vars: make(map[string]*varBinding), aliases: make(map[string]*Type)}
	prevCaller := c.curCaller
	c.curCaller = mi.CName
	c.callerPos[c.curCaller] = mi.Decl.Pos
	thisType := mi.Owner.Type
	if mi.IsImmut {
		thisType = WithImmut(thisType, true)
	}
	sc.vars["this"] = &varBinding{Name: "this", Type: thisType, IsImmut: mi.IsImmut, Used: true, Pos: mi.Decl.Pos}
	for _, p := range mi.Params {
		sc.vars[p.Name] = &varBinding{Name: p.Name, Type: p.Type, Used: false, Pos: mi.Decl.Pos, IsParam: true}
	}
	for _, r := range mi.Returns {
		if r.Name != "" {
			sc.vars[r.Name] = &varBinding{Name: r.Name, Type: r.Type, IsRet: true, Used: true, Pos: mi.Decl.Pos}
		}
	}
	c.checkFnBlock(mi.Decl.Body, sc, mi.Returns, typeEnv)
	c.curCaller = prevCaller
}

func (c *Checker) validateFuncParams(kind, name string, params []syntax.Param, typeEnv map[string]GenArg, overrides map[int]*Type, checkMultiVariadic bool) ([]ParamInfo, bool) {
	out := make([]ParamInfo, 0, len(params))
	hasSecret := false
	varCount := 0
	seenParams := make(map[string]bool, len(params))
	for i, p := range params {
		if p.Name != "" && p.Name != "_" {
			if seenParams[p.Name] {
				c.err(p.Pos, "duplicate parameter name %q in %s %q", p.Name, kind, name)
			}
			seenParams[p.Name] = true
		}
		pt := c.resolveType(p.Type, nil, typeEnv)
		if ov, ok := overrides[i]; ok {
			pt = ov
		}
		if pt.Kind == Array && pt.ContainsSecret() {
			c.err(p.Pos, "by-value secret array parameter %q of type %s is prohibited", p.Name, pt)
		}
		if p.IsVariadic {
			if checkMultiVariadic && varCount > 0 {
				c.err(p.Pos, "%s %q cannot have multiple variadic parameters", kind, name)
			}
			varCount++
			if i != len(params)-1 {
				c.err(p.Pos, "variadic parameter %q in %s %q must be the last parameter", p.Name, kind, name)
			}
			if pt.ContainsSecret() {
				c.err(p.Pos, "variadic parameter %q in %s %q cannot have secret type %s", p.Name, kind, name, pt)
			}
			if pt.IsSecondClass() {
				c.err(p.Pos, "variadic parameter %q in %s %q cannot have second-class type %s", p.Name, kind, name, pt)
			}
			if pt.Kind == Nullable {
				c.err(p.Pos, "variadic parameter %q in %s %q cannot have nullable type %s)", p.Name, kind, name, pt)
			}
			c.rejectInterfaceOutsideParam(p.Pos, pt, "variadic parameter element type")
			pt = MakeView(pt, true)
		}
		if pt.ContainsSecret() {
			hasSecret = true
		}
		out = append(out, ParamInfo{Name: p.Name, Type: pt, IsVariadic: p.IsVariadic})
	}
	return out, hasSecret
}

func (c *Checker) validateFuncReturns(kind, name string, returns []syntax.ReturnItem, contracts []syntax.ContractClause, declPos syntax.Pos, typeEnv map[string]GenArg, allowStreamRet bool) ([]ReturnInfo, bool, bool) {
	out := make([]ReturnInfo, 0, len(returns))
	hasStreamRet := false
	hasSecret := false
	hasNamedRet, hasUnnamedRet := false, false
	for _, r := range returns {
		rt := c.resolveType(r.Type, nil, typeEnv)
		if _, isImmut := r.Type.(*syntax.ImmutType); isImmut || (rt != nil && rt.IsImmut) {
			c.err(r.Pos, "return type cannot be qualified with immut")
		}
		c.rejectInterfaceOutsideParam(r.Pos, rt, "return type of "+kind+" "+name)
		if allowStreamRet && len(returns) > 1 && rt.Kind == Void {
			c.err(r.Pos, "void cannot appear in multi-value return type of %s %q", kind, name)
		}
		if rt.Kind == Array && rt.ContainsSecret() {
			c.err(r.Pos, "by-value secret array return type %s in %s %q is prohibited", rt, kind, name)
		}
		if rt.Kind == Stream {
			hasStreamRet = true
		}
		if rt.IsSecondClass() && !(allowStreamRet && len(returns) == 1 && rt.Kind == Stream) {
			c.err(r.Pos, "%s %q cannot return second-class type %s", kind, name, rt)
		}
		if rt.ContainsSecret() {
			hasSecret = true
		}
		if r.Name != "" {
			hasNamedRet = true
		} else {
			hasUnnamedRet = true
		}
		out = append(out, ReturnInfo{Name: r.Name, Type: rt})
	}
	if hasNamedRet && hasUnnamedRet {
		c.err(declPos, "%s %q cannot mix named and unnamed return values", kind, name)
	}
	if hasUnnamedRet && !(len(out) == 1 && out[0].Type != nil && out[0].Type.Kind == Void) {
		for _, cc := range contracts {
			if cc.Kind == syntax.ENSURE {
				c.err(cc.Pos, "ensure contract on %s %q requires named return value(s)", kind, name)
				break
			}
		}
	}
	return out, hasStreamRet, hasSecret
}

func (c *Checker) buildMethodInst(si *StructInstance, md *syntax.MethodDecl, typeEnv map[string]GenArg) *MethodInstance {
	mi := &MethodInstance{
		Owner:   si,
		Decl:    md,
		Name:    md.Name,
		IsImmut: md.IsImmut,
		TypeEnv: typeEnv,
		CName:   si.CName + "_" + md.Name,
	}
	var paramSecret, retSecret bool
	mi.Params, paramSecret = c.validateFuncParams("method", md.Name, md.Params, typeEnv, nil, false)
	mi.Returns, _, retSecret = c.validateFuncReturns("method", md.Name, md.Returns, md.Body.Contracts, md.Pos, typeEnv, false)
	if paramSecret || retSecret {
		mi.HasSecret = true
		c.prog.HasSecret = true
	}
	return mi
}

func (c *Checker) funcHasInterfaceParam(fd *syntax.FuncDecl) bool {
	for _, p := range fd.Params {
		pt := p.Type
		seenAliases := make(map[string]bool)
		for {
			if qt, ok := pt.(*syntax.ImmutType); ok {
				pt = qt.Elem
			} else if ptr, ok := pt.(*syntax.PointerType); ok {
				pt = ptr.Elem
			} else if nt, ok := pt.(*syntax.NamedType); ok && nt.Pkg == "" && len(nt.TypeArgs) == 0 {
				if ad, isAlias := c.aliases[nt.Name]; isAlias && !seenAliases[nt.Name] {
					seenAliases[nt.Name] = true
					pt = ad.Type
				} else {
					break
				}
			} else {
				break
			}
		}
		if nt, ok := pt.(*syntax.NamedType); ok {
			if _, isIface := c.ifaces[nt.Name]; isIface {
				return true
			}
			if nt.Pkg != "" {
				if modPath, ok := c.imports[nt.Pkg]; ok {
					if dep, ok := c.prog.ImportedPkgs[modPath]; ok && dep != nil {
						for _, ifd := range dep.Ifaces {
							if ifd.Name == nt.Name {
								return true
							}
						}
					}
				}
			}
		}
	}
	return false
}

func (c *Checker) findStructInst(key string) (*StructInstance, bool) {
	if si, ok := c.structCache[key]; ok {
		return si, true
	}
	for _, dep := range c.prog.ImportedPkgs {
		if dep == nil {
			continue
		}
		for _, cand := range dep.Structs {
			if cand != nil && cand.Type != nil && cand.Type.Canonical() == key {
				return cand, true
			}
		}
	}
	return nil, false
}

func (c *Checker) alphaRenameExpr(e syntax.Expr, renames map[string]string) syntax.Expr {
	if e == nil || len(renames) == 0 {
		return e
	}
	rn := func(x syntax.Expr) syntax.Expr { return c.alphaRenameExpr(x, renames) }
	var out syntax.Expr
	switch ex := e.(type) {
	case *syntax.IdentExpr:
		nw, ok := renames[ex.Name]
		if !ok {
			return ex
		}
		out = &syntax.IdentExpr{Pos: ex.Pos, Name: nw}
	case *syntax.UnaryExpr:
		out = &syntax.UnaryExpr{Pos: ex.Pos, Op: ex.Op, Operand: rn(ex.Operand)}
	case *syntax.BinaryExpr:
		out = &syntax.BinaryExpr{Pos: ex.Pos, Op: ex.Op, Left: rn(ex.Left), Right: rn(ex.Right)}
	case *syntax.ChainedCmpExpr:
		ops := make([]syntax.Expr, len(ex.Operands))
		for i, op := range ex.Operands {
			ops[i] = rn(op)
		}
		out = &syntax.ChainedCmpExpr{Pos: ex.Pos, Operands: ops, Ops: ex.Ops}
	case *syntax.MemberExpr:
		out = &syntax.MemberExpr{Pos: ex.Pos, Target: rn(ex.Target), Name: ex.Name}
	case *syntax.IndexExpr:
		out = &syntax.IndexExpr{Pos: ex.Pos, Target: rn(ex.Target), Index: rn(ex.Index)}
	case *syntax.SliceExpr:
		out = &syntax.SliceExpr{Pos: ex.Pos, Target: rn(ex.Target), Low: rn(ex.Low), High: rn(ex.High)}
	case *syntax.RangeExpr:
		out = &syntax.RangeExpr{Pos: ex.Pos, Low: rn(ex.Low), High: rn(ex.High)}
	case *syntax.CompositeLitExpr:
		elems := make([]syntax.Expr, len(ex.Elems))
		for i, el := range ex.Elems {
			elems[i] = rn(el)
		}
		out = &syntax.CompositeLitExpr{Pos: ex.Pos, Type: ex.Type, Elems: elems}
	case *syntax.ConversionExpr:
		out = &syntax.ConversionExpr{Pos: ex.Pos, Type: ex.Type, IsSecret: ex.IsSecret, Expr: rn(ex.Expr)}
	case *syntax.TryExpr:
		out = &syntax.TryExpr{Pos: ex.Pos, Expr: rn(ex.Expr)}
	case *syntax.DeclassifyExpr:
		out = &syntax.DeclassifyExpr{Pos: ex.Pos, Expr: rn(ex.Expr)}
	case *syntax.CallExpr:
		args := make([]syntax.CallArg, len(ex.Args))
		for i, a := range ex.Args {
			args[i] = syntax.CallArg{Expr: rn(a.Expr), Ellipsis: a.Ellipsis}
		}
		out = &syntax.CallExpr{Pos: ex.Pos, Callee: rn(ex.Callee), TypeArgs: ex.TypeArgs, Args: args}
	default:
		return e
	}
	if c.prog != nil && c.prog.ExprTypes != nil {
		if t, ok := c.prog.ExprTypes[e]; ok {
			c.prog.ExprTypes[out] = t
		}
	}
	return out
}

func (c *Checker) checkStructImplementsInterface(st *Type, ifaceName string, pos syntax.Pos) bool {
	if st == nil || st.Kind != Struct {
		c.err(pos, "type %s cannot satisfy interface %q (only structs may implement interfaces)", st, ifaceName)
		return false
	}
	var ifaceDep *CheckedProgram
	id, ok := c.ifaces[ifaceName]
	if !ok {
		for _, dep := range c.prog.ImportedPkgs {
			if dep != nil && dep.Ifaces != nil {
				if cand := dep.Ifaces[ifaceName]; cand != nil && cand.Vis == syntax.VisPublic {
					id, ifaceDep, ok = cand, dep, true
					break
				}
			}
		}
		if !ok {
			return false
		}
	}
	var resolveIfaceType func(te syntax.TypeExpr, env map[string]GenArg) *Type
	resolveIfaceType = func(te syntax.TypeExpr, env map[string]GenArg) *Type {
		if ifaceDep == nil {
			return c.resolveType(te, nil, env)
		}
		if te == nil {
			return TVoid
		}
		switch tt := te.(type) {
		case *syntax.ImmutType:
			return WithImmut(resolveIfaceType(tt.Elem, env), true)
		case *syntax.SecretType:
			return MakeSecret(resolveIfaceType(tt.Elem, env))
		case *syntax.PointerType:
			elem := resolveIfaceType(tt.Elem, env)
			return MakePointer(elem, elem.IsImmut)
		case *syntax.ViewType:
			return MakeView(resolveIfaceType(tt.Elem, env), false)
		case *syntax.NullableType:
			return MakeNullable(resolveIfaceType(tt.Elem, env))
		case *syntax.ArrayType:
			if base := c.resolveType(tt, nil, env); base != nil && base.Kind == Array {
				return MakeArray(resolveIfaceType(tt.Elem, env), base.Len)
			}
		case *syntax.NamedType:
			if len(tt.TypeArgs) == 0 && tt.Pkg == "" {
				if ds := ifaceDep.StructsByName[tt.Name]; ds != nil {
					return ds.Type
				}
				if de := ifaceDep.EnumsByName[tt.Name]; de != nil {
					return de.Type
				}
			}
		}
		return c.resolveType(te, nil, env)
	}
	si, ok := c.findStructInst(st.Canonical())
	if !ok {
		return false
	}
	for _, im := range id.Methods {
		var matched *MethodInstance
		for _, sm := range si.Methods {
			if sm.Name == im.Name {
				matched = sm
				break
			}
		}
		if matched == nil {
			c.err(pos, "struct %s does not implement interface %s method %q", st, ifaceName, im.Name)
			return false
		}
		if matched.Decl != nil && matched.Decl.Vis != syntax.VisPublic {
			c.err(pos, "struct %s method %q implementing interface %s must be public", st, im.Name, ifaceName)
			return false
		}
		if matched.Decl != nil && len(matched.Decl.TypeParams) > 0 {
			c.err(pos, "struct %s method %q implementing interface %s cannot declare extra method-level type parameters", st, im.Name, ifaceName)
			return false
		}
		// Signature checks: mutability, parameter count/types, return count/types
		if im.IsImmut && !matched.IsImmut {
			c.err(pos, "struct %s method %q must be immut to implement immut interface method %s.%s", st, im.Name, ifaceName, im.Name)
			return false
		}
		if len(matched.Params) != len(im.Params) {
			c.err(pos, "struct %s method %q has %d parameter(s), interface %s.%s expects %d", st, im.Name, len(matched.Params), ifaceName, im.Name, len(im.Params))
			return false
		}
		for i, ip := range im.Params {
			it := resolveIfaceType(ip.Type, si.TypeEnv)
			if ip.IsVariadic {
				it = MakeView(it, true)
			}
			mt := matched.Params[i].Type
			itCmp := it
			stripExempt := func(k Kind) bool {
				return k == Pointer || k == View || k == Box || k == Vec || k == Slot
			}
			if mt != nil && itCmp != nil && !stripExempt(mt.Kind) && !stripExempt(itCmp.Kind) {
				mt = StripImmut(mt)
				itCmp = StripImmut(itCmp)
			}
			if !Equal(mt, itCmp) || matched.Params[i].IsVariadic != ip.IsVariadic {
				c.err(pos, "struct %s method %q parameter %d has type %s, interface %s.%s expects %s", st, im.Name, i, matched.Params[i].Type, ifaceName, im.Name, it)
				return false
			}
		}
		if len(matched.Returns) != len(im.Returns) {
			c.err(pos, "struct %s method %q has %d return value(s), interface %s.%s expects %d", st, im.Name, len(matched.Returns), ifaceName, im.Name, len(im.Returns))
			return false
		}
		for i, ir := range im.Returns {
			irt := resolveIfaceType(ir.Type, si.TypeEnv)
			if !Equal(matched.Returns[i].Type, irt) {
				c.err(pos, "struct %s method %q return %d has type %s, interface %s.%s expects %s", st, im.Name, i, matched.Returns[i].Type, ifaceName, im.Name, irt)
				return false
			}
		}
		// Alpha-renaming map from interface param/return names -> concrete param/return names
		paramRenames := make(map[string]string)
		for i, ip := range im.Params {
			if i < len(matched.Params) && ip.Name != "" && matched.Params[i].Name != "" && ip.Name != matched.Params[i].Name {
				paramRenames[ip.Name] = matched.Params[i].Name
			}
		}
		retRenames := make(map[string]string)
		for k, v := range paramRenames {
			retRenames[k] = v
		}
		for i, ir := range im.Returns {
			if i < len(matched.Returns) && ir.Name != "" && matched.Returns[i].Name != "" && ir.Name != matched.Returns[i].Name {
				retRenames[ir.Name] = matched.Returns[i].Name
			}
		}
		// LSP check: verify Iface.require => Concrete.require
		if c.prog.Opts.VRACheck && matched.Decl != nil {
			reqState := NewState()
			seedVRATypeEnv(reqState, si.TypeEnv)
			for _, p := range matched.Params {
				seedVRAParam(reqState, p.Name, p.Type)
			}
			for _, cc := range im.Contracts {
				if cc.Kind == syntax.REQUIRE {
					for _, cl := range cc.Clauses {
						c.vraRefineCond(reqState, c.alphaRenameExpr(cl, paramRenames), false)
					}
				}
			}
			prev := c.vraState
			c.vraState = reqState
			for _, cc := range matched.Decl.Body.Contracts {
				if cc.Kind == syntax.REQUIRE {
					for _, cl := range cc.Clauses {
						c.vraCheckContract(pos, cl, "LSP require on "+ifaceName+"."+im.Name)
					}
				}
			}
			// LSP check: verify (Iface.require && Concrete.ensure) => Iface.ensure
			ensState := reqState.Clone()
			for _, r := range matched.Returns {
				if r.Name != "" {
					ensState.SetVar(r.Name, NewVarState(r.Type))
				}
			}
			for _, cc := range matched.Decl.Body.Contracts {
				if cc.Kind == syntax.ENSURE {
					for _, cl := range cc.Clauses {
						c.vraRefineCond(ensState, cl, false)
					}
				}
			}
			c.vraState = ensState
			for _, cc := range im.Contracts {
				if cc.Kind == syntax.ENSURE {
					for _, cl := range cc.Clauses {
						c.vraCheckContract(pos, c.alphaRenameExpr(cl, retRenames), "LSP ensure on "+ifaceName+"."+im.Name)
					}
				}
			}
			c.vraState = prev
		}
	}
	return true
}

func (c *Checker) instantiateAndCheckFuncs() {
	for _, name := range sortedKeys(c.funcs) {
		fd := c.funcs[name]
		if len(fd.TypeParams) != 0 {
			continue
		}
		if c.funcHasInterfaceParam(fd) {
			if len(fd.Returns) == 1 {
				if _, isStream := fd.Returns[0].Type.(*syntax.StreamType); isStream {
					for _, p := range fd.Params {
						pt := c.resolveType(p.Type, nil, nil)
						if pt != nil && pt.Kind == Interface {
							c.err(fd.Pos, "stream producer %q cannot accept interface parameter %q of type %s", fd.Name, p.Name, pt)
						}
					}
				}
			}
			continue
		}
		c.getOrInstantiateFunc(fd, nil, fd.Pos)
	}
}

func (c *Checker) getOrInstantiateFunc(fd *syntax.FuncDecl, gargs []GenArg, pos syntax.Pos) *FuncInstance {
	return c.getOrInstantiateFuncWithOverrides(fd, gargs, nil, pos)
}

func (c *Checker) getOrInstantiateFuncWithOverrides(fd *syntax.FuncDecl, gargs []GenArg, overrides map[int]*Type, pos syntax.Pos) *FuncInstance {
	typeEnv := make(map[string]GenArg)
	if len(gargs) != len(fd.TypeParams) {
		c.err(pos, "function %s expects %d generic argument(s), got %d", fd.Name, len(fd.TypeParams), len(gargs))
		return nil
	}
	for i, tp := range fd.TypeParams {
		typeEnv[tp.Name] = gargs[i]
	}

	key := fd.Name
	if len(gargs) > 0 {
		parts := make([]string, len(gargs))
		for i, g := range gargs {
			parts[i] = g.Key()
		}
		key = fmt.Sprintf("%s_G%d_%s", fd.Name, len(gargs), strings.Join(parts, "_"))
	}
	if len(overrides) > 0 {
		var iparts []string
		for i := 0; i < len(fd.Params); i++ {
			if ov, ok := overrides[i]; ok {
				base := derefPtr(ov)
				immut := 0
				if ov.IsImmut {
					immut = 1
				}
				iparts = append(iparts, fmt.Sprintf("P%dI%d_%s", i, immut, base.Canonical()))
			}
		}
		key = fmt.Sprintf("%s_IF_%s", key, strings.Join(iparts, "_"))
	}
	if existing, ok := c.funcCache[key]; ok {
		return existing
	}

	cName := "KARSIS_" + c.prog.PkgName + "_" + fd.Name
	if fd.Name == "main" {
		cName = "karsis_user_main"
	} else if len(gargs) > 0 || len(overrides) > 0 {
		cName = "KARSIS_" + c.prog.PkgName + "_" + key
	}

	fi := &FuncInstance{
		Decl:      fd,
		Name:      fd.Name,
		IsService: fd.IsService,
		TypeEnv:   typeEnv,
		CName:     cName,
	}
	c.funcCache[key] = fi
	c.prog.Funcs = append(c.prog.Funcs, fi)
	if (len(gargs) == 0 && len(overrides) == 0) || c.prog.FuncsByName[fd.Name] == nil {
		c.prog.FuncsByName[fd.Name] = fi
	}

	var paramSecret, retSecret bool
	fi.Params, paramSecret = c.validateFuncParams("function", fd.Name, fd.Params, typeEnv, overrides, true)
	var hasStreamRet bool
	fi.Returns, hasStreamRet, retSecret = c.validateFuncReturns("function", fd.Name, fd.Returns, fd.Body.Contracts, fd.Pos, typeEnv, true)
	if paramSecret || retSecret {
		fi.HasSecret = true
		c.prog.HasSecret = true
	}

	// main signature check: int main() or void main()
	if fd.Name == "main" {
		if fi.IsService {
			c.err(fd.Pos, "main function cannot have the service modifier")
		}
		if len(fd.TypeParams) > 0 {
			c.err(fd.Pos, "main function cannot have generic type parameters")
		}
		if len(fd.Params) > 0 {
			c.err(fd.Pos, "main function must take no parameters")
		}
		if len(fi.Returns) != 1 || (fi.Returns[0].Type.Kind != I32 && fi.Returns[0].Type.Kind != Void) {
			c.err(fd.Pos, "main function must return int or void")
		}
	}

	// Producer detection
	if hasStreamRet && len(fi.Returns) > 1 {
		c.err(fd.Pos, "stream producer %q cannot have multiple return values", fd.Name)
	}
	if len(fi.Returns) == 1 && fi.Returns[0].Type.Kind == Stream {
		fi.IsProducer = true
		if fi.IsService {
			c.err(fd.Pos, "service function %q cannot be a stream producer", fd.Name)
		}
		if c.prog.Opts.Metal {
			c.err(fd.Pos, "stream producer %q is ill-formed in --metal mode", fd.Name)
		}
		if fi.Returns[0].Name == "" {
			c.err(fd.Pos, "stream producer %q must have a named return stream", fd.Name)
		}
		prodForbidden := map[Kind]string{Pointer: "pointer", View: "view", Box: "box", Vec: "vec", Slot: "slot", Interface: "interface"}
		for _, p := range fi.Params {
			if p.Type == nil {
				continue
			}
			if lbl, bad := prodForbidden[p.Type.Kind]; bad {
				c.err(fd.Pos, "stream producer %q cannot accept %s parameter %q of type %s", fd.Name, lbl, p.Name, p.Type)
			} else if p.Type.ContainsSecret() {
				c.err(fd.Pos, "stream producer %q cannot accept secret parameter %q of type %s", fd.Name, p.Name, p.Type)
			} else if isOSHandleType(p.Type) {
				c.err(fd.Pos, "stream producer %q cannot accept OS handle parameter %q of type %s", fd.Name, p.Name, p.Type)
			}
		}
	}
	if fi.IsService {
		if c.prog.Opts.Metal {
			c.err(fd.Pos, "service function %q is ill-formed in --metal mode", fd.Name)
		}
		if fi.HasSecret {
			c.err(fd.Pos, "service function %q cannot accept or return secret types", fd.Name)
		}
	}

	// Check body
	prevCaller := c.curCaller
	c.curCaller = fi.CName
	c.callerPos[c.curCaller] = fd.Pos
	sc := &scope{
		fn:      fi,
		vars:    make(map[string]*varBinding),
		aliases: make(map[string]*Type),
		inMain:  fd.Name == "main",
		inSvc:   fd.IsService,
		inProd:  fi.IsProducer,
	}
	for _, p := range fi.Params {
		sc.vars[p.Name] = &varBinding{Name: p.Name, Type: p.Type, Used: false, Pos: fd.Pos, IsParam: true}
	}
	for _, r := range fi.Returns {
		if r.Name != "" {
			sc.vars[r.Name] = &varBinding{Name: r.Name, Type: r.Type, IsRet: true, Used: true, Pos: fd.Pos}
		}
	}
	prevCRP := c.constReqPos
	if len(gargs) > 0 && pos.Line > 0 {
		c.constReqPos = pos
	}
	c.checkFnBlock(fd.Body, sc, fi.Returns, typeEnv)
	c.constReqPos = prevCRP
	c.curCaller = prevCaller

	return fi
}

func (c *Checker) addCallEdge(callee string) {
	if c.curCaller == "" || callee == "" {
		return
	}
	if c.callEdges[c.curCaller] == nil {
		c.callEdges[c.curCaller] = make(map[string]bool)
	}
	c.callEdges[c.curCaller][callee] = true
}

func (s *scope) child() *scope {
	return &scope{
		parent:      s,
		vars:        make(map[string]*varBinding),
		aliases:     make(map[string]*Type),
		isLoop:      s.isLoop,
		inSwitch:    s.inSwitch,
		isDefer:     s.isDefer,
		isCtor:      s.isCtor,
		fn:          s.fn,
		method:      s.method,
		inMain:      s.inMain,
		inSvc:       s.inSvc,
		inProd:      s.inProd,
		breakStates:    s.breakStates,
		continueStates: s.continueStates,
	}
}

func (s *scope) lookup(name string) *varBinding {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.vars[name]; ok {
			return b
		}
	}
	return nil
}

func (s *scope) lookupWithScope(name string) (*varBinding, *scope) {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.vars[name]; ok {
			return b, cur
		}
	}
	return nil, nil
}

func scopeContains(outer, inner *scope) bool {
	for cur := inner; cur != nil; cur = cur.parent {
		if cur == outer {
			return true
		}
	}
	return false
}

func (s *scope) isIterLocked(name string) bool {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.iterLock != nil && cur.iterLock[name] {
			return true
		}
	}
	return false
}

func (s *scope) lookupAlias(name string) (*Type, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if t, ok := cur.aliases[name]; ok {
			return t, true
		}
	}
	return nil, false
}

func (s *scope) isInWith() bool {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.inWith {
			return true
		}
	}
	return false
}
