package ir

import (
	"testing"

	"karsis/sema"
)

func TestWalkStmtsAllKinds(t *testing.T) {
	isDefer := func(s Stmt) bool {
		_, ok := s.(*DeferStmt)
		return ok
	}

	cases := []struct {
		name string
		stmt Stmt
		want bool
	}{
		{"nil", nil, false},
		{"BlockStmt", &BlockStmt{Stmts: []Stmt{&DeferStmt{}}}, true},
		{"IfThen", &IfStmt{Then: []Stmt{&DeferStmt{}}}, true},
		{"IfElse", &IfStmt{Else: []Stmt{&DeferStmt{}}}, true},
		{"SwitchCase", &SwitchStmt{Cases: []SwitchCase{{Body: []Stmt{&DeferStmt{}}}}}, true},
		{"SwitchDefault", &SwitchStmt{Default: []Stmt{&DeferStmt{}}}, true},
		{"ForInit", &ForStmt{Init: &DeferStmt{}}, true},
		{"ForPost", &ForStmt{Post: &DeferStmt{}}, true},
		{"ForBody", &ForStmt{Body: []Stmt{&DeferStmt{}}}, true},
		{"ForRange", &ForRangeStmt{Body: []Stmt{&DeferStmt{}}}, true},
		{"Loop", &LoopStmt{Body: []Stmt{&DeferStmt{}}}, true},
		{"With", &WithStmt{Body: []Stmt{&DeferStmt{}}}, true},
		{"TryWithBody", &TryWithStmt{Body: []Stmt{&DeferStmt{}}}, true},
		{"TryWithElse", &TryWithStmt{Else: []Stmt{&DeferStmt{}}}, true},
		{"DeferDirect", &DeferStmt{}, true},
		{"Assign", &AssignStmt{}, false},
		{"VarDecl", &VarDeclStmt{}, false},
		{"Return", &ReturnStmt{}, false},
		{"StreamSend", &StreamSendStmt{}, false},
		{"Expr", &ExprStmt{}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasDeferStmt([]Stmt{tc.stmt}); got != tc.want {
				t.Fatalf("hasDeferStmt(%s) = %v, want %v", tc.name, got, tc.want)
			}
			if got := walkStmts([]Stmt{tc.stmt}, isDefer); got != tc.want {
				t.Fatalf("walkStmts(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}

	// Verify DeferStmt recurses into its Body when outer match returns false.
	nestedStream := &DeferStmt{Body: []Stmt{&ForRangeStmt{RangeKind: RangeStream}}}
	if !hasStreamRange([]Stmt{nestedStream}) {
		t.Fatal("expected hasStreamRange to descend into DeferStmt.Body")
	}
	if hasStreamRange([]Stmt{&ForRangeStmt{RangeKind: RangeInt}}) {
		t.Fatal("expected RangeInt not to match hasStreamRange")
	}
}

func TestWalkStmtsExprsAllKinds(t *testing.T) {
	needle := &IdentExpr{Name: "needle"}
	isNeedle := func(e Expr) bool {
		id, ok := e.(*IdentExpr)
		return ok && id.Name == "needle"
	}

	cases := []struct {
		name string
		stmt Stmt
		want bool
	}{
		{"nil", nil, false},
		{"VarDecl", &VarDeclStmt{Init: needle}, true},
		{"AssignLHS", &AssignStmt{LHS: []Expr{needle}}, true},
		{"AssignRHS", &AssignStmt{RHS: needle}, true},
		{"Expr", &ExprStmt{Expr: needle}, true},
		{"IfCond", &IfStmt{Cond: needle}, true},
		{"IfThen", &IfStmt{Then: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"IfElse", &IfStmt{Else: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"SwitchTag", &SwitchStmt{Tag: needle}, true},
		{"SwitchCaseExpr", &SwitchStmt{Cases: []SwitchCase{{Exprs: []Expr{needle}}}}, true},
		{"SwitchCaseBody", &SwitchStmt{Cases: []SwitchCase{{Body: []Stmt{&ExprStmt{Expr: needle}}}}}, true},
		{"SwitchDefault", &SwitchStmt{Default: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"ForInit", &ForStmt{Init: &ExprStmt{Expr: needle}}, true},
		{"ForCond", &ForStmt{Cond: needle}, true},
		{"ForPost", &ForStmt{Post: &ExprStmt{Expr: needle}}, true},
		{"ForBody", &ForStmt{Body: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"ForRangeIter", &ForRangeStmt{Iter: needle}, true},
		{"ForRangeLow", &ForRangeStmt{Low: needle}, true},
		{"ForRangeHigh", &ForRangeStmt{High: needle}, true},
		{"ForRangeBody", &ForRangeStmt{Body: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"Loop", &LoopStmt{Body: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"Return", &ReturnStmt{Values: []Expr{needle}}, true},
		{"Defer", &DeferStmt{Body: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"WithReceiver", &WithStmt{Receiver: needle}, true},
		{"WithHandle", &WithStmt{Handle: needle}, true},
		{"WithBody", &WithStmt{Body: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"TryWithReceiver", &TryWithStmt{Receiver: needle}, true},
		{"TryWithBody", &TryWithStmt{Body: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"TryWithElse", &TryWithStmt{Else: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"StreamSendStream", &StreamSendStmt{Stream: needle}, true},
		{"StreamSendValue", &StreamSendStmt{Value: needle}, true},
		{"Block", &BlockStmt{Stmts: []Stmt{&ExprStmt{Expr: needle}}}, true},
		{"Miss", &ExprStmt{Expr: &IdentExpr{Name: "other"}}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := walkStmtsExprs([]Stmt{tc.stmt}, isNeedle); got != tc.want {
				t.Fatalf("walkStmtsExprs(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestWalkExprAllKinds(t *testing.T) {
	needle := &IdentExpr{Name: "needle"}
	isNeedle := func(e Expr) bool {
		id, ok := e.(*IdentExpr)
		return ok && id.Name == "needle"
	}

	cases := []struct {
		name string
		expr Expr
		want bool
	}{
		{"nil", nil, false},
		{"Unary", &UnaryExpr{Operand: needle}, true},
		{"BinaryLeft", &BinaryExpr{Left: needle}, true},
		{"BinaryRight", &BinaryExpr{Right: needle}, true},
		{"LetValue", &LetExpr{Value: needle}, true},
		{"LetBody", &LetExpr{Body: needle}, true},
		{"CallCallee", &CallExpr{Callee: needle}, true},
		{"CallArg", &CallExpr{Args: []Expr{needle}}, true},
		{"Member", &MemberExpr{Base: needle}, true},
		{"IndexTarget", &IndexExpr{Target: needle}, true},
		{"IndexIdx", &IndexExpr{Index: needle}, true},
		{"SliceTarget", &SliceExpr{Target: needle}, true},
		{"SliceLow", &SliceExpr{Low: needle}, true},
		{"SliceHigh", &SliceExpr{High: needle}, true},
		{"Conv", &ConvExpr{Operand: needle}, true},
		{"Deref", &DerefExpr{Operand: needle}, true},
		{"CompositeLit", &CompositeLitExpr{Elems: []Expr{needle}}, true},
		{"Declassify", &DeclassifyExpr{Operand: needle}, true},
		{"TryNilCall", &TryExpr{Call: nil}, false},
		{"TryCall", &TryExpr{Call: &CallExpr{Args: []Expr{needle}}}, true},
		{"RangeLow", &RangeExpr{Low: needle}, true},
		{"RangeHigh", &RangeExpr{High: needle}, true},
		{"RawExpr", &RawExpr{}, false},
		{"LitExpr", &LitExpr{Kind: LitInt, Lexeme: "1"}, false},
		{"SizeAlign", &SizeAlignExpr{Query: "sizeof"}, false},
		{"TypeBound", &TypeBoundExpr{Bound: "max"}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := walkExpr(tc.expr, isNeedle); got != tc.want {
				t.Fatalf("walkExpr(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestCallsAsyncAndPropagateAsync(t *testing.T) {
	leafInst := &sema.FuncInstance{Name: "leaf"}
	prodInst := &sema.FuncInstance{Name: "prod", IsProducer: true}
	methodInst := &sema.MethodInstance{Name: "m"}
	callerInst := &sema.FuncInstance{Name: "caller"}

	leafFn := &Func{
		Name: "leaf",
		Raw:  leafInst,
		Body: []Stmt{&ForRangeStmt{RangeKind: RangeStream}},
	}
	prodFn := &Func{
		Name:       "prod",
		IsProducer: true,
		Raw:        prodInst,
		Body:       []Stmt{&ForRangeStmt{RangeKind: RangeStream}},
	}
	methodFn := &Func{
		Name:      "m",
		Kind:      FuncMethod,
		RawMethod: methodInst,
		Body: []Stmt{
			&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: leafInst}}},
		},
	}
	callerFn := &Func{
		Name: "caller",
		Raw:  callerInst,
		Body: []Stmt{
			&ExprStmt{Expr: &CallExpr{Target: nil}},
			&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: prodInst}}},
			&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallMethod, MethodInst: methodInst}}},
		},
	}

	l := &lowerer{
		out: &Program{
			Funcs:   []*Func{callerFn, leafFn, prodFn},
			Methods: []*Func{methodFn},
		},
		fnMap: map[*sema.FuncInstance]*Func{
			leafInst:   leafFn,
			prodInst:   prodFn,
			callerInst: callerFn,
		},
		methodMap: map[*sema.MethodInstance]*Func{
			methodInst: methodFn,
		},
	}

	l.propagateAsync()
	if !leafFn.IsAsync {
		t.Fatal("expected leafFn to be async")
	}
	if prodFn.IsAsync {
		t.Fatal("expected producer prodFn not to be async")
	}
	if !methodFn.IsAsync {
		t.Fatal("expected methodFn calling async func to be async")
	}
	if !callerFn.IsAsync {
		t.Fatal("expected callerFn calling async method to be async")
	}

	// Producer call alone must not count as async.
	if callsAsync([]Stmt{&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: prodInst}}}}, l.fnMap, l.methodMap, nil) {
		t.Fatal("expected callsAsync to ignore producer func")
	}
}

func TestEliminateDeadCodeEdgeCases(t *testing.T) {
	// nil program is a no-op.
	var nilProg *Program
	nilProg.EliminateDeadCode()

	// Program without main preserves all functions, methods, and ctors.
	lib := &Program{
		Funcs:   []*Func{{Name: "helper"}},
		Methods: []*Func{{Name: "m", Kind: FuncMethod}},
		Ctors:   []*Func{{Name: "ctor", Kind: FuncCtor}},
	}
	lib.EliminateDeadCode()
	if len(lib.Funcs) != 1 || len(lib.Methods) != 1 || len(lib.Ctors) != 1 {
		t.Fatalf("expected library without main to keep all defs, got %d/%d/%d", len(lib.Funcs), len(lib.Methods), len(lib.Ctors))
	}

	// Program with main, metalTrap, metalSchedule, transitive func/method/ctor calls, and dead defs.
	mainInst := &sema.FuncInstance{Name: "main"}
	usedInst := &sema.FuncInstance{Name: "used"}
	deadInst := &sema.FuncInstance{Name: "dead"}
	usedMethodInst := &sema.MethodInstance{Name: "usedM"}
	deadMethodInst := &sema.MethodInstance{Name: "deadM"}
	usedStruct := &sema.StructInstance{}
	deadStruct := &sema.StructInstance{}

	prog := &Program{
		Funcs: []*Func{
			{
				Name: "main",
				Raw:  mainInst,
				Body: []Stmt{
					&ExprStmt{Expr: &CallExpr{Target: nil}},
					&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: usedInst}}},
				},
			},
			{
				Name: "used",
				Raw:  usedInst,
				Body: []Stmt{
					&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallMethod, MethodInst: usedMethodInst}}},
				},
			},
			{Name: "dead", Raw: deadInst},
			{Name: "metalTrap"},
			{Name: "metalSchedule"},
		},
		Methods: []*Func{
			{
				Name:      "usedM",
				Kind:      FuncMethod,
				RawMethod: usedMethodInst,
				Body: []Stmt{
					&ExprStmt{Expr: &CallExpr{Target: &sema.CallTarget{Kind: sema.CallCtor, StructInst: usedStruct}}},
				},
			},
			{Name: "deadM", Kind: FuncMethod, RawMethod: deadMethodInst},
		},
		Ctors: []*Func{
			{Name: "usedCtor", Kind: FuncCtor, Owner: usedStruct},
			{Name: "deadCtor", Kind: FuncCtor, Owner: deadStruct},
		},
	}

	prog.EliminateDeadCode()

	gotFuncs := make(map[string]bool, len(prog.Funcs))
	for _, fn := range prog.Funcs {
		gotFuncs[fn.Name] = true
	}
	for _, want := range []string{"main", "used", "metalTrap", "metalSchedule"} {
		if !gotFuncs[want] {
			t.Fatalf("expected live func %q to remain", want)
		}
	}
	if gotFuncs["dead"] || len(prog.Funcs) != 4 {
		t.Fatalf("unexpected funcs after DCE: %v", gotFuncs)
	}
	if len(prog.Methods) != 1 || prog.Methods[0].Name != "usedM" {
		t.Fatalf("unexpected methods after DCE: %+v", prog.Methods)
	}
	if len(prog.Ctors) != 1 || prog.Ctors[0].Name != "usedCtor" {
		t.Fatalf("unexpected ctors after DCE: %+v", prog.Ctors)
	}
}
