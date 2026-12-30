package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"karsis/sema"
	"karsis/syntax"
	"strings"
	"testing"
)

func TestHoverSignatureAndCompletion(t *testing.T) {
	src := `package main
import "std/time"

fn clampAdd(i32 a, i32 b) (i32 res) {
    require a >= 0, b >= 0 && b <= 100
    ensure res >= 0
    return a + b
}

fn main() i32 {
    i32 x = clampAdd(1, 2)
    time.SystemTime st = time.unixNow()
    time.DateTime dt = st.toUTC()
    _ = x; _ = dt
    return 0
}
`
	s := newServer()
	uri := "file:///tmp/main.krs"
	s.docs[uri] = src
	prog, _, diags := s.checkInMemory("/tmp/main.krs", src, "main", "main")
	if prog == nil {
		t.Fatalf("expected checked program, got diags: %+v", diags)
	}
	s.last[uri] = prog

	// 1. Hover on clampAdd call shows params, return type, require, and ensure
	h := s.handleHover(uri, lspPosition{Line: 10, Character: 15})
	if h == nil {
		t.Fatal("expected hover on clampAdd")
	}
	for _, want := range []string{"(int res) clampAdd(int a, int b)", "require:", "a >= 0", "ensure:", "res >= 0"} {
		if !strings.Contains(h.Contents.Value, want) {
			t.Fatalf("hover missing %q:\n%s", want, h.Contents.Value)
		}
	}

	// 2. SignatureHelp inside clampAdd(1, 2) highlights active param 1 and shows require overlay
	sh := s.handleSignatureHelp(uri, lspPosition{Line: 10, Character: 25})
	if sh == nil || len(sh.Signatures) == 0 {
		t.Fatal("expected signatureHelp inside clampAdd")
	}
	if sh.ActiveParameter != 1 {
		t.Fatalf("ActiveParameter = %d, want 1", sh.ActiveParameter)
	}
	sig := sh.Signatures[0]
	if len(sig.Parameters) != 2 {
		t.Fatalf("got %d parameters, want 2", len(sig.Parameters))
	}
	if sig.Documentation == nil || !strings.Contains(sig.Documentation.Value, "require:") {
		t.Fatalf("expected require contract in signatureHelp doc, got %+v", sig.Documentation)
	}

	// 3. Hover on stdlib time.unixNow
	th := s.handleHover(uri, lspPosition{Line: 11, Character: 33})
	if th == nil || !strings.Contains(th.Contents.Value, "time.SystemTime time.unixNow()") {
		t.Fatalf("unexpected time.unixNow hover: %+v", th)
	}

	// 4. Completion detail shows full function signature
	items := s.handleCompletion(uri, lspPosition{Line: 10, Character: 12})
	found := false
	for _, it := range items {
		if it.Label == "clampAdd" {
			found = true
			if !strings.Contains(it.Detail, "(int res) clampAdd(int a, int b)") {
				t.Fatalf("unexpected completion detail: %q", it.Detail)
			}
			if it.Documentation == nil || !strings.Contains(it.Documentation.Value, "require:") {
				t.Fatalf("expected require doc in completion, got %+v", it.Documentation)
			}
		}
	}
	if !found {
		t.Fatal("clampAdd missing from completion items")
	}

	// 5. Hover uses ```c coloring
	if !strings.HasPrefix(h.Contents.Value, "```c\n") {
		t.Fatalf("expected ```c hover fence for editor coloring, got:\n%s", h.Contents.Value)
	}
}

func TestMethodCompletionAndGenericSignatureHelp(t *testing.T) {
	src := `package main
import "std/time"

struct Counter {
    pub i32 val
    pub fn inc(i32 d) {
        require d > 0
        this.val += d
    }
}

fn main() i32 {
    Counter c = Counter{0}
    c.inc(1)
    time.SystemTime st = time.unixNow()
    st.toUTC()
    time.Duration d = time.from[time.MS](10)
    _ = c; _ = st; _ = d
    return 0
}
`
	s := newServer()
	uri := "file:///tmp/methods.krs"
	s.docs[uri] = src
	prog, _, diags := s.checkInMemory("/tmp/methods.krs", src, "main", "main")
	if prog == nil {
		t.Fatalf("expected checked program, got diags: %+v", diags)
	}
	s.last[uri] = prog

	// 1. Struct variable dot-completion (`c.`) suggests both field `val` and method `inc`
	cItems := s.handleCompletion(uri, lspPosition{Line: 13, Character: 6})
	var gotVal, gotInc bool
	for _, it := range cItems {
		if it.Label == "val" {
			gotVal = true
		}
		if it.Label == "inc" {
			gotInc = true
			if it.Documentation == nil || !strings.Contains(it.Documentation.Value, "d > 0") {
				t.Fatalf("expected inc require doc, got %+v", it.Documentation)
			}
		}
	}
	if !gotVal || !gotInc {
		t.Fatalf("expected both val and inc on c., got val=%v inc=%v items=%+v", gotVal, gotInc, cItems)
	}

	// 2. Stdlib struct variable dot-completion (`st.`) suggests `toUTC`
	stItems := s.handleCompletion(uri, lspPosition{Line: 15, Character: 7})
	var gotToUTC bool
	for _, it := range stItems {
		if it.Label == "toUTC" {
			gotToUTC = true
		}
	}
	if !gotToUTC {
		t.Fatalf("expected toUTC on st., got %+v", stItems)
	}

	// 3. Generic signatureHelp inside `time.from[`
	shBracket := s.handleSignatureHelp(uri, lspPosition{Line: 16, Character: 32})
	if shBracket == nil || len(shBracket.Signatures) == 0 || !strings.Contains(shBracket.Signatures[0].Label, "time.from[Unit]") {
		t.Fatalf("expected signatureHelp inside time.from[, got %+v", shBracket)
	}

	// 4. Generic signatureHelp inside `time.from[time.MS](`
	shParen := s.handleSignatureHelp(uri, lspPosition{Line: 16, Character: 41})
	if shParen == nil || len(shParen.Signatures) == 0 || !strings.Contains(shParen.Signatures[0].Label, "time.from[Unit]") {
		t.Fatalf("expected signatureHelp inside time.from[time.MS](, got %+v", shParen)
	}
	if shParen.Signatures[0].Documentation == nil || !strings.Contains(shParen.Signatures[0].Documentation.Value, "const Unit > 0") {
		t.Fatalf("expected require doc in time.from signatureHelp, got %+v", shParen.Signatures[0].Documentation)
	}
}

func TestStrBufConvErrAndThisCompletion(t *testing.T) {
	src := `package main
import "std/conv"
import "std/io"

struct Woman {
    u8 age
    pub [20]char name
    pub fn printAbouts() {
        _ = io.println(this.name)
        a := conv.StrBuf[4]()
        a.fmt(this.age)
        if a.err() != conv.Err.OK {
            return
        }
    }
}

fn main() i32 { return 0 }
`
	s := newServer()
	uri := "file:///tmp/woman.krs"
	s.docs[uri] = src
	prog, _, diags := s.checkInMemory("/tmp/woman.krs", src, "main", "main")
	if prog == nil {
		t.Fatalf("expected checked program, got diags: %+v", diags)
	}
	s.last[uri] = prog

	has := func(items []lspCompletionItem, want string) bool {
		for _, it := range items {
			if it.Label == want {
				return true
			}
		}
		return false
	}

	// 1. `this.` suggests struct fields (`age`, `name`) and methods (`printAbouts`)
	thisItems := s.handleCompletion(uri, lspPosition{Line: 8, Character: 28})
	if !has(thisItems, "age") || !has(thisItems, "name") || !has(thisItems, "printAbouts") {
		t.Fatalf("missing fields/methods on this.: %+v", thisItems)
	}

	// 2. `a.` on `a := conv.StrBuf[4]()` suggests StrBuf methods (`fmt`, `err`, `raw`, `len`, `reset`)
	aItems := s.handleCompletion(uri, lspPosition{Line: 10, Character: 10})
	for _, want := range []string{"fmt", "err", "raw", "len", "reset", "str", "ch"} {
		if !has(aItems, want) {
			t.Fatalf("missing %q on a. (StrBuf): %+v", want, aItems)
		}
	}

	// 3. `conv.Err.` suggests enum variants (`OK`, `EMPTY`, `INVALID_SYNTAX`, `OVERFLOW`, `BUFFER_TOO_SMALL`)
	errItems := s.handleCompletion(uri, lspPosition{Line: 11, Character: 31})
	for _, want := range []string{"OK", "EMPTY", "INVALID_SYNTAX", "OVERFLOW", "BUFFER_TOO_SMALL"} {
		if !has(errItems, want) {
			t.Fatalf("missing %q on conv.Err.: %+v", want, errItems)
		}
	}
}

func TestUninstantiatedGenericFuncSupport(t *testing.T) {
	src := `package main
import "std/io"

fn askUser[usize N](immut view[char] msg) ([N]char answer, io.Err err) {
    err = io.println(msg)
    answer = [N]char{}
    if err != io.Err.OK { return }
    _, err = io.readLine(answer[:])
    return
}

fn main() i32 {
    askUser[32]("hi")
    return 0
}
`
	s := newServer()
	uri := "file:///tmp/generic.krs"
	s.docs[uri] = src
	// Parse AST only (simulate uninstantiated generic before sema instantiates it).
	_, astFiles, diags := s.checkInMemory("/tmp/generic.krs", src, "main", "main")
	if len(astFiles) == 0 {
		t.Fatalf("expected parsed AST files, got diags: %+v", diags)
	}
	s.asts[uri] = astFiles

	// 1. Hover on uninstantiated `askUser`
	h := s.handleHover(uri, lspPosition{Line: 12, Character: 10})
	if h == nil || !strings.Contains(h.Contents.Value, "askUser[usize N](immut view[char] msg)") {
		t.Fatalf("unexpected askUser hover: %+v", h)
	}

	// 2. SignatureHelp inside `askUser[` and `askUser[32](`
	shB := s.handleSignatureHelp(uri, lspPosition{Line: 12, Character: 16})
	if shB == nil || !strings.Contains(shB.Signatures[0].Label, "askUser[usize N]") {
		t.Fatalf("expected signatureHelp inside askUser[, got %+v", shB)
	}
	shP := s.handleSignatureHelp(uri, lspPosition{Line: 12, Character: 20})
	if shP == nil || !strings.Contains(shP.Signatures[0].Label, "askUser[usize N]") {
		t.Fatalf("expected signatureHelp inside askUser[32](, got %+v", shP)
	}

	// 3. Completion suggests uninstantiated `askUser` with full signature
	items := s.handleCompletion(uri, lspPosition{Line: 12, Character: 8})
	found := false
	for _, it := range items {
		if it.Label == "askUser" && strings.Contains(it.Detail, "askUser[usize N](immut view[char] msg)") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected uninstantiated askUser in completion, got %+v", items)
	}
}

func newTestServer() (*server, *bytes.Buffer) {
	var out bytes.Buffer
	s := &server{
		in:   bufio.NewReader(strings.NewReader("")),
		out:  &out,
		docs: make(map[string]string),
		last: make(map[string]*sema.CheckedProgram),
		asts: make(map[string][]*syntax.File),
	}
	return s, &out
}

func decodeSingleMsg(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	r := bufio.NewReader(bytes.NewReader(buf.Bytes()))
	s := &server{in: r}
	raw, err := s.readMsg()
	if err != nil {
		t.Fatalf("readMsg failed: %v (buf=%q)", err, buf.String())
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("json.Unmarshal failed: %v (raw=%q)", err, string(raw))
	}
	return m
}

func TestRPCResponseResultNull(t *testing.T) {
	// 1. Nil result with no error MUST include "result": null
	b, err := json.Marshal(rpcResponse{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Result:  nil,
	})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var okMap map[string]any
	if err := json.Unmarshal(b, &okMap); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	val, exists := okMap["result"]
	if !exists || val != nil {
		t.Fatalf("expected \"result\": null, got exists=%v val=%v raw=%s", exists, val, string(b))
	}
	if _, hasErr := okMap["error"]; hasErr {
		t.Fatalf("unexpected error field in ok response: %s", string(b))
	}

	// 2. Error response MUST omit "result"
	eb, err := json.Marshal(rpcResponse{
		JSONRPC: "2.0",
		ID:      json.RawMessage("2"),
		Error:   &rpcError{Code: -32602, Message: "bad params"},
	})
	if err != nil {
		t.Fatalf("marshal error response failed: %v", err)
	}
	var errMap map[string]any
	if err := json.Unmarshal(eb, &errMap); err != nil {
		t.Fatalf("unmarshal error response failed: %v", err)
	}
	if _, hasRes := errMap["result"]; hasRes {
		t.Fatalf("expected error response to omit \"result\", got: %s", string(eb))
	}
	if _, hasErr := errMap["error"]; !hasErr {
		t.Fatalf("expected error field in error response: %s", string(eb))
	}
}

func TestReadMsgMaxContentLength(t *testing.T) {
	tooBig := fmt.Sprintf("Content-Length: %d\r\n\r\n", maxContentLength+1)
	s := &server{in: bufio.NewReader(strings.NewReader(tooBig))}
	if _, err := s.readMsg(); err == nil || !strings.Contains(err.Error(), "exceeds maximum") {
		t.Fatalf("expected max length error, got %v", err)
	}

	payload := `{"jsonrpc":"2.0","method":"initialized"}`
	okMsg := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(payload), payload)
	s2 := &server{in: bufio.NewReader(strings.NewReader(okMsg))}
	got, err := s2.readMsg()
	if err != nil {
		t.Fatalf("unexpected readMsg error: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("got %q, want %q", string(got), payload)
	}
}

func TestDidCloseClearsCacheAndPublishesEmptyDiagnostics(t *testing.T) {
	s, out := newTestServer()
	uri := "file:///tmp/close.krs"
	s.docs[uri] = "fn main() i32 { return 0 }"
	s.last[uri] = &sema.CheckedProgram{}
	s.asts[uri] = []*syntax.File{{}}

	params, _ := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	s.handleRequest(rpcRequest{
		JSONRPC: "2.0",
		Method:  "textDocument/didClose",
		Params:  params,
	})

	if _, ok := s.docs[uri]; ok {
		t.Fatal("expected docs cache entry to be deleted on didClose")
	}
	if _, ok := s.last[uri]; ok {
		t.Fatal("expected last cache entry to be deleted on didClose")
	}
	if _, ok := s.asts[uri]; ok {
		t.Fatal("expected asts cache entry to be deleted on didClose")
	}

	msg := decodeSingleMsg(t, out)
	if msg["method"] != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %v", msg["method"])
	}
	p := msg["params"].(map[string]any)
	if p["uri"] != uri {
		t.Fatalf("got uri=%v, want %v", p["uri"], uri)
	}
	diags, ok := p["diagnostics"].([]any)
	if !ok || len(diags) != 0 {
		t.Fatalf("expected empty diagnostics array, got %#v", p["diagnostics"])
	}
}

func TestMalformedParamsReturnInvalidParamsError(t *testing.T) {
	methods := []string{
		"textDocument/hover",
		"textDocument/signatureHelp",
		"textDocument/completion",
		"textDocument/inlayHint",
	}
	for _, method := range methods {
		t.Run(method, func(t *testing.T) {
			s, out := newTestServer()
			s.handleRequest(rpcRequest{
				JSONRPC: "2.0",
				ID:      json.RawMessage("42"),
				Method:  method,
				Params:  json.RawMessage(`"not-an-object"`),
			})
			msg := decodeSingleMsg(t, out)
			if _, hasRes := msg["result"]; hasRes {
				t.Fatalf("expected error response to omit result, got %v", msg)
			}
			errObj, ok := msg["error"].(map[string]any)
			if !ok {
				t.Fatalf("expected error object, got %v", msg)
			}
			if int(errObj["code"].(float64)) != -32602 {
				t.Fatalf("expected code -32602, got %v", errObj["code"])
			}
		})
	}
}

func TestFormatExprNewCases(t *testing.T) {
	cases := []struct {
		name string
		expr syntax.Expr
		want string
	}{
		{
			name: "SliceExpr bounded",
			expr: &syntax.SliceExpr{
				Target: &syntax.IdentExpr{Name: "buf"},
				Low:    &syntax.IntLitExpr{Lexeme: "1"},
				High:   &syntax.IntLitExpr{Lexeme: "4"},
			},
			want: "buf[1:4]",
		},
		{
			name: "SliceExpr unbounded",
			expr: &syntax.SliceExpr{
				Target: &syntax.IdentExpr{Name: "buf"},
			},
			want: "buf[:]",
		},
		{
			name: "RangeExpr",
			expr: &syntax.RangeExpr{
				Low:  &syntax.IntLitExpr{Lexeme: "0"},
				High: &syntax.IntLitExpr{Lexeme: "10"},
			},
			want: "0..10",
		},
		{
			name: "CompositeLitExpr typed",
			expr: &syntax.CompositeLitExpr{
				Type: &syntax.NamedType{Name: "Point"},
				Elems: []syntax.Expr{
					&syntax.IntLitExpr{Lexeme: "1"},
					&syntax.IntLitExpr{Lexeme: "2"},
				},
			},
			want: "Point{1, 2}",
		},
		{
			name: "CompositeLitExpr untyped",
			expr: &syntax.CompositeLitExpr{
				Elems: []syntax.Expr{&syntax.IntLitExpr{Lexeme: "3"}},
			},
			want: "{3}",
		},
		{
			name: "ConversionExpr",
			expr: &syntax.ConversionExpr{
				Type: &syntax.NamedType{Name: "i32"},
				Expr: &syntax.IdentExpr{Name: "x"},
			},
			want: "i32(x)",
		},
		{
			name: "ConversionExpr secret bare",
			expr: &syntax.ConversionExpr{
				IsSecret: true,
				Expr:     &syntax.IdentExpr{Name: "x"},
			},
			want: "secret(x)",
		},
		{
			name: "ConversionExpr secret typed",
			expr: &syntax.ConversionExpr{
				IsSecret: true,
				Type:     &syntax.NamedType{Name: "ui8"},
				Expr:     &syntax.IdentExpr{Name: "x"},
			},
			want: "secret ui8(x)",
		},
		{
			name: "TryExpr",
			expr: &syntax.TryExpr{
				Expr: &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "read"}},
			},
			want: "try read()",
		},
		{
			name: "DeclassifyExpr",
			expr: &syntax.DeclassifyExpr{
				Expr: &syntax.IdentExpr{Name: "tok"},
			},
			want: "declassify(tok)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatExpr(tc.expr); got != tc.want {
				t.Fatalf("formatExpr() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatTypeExprVecAndSlot(t *testing.T) {
	vecNullable := &syntax.VecType{
		Elem: &syntax.NullableType{
			Elem: &syntax.NamedType{Name: "T"},
		},
	}
	if got := formatTypeExpr(vecNullable); got != "vec[T?]" {
		t.Fatalf("got %q, want %q", got, "vec[T?]")
	}

	slot := &syntax.SlotType{
		Elem: &syntax.NamedType{Name: "T"},
	}
	if got := formatTypeExpr(slot); got != "slot[T]" {
		t.Fatalf("got %q, want %q", got, "slot[T]")
	}
}

func TestHandleInlayHints(t *testing.T) {
	src := `package main

fn alwaysPos(i32 x) i32 {
    require x >= 0
    return x + 1
}

fn explicitEnsure(i32 x) (i32 res) {
    require x >= 0
    ensure res >= 1
    return x + 1
}

fn main() i32 { return 0 }
`
	s, _ := newTestServer()
	uri := "file:///tmp/inlay.krs"
	s.docs[uri] = src
	prog, _, diags := s.checkInMemory("/tmp/inlay.krs", src, "main", "main")
	if prog == nil {
		t.Fatalf("expected checked program, got diags: %+v", diags)
	}
	s.last[uri] = prog

	hints := s.handleInlayHints(uri)
	if len(hints) == 0 {
		t.Fatal("expected at least one inlay hint for alwaysPos")
	}
	foundAlwaysPos := false
	for _, h := range hints {
		if h.Position.Line == 2 && strings.Contains(h.Label, "ensure:") {
			foundAlwaysPos = true
		}
		if h.Position.Line == 7 {
			t.Fatalf("did not expect inlay hint on explicitEnsure (line 7), got %+v", h)
		}
	}
	if !foundAlwaysPos {
		t.Fatalf("expected inlay hint on line 2 (alwaysPos), got %+v", hints)
	}
}

func TestNilTypeFormattingSafety(t *testing.T) {
	if got := formatReturns([]sema.ReturnInfo{{Name: "r", Type: nil}}); got != "(unknown r)" {
		t.Fatalf("formatReturns nil type = %q, want %q", got, "(unknown r)")
	}
	fn := &sema.FuncInstance{
		Name:    "f",
		Params:  []sema.ParamInfo{{Name: "p", Type: nil}},
		Returns: []sema.ReturnInfo{{Type: nil}},
	}
	if got := formatFuncSig(fn).label; got != "unknown f(unknown p)" {
		t.Fatalf("formatFuncSig nil types = %q, want %q", got, "unknown f(unknown p)")
	}
	md := &sema.MethodInstance{
		Name:    "m",
		Params:  []sema.ParamInfo{{Type: nil}},
		Returns: []sema.ReturnInfo{{Type: nil}},
	}
	if got := formatMethodSig("S", md).label; got != "unknown S.m(unknown)" {
		t.Fatalf("formatMethodSig nil types = %q, want %q", got, "unknown S.m(unknown)")
	}
}
