package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestURIToPathAndReadMsgErrors(t *testing.T) {
	// Malformed URI & bad escape.
	if got := uriToPath("file:///tmp/a%20b.krs"); got != "/tmp/a b.krs" {
		t.Fatalf("uriToPath escaped = %q", got)
	}
	if got := uriToPath("file:///tmp/bad%ZZ.krs"); !strings.Contains(got, "bad%ZZ.krs") {
		t.Fatalf("uriToPath bad escape = %q", got)
	}
	if got := uriToPath("not-a-uri://%ZZ"); !strings.Contains(got, "not-a-uri") {
		t.Fatalf("uriToPath malformed = %q", got)
	}
	if got := uriToPath("/plain/path.krs"); got != "/plain/path.krs" {
		t.Fatalf("uriToPath plain = %q", got)
	}

	// readMsg EOF.
	sEOF := &server{in: bufio.NewReader(strings.NewReader(""))}
	if _, err := sEOF.readMsg(); err == nil {
		t.Fatal("expected EOF error from readMsg")
	}

	// readMsg truncated body.
	sTrunc := &server{in: bufio.NewReader(strings.NewReader("Content-Length: 50\r\n\r\nshort"))}
	if _, err := sTrunc.readMsg(); err == nil {
		t.Fatal("expected truncated body error from readMsg")
	}
}

func TestCheckAndPublishAndCheckInMemory(t *testing.T) {
	// Empty URI is a no-op.
	s, out := newTestServer()
	s.checkAndPublish("")
	if out.Len() != 0 {
		t.Fatalf("expected no output for empty URI, got %s", out.String())
	}

	// Saved file under karsis.mod root with unsaved in-memory buffer (verifies line 231 fix!).
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "karsis.mod"), []byte("name = \"proj\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(proj, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	subFile := filepath.Join(sub, "sub.krs")
	if err := os.WriteFile(subFile, []byte("package sub\npublic int v() { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainFile := filepath.Join(proj, "main.krs")
	savedMain := "package main\nimport \"sub\"\nint main() { _ = sub.v(); return 0 }\n"
	if err := os.WriteFile(mainFile, []byte(savedMain), 0o644); err != nil {
		t.Fatal(err)
	}
	mainURI := "file://" + mainFile

	// 1. Saved file via CheckPath.
	s, out = newTestServer()
	s.docs[mainURI] = savedMain
	s.checkAndPublish(mainURI)
	msg := decodeSingleMsg(t, out)
	if msg["method"] != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %v", msg)
	}
	if _, ok := s.last[mainURI]; !ok {
		t.Fatal("expected cached CheckedProgram for saved karsis.mod project file")
	}

	// 2. Unsaved in-memory buffer under karsis.mod root (different from disk).
	// Also tests that checkInMemory reuses cached package deps & extraTypes.
	unsavedSub := "package sub\nstruct lowercase_bad { i32 x }\npublic int v() { return 1 }\n"
	subURI := "file://" + subFile
	s.docs[subURI] = unsavedSub
	out.Reset()
	s.checkAndPublish(subURI)
	msg = decodeSingleMsg(t, out)
	diags := msg["params"].(map[string]any)["diagnostics"].([]any)
	foundWarning := false
	for _, raw := range diags {
		d := raw.(map[string]any)
		if int(d["severity"].(float64)) == 2 {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("expected warning (severity 2) from unsaved buffer under karsis.mod root, got %v", diags)
	}

	// 3. checkInMemory with lexer error and parser error.
	s2, _ := newTestServer()
	if prog, asts, ds := s2.checkInMemory("/tmp/lex.krs", "int main() { @ }", "main", "main"); prog != nil || len(asts) != 0 || len(ds) == 0 {
		t.Fatalf("expected lexer error diags, got prog=%v asts=%v ds=%+v", prog, asts, ds)
	}
	if prog, asts, ds := s2.checkInMemory("/tmp/par.krs", "int main( {", "main", "main"); prog != nil || len(asts) != 0 || len(ds) == 0 {
		t.Fatalf("expected parser error diags, got prog=%v asts=%v ds=%+v", prog, asts, ds)
	}

	// 4. checkInMemory reusing cached package extraTypes & deps.
	s3, _ := newTestServer()
	s3.last["file:///tmp/cache.krs"] = &sema.CheckedProgram{
		PkgName: "main",
		Structs: []*sema.StructInstance{{Type: &sema.Type{Name: "CachedBox"}}},
		Enums:   []*sema.EnumInstance{{Type: &sema.Type{Name: "CachedKind"}}},
	}
	prog, _, _ := s3.checkInMemory("/tmp/use.krs", "package main\nstruct CachedBox { i32 x }\nenum CachedKind { A }\nvoid main() {}\n", "main", "main")
	if prog == nil {
		t.Fatal("expected checkInMemory with cached extraTypes to succeed")
	}

	// 5. Severity mapping & cross-file filtering with non-project file.
	tmpFile := filepath.Join(t.TempDir(), "warn.krs")
	warnSrc := "struct bad_name { i32 x }\nvoid main() {}\n"
	s4, out4 := newTestServer()
	s4.docs["file://"+tmpFile] = warnSrc
	s4.checkAndPublish("file://" + tmpFile)
	msg4 := decodeSingleMsg(t, out4)
	if len(msg4["params"].(map[string]any)["diagnostics"].([]any)) == 0 {
		t.Fatal("expected warning diagnostic for bad_name")
	}

	// 6. Unsaved edit with type error triggers severity 1 (Error).
	errFile := filepath.Join(t.TempDir(), "err.krs")
	s5, out5 := newTestServer()
	s5.docs["file://"+errFile] = "void main() { i32 x = \"bad\" }\n"
	s5.checkAndPublish("file://" + errFile)
	msg5 := decodeSingleMsg(t, out5)
	diags5 := msg5["params"].(map[string]any)["diagnostics"].([]any)
	if len(diags5) == 0 || int(diags5[0].(map[string]any)["severity"].(float64)) != 1 {
		t.Fatalf("expected error diagnostic severity 1, got %v", diags5)
	}
}

func TestFormattingHelpers(t *testing.T) {
	// formatExpr additional cases.
	if got := formatExpr(nil); got != "" {
		t.Fatalf("formatExpr(nil) = %q", got)
	}
	if got := formatExpr(&syntax.ThisExpr{}); got != "this" {
		t.Fatalf("formatExpr(ThisExpr) = %q", got)
	}
	if got := formatExpr(&syntax.NilExpr{}); got != "NIL" {
		t.Fatalf("formatExpr(NilExpr) = %q", got)
	}
	if got := formatExpr(&syntax.BoolLitExpr{Value: true}); got != "true" {
		t.Fatalf("formatExpr(true) = %q", got)
	}
	if got := formatExpr(&syntax.BoolLitExpr{Value: false}); got != "false" {
		t.Fatalf("formatExpr(false) = %q", got)
	}
	if got := formatExpr(&syntax.StringLitExpr{Lexeme: `"hi"`}); got != `"hi"` {
		t.Fatalf("formatExpr(StringLitExpr) = %q", got)
	}
	if got := formatExpr(&syntax.CharLitExpr{Lexeme: "'a'"}); got != "'a'" {
		t.Fatalf("formatExpr(CharLitExpr) = %q", got)
	}
	if got := formatExpr(&syntax.FloatLitExpr{Lexeme: "1.5"}); got != "1.5" {
		t.Fatalf("formatExpr(FloatLitExpr) = %q", got)
	}
	if got := formatExpr(&syntax.IndexExpr{
		Target: &syntax.IdentExpr{Name: "arr"},
		Index:  &syntax.IntLitExpr{Lexeme: "0"},
	}); got != "arr[0]" {
		t.Fatalf("formatExpr(IndexExpr) = %q", got)
	}
	if got := formatExpr(&syntax.UnaryExpr{
		Op:      syntax.MINUS,
		Operand: &syntax.IntLitExpr{Lexeme: "1"},
	}); got != "-1" {
		t.Fatalf("formatExpr(UnaryExpr) = %q", got)
	}
	if got := formatExpr(&syntax.ChainedCmpExpr{
		Operands: []syntax.Expr{
			&syntax.IntLitExpr{Lexeme: "0"},
			&syntax.IdentExpr{Name: "x"},
			&syntax.IntLitExpr{Lexeme: "10"},
		},
		Ops: []syntax.Kind{syntax.LT, syntax.LE},
	}); got != "0 < x <= 10" {
		t.Fatalf("formatExpr(ChainedCmpExpr) = %q", got)
	}
	if got := formatExpr(&syntax.TypeBoundExpr{Kind: syntax.KW_I32, Bound: "MAX"}); got != "i32.MAX" {
		t.Fatalf("formatExpr(TypeBoundExpr) = %q", got)
	}
	if got := formatExpr(&syntax.SizeAlignExpr{Op: syntax.SIZEOF}); got != "sizeof(...)" {
		t.Fatalf("formatExpr(SizeAlignExpr) = %q", got)
	}

	// formatReturns.
	if got := formatReturns(nil); got != "void" {
		t.Fatalf("formatReturns(nil) = %q", got)
	}
	if got := formatReturns([]sema.ReturnInfo{
		{Name: "a", Type: &sema.Type{Kind: sema.I32, Name: "i32"}},
		{Type: &sema.Type{Kind: sema.Bool, Name: "bool"}},
	}); got != "(int a, bool)" {
		t.Fatalf("formatReturns multi = %q", got)
	}

	// formatContracts with const require, empty clause skipped, require & ensure.
	doc := formatContracts(
		[]syntax.ConstRequireDecl{
			{Clauses: nil},
			{Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "N"}}},
		},
		[]syntax.ContractClause{
			{Kind: syntax.REQUIRE, Clauses: nil},
			{Kind: syntax.REQUIRE, Clauses: []syntax.Expr{&syntax.BoolLitExpr{Value: true}}},
			{Kind: syntax.ENSURE, Clauses: []syntax.Expr{&syntax.BoolLitExpr{Value: true}}},
		},
		nil,
	)
	if !strings.Contains(doc, "const require:") || !strings.Contains(doc, "require:") || !strings.Contains(doc, "ensure:") {
		t.Fatalf("unexpected formatContracts: %q", doc)
	}

	// formatTypeExpr coverage.
	if got := formatTypeExpr(nil); got != "void" {
		t.Fatalf("formatTypeExpr(nil) = %q", got)
	}
	if got := formatTypeExpr(&syntax.PointerType{Elem: &syntax.NamedType{Name: "T"}}); got != "T*" {
		t.Fatalf("formatTypeExpr(PointerType) = %q", got)
	}
	if got := formatTypeExpr(&syntax.SecretType{Elem: &syntax.FundamentalType{Kind: syntax.KW_UI8}}); got != "secret ui8" {
		t.Fatalf("formatTypeExpr(SecretType) = %q", got)
	}
	if got := formatTypeExpr(&syntax.StreamType{Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}, Len: &syntax.IntLitExpr{Lexeme: "8"}}); got != "stream[i32, 8]" {
		t.Fatalf("formatTypeExpr(StreamType) = %q", got)
	}

	// formatFuncSig service/producer prefixes & formatMethodSig immut.
	svcSig := formatFuncSig(&sema.FuncInstance{Name: "serve", IsService: true})
	if !strings.HasPrefix(svcSig.label, "service ") {
		t.Fatalf("expected service prefix, got %q", svcSig.label)
	}
	prodSig := formatFuncSig(&sema.FuncInstance{Name: "gen", IsProducer: true})
	if !strings.HasPrefix(prodSig.label, "producer ") {
		t.Fatalf("expected producer prefix, got %q", prodSig.label)
	}
	immutMd := formatMethodSig("S", &sema.MethodInstance{
		Name: "get",
		Decl: &syntax.MethodDecl{IsImmut: true},
	})
	if !strings.HasSuffix(immutMd.label, "immut") {
		t.Fatalf("expected immut suffix, got %q", immutMd.label)
	}

	// formatStdFuncSig hosted + multi-return + nil param.
	stdSig := formatStdFuncSig("m", "f", &sema.StdFunc{
		Params:     []*sema.Type{nil},
		Returns:    []*sema.Type{nil, {Kind: sema.I32, Name: "i32"}},
		IsImmut:    true,
		HostedOnly: true,
		Requires:   []string{"x > 0"},
	})
	if !strings.Contains(stdSig.label, "(any, int) m.f(any) immut") || !strings.Contains(stdSig.doc, "Hosted") {
		t.Fatalf("unexpected formatStdFuncSig: %+v", stdSig)
	}

	// formatFuncDeclSig service, unnamed return, multi-return.
	fd := &syntax.FuncDecl{
		Name:      "work",
		IsService: true,
		Params:    []syntax.Param{{Type: &syntax.FundamentalType{Kind: syntax.KW_I32}}},
		Returns: []syntax.ReturnItem{
			{Type: &syntax.FundamentalType{Kind: syntax.KW_I32}},
			{Name: "ok", Type: &syntax.FundamentalType{Kind: syntax.KW_BOOL}},
		},
	}
	fdSig := formatFuncDeclSig(fd)
	if !strings.Contains(fdSig.label, "service (i32, bool ok) work(i32)") {
		t.Fatalf("unexpected formatFuncDeclSig: %q", fdSig.label)
	}
}

func TestHoverCompletionResolveDepAndVarType(t *testing.T) {
	depProg := &sema.CheckedProgram{
		PkgName: "mylib",
		FuncsByName: map[string]*sema.FuncInstance{
			"pubFn": {
				Name: "pubFn",
				Decl: &syntax.FuncDecl{Name: "pubFn", Vis: syntax.VisPublic},
			},
		},
		StructsByName: map[string]*sema.StructInstance{
			"Widget": {
				Type: &sema.Type{
					Name: "Widget",
					StructInfo: &sema.StructType{
						Fields: []sema.StructField{{Name: "id", Type: &sema.Type{Kind: sema.I32, Name: "i32"}}},
					},
				},
				Decl: &syntax.StructDecl{Name: "Widget", Vis: syntax.VisPublic},
			},
		},
		EnumsByName: map[string]*sema.EnumInstance{
			"Mode": {
				Type: &sema.Type{Name: "Mode"},
				Decl: &syntax.EnumDecl{
					Name:    "Mode",
					Vis:     syntax.VisPublic,
					Members: []syntax.EnumMember{{Name: "Fast"}, {Name: "Slow"}},
				},
			},
		},
		Ifaces: map[string]*syntax.InterfaceDecl{
			"Runner": {Name: "Runner", Vis: syntax.VisPublic},
		},
		Globals: []*sema.GlobalInstance{
			{Name: "MAX", Type: &sema.Type{Kind: sema.I32, Name: "i32"}, Decl: &syntax.GlobalDecl{Vis: syntax.VisPublic}},
		},
	}
	depProg.Funcs = []*sema.FuncInstance{depProg.FuncsByName["pubFn"]}
	depProg.Structs = []*sema.StructInstance{depProg.StructsByName["Widget"]}
	depProg.Enums = []*sema.EnumInstance{depProg.EnumsByName["Mode"]}

	localEnum := &sema.EnumInstance{
		Type: &sema.Type{Name: "Color"},
		Decl: &syntax.EnumDecl{
			Name:    "Color",
			Members: []syntax.EnumMember{{Name: "Red"}, {Name: "Blue"}},
		},
	}
	prog := &sema.CheckedProgram{
		PkgName:      "main",
		ImportedPkgs: map[string]*sema.CheckedProgram{"github.com/t/mylib": depProg},
		UsedStd:      map[string]bool{"time": true},
		Enums:        []*sema.EnumInstance{localEnum},
		EnumsByName:  map[string]*sema.EnumInstance{"Color": localEnum},
		GlobalsByName: map[string]*sema.GlobalInstance{
			"gWidget": {Name: "gWidget", Type: &sema.Type{Name: "Widget"}},
		},
	}

	// findDep.
	if findDep(nil, "mylib") != nil {
		t.Fatal("findDep(nil) should be nil")
	}
	if findDep(prog, "mylib") != depProg {
		t.Fatal("findDep by PkgName failed")
	}
	if findDep(prog, "github.com/t/mylib") != depProg {
		t.Fatal("findDep by full import path failed")
	}

	// resolveCallable on dep public fn & missing.
	if si, ok := resolveCallable(prog, "mylib", "pubFn"); !ok || !strings.Contains(si.label, "pubFn") {
		t.Fatalf("resolveCallable dep pubFn failed: %+v %v", si, ok)
	}
	if _, ok := resolveCallable(prog, "mylib", "nope"); ok {
		t.Fatal("expected resolveCallable miss")
	}

	// hoverStruct & hoverEnum directly.
	hs := hoverStruct("Widget", depProg.StructsByName["Widget"])
	if !strings.Contains(hs.Contents.Value, "struct Widget") || !strings.Contains(hs.Contents.Value, "id") {
		t.Fatalf("unexpected hoverStruct: %+v", hs)
	}
	he := hoverEnum("Color", localEnum)
	if !strings.Contains(he.Contents.Value, "enum Color { Red, Blue }") {
		t.Fatalf("unexpected hoverEnum: %+v", he)
	}

	s, _ := newTestServer()
	uri := "file:///tmp/hc.krs"
	s.docs[uri] = "mylib.Widget\nmylib.Mode\nColor\nmylib.Mode.\nmylib.\ntime.\nColor.\n"
	s.last[uri] = prog

	// handleHover on dep struct, dep enum, local enum.
	if h := s.handleHover(uri, lspPosition{Line: 0, Character: 8}); h == nil || !strings.Contains(h.Contents.Value, "struct mylib.Widget") {
		t.Fatalf("unexpected dep struct hover: %+v", h)
	}
	if h := s.handleHover(uri, lspPosition{Line: 1, Character: 8}); h == nil || !strings.Contains(h.Contents.Value, "enum mylib.Mode") {
		t.Fatalf("unexpected dep enum hover: %+v", h)
	}
	if h := s.handleHover(uri, lspPosition{Line: 2, Character: 2}); h == nil || !strings.Contains(h.Contents.Value, "enum Color") {
		t.Fatalf("unexpected local enum hover: %+v", h)
	}

	hasLabel := func(items []lspCompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}

	// handleCompletion: dep enum (`mylib.Mode.`).
	if items := s.handleCompletion(uri, lspPosition{Line: 3, Character: 11}); !hasLabel(items, "Fast") || !hasLabel(items, "Slow") {
		t.Fatalf("dep enum completion missing Fast/Slow: %+v", items)
	}
	// handleCompletion: dep items (`mylib.`).
	depItems := s.handleCompletion(uri, lspPosition{Line: 4, Character: 6})
	for _, want := range []string{"pubFn", "Widget", "Mode", "Runner", "MAX"} {
		if !hasLabel(depItems, want) {
			t.Fatalf("dep completion missing %q: %+v", want, depItems)
		}
	}
	// handleCompletion: stdlib (`time.`).
	if items := s.handleCompletion(uri, lspPosition{Line: 5, Character: 5}); !hasLabel(items, "unixNow") {
		t.Fatalf("stdlib completion missing unixNow: %+v", items)
	}
	// handleCompletion: local enum (`Color.`).
	if items := s.handleCompletion(uri, lspPosition{Line: 6, Character: 6}); !hasLabel(items, "Red") || !hasLabel(items, "Blue") {
		t.Fatalf("local enum completion missing Red/Blue: %+v", items)
	}
	// handleCompletion: general items.
	genItems := s.handleCompletion(uri, lspPosition{Line: 0, Character: 0})
	if !hasLabel(genItems, "mylib") || !hasLabel(genItems, "time") || !hasLabel(genItems, "Color") {
		t.Fatalf("general completion missing expected symbols")
	}

	// resolveVarType: global, this, typed var, := from dep.
	if _, tn, ok := resolveVarType("", lspPosition{}, "gWidget", prog); !ok || tn != "Widget" {
		t.Fatalf("resolveVarType global failed: %q %v", tn, ok)
	}
	buf := "struct Foo {\n    void m() {\n        this.x\n    }\n}\nvoid f() {\n    mylib.Widget w = mylib.Widget{}\n    w2 := mylib.pubFn()\n}\n"
	if _, tn, ok := resolveVarType(buf, lspPosition{Line: 2, Character: 12}, "this", prog); !ok || tn != "Foo" {
		t.Fatalf("resolveVarType this failed: %q %v", tn, ok)
	}
	if q, tn, ok := resolveVarType(buf, lspPosition{Line: 7, Character: 5}, "w", prog); !ok || q != "mylib" || tn != "Widget" {
		t.Fatalf("resolveVarType typed var failed: %q %q %v", q, tn, ok)
	}
}

func TestHandleRequestLifecycle(t *testing.T) {
	s, out := newTestServer()

	// initialize.
	s.handleRequest(rpcRequest{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "initialize"})
	msg := decodeSingleMsg(t, out)
	if msg["result"].(map[string]any)["serverInfo"].(map[string]any)["name"] != "karsis-lsp" {
		t.Fatalf("unexpected initialize response: %v", msg)
	}
	out.Reset()

	// initialized (no-op).
	if !s.handleRequest(rpcRequest{JSONRPC: "2.0", Method: "initialized"}) {
		t.Fatal("initialized should return true")
	}
	if out.Len() != 0 {
		t.Fatalf("expected no output for initialized, got %s", out.String())
	}

	// didOpen, didChange, didSave.
	srcFile := filepath.Join(t.TempDir(), "app.krs")
	uri := "file://" + srcFile
	openParams, _ := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uri, "text": "void main() {}\n"},
	})
	s.handleRequest(rpcRequest{JSONRPC: "2.0", Method: "textDocument/didOpen", Params: openParams})
	if out.Len() == 0 {
		t.Fatal("expected publishDiagnostics after didOpen")
	}
	out.Reset()

	chgParams, _ := json.Marshal(map[string]any{
		"textDocument":   map[string]any{"uri": uri},
		"contentChanges": []map[string]any{{"text": "int main() { return 0 }\n"}},
	})
	s.handleRequest(rpcRequest{JSONRPC: "2.0", Method: "textDocument/didChange", Params: chgParams})
	if out.Len() == 0 {
		t.Fatal("expected publishDiagnostics after didChange")
	}
	out.Reset()

	saveParams, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": uri}})
	s.handleRequest(rpcRequest{JSONRPC: "2.0", Method: "textDocument/didSave", Params: saveParams})
	if out.Len() == 0 {
		t.Fatal("expected publishDiagnostics after didSave")
	}
	out.Reset()

	// hover, signatureHelp, completion, inlayHint valid calls.
	posParams, _ := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": 0, "character": 0},
	})
	for _, m := range []string{"textDocument/hover", "textDocument/signatureHelp", "textDocument/completion", "textDocument/inlayHint"} {
		out.Reset()
		s.handleRequest(rpcRequest{JSONRPC: "2.0", ID: json.RawMessage("2"), Method: m, Params: posParams})
		resp := decodeSingleMsg(t, out)
		if _, hasErr := resp["error"]; hasErr {
			t.Fatalf("%s returned unexpected error: %v", m, resp)
		}
	}

	// unknown method returns -32601.
	out.Reset()
	s.handleRequest(rpcRequest{JSONRPC: "2.0", ID: json.RawMessage("9"), Method: "workspace/nope"})
	unk := decodeSingleMsg(t, out)
	if int(unk["error"].(map[string]any)["code"].(float64)) != -32601 {
		t.Fatalf("expected -32601 for unknown method, got %v", unk)
	}

	// shutdown returns result: null.
	out.Reset()
	s.handleRequest(rpcRequest{JSONRPC: "2.0", ID: json.RawMessage("10"), Method: "shutdown"})
	shut := decodeSingleMsg(t, out)
	if v, ok := shut["result"]; !ok || v != nil {
		t.Fatalf("expected shutdown result null, got %v", shut)
	}

	// exit returns false.
	if s.handleRequest(rpcRequest{JSONRPC: "2.0", Method: "exit"}) {
		t.Fatal("expected exit to return false")
	}
}
