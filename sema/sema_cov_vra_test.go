package sema

import (
	"fmt"
	"math/big"
	"testing"

	"karsis/syntax"
)

func newVRACovChecker() *Checker {
	prog := &CheckedProgram{
		Opts:         Options{VRACheck: true},
		ExprTypes:    make(map[syntax.Expr]*Type),
		ImportedPkgs: make(map[string]*CheckedProgram),
	}
	return &Checker{
		prog:     prog,
		vraState: NewState(),
	}
}

func TestSemaCovVRAIntervalEqual(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()
	r1 := Int64Interval(1, 5)
	r1b := Int64Interval(1, 5)
	r2 := Int64Interval(2, 5)
	r3 := Int64Interval(1, 6)
	openLo := Interval{Hi: big.NewInt(5)}
	openHi := Interval{Lo: big.NewInt(1)}

	if !bot.Equal(BotInterval()) {
		t.Error("empty intervals should be equal")
	}
	if bot.Equal(r1) || r1.Equal(bot) {
		t.Error("empty and non-empty intervals should differ")
	}
	if !top.Equal(TopInterval()) {
		t.Error("top intervals should be equal")
	}
	if !r1.Equal(r1b) {
		t.Error("identical bounded intervals should be equal")
	}
	if r1.Equal(r2) {
		t.Error("different Lo should not be equal")
	}
	if r1.Equal(r3) {
		t.Error("different Hi should not be equal")
	}
	if r1.Equal(openLo) || openLo.Equal(r1) {
		t.Error("nil Lo and non-nil Lo should not be equal")
	}
	if r1.Equal(openHi) || openHi.Equal(r1) {
		t.Error("nil Hi and non-nil Hi should not be equal")
	}
}

func TestSemaCovVRACongruenceEqual(t *testing.T) {
	inv := Congruence{}
	c1 := MakeCong(big.NewInt(4), big.NewInt(2))
	c1b := MakeCong(big.NewInt(4), big.NewInt(6))
	cDiffMod := MakeCong(big.NewInt(8), big.NewInt(2))
	cDiffRem := MakeCong(big.NewInt(4), big.NewInt(1))

	if !inv.Equal(Congruence{}) {
		t.Error("invalid congruences should be equal")
	}
	if inv.Equal(c1) || c1.Equal(inv) {
		t.Error("valid and invalid congruences should differ")
	}
	if !c1.Equal(c1b) {
		t.Error("equivalent congruences should be equal")
	}
	if c1.Equal(cDiffMod) {
		t.Error("different mod should differ")
	}
	if c1.Equal(cDiffRem) {
		t.Error("different rem should differ")
	}
}

func TestSemaCovVRAStateSetVar(t *testing.T) {
	s := NewState()
	s.AddDiff("x", "y", big.NewInt(0))
	s.AddDiff("y", "z", big.NewInt(1))

	s.SetVar("x", VarState{Iv: Int64Interval(0, 10), Cong: TopCong()})
	if _, ok := s.DBM[DBMKey{"x", "y"}]; ok {
		t.Error("SetVar should clear DBM entries involving assigned var")
	}
	if _, ok := s.DBM[DBMKey{"y", "z"}]; !ok {
		t.Error("SetVar should preserve unrelated DBM entries")
	}

	// Empty interval with MaybeNil should NOT mark state as Bot.
	s.SetVar("p", VarState{Iv: BotInterval(), MaybeNil: true})
	if s.Bot {
		t.Error("MaybeNil empty interval should not set Bot")
	}

	// Empty interval without MaybeNil marks state as Bot.
	s.SetVar("bad", VarState{Iv: BotInterval(), MaybeNil: false})
	if !s.Bot {
		t.Error("non-MaybeNil empty interval should set Bot")
	}

	// Calling SetVar on a Bot state is a no-op.
	s.SetVar("after", VarState{Iv: Int64Interval(1, 2)})
	if _, ok := s.Vars["after"]; ok {
		t.Error("SetVar on Bot state should be a no-op")
	}
}

func TestSemaCovVRADBMProvesRelOp(t *testing.T) {
	s := NewState()
	// a - b <= -1  => a < b (and a <= b, a != b)
	s.AddDiff("a", "b", Neg1)
	if !s.dbmProvesRelOp("a", "b", syntax.LT) {
		t.Error("expected a < b")
	}
	if !s.dbmProvesRelOp("a", "b", syntax.LE) {
		t.Error("expected a <= b")
	}
	if !s.dbmProvesRelOp("a", "b", syntax.NE) {
		t.Error("expected a != b")
	}
	if s.dbmProvesRelOp("a", "b", syntax.GT) {
		t.Error("did not expect a > b")
	}
	if s.dbmProvesRelOp("a", "b", syntax.GE) {
		t.Error("did not expect a >= b")
	}
	if s.dbmProvesRelOp("a", "b", syntax.EQ) {
		t.Error("did not expect a == b")
	}
	if !s.dbmProvesRelOp("b", "a", syntax.GT) {
		t.Error("expected b > a")
	}
	if !s.dbmProvesRelOp("b", "a", syntax.GE) {
		t.Error("expected b >= a")
	}
	if !s.dbmProvesRelOp("b", "a", syntax.NE) {
		t.Error("expected b != a via right branch")
	}
	if s.dbmProvesRelOp("a", "b", syntax.PLUS) {
		t.Error("non-relational op should return false")
	}

	// Equality: c - d <= 0 and d - c <= 0
	s.AddDiff("c", "d", Zero)
	s.AddDiff("d", "c", Zero)
	if !s.dbmProvesRelOp("c", "d", syntax.EQ) {
		t.Error("expected c == d")
	}
	if s.dbmProvesRelOp("c", "d", syntax.NE) {
		t.Error("did not expect c != d")
	}
	if s.dbmProvesRelOp("c", "d", syntax.LT) {
		t.Error("did not expect c < d")
	}
}

func TestSemaCovVRADBMNodeCount(t *testing.T) {
	var nilState *State
	if got := nilState.dbmNodeCount(); got != 0 {
		t.Errorf("nil state: got %d, want 0", got)
	}
	s := NewState()
	if got := s.dbmNodeCount(); got != 0 {
		t.Errorf("empty DBM: got %d, want 0", got)
	}
	s.DBM[DBMKey{"a", "b"}] = big.NewInt(0)
	s.DBM[DBMKey{"b", "c"}] = big.NewInt(1)
	if got := s.dbmNodeCount(); got != 3 {
		t.Errorf("small DBM: got %d, want 3", got)
	}
	// Exceed the 32-node early exit threshold.
	for i := 0; i < 40; i++ {
		a := fmt.Sprintf("v%d", i)
		b := fmt.Sprintf("w%d", i)
		s.DBM[DBMKey{a, b}] = big.NewInt(0)
	}
	if got := s.dbmNodeCount(); got <= 32 {
		t.Errorf("large DBM: got %d, expected > 32", got)
	}
}

func TestSemaCovVRAGuardPredEqualAndStructEqual(t *testing.T) {
	idX := &syntax.IdentExpr{Name: "x"}
	idX2 := &syntax.IdentExpr{Name: "x"}
	idY := &syntax.IdentExpr{Name: "y"}

	// guardPredEqual branches
	if !guardPredEqual(nil, nil) {
		t.Error("nil == nil")
	}
	if guardPredEqual(nil, idX) || guardPredEqual(idX, nil) {
		t.Error("nil != non-nil")
	}
	if !guardPredEqual(idX, idX2) {
		t.Error("structurally equal exprs should match")
	}
	if guardPredEqual(idX, idY) {
		t.Error("different exprs should not match")
	}
	if guardPredEqual(idX, "x") {
		t.Error("expr vs non-expr should not match")
	}
	if !guardPredEqual("pred", "pred") || guardPredEqual("a", "b") {
		t.Error("non-expr equality mismatch")
	}

	// exprsStructurallyEqual branches
	if !exprsStructurallyEqual(nil, nil) {
		t.Error("nil exprs equal")
	}
	if exprsStructurallyEqual(nil, idX) || exprsStructurallyEqual(idX, nil) {
		t.Error("nil vs non-nil expr")
	}

	cases := []struct {
		name string
		a, b syntax.Expr
		want bool
	}{
		{"ident eq", idX, idX2, true},
		{"ident neq", idX, idY, false},
		{"ident kind mismatch", idX, &syntax.IntLitExpr{Lexeme: "1"}, false},
		{"int eq", &syntax.IntLitExpr{Lexeme: "42"}, &syntax.IntLitExpr{Lexeme: "42"}, true},
		{"int neq", &syntax.IntLitExpr{Lexeme: "42"}, &syntax.IntLitExpr{Lexeme: "43"}, false},
		{"bool eq", &syntax.BoolLitExpr{Value: true}, &syntax.BoolLitExpr{Value: true}, true},
		{"bool neq", &syntax.BoolLitExpr{Value: true}, &syntax.BoolLitExpr{Value: false}, false},
		{"char eq", &syntax.CharLitExpr{Lexeme: "'a'"}, &syntax.CharLitExpr{Lexeme: "'a'"}, true},
		{"char neq", &syntax.CharLitExpr{Lexeme: "'a'"}, &syntax.CharLitExpr{Lexeme: "'b'"}, false},
		{"str eq", &syntax.StringLitExpr{Lexeme: `"hi"`}, &syntax.StringLitExpr{Lexeme: `"hi"`}, true},
		{"str neq", &syntax.StringLitExpr{Lexeme: `"hi"`}, &syntax.StringLitExpr{Lexeme: `"lo"`}, false},
		{"nil eq", &syntax.NilExpr{}, &syntax.NilExpr{}, true},
		{"nil neq", &syntax.NilExpr{}, &syntax.ThisExpr{}, false},
		{"this eq", &syntax.ThisExpr{}, &syntax.ThisExpr{}, true},
		{"this neq", &syntax.ThisExpr{}, &syntax.NilExpr{}, false},
		{"typebound eq", &syntax.TypeBoundExpr{Kind: syntax.INT, Bound: "max"}, &syntax.TypeBoundExpr{Kind: syntax.INT, Bound: "max"}, true},
		{"typebound neq", &syntax.TypeBoundExpr{Kind: syntax.INT, Bound: "min"}, &syntax.TypeBoundExpr{Kind: syntax.INT, Bound: "max"}, false},
		{"unary eq", &syntax.UnaryExpr{Op: syntax.MINUS, Operand: idX}, &syntax.UnaryExpr{Op: syntax.MINUS, Operand: idX2}, true},
		{"unary neq", &syntax.UnaryExpr{Op: syntax.MINUS, Operand: idX}, &syntax.UnaryExpr{Op: syntax.PLUS, Operand: idX}, false},
		{"declassify eq", &syntax.DeclassifyExpr{Expr: idX}, &syntax.DeclassifyExpr{Expr: idX2}, true},
		{"declassify neq", &syntax.DeclassifyExpr{Expr: idX}, &syntax.DeclassifyExpr{Expr: idY}, false},
		{"try eq", &syntax.TryExpr{Expr: idX}, &syntax.TryExpr{Expr: idX2}, true},
		{"try neq", &syntax.TryExpr{Expr: idX}, &syntax.TryExpr{Expr: idY}, false},
		{"member eq", &syntax.MemberExpr{Target: idX, Name: "len"}, &syntax.MemberExpr{Target: idX2, Name: "len"}, true},
		{"member neq", &syntax.MemberExpr{Target: idX, Name: "len"}, &syntax.MemberExpr{Target: idX, Name: "cap"}, false},
		{"binary eq", &syntax.BinaryExpr{Op: syntax.PLUS, Left: idX, Right: idY}, &syntax.BinaryExpr{Op: syntax.PLUS, Left: idX2, Right: idY}, true},
		{"binary neq", &syntax.BinaryExpr{Op: syntax.PLUS, Left: idX, Right: idY}, &syntax.BinaryExpr{Op: syntax.MINUS, Left: idX, Right: idY}, false},
		{"conv eq", &syntax.ConversionExpr{Expr: idX}, &syntax.ConversionExpr{Expr: idX2}, true},
		{"conv neq", &syntax.ConversionExpr{Expr: idX}, &syntax.ConversionExpr{Expr: idY}, false},
		{"index eq", &syntax.IndexExpr{Target: idX, Index: idY}, &syntax.IndexExpr{Target: idX2, Index: idY}, true},
		{"index neq", &syntax.IndexExpr{Target: idX, Index: idY}, &syntax.IndexExpr{Target: idX, Index: idX}, false},
		{"slice eq", &syntax.SliceExpr{Target: idX, Low: idY, High: idX}, &syntax.SliceExpr{Target: idX2, Low: idY, High: idX2}, true},
		{"slice neq", &syntax.SliceExpr{Target: idX, Low: idY, High: idX}, &syntax.SliceExpr{Target: idX, Low: nil, High: idX}, false},
		{"range eq", &syntax.RangeExpr{Low: idX, High: idY}, &syntax.RangeExpr{Low: idX2, High: idY}, true},
		{"range neq", &syntax.RangeExpr{Low: idX, High: idY}, &syntax.RangeExpr{Low: idY, High: idX}, false},
		{"chained eq",
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT, syntax.LE}, Operands: []syntax.Expr{idX, idY, idX}},
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT, syntax.LE}, Operands: []syntax.Expr{idX2, idY, idX2}},
			true,
		},
		{"chained len mismatch",
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT}, Operands: []syntax.Expr{idX, idY}},
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT, syntax.LE}, Operands: []syntax.Expr{idX, idY, idX}},
			false,
		},
		{"chained op mismatch",
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT}, Operands: []syntax.Expr{idX, idY}},
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LE}, Operands: []syntax.Expr{idX, idY}},
			false,
		},
		{"chained operand mismatch",
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT}, Operands: []syntax.Expr{idX, idY}},
			&syntax.ChainedCmpExpr{Ops: []syntax.Kind{syntax.LT}, Operands: []syntax.Expr{idY, idX}},
			false,
		},
		{"unhandled expr", &syntax.CallExpr{Callee: idX}, &syntax.CallExpr{Callee: idX}, false},
	}
	for _, tc := range cases {
		if got := exprsStructurallyEqual(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSemaCovVRAEvalUnary(t *testing.T) {
	c := newVRACovChecker()
	c.vraState.SetVar("x", VarState{Iv: Int64Interval(2, 4), Cong: MakeCong(big.NewInt(2), big.NewInt(0))})
	c.vraState.SetVar("nocong", VarState{Iv: Int64Interval(1, 5)})
	c.vraState.SetVar("z", VarState{Iv: ConstInterval(Zero), Cong: ConstCong(Zero)})
	c.vraState.SetVar("nz", VarState{Iv: ConstInterval(big.NewInt(3)), Cong: ConstCong(big.NewInt(3))})

	// MINUS with valid congruence
	vs, ok := c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IdentExpr{Name: "x"}})
	if !ok || !vs.Iv.Equal(Int64Interval(-4, -2)) || !vs.Cong.Valid {
		t.Errorf("unary minus with cong: got %+v ok=%v", vs, ok)
	}
	// MINUS with invalid congruence
	vs, ok = c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IdentExpr{Name: "nocong"}})
	if !ok || !vs.Iv.Equal(Int64Interval(-5, -1)) || vs.Cong.Valid {
		t.Errorf("unary minus no cong: got %+v ok=%v", vs, ok)
	}
	// PLUS
	vs, ok = c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.PLUS, Operand: &syntax.IdentExpr{Name: "x"}})
	if !ok || !vs.Iv.Equal(Int64Interval(2, 4)) {
		t.Errorf("unary plus: got %+v ok=%v", vs, ok)
	}
	// BANG on const 0 -> 1
	vs, ok = c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.BANG, Operand: &syntax.IdentExpr{Name: "z"}})
	if !ok || !vs.Iv.Equal(ConstInterval(One)) {
		t.Errorf("bang(0): got %+v ok=%v", vs, ok)
	}
	// BANG on const non-zero -> 0
	vs, ok = c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.BANG, Operand: &syntax.IdentExpr{Name: "nz"}})
	if !ok || !vs.Iv.Equal(ConstInterval(Zero)) {
		t.Errorf("bang(3): got %+v ok=%v", vs, ok)
	}
	// BANG on non-const -> [0, 1]
	vs, ok = c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.BANG, Operand: &syntax.IdentExpr{Name: "x"}})
	if !ok || !vs.Iv.Equal(Int64Interval(0, 1)) {
		t.Errorf("bang(x): got %+v ok=%v", vs, ok)
	}
	// Unhandled unary op
	if _, ok := c.vraEvalUnary(&syntax.UnaryExpr{Op: syntax.AMP, Operand: &syntax.IdentExpr{Name: "x"}}); ok {
		t.Error("expected false for unhandled unary op")
	}
}

func TestSemaCovVRAEvalMember(t *testing.T) {
	c := newVRACovChecker()
	c.vraState.SetVar("this.count", VarState{Iv: Int64Interval(0, 10), Cong: TopCong()})

	// this.field hit
	vs, ok := c.vraEvalMember(&syntax.MemberExpr{Target: &syntax.ThisExpr{}, Name: "count"}, TI32)
	if !ok || !vs.Iv.Equal(Int64Interval(0, 10)) {
		t.Errorf("this.count: got %+v ok=%v", vs, ok)
	}

	// .len on pointer to array
	arrT := &Type{Kind: Array, Elem: TI32, Len: 8}
	ptrArrT := &Type{Kind: Pointer, Elem: arrT}
	arrExpr := &syntax.IdentExpr{Name: "arr"}
	c.prog.ExprTypes[arrExpr] = ptrArrT
	vs, ok = c.vraEvalMember(&syntax.MemberExpr{Target: arrExpr, Name: "len"}, TSizeT)
	if !ok || !vs.Iv.Equal(ConstInterval(big.NewInt(8))) {
		t.Errorf("ptr-to-array len: got %+v ok=%v", vs, ok)
	}

	// .len on tracked slice lenKey
	slExpr := &syntax.IdentExpr{Name: "sl"}
	c.vraState.SetVar("sl.len", VarState{Iv: Int64Interval(1, 5), Cong: TopCong()})
	vs, ok = c.vraEvalMember(&syntax.MemberExpr{Target: slExpr, Name: "len"}, TSizeT)
	if !ok || !vs.Iv.Equal(Int64Interval(1, 5)) {
		t.Errorf("tracked slice len: got %+v ok=%v", vs, ok)
	}

	// .len on untracked View type caps Hi
	vwExpr := &syntax.IdentExpr{Name: "vw"}
	c.prog.ExprTypes[vwExpr] = &Type{Kind: View, Elem: TI64}
	vs, ok = c.vraEvalMember(&syntax.MemberExpr{Target: vwExpr, Name: "len"}, TSizeT)
	if !ok || vs.Iv.Hi == nil {
		t.Errorf("view len should cap Hi: got %+v ok=%v", vs, ok)
	}

	// Imported package constant
	c.prog.ImportedPkgs["ext/pkg"] = &CheckedProgram{
		PkgName: "pkg",
		Globals: []*GlobalInstance{
			{Name: "LIMIT", IsConst: true, Val: &ConstVal{IntVal: big.NewInt(99)}},
		},
	}
	vs, ok = c.vraEvalMember(&syntax.MemberExpr{Target: &syntax.IdentExpr{Name: "pkg"}, Name: "LIMIT"}, TI32)
	if !ok || !vs.Iv.Equal(ConstInterval(big.NewInt(99))) {
		t.Errorf("imported pkg const: got %+v ok=%v", vs, ok)
	}

	// Unhandled member
	if _, ok := c.vraEvalMember(&syntax.MemberExpr{Target: &syntax.IdentExpr{Name: "obj"}, Name: "field"}, TI32); ok {
		t.Error("expected false for unknown member")
	}
}

func TestSemaCovVRAEvalBinaryAndMidpoint(t *testing.T) {
	c := newVRACovChecker()
	c.vraState.SetVar("lo", VarState{Iv: Int64Interval(0, 5), Cong: TopCong()})
	c.vraState.SetVar("hi", VarState{Iv: Int64Interval(6, 10), Cong: TopCong()})
	c.vraState.SetVar("a", VarState{Iv: Int64Interval(0, 10), Cong: MakeCong(big.NewInt(2), big.NewInt(0))})
	c.vraState.SetVar("b", VarState{Iv: Int64Interval(0, 5), Cong: MakeCong(big.NewInt(2), big.NewInt(1))})
	c.vraState.AddDiff("b", "a", Zero) // b <= a => a >= b

	loId := &syntax.IdentExpr{Name: "lo"}
	hiId := &syntax.IdentExpr{Name: "hi"}
	subExpr := &syntax.BinaryExpr{Op: syntax.MINUS, Left: hiId, Right: loId}
	c.prog.ExprTypes[subExpr] = TI64
	midExpr := &syntax.BinaryExpr{
		Op:   syntax.PLUS,
		Left: loId,
		Right: &syntax.BinaryExpr{
			Op:    syntax.SLASH,
			Left:  subExpr,
			Right: &syntax.IntLitExpr{Lexeme: "2"},
		},
	}
	vs, ok := c.vraEvalBinary(midExpr, TI64)
	if !ok || vs.Iv.Hi == nil || vs.Iv.Hi.Cmp(big.NewInt(9)) != 0 {
		t.Errorf("midpoint PLUS: got %+v ok=%v", vs, ok)
	}

	// Normal PLUS, MINUS (unsigned DBM clamp), STAR, SLASH, PERCENT
	aId := &syntax.IdentExpr{Name: "a"}
	bId := &syntax.IdentExpr{Name: "b"}
	if _, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.PLUS, Left: aId, Right: bId}, TI64); !ok {
		t.Error("PLUS failed")
	}
	minusVS, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.MINUS, Left: aId, Right: bId}, TUI64)
	if !ok || minusVS.Iv.Lo == nil || minusVS.Iv.Lo.Sign() != 0 {
		t.Errorf("unsigned DBM-clamped MINUS: got %+v ok=%v", minusVS, ok)
	}
	if _, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.STAR, Left: aId, Right: bId}, TI64); !ok {
		t.Error("STAR failed")
	}
	if _, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.SLASH, Left: aId, Right: &syntax.IntLitExpr{Lexeme: "2"}}, TI64); !ok {
		t.Error("SLASH failed")
	}
	if _, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.PERCENT, Left: aId, Right: &syntax.IntLitExpr{Lexeme: "3"}}, TI64); !ok {
		t.Error("PERCENT failed")
	}

	// SHL / SHR on Bitset (out-of-bounds clamp and meet)
	bsT := &Type{Kind: Bitset, Len: 4} // [0, 15]
	shlOut, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.SHL, Left: &syntax.IntLitExpr{Lexeme: "1"}, Right: &syntax.IntLitExpr{Lexeme: "6"}}, bsT)
	if !ok || !shlOut.Iv.Equal(TypeInterval(bsT)) {
		t.Errorf("SHL bitset clamp: got %+v ok=%v", shlOut, ok)
	}
	shrVS, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.SHR, Left: aId, Right: &syntax.IntLitExpr{Lexeme: "1"}}, bsT)
	if !ok || shrVS.Iv.Hi == nil || shrVS.Iv.Hi.Cmp(big.NewInt(15)) > 0 {
		t.Errorf("SHR bitset meet: got %+v ok=%v", shrVS, ok)
	}

	// Unhandled binary op
	if _, ok := c.vraEvalBinary(&syntax.BinaryExpr{Op: syntax.AMP, Left: aId, Right: bId}, TI64); ok {
		t.Error("expected false for unhandled binary op")
	}

	// Extra evalMidpointUpper negative/edge branches
	if _, ok := c.evalMidpointUpper(&syntax.BinaryExpr{Op: syntax.MINUS}); ok {
		t.Error("non-PLUS should return false")
	}
	if _, ok := c.evalMidpointUpper(&syntax.BinaryExpr{Op: syntax.PLUS, Right: aId}); ok {
		t.Error("non-SLASH right should return false")
	}
	if _, ok := c.evalMidpointUpper(&syntax.BinaryExpr{
		Op: syntax.PLUS, Left: loId,
		Right: &syntax.BinaryExpr{Op: syntax.SLASH, Left: subExpr, Right: &syntax.IntLitExpr{Lexeme: "1"}},
	}); ok {
		t.Error("divisor < 2 should return false")
	}
	if _, ok := c.evalMidpointUpper(&syntax.BinaryExpr{
		Op: syntax.PLUS, Left: &syntax.IntLitExpr{Lexeme: "0"},
		Right: &syntax.BinaryExpr{Op: syntax.SLASH, Left: subExpr, Right: &syntax.IntLitExpr{Lexeme: "2"}},
	}); ok {
		t.Error("non-ident lo should return false")
	}
	// hiIv.Hi == nil branch with DBM proving lo < hi and unsigned sub type
	c.vraState.SetVar("uLo", VarState{Iv: Interval{Lo: big.NewInt(0)}})
	c.vraState.SetVar("uHi", VarState{Iv: Interval{Lo: big.NewInt(1)}})
	c.vraState.AddDiff("uLo", "uHi", Neg1)
	uLoId := &syntax.IdentExpr{Name: "uLo"}
	uHiId := &syntax.IdentExpr{Name: "uHi"}
	uSub := &syntax.BinaryExpr{Op: syntax.MINUS, Left: uHiId, Right: uLoId}
	c.prog.ExprTypes[uSub] = TUI64
	uMid := &syntax.BinaryExpr{
		Op: syntax.PLUS, Left: uLoId,
		Right: &syntax.BinaryExpr{Op: syntax.SLASH, Left: uSub, Right: &syntax.IntLitExpr{Lexeme: "2"}},
	}
	hiBound, ok := c.evalMidpointUpper(uMid)
	if !ok || hiBound != nil {
		t.Errorf("unbounded unsigned midpoint: got %v ok=%v, want nil true", hiBound, ok)
	}
	// Non-int subT returns false
	c.prog.ExprTypes[uSub] = TDouble
	if _, ok := c.evalMidpointUpper(uMid); ok {
		t.Error("float subT should return false")
	}
	// Secret subT returns false
	c.prog.ExprTypes[uSub] = &Type{Kind: I64, IsSecret: true}
	if _, ok := c.evalMidpointUpper(uMid); ok {
		t.Error("secret subT should return false")
	}
}

func TestSemaCovVRACheckCast(t *testing.T) {
	pos := syntax.Pos{}
	// Disabled / nil / bot / nil dst early returns
	c := newVRACovChecker()
	c.prog.Opts.VRACheck = false
	c.vraCheckCast(pos, &syntax.IdentExpr{Name: "x"}, TI8)
	c.prog.Opts.VRACheck = true
	c.vraState = nil
	c.vraCheckCast(pos, &syntax.IdentExpr{Name: "x"}, TI8)
	c.vraState = NewState()
	c.vraState.Bot = true
	c.vraCheckCast(pos, &syntax.IdentExpr{Name: "x"}, TI8)
	c.vraState = NewState()
	c.vraCheckCast(pos, &syntax.IdentExpr{Name: "x"}, nil)
	if len(c.errors) != 0 {
		t.Fatalf("early returns should produce no diags, got %d", len(c.errors))
	}

	bs4 := &Type{Kind: Bitset, Len: 4}
	bs16 := &Type{Kind: Bitset, Len: 16}

	// Signed src -> bitset error
	sExpr := &syntax.IdentExpr{Name: "s"}
	c.prog.ExprTypes[sExpr] = TI8
	c.vraCheckCast(pos, sExpr, bs4)
	// dst.Len > srcT.BitWidth() error
	u8Expr := &syntax.IdentExpr{Name: "u8"}
	c.prog.ExprTypes[u8Expr] = TUI8
	c.vraCheckCast(pos, u8Expr, bs16)
	// Narrowing secret unsigned -> bitset error
	secU8 := &syntax.IdentExpr{Name: "sec"}
	c.prog.ExprTypes[secU8] = &Type{Kind: UI8, IsSecret: true}
	c.vraCheckCast(pos, secU8, bs4)
	// Narrowing non-secret unsigned out of range -> error
	c.vraState.SetVar("u8", VarState{Iv: Int64Interval(0, 20)})
	c.vraCheckCast(pos, u8Expr, bs4)
	if len(c.errors) != 4 {
		t.Errorf("expected 4 bitset cast diags, got %d: %v", len(c.errors), c.errors)
	}
	// Narrowing non-secret unsigned in range -> ok
	c.vraState.SetVar("u8", VarState{Iv: Int64Interval(0, 15)})
	c.vraCheckCast(pos, u8Expr, bs4)
	if len(c.errors) != 4 {
		t.Errorf("valid bitset cast should not add diag, got %d", len(c.errors))
	}
	// Non-int dst -> no-op
	c.vraCheckCast(pos, u8Expr, TDouble)
	// Non-int src -> no-op
	fExpr := &syntax.IdentExpr{Name: "f"}
	c.prog.ExprTypes[fExpr] = TDouble
	c.vraCheckCast(pos, fExpr, TI8)
	// Lossy int cast -> error
	c.vraState.SetVar("big", VarState{Iv: Int64Interval(0, 1000)})
	bigExpr := &syntax.IdentExpr{Name: "big"}
	c.prog.ExprTypes[bigExpr] = TI64
	c.vraCheckCast(pos, bigExpr, TI8)
	if len(c.errors) != 5 {
		t.Errorf("expected 5 total cast diags, got %d", len(c.errors))
	}
}

func TestSemaCovVRACheckContractMode(t *testing.T) {
	c := newVRACovChecker()
	pos := syntax.Pos{}
	c.vraState.SetVar("x", VarState{Iv: Int64Interval(0, 8), Cong: MakeCong(big.NewInt(4), big.NewInt(0))})
	c.vraState.SetVar("y", VarState{Iv: Int64Interval(1, 9), Cong: MakeCong(big.NewInt(4), big.NewInt(1))})
	c.vraState.SetVar("p", VarState{Iv: Int64Interval(0, 10), NotNil: true, MaybeNil: false})
	c.vraState.SetVar("q", VarState{Iv: BotInterval(), MaybeNil: true, NotNil: false})

	xId := &syntax.IdentExpr{Name: "x"}
	yId := &syntax.IdentExpr{Name: "y"}
	pId := &syntax.IdentExpr{Name: "p"}
	qId := &syntax.IdentExpr{Name: "q"}

	// nil pred -> true
	if !c.vraCheckContractMode(pos, nil, "pre", false) {
		t.Error("nil pred should return true")
	}
	// BoolLitExpr true/false
	if !c.vraCheckContractMode(pos, &syntax.BoolLitExpr{Value: true}, "pre", false) {
		t.Error("bool true should pass")
	}
	if c.vraCheckContractMode(pos, &syntax.BoolLitExpr{Value: false}, "pre", true) {
		t.Error("bool false should fail")
	}
	// LAND
	andPred := &syntax.BinaryExpr{Op: syntax.LAND, Left: &syntax.BoolLitExpr{Value: true}, Right: &syntax.BoolLitExpr{Value: true}}
	if !c.vraCheckContractMode(pos, andPred, "pre", false) {
		t.Error("LAND true&&true should pass")
	}
	// Guarded-NIL LOR
	guardedOr := &syntax.BinaryExpr{
		Op:    syntax.LOR,
		Left:  &syntax.BinaryExpr{Op: syntax.EQ, Left: qId, Right: &syntax.NilExpr{}},
		Right: &syntax.BoolLitExpr{Value: true},
	}
	if !c.vraCheckContractMode(pos, guardedOr, "pre", false) {
		t.Error("guarded-NIL disjunction should pass")
	}
	// Non-guarded LOR -> rejected
	badOr := &syntax.BinaryExpr{Op: syntax.LOR, Left: &syntax.BoolLitExpr{Value: true}, Right: &syntax.BoolLitExpr{Value: false}}
	if c.vraCheckContractMode(pos, badOr, "pre", true) {
		t.Error("non-guarded LOR should fail")
	}
	// Congruence EQ (x % 4 == 0) proved, and (x % 4 == 1) unproved
	modEqOk := &syntax.BinaryExpr{
		Op:    syntax.EQ,
		Left:  &syntax.BinaryExpr{Op: syntax.PERCENT, Left: xId, Right: &syntax.IntLitExpr{Lexeme: "4"}},
		Right: &syntax.IntLitExpr{Lexeme: "0"},
	}
	if !c.vraCheckContractMode(pos, modEqOk, "pre", false) {
		t.Error("x % 4 == 0 should be proved")
	}
	modEqBad := &syntax.BinaryExpr{
		Op:    syntax.EQ,
		Left:  &syntax.BinaryExpr{Op: syntax.PERCENT, Left: xId, Right: &syntax.IntLitExpr{Lexeme: "4"}},
		Right: &syntax.IntLitExpr{Lexeme: "1"},
	}
	if c.vraCheckContractMode(pos, modEqBad, "pre", true) {
		t.Error("x % 4 == 1 should fail")
	}
	// Congruence NE (y % 4 != 0) proved
	modNeOk := &syntax.BinaryExpr{
		Op:    syntax.NE,
		Left:  &syntax.BinaryExpr{Op: syntax.PERCENT, Left: yId, Right: &syntax.IntLitExpr{Lexeme: "4"}},
		Right: &syntax.IntLitExpr{Lexeme: "0"},
	}
	if !c.vraCheckContractMode(pos, modNeOk, "pre", false) {
		t.Error("y % 4 != 0 should be proved")
	}
	// NIL cmp: p != NIL (proved), q == NIL (proved), q != NIL (unproved)
	if !c.vraCheckContractMode(pos, &syntax.BinaryExpr{Op: syntax.NE, Left: pId, Right: &syntax.NilExpr{}}, "pre", false) {
		t.Error("p != NIL should be proved")
	}
	if !c.vraCheckContractMode(pos, &syntax.BinaryExpr{Op: syntax.EQ, Left: qId, Right: &syntax.NilExpr{}}, "pre", false) {
		t.Error("q == NIL should be proved")
	}
	if c.vraCheckContractMode(pos, &syntax.BinaryExpr{Op: syntax.NE, Left: qId, Right: &syntax.NilExpr{}}, "pre", true) {
		t.Error("q != NIL should fail")
	}
	// ChainedCmpExpr
	chain := &syntax.ChainedCmpExpr{
		Ops:      []syntax.Kind{syntax.LE, syntax.LE},
		Operands: []syntax.Expr{&syntax.IntLitExpr{Lexeme: "0"}, xId, &syntax.IntLitExpr{Lexeme: "8"}},
	}
	if !c.vraCheckContractMode(pos, chain, "pre", false) {
		t.Error("0 <= x <= 8 should be proved")
	}
	// IdentExpr boolean predicate (non-const -> fails)
	if c.vraCheckContractMode(pos, xId, "pre", true) {
		t.Error("non-const ident pred should fail")
	}
	// IdentExpr boolean predicate (const non-zero -> passes)
	c.vraState.SetVar("tflag", VarState{Iv: ConstInterval(One), Cong: ConstCong(One)})
	if !c.vraCheckContractMode(pos, &syntax.IdentExpr{Name: "tflag"}, "pre", false) {
		t.Error("const true ident pred should pass")
	}
	// Unhandled expr kind -> fails
	if c.vraCheckContractMode(pos, &syntax.CallExpr{Callee: xId}, "pre", true) {
		t.Error("unhandled expr kind should fail")
	}
	// Empty interval comparison -> fails
	if c.vraCheckContractMode(pos, &syntax.BinaryExpr{Op: syntax.LT, Left: qId, Right: xId}, "pre", true) {
		t.Error("empty interval comparison should fail")
	}
}

func TestSemaCovVRAConstArrayEnvelope(t *testing.T) {
	if _, ok := constArrayEnvelope(nil); ok {
		t.Error("nil ConstVal should return false")
	}
	if _, ok := constArrayEnvelope(&ConstVal{}); ok {
		t.Error("non-comp without IntVal should return false")
	}
	if iv, ok := constArrayEnvelope(&ConstVal{IntVal: big.NewInt(7)}); !ok || !iv.Equal(ConstInterval(big.NewInt(7))) {
		t.Errorf("scalar const: got %s ok=%v", iv, ok)
	}
	if _, ok := constArrayEnvelope(&ConstVal{IsComp: true}); ok {
		t.Error("empty comp should return false")
	}
	// Nested 2D array: [[-3, 2], [5, 1]] -> [-3, 5]
	nested := &ConstVal{
		IsComp: true,
		Elems: []*ConstVal{
			{IsComp: true, Elems: []*ConstVal{{IntVal: big.NewInt(-3)}, {IntVal: big.NewInt(2)}}},
			{IsComp: true, Elems: []*ConstVal{{IntVal: big.NewInt(5)}, {IntVal: big.NewInt(1)}}},
		},
	}
	iv, ok := constArrayEnvelope(nested)
	if !ok || !iv.Equal(Int64Interval(-3, 5)) {
		t.Errorf("nested array envelope: got %s ok=%v, want [-3, 5]", iv, ok)
	}
	// Comp containing invalid leaf -> false
	badNested := &ConstVal{
		IsComp: true,
		Elems:  []*ConstVal{{IntVal: big.NewInt(1)}, {}},
	}
	if _, ok := constArrayEnvelope(badNested); ok {
		t.Error("comp with invalid elem should return false")
	}
}
