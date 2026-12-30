package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"karsis/analysis"
	"karsis/compiler"
	"karsis/diag"
	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/target"
	_ "karsis/targets/c17"
	_ "karsis/targets/ts"
)

// ============================================================================
// Minimal JSON-RPC / LSP types
// ============================================================================

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"-"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (r rpcResponse) MarshalJSON() ([]byte, error) {
	if r.Error != nil {
		return json.Marshal(struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Error   *rpcError       `json:"error"`
		}{
			JSONRPC: r.JSONRPC,
			ID:      r.ID,
			Error:   r.Error,
		})
	}
	return json.Marshal(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result"`
	}{
		JSONRPC: r.JSONRPC,
		ID:      r.ID,
		Result:  r.Result,
	})
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspDiagnostic struct {
	Range    lspRange `json:"range"`
	Severity int      `json:"severity"` // 1=Error, 2=Warning, 3=Info, 4=Hint
	Code     string   `json:"code,omitempty"`
	Source   string   `json:"source"`
	Message  string   `json:"message"`
}

type lspMarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type lspCompletionItem struct {
	Label         string            `json:"label"`
	Kind          int               `json:"kind"` // 2=Method, 3=Function, 6=Variable, 7=Class/Struct, 9=Module, 13=Enum, 14=Keyword, 21=Constant
	Detail        string            `json:"detail,omitempty"`
	Documentation *lspMarkupContent `json:"documentation,omitempty"`
}

type lspHover struct {
	Contents lspMarkupContent `json:"contents"`
}

type lspParameterInfo struct {
	Label [2]int `json:"label"`
}

type lspSignatureInfo struct {
	Label         string             `json:"label"`
	Documentation *lspMarkupContent  `json:"documentation,omitempty"`
	Parameters    []lspParameterInfo `json:"parameters,omitempty"`
}

type lspSignatureHelp struct {
	Signatures      []lspSignatureInfo `json:"signatures"`
	ActiveSignature int                `json:"activeSignature"`
	ActiveParameter int                `json:"activeParameter"`
}

type lspInlayHint struct {
	Position    lspPosition `json:"position"`
	Label       string      `json:"label"`
	Kind        int         `json:"kind,omitempty"` // 1=Type, 2=Parameter
	PaddingLeft bool        `json:"paddingLeft,omitempty"`
}

// ============================================================================
// Server state
// ============================================================================

type server struct {
	in   *bufio.Reader
	out  io.Writer
	docs map[string]string
	last map[string]*sema.CheckedProgram // cached last good CheckedProgram per URI
	asts map[string][]*syntax.File       // cached last parsed AST files per URI (for uninstantiated generics)
}

func newServer() *server {
	return &server{
		in:   bufio.NewReader(os.Stdin),
		out:  os.Stdout,
		docs: make(map[string]string),
		last: make(map[string]*sema.CheckedProgram),
		asts: make(map[string][]*syntax.File),
	}
}

func (s *server) writeMsg(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.out, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return err
}

const (
	maxContentLength    = 32 << 20 // 32 MiB
	maxHeaderLineLength = 8 << 10  // 8 KiB
	maxHeaderLines      = 128
)

func readLineLimited(r *bufio.Reader, max int) (string, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			return "", fmt.Errorf("LSP header line exceeds maximum %d bytes", max)
		}
		buf = append(buf, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return "", err
		}
		return string(buf), nil
	}
}

func (s *server) readMsg() ([]byte, error) {
	contentLen := -1
	for lines := 0; ; lines++ {
		if lines >= maxHeaderLines {
			return nil, fmt.Errorf("too many LSP header lines (max %d)", maxHeaderLines)
		}
		line, err := readLineLimited(s.in, maxHeaderLineLength)
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			v := strings.TrimSpace(line[len("content-length:"):])
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, err
			}
			contentLen = n
		}
	}
	if contentLen < 0 {
		return nil, fmt.Errorf("missing Content-Length header")
	}
	if contentLen > maxContentLength {
		return nil, fmt.Errorf("Content-Length %d exceeds maximum %d", contentLen, maxContentLength)
	}
	buf := make([]byte, contentLen)
	if _, err := io.ReadFull(s.in, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func uriToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return strings.TrimPrefix(uri, "file://")
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil {
		return u.Path
	}
	return p
}

// ============================================================================
// Checking
// ============================================================================

func (s *server) checkAndPublish(uri string) {
	path := uriToPath(uri)
	if path == "" {
		return
	}
	absPath, _ := filepath.Abs(path)
	pkgDir := filepath.Dir(absPath)

	var allDiags []diag.Diagnostic
	var prog *sema.CheckedProgram
	var astFiles []*syntax.File

	// Try full project package loading when the file lives under a karsis.mod project root
	if projRoot, ok := compiler.FindProjectRoot(absPath); ok {
		codeRoot := projRoot
		rel, rErr := filepath.Rel(codeRoot, pkgDir)
		pkgKey := "main"
		pkgDefault := "main"
		if rErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			pkgKey = filepath.ToSlash(rel)
			pkgDefault = filepath.Base(pkgDir)
		} else if st, err := os.Stat(filepath.Join(projRoot, "main")); err == nil && st.IsDir() {
			pkgKey = "__root__"
		}

		// If the user has unsaved edits for this URI or any sibling file in the
		// same package directory, run fast in-memory parse+check using the cached
		// package dependencies so diagnostics update while typing.
		text, hasBuf := s.docs[uri]
		hasUnsaved := false
		if hasBuf {
			if diskData, rErr := os.ReadFile(absPath); rErr != nil || string(diskData) != text {
				hasUnsaved = true
			}
		}
		if !hasUnsaved {
			for docURI, docText := range s.docs {
				dp, _ := filepath.Abs(uriToPath(docURI))
				if dp == absPath || filepath.Dir(dp) != pkgDir {
					continue
				}
				ext := filepath.Ext(dp)
				if ext != ".krs" && ext != ".krx" {
					continue
				}
				if diskData, rErr := os.ReadFile(dp); rErr != nil || string(diskData) != docText {
					hasUnsaved = true
					break
				}
			}
		}
		if hasUnsaved {
			if !hasBuf {
				if diskData, rErr := os.ReadFile(absPath); rErr == nil {
					text = string(diskData)
				}
			}
			prog, astFiles, allDiags = s.checkInMemory(absPath, text, pkgKey, pkgDefault, "app")
		} else if res, err := compiler.CheckPath(absPath, false); res != nil {
			prog = res.Pkg
			astFiles = res.Files
			allDiags = append(allDiags, res.Diags...)
			if err != nil && len(res.Diags) == 0 {
				allDiags = append(allDiags, diag.Diagnostic{
					Category: "type",
					Severity: diag.Error,
					Pos:      diag.Pos{File: absPath, Line: 1, Column: 1},
					Message:  err.Error(),
				})
			}
		} else if err != nil {
			allDiags = append(allDiags, diag.Diagnostic{
				Category: "type",
				Severity: diag.Error,
				Pos:      diag.Pos{File: absPath, Line: 1, Column: 1},
				Message:  err.Error(),
			})
		}
	} else if text, ok := s.docs[uri]; ok {
		prog, astFiles, allDiags = s.checkInMemory(absPath, text, "main", "main", "single")
	}

	if len(astFiles) > 0 {
		s.asts[uri] = astFiles
	}
	hasSemaErrs := false
	for _, d := range allDiags {
		if d.Severity == diag.Error {
			hasSemaErrs = true
			break
		}
	}
	if prog != nil && !hasSemaErrs {
		s.last[uri] = prog
		if b, err := target.Get("c17"); err == nil {
			irProg := ir.Lower(prog)
			allDiags = append(allDiags, b.Validate(irProg, target.EmitOptions{})...)
		}
		if len(astFiles) > 0 {
			allDiags = append(allDiags, analysis.RunAll(prog, astFiles)...)
		}
	}

	lspDiags := make([]lspDiagnostic, 0, len(allDiags))
	for _, d := range allDiags {
		if d.Pos.File != "" {
			dfAbs, _ := filepath.Abs(d.Pos.File)
			if dfAbs != absPath {
				continue
			}
		}
		line := d.Pos.Line - 1
		if line < 0 {
			line = 0
		}
		col := d.Pos.Column - 1
		if col < 0 {
			col = 0
		}
		sev := 1
		switch d.Severity {
		case diag.Warning:
			sev = 2
		case diag.Info:
			sev = 3
		case diag.Hint:
			sev = 4
		}
		lspDiags = append(lspDiags, lspDiagnostic{
			Range: lspRange{
				Start: lspPosition{Line: line, Character: col},
				End:   lspPosition{Line: line, Character: col + 1},
			},
			Severity: sev,
			Code:     d.Code,
			Source:   "karsis",
			Message:  diag.StripClause(d.Message),
		})
	}
	_ = s.writeMsg(rpcNotification{
		JSONRPC: "2.0",
		Method:  "textDocument/publishDiagnostics",
		Params: map[string]any{
			"uri":         uri,
			"diagnostics": lspDiags,
		},
	})
}

func (s *server) checkInMemory(filePath, text, pkgKey, pkgDefault string, modes ...string) (*sema.CheckedProgram, []*syntax.File, []diag.Diagnostic) {
	mode := "app"
	if len(modes) > 0 && modes[0] != "" {
		mode = modes[0]
	}
	absTarget, _ := filepath.Abs(filePath)
	curDir := filepath.Dir(absTarget)
	type srcEntry struct {
		path string
		text string
	}
	sources := []srcEntry{{path: filePath, text: text}}
	if mode != "single" {
		openByPath := make(map[string]string, len(s.docs))
		for k, v := range s.docs {
			kp, _ := filepath.Abs(uriToPath(k))
			openByPath[kp] = v
		}
		if entries, err := os.ReadDir(curDir); err == nil {
			var sibPaths []string
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				ext := filepath.Ext(e.Name())
				if ext != ".krs" && ext != ".krx" {
					continue
				}
				sp, _ := filepath.Abs(filepath.Join(curDir, e.Name()))
				if sp == absTarget {
					continue
				}
				sibPaths = append(sibPaths, sp)
			}
			sort.Strings(sibPaths)
			for _, sp := range sibPaths {
				if buf, ok := openByPath[sp]; ok {
					sources = append(sources, srcEntry{path: sp, text: buf})
				} else if data, err := os.ReadFile(sp); err == nil {
					sources = append(sources, srcEntry{path: sp, text: string(data)})
				}
			}
		}
	}

	var diags []diag.Diagnostic
	// Gather known type names from cached package if available so parser handles structs cleanly.
	var extraTypes []string
	var deps map[string]*sema.CheckedProgram
	var cached *sema.CheckedProgram
	keys := make([]string, 0, len(s.last))
	for k := range s.last {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		kp, _ := filepath.Abs(uriToPath(k))
		if filepath.Dir(kp) != curDir {
			continue
		}
		cp := s.last[k]
		if cp != nil && (cp.PkgName == pkgDefault || (pkgKey == "main" && cp.PkgName == "main")) {
			cached = cp
			break
		}
	}
	if cached != nil {
		deps = cached.ImportedPkgs
		for _, st := range cached.Structs {
			if st.Type != nil {
				extraTypes = append(extraTypes, st.Type.Name)
			}
		}
		for _, en := range cached.Enums {
			if en.Type != nil {
				extraTypes = append(extraTypes, en.Type.Name)
			}
		}
	}

	var astFiles []*syntax.File
	hasKrs, hasKrx := false, false
	for _, src := range sources {
		switch filepath.Ext(src.path) {
		case ".krs":
			hasKrs = true
		case ".krx":
			hasKrx = true
		}
	}
	if hasKrs && hasKrx {
		diags = append(diags, diag.Diagnostic{
			Category: "syntax",
			Severity: diag.Error,
			Pos:      diag.Pos{File: filePath, Line: 1, Column: 1},
			Message:  fmt.Sprintf("error: cannot mix .krs and .krx files in the same package %s", curDir),
		})
		return nil, nil, diags
	}
	isKarex := hasKrx
	hasParseErr := false
	type lexedSrc struct {
		path string
		toks []syntax.Token
	}
	lexed := make([]lexedSrc, 0, len(sources))
	pkgTypeNames := append([]string(nil), extraTypes...)
	for _, src := range sources {
		lx := syntax.NewLexer(src.path, src.text)
		toks, lerrs := lx.Tokenize()
		for _, le := range lerrs {
			diags = append(diags, diag.Diagnostic{
				Category: "lexer",
				Severity: diag.Error,
				Pos:      diag.Pos{File: le.Pos.File, Line: le.Pos.Line, Column: le.Pos.Column, Offset: le.Pos.Offset},
				Message:  le.Msg,
			})
		}
		ts, _ := syntax.PrescanFile(toks)
		pkgTypeNames = append(pkgTypeNames, ts...)
		lexed = append(lexed, lexedSrc{path: src.path, toks: toks})
	}
	for _, ls := range lexed {
		p := syntax.NewParser(ls.path, ls.toks, pkgTypeNames...)
		af, perrs := p.ParseFile()
		for _, pe := range perrs {
			diags = append(diags, diag.Diagnostic{
				Category: "syntax",
				Severity: diag.Error,
				Pos:      diag.Pos{File: pe.Pos.File, Line: pe.Pos.Line, Column: pe.Pos.Column, Offset: pe.Pos.Offset},
				Message:  pe.Msg,
			})
		}
		if af == nil || len(perrs) > 0 {
			hasParseErr = true
			continue
		}
		astFiles = append(astFiles, af)
	}
	if hasParseErr || len(astFiles) == 0 {
		return nil, nil, diags
	}
	prog, cerrs := sema.Check(astFiles, sema.Options{
		Mode:         mode,
		PkgName:      pkgDefault,
		PkgImport:    pkgKey,
		IsKarex:      isKarex,
		VRACheck:     true,
		ImportedPkgs: deps,
	})
	for _, ce := range cerrs {
		cat := "type"
		if strings.HasPrefix(ce.Msg, "VRA:") {
			cat = "vra"
		}
		diags = append(diags, diag.Diagnostic{
			Category: cat,
			Severity: diag.Error,
			Pos:      diag.Pos{File: ce.Pos.File, Line: ce.Pos.Line, Column: ce.Pos.Column, Offset: ce.Pos.Offset},
			Message:  ce.Msg,
		})
	}
	return prog, astFiles, diags
}

// ============================================================================
// Signature & Contract Formatting (shared by Completion, Hover, SignatureHelp)
// ============================================================================

type sigInfo struct {
	label     string
	doc       string
	paramSpans [][2]int
}

func formatExpr(e syntax.Expr) string {
	if e == nil {
		return ""
	}
	switch x := e.(type) {
	case *syntax.IdentExpr:
		return x.Name
	case *syntax.ThisExpr:
		return "this"
	case *syntax.NilExpr:
		return "NIL"
	case *syntax.IntLitExpr:
		return x.Lexeme
	case *syntax.FloatLitExpr:
		return x.Lexeme
	case *syntax.StringLitExpr:
		return x.Lexeme
	case *syntax.CharLitExpr:
		return x.Lexeme
	case *syntax.BoolLitExpr:
		if x.Value {
			return "true"
		}
		return "false"
	case *syntax.UnaryExpr:
		return x.Op.String() + formatExpr(x.Operand)
	case *syntax.BinaryExpr:
		return formatExpr(x.Left) + " " + x.Op.String() + " " + formatExpr(x.Right)
	case *syntax.ChainedCmpExpr:
		var b strings.Builder
		for i, op := range x.Operands {
			if i > 0 && i-1 < len(x.Ops) {
				b.WriteString(" " + x.Ops[i-1].String() + " ")
			}
			b.WriteString(formatExpr(op))
		}
		return b.String()
	case *syntax.MemberExpr:
		return formatExpr(x.Target) + "." + x.Name
	case *syntax.IndexExpr:
		return formatExpr(x.Target) + "[" + formatExpr(x.Index) + "]"
	case *syntax.SliceExpr:
		return formatExpr(x.Target) + "[" + formatExpr(x.Low) + ":" + formatExpr(x.High) + "]"
	case *syntax.RangeExpr:
		return formatExpr(x.Low) + ".." + formatExpr(x.High)
	case *syntax.CompositeLitExpr:
		elems := make([]string, len(x.Elems))
		for i, el := range x.Elems {
			elems[i] = formatExpr(el)
		}
		prefix := ""
		if x.Type != nil {
			prefix = formatTypeExpr(x.Type)
		}
		return prefix + "{" + strings.Join(elems, ", ") + "}"
	case *syntax.ConversionExpr:
		if x.IsSecret {
			if x.Type != nil {
				return "secret " + formatTypeExpr(x.Type) + "(" + formatExpr(x.Expr) + ")"
			}
			return "secret(" + formatExpr(x.Expr) + ")"
		}
		return formatTypeExpr(x.Type) + "(" + formatExpr(x.Expr) + ")"
	case *syntax.TryExpr:
		return "try " + formatExpr(x.Expr)
	case *syntax.DeclassifyExpr:
		return "declassify(" + formatExpr(x.Expr) + ")"
	case *syntax.CallExpr:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = formatExpr(a.Expr)
		}
		return formatExpr(x.Callee) + "(" + strings.Join(args, ", ") + ")"
	case *syntax.TypeBoundExpr:
		return x.Kind.String() + "." + x.Bound
	case *syntax.SizeAlignExpr:
		return x.Op.String() + "(...)"
	default:
		return fmt.Sprint(e)
	}
}

func typeString(t *sema.Type) string {
	if t == nil {
		return "unknown"
	}
	return t.String()
}

func formatReturns(rets []sema.ReturnInfo) string {
	if len(rets) == 0 || (len(rets) == 1 && rets[0].Type != nil && rets[0].Type.Kind == sema.Void) {
		return "void"
	}
	if len(rets) == 1 {
		r := rets[0]
		if r.Name != "" {
			return "(" + typeString(r.Type) + " " + r.Name + ")"
		}
		return typeString(r.Type)
	}
	parts := make([]string, len(rets))
	for i, r := range rets {
		if r.Name != "" {
			parts[i] = typeString(r.Type) + " " + r.Name
		} else {
			parts[i] = typeString(r.Type)
		}
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func buildSigInfo(prefix, name string, typeParams []string, params []string, suffix string, doc string) sigInfo {
	var b strings.Builder
	if prefix != "" {
		b.WriteString(prefix)
		b.WriteByte(' ')
	}
	b.WriteString(name)
	if len(typeParams) > 0 {
		b.WriteByte('[')
		b.WriteString(strings.Join(typeParams, ", "))
		b.WriteByte(']')
	}
	b.WriteByte('(')
	spans := make([][2]int, len(params))
	for i, p := range params {
		if i > 0 {
			b.WriteString(", ")
		}
		start := b.Len()
		b.WriteString(p)
		spans[i] = [2]int{start, b.Len()}
	}
	b.WriteByte(')')
	if suffix != "" {
		b.WriteByte(' ')
		b.WriteString(suffix)
	}
	return sigInfo{label: b.String(), doc: doc, paramSpans: spans}
}

func formatContracts(constReqs []syntax.ConstRequireDecl, contracts []syntax.ContractClause, inferred *sema.Interval) string {
	var lines []string
	for _, cr := range constReqs {
		if len(cr.Clauses) == 0 {
			continue
		}
		parts := make([]string, len(cr.Clauses))
		for i, cl := range cr.Clauses {
			parts[i] = formatExpr(cl)
		}
		lines = append(lines, "- **const require:** `"+strings.Join(parts, ", ")+"`")
	}
	for _, cc := range contracts {
		if len(cc.Clauses) == 0 {
			continue
		}
		parts := make([]string, len(cc.Clauses))
		for i, cl := range cc.Clauses {
			parts[i] = formatExpr(cl)
		}
		label := "require"
		if cc.Kind == syntax.ENSURE {
			label = "ensure"
		}
		lines = append(lines, "- **"+label+":** `"+strings.Join(parts, ", ")+"`")
	}
	if inferred != nil {
		if iv := formatInterval(inferred); iv != "" {
			lines = append(lines, "- **inferred:** `"+iv+"`")
		}
	}
	return strings.Join(lines, "\n")
}

func formatFuncSig(fn *sema.FuncInstance) sigInfo {
	params := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		if p.Name != "" {
			params[i] = typeString(p.Type) + " " + p.Name
		} else {
			params[i] = typeString(p.Type)
		}
	}
	var tps []string
	var doc string
	var prefix string
	if fn.IsService {
		prefix = "service "
	} else if fn.IsProducer {
		prefix = "producer "
	}
	if fn.Decl != nil {
		for _, tp := range fn.Decl.TypeParams {
			tps = append(tps, tp.Name)
		}
		doc = formatContracts(fn.Decl.Body.ConstRequires, fn.Decl.Body.Contracts, fn.InferredRet)
	}
	return buildSigInfo(prefix+formatReturns(fn.Returns), fn.Name, tps, params, "", doc)
}

func formatMethodSig(owner string, md *sema.MethodInstance) sigInfo {
	params := make([]string, len(md.Params))
	for i, p := range md.Params {
		if p.Name != "" {
			params[i] = typeString(p.Type) + " " + p.Name
		} else {
			params[i] = typeString(p.Type)
		}
	}
	var tps []string
	var doc string
	suffix := ""
	if md.Decl != nil {
		for _, tp := range md.Decl.TypeParams {
			tps = append(tps, tp.Name)
		}
		if md.Decl.IsImmut {
			suffix = "immut"
		}
		doc = formatContracts(md.Decl.Body.ConstRequires, md.Decl.Body.Contracts, md.InferredRet)
	}
	name := md.Name
	if owner != "" {
		name = owner + "." + md.Name
	}
	return buildSigInfo(formatReturns(md.Returns), name, tps, params, suffix, doc)
}

func formatStdFuncSig(prefix, name string, sf *sema.StdFunc) sigInfo {
	params := make([]string, len(sf.Params))
	for i, p := range sf.Params {
		if p != nil {
			params[i] = p.String()
		} else {
			params[i] = "any"
		}
	}
	ret := "void"
	if len(sf.Returns) == 1 && sf.Returns[0] != nil {
		ret = sf.Returns[0].String()
	} else if len(sf.Returns) > 1 {
		rs := make([]string, len(sf.Returns))
		for i, r := range sf.Returns {
			if r != nil {
				rs[i] = r.String()
			} else {
				rs[i] = "any"
			}
		}
		ret = "(" + strings.Join(rs, ", ") + ")"
	}
	suffix := ""
	if sf.IsImmut {
		suffix = "immut"
	}
	var docLines []string
	if sf.HostedOnly {
		docLines = append(docLines, "- *Hosted (Level 2)*")
	}
	for _, r := range sf.Requires {
		docLines = append(docLines, "- **require:** `"+r+"`")
	}
	fullName := name
	if prefix != "" {
		fullName = prefix + "." + name
	}
	return buildSigInfo(ret, fullName, sf.TypeParams, params, suffix, strings.Join(docLines, "\n"))
}

func formatMarkdown(si sigInfo) *lspMarkupContent {
	var b strings.Builder
	b.WriteString("```c\n")
	b.WriteString(si.label)
	b.WriteString("\n```")
	if si.doc != "" {
		b.WriteString("\n\n")
		b.WriteString(si.doc)
	}
	return &lspMarkupContent{Kind: "markdown", Value: b.String()}
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func findDep(prog *sema.CheckedProgram, alias string) *sema.CheckedProgram {
	if prog == nil {
		return nil
	}
	for impPath, dep := range prog.ImportedPkgs {
		if dep == nil {
			continue
		}
		base := filepath.Base(filepath.FromSlash(impPath))
		if dep.PkgName == alias || base == alias || impPath == alias {
			return dep
		}
	}
	return nil
}

// resolveCallable returns signature info for a qualified (`pkg.fn` / `obj.method`) or unqualified (`fn`) name.
func resolveCallable(prog *sema.CheckedProgram, qualifier, name string) (sigInfo, bool) {
	if qualifier != "" {
		if mod := sema.GetStdModule(qualifier); mod != nil {
			if sf, ok := mod.Funcs[name]; ok {
				return formatStdFuncSig(qualifier, name, sf), true
			}
		}
		if dep := findDep(prog, qualifier); dep != nil {
			if fn, ok := dep.FuncsByName[name]; ok && fn.Decl != nil && fn.Decl.Vis == syntax.VisPublic {
				return formatFuncSig(fn), true
			}
			for _, fn := range dep.Funcs {
				if fn.Name == name && fn.Decl != nil && fn.Decl.Vis == syntax.VisPublic {
					return formatFuncSig(fn), true
				}
			}
		}
		if prog != nil {
			// Check struct/type name method (`Type.method`)
			if si, ok := prog.StructsByName[qualifier]; ok && si != nil {
				for _, md := range si.Methods {
					if md.Name == name {
						return formatMethodSig(qualifier, md), true
					}
				}
			}
			// Check stdlib methods by suffix (e.g. `conn.read`, `dt.toSystemTime`, `st.toUTC`)
			suffix := "." + name
			for modName := range prog.UsedStd {
				if mod := sema.GetStdModule(modName); mod != nil {
					for key, sf := range mod.Methods {
						if strings.HasSuffix(key, suffix) {
							tName := strings.TrimSuffix(key, suffix)
							return formatStdFuncSig(modName+"."+tName, name, sf), true
						}
					}
				}
			}
			// Fallback: any struct method matching `name` in current package
			for _, si := range prog.Structs {
				for _, md := range si.Methods {
					if md.Name == name {
						owner := ""
						if si.Type != nil {
							owner = si.Type.Name
						}
						return formatMethodSig(owner, md), true
					}
				}
			}
		}
		return sigInfo{}, false
	}
	if prog == nil {
		return sigInfo{}, false
	}
	if fn, ok := prog.FuncsByName[name]; ok && fn != nil {
		return formatFuncSig(fn), true
	}
	for _, fn := range prog.Funcs {
		if fn.Name == name {
			return formatFuncSig(fn), true
		}
	}
	if si, ok := prog.StructsByName[name]; ok && si != nil && len(si.CtorParams) > 0 {
		params := make([]string, len(si.CtorParams))
		for i, p := range si.CtorParams {
			if p.Name != "" {
				params[i] = typeString(p.Type) + " " + p.Name
			} else {
				params[i] = typeString(p.Type)
			}
		}
		var doc string
		if si.Ctor != nil {
			doc = formatContracts(si.Ctor.Body.ConstRequires, si.Ctor.Body.Contracts, nil)
		}
		return buildSigInfo(name, name, nil, params, "", doc), true
	}
	return sigInfo{}, false
}

// ============================================================================
// Hover & Signature Help
// ============================================================================

func identAtPos(text string, pos lspPosition) (qualifier, name string) {
	lines := strings.Split(text, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return "", ""
	}
	line := lines[pos.Line]
	col := pos.Character
	if col > len(line) {
		col = len(line)
	}
	if col < 0 {
		return "", ""
	}
	start := col
	for start > 0 && isIdentChar(line[start-1]) {
		start--
	}
	end := col
	for end < len(line) && isIdentChar(line[end]) {
		end++
	}
	if start == end {
		return "", ""
	}
	name = line[start:end]
	if start > 1 && line[start-1] == '.' {
		qEnd := start - 1
		qStart := qEnd
		for qStart > 0 && isIdentChar(line[qStart-1]) {
			qStart--
		}
		if qStart < qEnd {
			qualifier = line[qStart:qEnd]
		}
	}
	return qualifier, name
}

func callContextAtPos(text string, pos lspPosition) (qualifier, name string, activeParam int, isTypeArg bool, ok bool) {
	lines := strings.Split(text, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return "", "", 0, false, false
	}
	var offset int
	for i := 0; i < pos.Line; i++ {
		offset += len(lines[i]) + 1
	}
	col := pos.Character
	if col < 0 {
		col = 0
	}
	if col > len(lines[pos.Line]) {
		col = len(lines[pos.Line])
	}
	offset += col
	if offset > len(text) {
		offset = len(text)
	}

	depth := 0
	commas := 0
	inStr := false
	for i := offset - 1; i >= 0; i-- {
		c := text[i]
		if c == '"' {
			bsCount := 0
			for j := i - 1; j >= 0 && text[j] == '\\'; j-- {
				bsCount++
			}
			if bsCount%2 == 0 {
				inStr = !inStr
				continue
			}
		}
		if inStr {
			continue
		}
		switch c {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			if depth > 0 {
				depth--
				continue
			}
			if c != '(' && c != '[' {
				return "", "", 0, false, false
			}
			end := i
			for end > 0 && (text[end-1] == ' ' || text[end-1] == '\t') {
				end--
			}
			// If this is `fn[T, N](...)`, skip back over balanced `[...]` to find `fn`.
			if c == '(' && end > 0 && text[end-1] == ']' {
				bd := 1
				j := end - 2
				for j >= 0 && bd > 0 {
					if text[j] == ']' {
						bd++
					} else if text[j] == '[' {
						bd--
					}
					j--
				}
				if bd == 0 {
					end = j + 1
					for end > 0 && (text[end-1] == ' ' || text[end-1] == '\t') {
						end--
					}
				}
			}
			start := end
			for start > 0 && isIdentChar(text[start-1]) {
				start--
			}
			if start == end {
				return "", "", 0, false, false
			}
			name = text[start:end]
			if start > 1 && text[start-1] == '.' {
				qEnd := start - 1
				qStart := qEnd
				for qStart > 0 && isIdentChar(text[qStart-1]) {
					qStart--
				}
				if qStart < qEnd {
					qualifier = text[qStart:qEnd]
				}
			}
			return qualifier, name, commas, c == '[', true
		case ',':
			if depth == 0 {
				commas++
			}
		}
	}
	return "", "", 0, false, false
}

func formatTypeExpr(t syntax.TypeExpr) string {
	if t == nil {
		return "void"
	}
	switch x := t.(type) {
	case *syntax.FundamentalType:
		return x.Kind.String()
	case *syntax.NamedType:
		s := x.Name
		if len(x.TypeArgs) > 0 {
			args := make([]string, len(x.TypeArgs))
			for i, a := range x.TypeArgs {
				if a.Type != nil {
					args[i] = formatTypeExpr(a.Type)
				} else {
					args[i] = formatExpr(a.Expr)
				}
			}
			s += "[" + strings.Join(args, ", ") + "]"
		}
		return s
	case *syntax.ArrayType:
		return "[" + formatExpr(x.Len) + "]" + formatTypeExpr(x.Elem)
	case *syntax.ViewType:
		return "view[" + formatTypeExpr(x.Elem) + "]"
	case *syntax.PointerType:
		return formatTypeExpr(x.Elem) + "*"
	case *syntax.NullableType:
		return formatTypeExpr(x.Elem) + "?"
	case *syntax.ImmutType:
		return "immut " + formatTypeExpr(x.Elem)
	case *syntax.SecretType:
		return "secret " + formatTypeExpr(x.Elem)
	case *syntax.StreamType:
		return "stream[" + formatTypeExpr(x.Elem) + ", " + formatExpr(x.Len) + "]"
	case *syntax.VecType:
		return "vec[" + formatTypeExpr(x.Elem) + "]"
	case *syntax.SlotType:
		return "slot[" + formatTypeExpr(x.Elem) + "]"
	default:
		return fmt.Sprint(t)
	}
}

func formatFuncDeclSig(fn *syntax.FuncDecl) sigInfo {
	var ret string
	switch len(fn.Returns) {
	case 0:
		ret = "void"
	case 1:
		r := fn.Returns[0]
		if r.Name != "" {
			ret = "(" + formatTypeExpr(r.Type) + " " + r.Name + ")"
		} else {
			ret = formatTypeExpr(r.Type)
		}
	default:
		parts := make([]string, len(fn.Returns))
		for i, r := range fn.Returns {
			if r.Name != "" {
				parts[i] = formatTypeExpr(r.Type) + " " + r.Name
			} else {
				parts[i] = formatTypeExpr(r.Type)
			}
		}
		ret = "(" + strings.Join(parts, ", ") + ")"
	}
	params := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		if p.Name != "" {
			params[i] = formatTypeExpr(p.Type) + " " + p.Name
		} else {
			params[i] = formatTypeExpr(p.Type)
		}
	}
	tps := make([]string, len(fn.TypeParams))
	for i, tp := range fn.TypeParams {
		if tp.Type != nil {
			tps[i] = formatTypeExpr(tp.Type) + " " + tp.Name
		} else {
			tps[i] = tp.Name
		}
	}
	prefix := ""
	if fn.IsService {
		prefix = "service "
	}
	doc := formatContracts(fn.Body.ConstRequires, fn.Body.Contracts, nil)
	return buildSigInfo(prefix+ret, fn.Name, tps, params, "", doc)
}

func resolveASTFunc(files []*syntax.File, name string) (sigInfo, bool) {
	for _, f := range files {
		if f == nil {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*syntax.FuncDecl); ok && fn.Name == name {
				return formatFuncDeclSig(fn), true
			}
		}
	}
	return sigInfo{}, false
}

func (s *server) handleHover(uri string, pos lspPosition) *lspHover {
	text := s.docs[uri]
	prog := s.last[uri]
	qual, name := identAtPos(text, pos)
	if name == "" {
		return nil
	}
	if si, ok := resolveCallable(prog, qual, name); ok {
		return &lspHover{Contents: *formatMarkdown(si)}
	}
	if qual == "" {
		if si, ok := resolveASTFunc(s.asts[uri], name); ok {
			return &lspHover{Contents: *formatMarkdown(si)}
		}
	}
	// Struct / enum / const hover
	if qual != "" {
		if mod := sema.GetStdModule(qual); mod != nil {
			if st, ok := mod.Structs[name]; ok && st != nil && st.StructInfo != nil {
				var lines []string
				lines = append(lines, fmt.Sprintf("struct %s.%s {", qual, name))
				for _, f := range st.StructInfo.Fields {
					vis := "public"
					if f.IsPrivate {
						vis = "private"
					}
					lines = append(lines, fmt.Sprintf("    %s %s %s", vis, typeString(f.Type), f.Name))
				}
				lines = append(lines, "}")
				return &lspHover{Contents: lspMarkupContent{Kind: "markdown", Value: "```c\n" + strings.Join(lines, "\n") + "\n```"}}
			}
			if c, ok := mod.Consts[name]; ok {
				return &lspHover{Contents: lspMarkupContent{Kind: "markdown", Value: fmt.Sprintf("```c\nconst %s %s.%s = %d\n```", typeString(c.Type), qual, name, c.IntVal)}}
			}
			if ift, ok := mod.Interfaces[name]; ok && ift != nil && ift.IfaceInfo != nil {
				var lines []string
				lines = append(lines, fmt.Sprintf("interface %s.%s {", qual, name))
				for _, m := range ift.IfaceInfo.Methods {
					ps := make([]string, len(m.Params))
					for i, p := range m.Params {
						ps[i] = typeString(p)
					}
					rs := make([]string, len(m.Returns))
					for i, r := range m.Returns {
						rs[i] = typeString(r)
					}
					lines = append(lines, fmt.Sprintf("    (%s) %s(%s)", strings.Join(rs, ", "), m.Name, strings.Join(ps, ", ")))
				}
				lines = append(lines, "}")
				return &lspHover{Contents: lspMarkupContent{Kind: "markdown", Value: "```c\n" + strings.Join(lines, "\n") + "\n```"}}
			}
		}
		if dep := findDep(prog, qual); dep != nil {
			if st, ok := dep.StructsByName[name]; ok && st.Type != nil {
				return hoverStruct(qual+"."+name, st)
			}
			if en, ok := dep.EnumsByName[name]; ok && en.Decl != nil {
				return hoverEnum(qual+"."+name, en)
			}
		}
		return nil
	}
	if prog != nil {
		if st, ok := prog.StructsByName[name]; ok && st.Type != nil {
			return hoverStruct(name, st)
		}
		if en, ok := prog.EnumsByName[name]; ok && en.Decl != nil {
			return hoverEnum(name, en)
		}
		if g, ok := prog.GlobalsByName[name]; ok && g.Type != nil {
			kw := "immut"
			if g.Decl != nil && g.Decl.IsConst {
				kw = "const"
			}
			return &lspHover{Contents: lspMarkupContent{Kind: "markdown", Value: fmt.Sprintf("```c\n%s %s %s\n```", kw, g.Type.String(), g.Name)}}
		}
	}
	return nil
}

func hoverStruct(name string, si *sema.StructInstance) *lspHover {
	var lines []string
	lines = append(lines, "struct "+name+" {")
	if si.Type != nil && si.Type.StructInfo != nil {
		for _, f := range si.Type.StructInfo.Fields {
			lines = append(lines, fmt.Sprintf("    %s %s", typeString(f.Type), f.Name))
		}
	}
	lines = append(lines, "}")
	return &lspHover{Contents: lspMarkupContent{Kind: "markdown", Value: "```c\n" + strings.Join(lines, "\n") + "\n```"}}
}

func hoverEnum(name string, en *sema.EnumInstance) *lspHover {
	members := make([]string, len(en.Decl.Members))
	for i, m := range en.Decl.Members {
		members[i] = m.Name
	}
	return &lspHover{Contents: lspMarkupContent{Kind: "markdown", Value: fmt.Sprintf("```c\nenum %s { %s }\n```", name, strings.Join(members, ", "))}}
}

func (s *server) handleSignatureHelp(uri string, pos lspPosition) *lspSignatureHelp {
	text := s.docs[uri]
	prog := s.last[uri]
	qual, name, activeParam, isTypeArg, ok := callContextAtPos(text, pos)
	if !ok {
		return nil
	}
	si, found := resolveCallable(prog, qual, name)
	if !found && qual == "" {
		si, found = resolveASTFunc(s.asts[uri], name)
	}
	if !found {
		return nil
	}
	params := make([]lspParameterInfo, len(si.paramSpans))
	for i, sp := range si.paramSpans {
		params[i] = lspParameterInfo{Label: sp}
	}
	if isTypeArg {
		activeParam = 0
	} else if activeParam >= len(params) && len(params) > 0 {
		activeParam = len(params) - 1
	}
	var doc *lspMarkupContent
	if si.doc != "" {
		doc = &lspMarkupContent{Kind: "markdown", Value: si.doc}
	}
	return &lspSignatureHelp{
		Signatures: []lspSignatureInfo{{
			Label:         si.label,
			Documentation: doc,
			Parameters:    params,
		}},
		ActiveSignature: 0,
		ActiveParameter: activeParam,
	}
}

// ============================================================================
// Completion
// ============================================================================

func wordBeforeDot(text string, pos lspPosition) (qual, name string) {
	lines := strings.Split(text, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return "", ""
	}
	line := lines[pos.Line]
	col := pos.Character
	if col < 0 {
		col = 0
	}
	if col > len(line) {
		col = len(line)
	}
	prefix := line[:col]
	// Strip partial identifier currently being typed after dot
	dot := strings.LastIndexByte(prefix, '.')
	if dot < 0 {
		return "", ""
	}
	// Make sure only identifier chars appear after '.'
	for i := dot + 1; i < len(prefix); i++ {
		if !isIdentChar(prefix[i]) {
			return "", ""
		}
	}
	end := dot
	start := end
	for start > 0 && isIdentChar(prefix[start-1]) {
		start--
	}
	name = prefix[start:end]
	if start > 1 && prefix[start-1] == '.' {
		qEnd := start - 1
		qStart := qEnd
		for qStart > 0 && isIdentChar(prefix[qStart-1]) {
			qStart--
		}
		if qStart < qEnd {
			qual = prefix[qStart:qEnd]
		}
	}
	return qual, name
}

func (s *server) handleCompletion(uri string, pos lspPosition) []lspCompletionItem {
	text := s.docs[uri]
	prog := s.last[uri]
	dotQual, pkgPrefix := wordBeforeDot(text, pos)

	seen := make(map[string]bool)
	items := []lspCompletionItem{}
	add := func(label string, kind int, detail string, doc ...string) {
		if label == "" || seen[label] {
			return
		}
		seen[label] = true
		item := lspCompletionItem{Label: label, Kind: kind, Detail: detail}
		if len(doc) > 0 && doc[0] != "" {
			item.Documentation = &lspMarkupContent{Kind: "markdown", Value: doc[0]}
		}
		items = append(items, item)
	}

	if pkgPrefix != "" {
		// 0. Chained dot completion (e.g. `conv.Err.`, `io.Err.`, `pkg.MyEnum.`, `pkg.MyStruct.`)
		if dotQual != "" {
			if mod := sema.GetStdModule(dotQual); mod != nil {
				if en, ok := mod.Enums[pkgPrefix]; ok && en != nil && en.EnumInfo != nil {
					for _, m := range en.EnumInfo.Members {
						add(m.Name, 20, dotQual+"."+pkgPrefix+"."+m.Name)
					}
				}
			}
			if dep := findDep(prog, dotQual); dep != nil {
				if en, ok := dep.EnumsByName[pkgPrefix]; ok && en.Decl != nil {
					for _, v := range en.Decl.Members {
						add(v.Name, 20, dotQual+"."+pkgPrefix+"."+v.Name)
					}
				}
			}
			addTypeMembers(prog, dotQual, pkgPrefix, add)
			if len(items) > 0 {
				sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
				return items
			}
		}
		// 1. Standard library module completion (io., net., os., ct., ...)
		if mod := sema.GetStdModule(pkgPrefix); mod != nil {
			for name, sf := range mod.Funcs {
				si := formatStdFuncSig(pkgPrefix, name, sf)
				add(name, 3, si.label, si.doc)
			}
			for name := range mod.Structs {
				add(name, 7, "struct "+pkgPrefix+"."+name)
			}
			for name := range mod.Enums {
				add(name, 13, "enum "+pkgPrefix+"."+name)
			}
			for name := range mod.Interfaces {
				add(name, 8, "interface "+pkgPrefix+"."+name)
			}
			for name, c := range mod.Consts {
				add(name, 21, fmt.Sprintf("const %s = %d", typeString(c.Type), c.IntVal))
			}
		}
		// 2. Imported local package completion (dns., tls13., http., html., ...)
		if dep := findDep(prog, pkgPrefix); dep != nil {
			for _, fn := range dep.Funcs {
				if fn.Decl != nil && fn.Decl.Vis == syntax.VisPublic {
					si := formatFuncSig(fn)
					add(fn.Name, 3, si.label, si.doc)
				}
			}
			for _, st := range dep.Structs {
				if st.Decl != nil && st.Decl.Vis == syntax.VisPublic && st.Type != nil {
					add(st.Type.Name, 7, "struct "+dep.PkgName+"."+st.Type.Name)
				}
			}
			for _, en := range dep.Enums {
				if en.Decl != nil && en.Decl.Vis == syntax.VisPublic && en.Type != nil {
					add(en.Type.Name, 13, "enum "+dep.PkgName+"."+en.Type.Name)
				}
			}
			for name, ifd := range dep.Ifaces {
				if ifd != nil && ifd.Vis == syntax.VisPublic {
					add(name, 8, "interface "+dep.PkgName+"."+name)
				}
			}
			for _, g := range dep.Globals {
				if g.Decl != nil && g.Decl.Vis == syntax.VisPublic {
					detail := "global"
					if g.Type != nil {
						detail = g.Type.String()
					}
					add(g.Name, 21, detail)
				}
			}
		}
		// 3. Enum variant completion (e.g. UrlErr.) & struct methods/fields on Type. or var.
		if prog != nil {
			for _, en := range prog.Enums {
				if en.Type != nil && en.Type.Name == pkgPrefix && en.Decl != nil {
					for _, v := range en.Decl.Members {
						add(v.Name, 20, en.Type.Name+"."+v.Name)
					}
				}
			}
		}
		// Resolve type name directly (`MyStruct.`) or via variable declaration (`st.`).
		typeQual, typeName := "", pkgPrefix
		if q, tn, ok := resolveVarType(text, pos, pkgPrefix, prog); ok {
			typeQual, typeName = q, tn
		}
		addTypeMembers(prog, typeQual, typeName, add)
		sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
		return items
	}

	// General completion: types, keywords, imports, and current package symbols
	for _, ty := range syntax.FundamentalTypes() {
		add(ty, 7, "type")
	}
	for _, kw := range syntax.Keywords() {
		add(kw, 14, "keyword")
	}
	if prog != nil {
		for mod := range prog.UsedStd {
			add(mod, 9, "stdlib")
		}
		for impPath, dep := range prog.ImportedPkgs {
			if dep != nil && dep.PkgName != "" {
				add(dep.PkgName, 9, "import "+impPath)
			} else {
				add(filepath.Base(filepath.FromSlash(impPath)), 9, "import")
			}
		}
		for _, fn := range prog.Funcs {
			si := formatFuncSig(fn)
			add(fn.Name, 3, si.label, si.doc)
		}
		for _, st := range prog.Structs {
			if st.Type != nil {
				add(st.Type.Name, 7, "struct")
			}
		}
		for _, en := range prog.Enums {
			if en.Type != nil {
				add(en.Type.Name, 13, "enum")
			}
		}
		for name := range prog.Ifaces {
			add(name, 8, "interface")
		}
		for _, g := range prog.Globals {
			add(g.Name, 6, "global")
		}
	}
	// Include uninstantiated generic (and any AST-parsed) functions from current file/package.
	for _, f := range s.asts[uri] {
		if f == nil {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*syntax.FuncDecl); ok {
				si := formatFuncDeclSig(fn)
				add(fn.Name, 3, si.label, si.doc)
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items
}

var builtinSizedBufMethods = map[string][]struct {
	name, detail, doc string
}{
	"conv.StrBuf": {
		{"len", "size_t len() immut", "- **ensure:** `res <= N`"},
		{"err", "conv.Err err() immut", ""},
		{"raw", "[N]char raw() immut", "Backing buffer (no NUL terminator; slice to `b.len()`)"},
		{"reset", "void reset()", "Resets `len = 0` and `err = OK`"},
		{"str", "void str(immut view[char] s)", "Appends bytes; sticky `Err.BUFFER_TOO_SMALL` on overflow"},
		{"ch", "void ch(char c)", "Appends one character; sticky `Err.BUFFER_TOO_SMALL` on overflow"},
		{"fmt", "void fmt[type T](T v)", "Appends formatted integer or bool"},
		{"fmtRadix", "void fmtRadix(ui64 v, ui8 base)", "- **require:** `2 <= base <= 36`"},
		{"fmtFloat", "void fmtFloat[type T](T v, ui8 precision)", "- *Hosted (Level 2)*\n- **require:** `precision <= 9` (float) or `<= 17` (double)"},
	},
	"io.Chunk": {
		{"len", "size_t len() immut", "- **ensure:** `res <= N`"},
		{"err", "io.Err err() immut", ""},
		{"raw", "[N]ui8 raw() immut", "Backing buffer; slice to `chunk.len()`"},
	},
}

func addTypeMembers(prog *sema.CheckedProgram, qual, typeName string, add func(label string, kind int, detail string, doc ...string)) {
	// Stdlib struct fields & methods (e.g. time.SystemTime, conv.StrBuf, net.TcpConn)
	checkStd := func(modName string) {
		if ms, ok := builtinSizedBufMethods[modName+"."+typeName]; ok {
			for _, m := range ms {
				add(m.name, 2, m.detail, m.doc)
			}
		}
		mod := sema.GetStdModule(modName)
		if mod == nil {
			return
		}
		if st, ok := mod.Structs[typeName]; ok && st != nil && st.StructInfo != nil {
			for _, f := range st.StructInfo.Fields {
				if !f.IsPrivate {
					add(f.Name, 5, typeString(f.Type)+" "+f.Name)
				}
			}
		}
		pfx := typeName + "."
		for key, sf := range mod.Methods {
			if strings.HasPrefix(key, pfx) {
				mName := strings.TrimPrefix(key, pfx)
				si := formatStdFuncSig(modName+"."+typeName, mName, sf)
				add(mName, 2, si.label, si.doc)
			}
		}
	}
	if qual != "" {
		checkStd(qual)
		if dep := findDep(prog, qual); dep != nil {
			if si, ok := dep.StructsByName[typeName]; ok && si != nil {
				addStructInstanceMembers(qual+"."+typeName, si, true, add)
			}
		}
		return
	}
	if prog != nil {
		if si, ok := prog.StructsByName[typeName]; ok && si != nil {
			addStructInstanceMembers(typeName, si, false, add)
		}
		for modName := range prog.UsedStd {
			checkStd(modName)
		}
	}
}

func addStructInstanceMembers(owner string, si *sema.StructInstance, publicOnly bool, add func(label string, kind int, detail string, doc ...string)) {
	if si.Type != nil && si.Type.StructInfo != nil {
		for _, f := range si.Type.StructInfo.Fields {
			if publicOnly && f.IsPrivate {
				continue
			}
			add(f.Name, 5, typeString(f.Type)+" "+f.Name)
		}
	}
	for _, md := range si.Methods {
		if publicOnly && (md.Decl == nil || md.Decl.Vis != syntax.VisPublic) {
			continue
		}
		mi := formatMethodSig(owner, md)
		add(md.Name, 2, mi.label, mi.doc)
	}
}

func isLikelyTypeName(cand string) bool {
	if strings.ContainsRune(cand, '.') {
		return true
	}
	switch cand {
	case "if", "else", "for", "loop", "switch", "case", "default", "break", "continue",
		"return", "defer", "with", "try", "require", "ensure", "const", "immut",
		"var", "let", "import", "package", "struct", "box", "enum", "interface",
		"type", "public", "private", "service", "producer", "declassify", "sizeof",
		"alignof", "true", "false", "NIL":
		return false
	}
	return true
}

// resolveVarType scans declarations in the current buffer (and globals) to find a variable's type.
func resolveVarType(text string, pos lspPosition, varName string, prog *sema.CheckedProgram) (qual, typeName string, ok bool) {
	lines := strings.Split(text, "\n")
	limit := pos.Line
	if limit >= len(lines) {
		limit = len(lines) - 1
	}
	if varName == "this" {
		for i := limit; i >= 0; i-- {
			line := strings.TrimSpace(lines[i])
			line = strings.TrimPrefix(line, "public ")
			line = strings.TrimPrefix(line, "private ")
			if strings.HasPrefix(line, "struct ") || strings.HasPrefix(line, "box ") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					name := strings.TrimRight(fields[1], "{[")
					if idx := strings.IndexByte(name, '['); idx > 0 {
						name = name[:idx]
					}
					if name != "" {
						return "", name, true
					}
				}
			}
		}
		return "", "", false
	}
	if prog != nil {
		if g, found := prog.GlobalsByName[varName]; found && g.Type != nil {
			return "", g.Type.Name, true
		}
	}
	for i := limit; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		search := 0
		for search < len(line) {
			rel := strings.Index(line[search:], varName)
			if rel < 0 {
				break
			}
			idx := search + rel
			search = idx + len(varName)
			after := idx + len(varName)
			if (idx != 0 && isIdentChar(line[idx-1])) || (after != len(line) && isIdentChar(line[after])) {
				continue
			}
			before := strings.TrimRight(strings.TrimSpace(line[:idx]), "*?& ")
			start := len(before)
			for start > 0 && (isIdentChar(before[start-1]) || before[start-1] == '.') {
				start--
			}
			cand := before[start:]
			if cand != "" && isLikelyTypeName(cand) {
				if dot := strings.LastIndexByte(cand, '.'); dot >= 0 {
					return cand[:dot], cand[dot+1:], true
				}
				return "", cand, true
			}
			rest := strings.TrimSpace(line[after:])
			if strings.HasPrefix(rest, ":=") {
				rhs := strings.TrimSpace(rest[2:])
				if paren := strings.IndexByte(rhs, '('); paren > 0 {
					callee := strings.TrimSpace(rhs[:paren])
					// Strip generic args like `conv.StrBuf[4]` -> `conv.StrBuf`.
					if br := strings.IndexByte(callee, '['); br > 0 {
						callee = strings.TrimSpace(callee[:br])
					}
					if dot := strings.LastIndexByte(callee, '.'); dot >= 0 {
						q, fn := callee[:dot], callee[dot+1:]
						if mod := sema.GetStdModule(q); mod != nil {
							if _, found := mod.Structs[fn]; found {
								return q, fn, true
							}
							if sf, found := mod.Funcs[fn]; found && len(sf.Returns) > 0 && sf.Returns[0] != nil {
								return q, sf.Returns[0].Name, true
							}
						}
						if dep := findDep(prog, q); dep != nil {
							if _, found := dep.StructsByName[fn]; found {
								return q, fn, true
							}
							if fi, found := dep.FuncsByName[fn]; found && len(fi.Returns) > 0 && fi.Returns[0].Type != nil {
								return q, fi.Returns[0].Type.Name, true
							}
						}
					} else if prog != nil {
						if _, found := prog.StructsByName[callee]; found {
							return "", callee, true
						}
						if fi, found := prog.FuncsByName[callee]; found && len(fi.Returns) > 0 && fi.Returns[0].Type != nil {
							return "", fi.Returns[0].Type.Name, true
						}
					}
				}
			}
		}
	}
	return "", "", false
}

// ============================================================================
// Inlay Hints (inferred ensure: return ranges in grayed-out text)
// ============================================================================

func formatInterval(iv *sema.Interval) string {
	if iv == nil || iv.Empty || (iv.Lo == nil && iv.Hi == nil) {
		return ""
	}
	if iv.Lo != nil && iv.Hi != nil && iv.Lo.Cmp(iv.Hi) == 0 {
		return fmt.Sprintf("ensure: == %s", iv.Lo.String())
	}
	loStr := "-∞"
	if iv.Lo != nil {
		loStr = iv.Lo.String()
	}
	hiStr := "+∞"
	if iv.Hi != nil {
		hiStr = iv.Hi.String()
	}
	return fmt.Sprintf("ensure: [%s, %s]", loStr, hiStr)
}

func (s *server) handleInlayHints(uri string) []lspInlayHint {
	prog := s.last[uri]
	if prog == nil {
		return []lspInlayHint{}
	}
	absPath, _ := filepath.Abs(uriToPath(uri))
	text := s.docs[uri]
	lines := strings.Split(text, "\n")

	var hints []lspInlayHint
	seen := make(map[int]bool)
	for _, fn := range prog.Funcs {
		if fn == nil || fn.Decl == nil || fn.InferredRet == nil {
			continue
		}
		// Skip functions that already have an explicit ensure: block
		hasEnsure := false
		for _, c := range fn.Decl.Body.Contracts {
			if c.Kind == syntax.ENSURE {
				hasEnsure = true
				break
			}
		}
		if hasEnsure {
			continue
		}
		fAbs, _ := filepath.Abs(fn.Decl.Pos.File)
		if fAbs != absPath {
			continue
		}
		line := fn.Decl.Pos.Line - 1
		if line < 0 || line >= len(lines) || seen[line] {
			continue
		}
		label := formatInterval(fn.InferredRet)
		if label == "" {
			continue
		}
		seen[line] = true
		col := len(strings.TrimRight(lines[line], " \t\r"))
		hints = append(hints, lspInlayHint{
			Position:    lspPosition{Line: line, Character: col},
			Label:       "  // " + label,
			Kind:        1,
			PaddingLeft: true,
		})
	}
	return hints
}

// ============================================================================
// Main loop
// ============================================================================

func (s *server) writeInvalidParams(id json.RawMessage, err error) {
	_ = s.writeMsg(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: -32602, Message: "invalid params: " + err.Error()},
	})
}

func (s *server) handleDidClose(uri string) {
	delete(s.docs, uri)
	delete(s.last, uri)
	delete(s.asts, uri)
	_ = s.writeMsg(rpcNotification{
		JSONRPC: "2.0",
		Method:  "textDocument/publishDiagnostics",
		Params: map[string]any{
			"uri":         uri,
			"diagnostics": []lspDiagnostic{},
		},
	})
}

func (s *server) handleRequest(req rpcRequest) bool {
	switch req.Method {
	case "initialize":
		_ = s.writeMsg(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"capabilities": map[string]any{
					"textDocumentSync": 1,
					"completionProvider": map[string]any{
						"triggerCharacters": []string{".", ":"},
					},
					"hoverProvider": true,
					"signatureHelpProvider": map[string]any{
						"triggerCharacters":   []string{"(", "[", ","},
						"retriggerCharacters": []string{",", " ", "["},
					},
					"inlayHintProvider": true,
				},
				"serverInfo": map[string]any{
					"name":    "karsis-lsp",
					"version": "0.1.0",
				},
			},
		})
	case "initialized":
		// no-op
	case "shutdown":
		_ = s.writeMsg(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: nil})
	case "exit":
		return false
	case "textDocument/didOpen":
		var p struct {
			TextDocument struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(req.Params, &p) == nil {
			s.docs[p.TextDocument.URI] = p.TextDocument.Text
			s.checkAndPublish(p.TextDocument.URI)
		}
	case "textDocument/didChange":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
		}
		if json.Unmarshal(req.Params, &p) == nil && len(p.ContentChanges) > 0 {
			s.docs[p.TextDocument.URI] = p.ContentChanges[len(p.ContentChanges)-1].Text
			s.checkAndPublish(p.TextDocument.URI)
		}
	case "textDocument/didSave":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(req.Params, &p) == nil {
			s.checkAndPublish(p.TextDocument.URI)
		}
	case "textDocument/didClose":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(req.Params, &p) == nil {
			s.handleDidClose(p.TextDocument.URI)
		}
	case "textDocument/hover":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Position lspPosition `json:"position"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeInvalidParams(req.ID, err)
			return true
		}
		_ = s.writeMsg(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  s.handleHover(p.TextDocument.URI, p.Position),
		})
	case "textDocument/signatureHelp":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Position lspPosition `json:"position"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeInvalidParams(req.ID, err)
			return true
		}
		_ = s.writeMsg(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  s.handleSignatureHelp(p.TextDocument.URI, p.Position),
		})
	case "textDocument/completion":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Position lspPosition `json:"position"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeInvalidParams(req.ID, err)
			return true
		}
		_ = s.writeMsg(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  s.handleCompletion(p.TextDocument.URI, p.Position),
		})
	case "textDocument/inlayHint":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeInvalidParams(req.ID, err)
			return true
		}
		_ = s.writeMsg(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  s.handleInlayHints(p.TextDocument.URI),
		})
	default:
		if len(req.ID) > 0 && string(req.ID) != "null" {
			_ = s.writeMsg(rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
			})
		}
	}
	return true
}

func main() {
	s := newServer()
	for {
		raw, err := s.readMsg()
		if err != nil {
			return
		}
		var req rpcRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		if !s.handleRequest(req) {
			return
		}
	}
}
