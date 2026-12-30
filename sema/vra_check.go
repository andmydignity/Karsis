package sema

import (
	"math"
	"math/big"
	"strings"

	"karsis/syntax"
)

func isVRAScalar(t *Type) bool {
	return t != nil && (t.IsInteger() || t.Kind == Char || t.Kind == Bool)
}

func constVS(v *big.Int) VarState {
	return VarState{Iv: ConstInterval(v), Cong: ConstCong(v)}
}

var negateCmpOpMap = map[syntax.Kind]syntax.Kind{
	syntax.LT: syntax.GE,
	syntax.LE: syntax.GT,
	syntax.GT: syntax.LE,
	syntax.GE: syntax.LT,
	syntax.EQ: syntax.NE,
	syntax.NE: syntax.EQ,
}

func evalAddSubMul(op syntax.Kind, l, r Interval) (Interval, bool) {
	switch op {
	case syntax.PLUS:
		return l.Add(r), true
	case syntax.MINUS:
		return l.Sub(r), true
	case syntax.STAR:
		return l.Mul(r), true
	}
	return Interval{}, false
}

func ivProvesRelOp(lv, rv Interval, op syntax.Kind) bool {
	switch op {
	case syntax.LT:
		return lv.Hi != nil && rv.Lo != nil && lv.Hi.Cmp(rv.Lo) < 0
	case syntax.LE:
		return lv.Hi != nil && rv.Lo != nil && lv.Hi.Cmp(rv.Lo) <= 0
	case syntax.GT:
		return lv.Lo != nil && rv.Hi != nil && lv.Lo.Cmp(rv.Hi) > 0
	case syntax.GE:
		return lv.Lo != nil && rv.Hi != nil && lv.Lo.Cmp(rv.Hi) >= 0
	case syntax.EQ:
		c1, ok1 := lv.IsConst()
		c2, ok2 := rv.IsConst()
		return ok1 && ok2 && c1.Cmp(c2) == 0
	case syntax.NE:
		return (lv.Hi != nil && rv.Lo != nil && lv.Hi.Cmp(rv.Lo) < 0) ||
			(lv.Lo != nil && rv.Hi != nil && lv.Lo.Cmp(rv.Hi) > 0)
	}
	return false
}

func (s *State) dbmProvesRelOp(lk, rk string, op syntax.Kind) bool {
	switch op {
	case syntax.LT:
		return s.diffLe(lk, rk, Neg1)
	case syntax.LE:
		return s.diffLe(lk, rk, Zero)
	case syntax.GT:
		return s.diffLe(rk, lk, Neg1)
	case syntax.GE:
		return s.diffLe(rk, lk, Zero)
	case syntax.EQ:
		return s.diffLe(lk, rk, Zero) && s.diffLe(rk, lk, Zero)
	case syntax.NE:
		return s.diffLe(lk, rk, Neg1) || s.diffLe(rk, lk, Neg1)
	}
	return false
}

// vraEval evaluates an AST expression under the current VRA abstract state.
func (c *Checker) vraEval(e syntax.Expr) VarState {
	if e == nil || c.vraState == nil || c.vraState.Bot {
		return VarState{Iv: TopInterval(), Cong: TopCong()}
	}
	t := c.prog.ExprTypes[e]
	switch ex := e.(type) {
	case *syntax.IntLitExpr:
		if v := parseIntLiteral(ex.Lexeme); v != nil {
			return constVS(v)
		}
	case *syntax.BoolLitExpr:
		if ex.Value {
			return constVS(One)
		}
		return constVS(Zero)
	case *syntax.CompositeLitExpr:
		if vs, ok := c.vraEvalCompositeLit(ex); ok {
			return vs
		}
	case *syntax.CallExpr:
		if vs, ok := c.vraEvalCall(ex); ok {
			return vs
		}
	case *syntax.CharLitExpr:
		return constVS(big.NewInt(parseCharLiteral(ex.Lexeme)))
	case *syntax.NilExpr:
		return VarState{Iv: BotInterval(), MaybeNil: true}
	case *syntax.TypeBoundExpr:
		ft := fundamentalKindToType(ex.Kind)
		if lo, hi, ok := ft.IntBounds(); ok {
			if ex.Bound == "min" {
				return constVS(lo)
			}
			return constVS(hi)
		}
	case *syntax.IndexExpr:
		return c.vraEvalIndex(ex, t)
	case *syntax.IdentExpr:
		return c.vraEvalIdent(ex, t)
	case *syntax.MemberExpr:
		if vs, ok := c.vraEvalMember(ex, t); ok {
			return vs
		}
	case *syntax.UnaryExpr:
		if vs, ok := c.vraEvalUnary(ex); ok {
			return vs
		}
	case *syntax.BinaryExpr:
		if vs, ok := c.vraEvalBinary(ex, t); ok {
			return vs
		}
	case *syntax.ConversionExpr:
		if ex.Type != nil && t != nil && (t.IsInteger() || t.Kind == Bitset || t.Kind == Char) {
			return c.vraEval(ex.Expr)
		}
	}
	return NewVarState(t)
}

func (c *Checker) vraEvalCompositeLit(ex *syntax.CompositeLitExpr) (VarState, bool) {
	t := c.prog.ExprTypes[ex]
	if t == nil || t.Kind != Array || t.Elem == nil || (!t.Elem.IsInteger() && t.Elem.Kind != Char && t.Elem.Kind != Bool) {
		return VarState{}, false
	}
	if len(ex.Elems) == 0 {
		return VarState{Iv: TopInterval(), Cong: TopCong(), ElemIv: ConstInterval(Zero), ElemCong: ConstCong(Zero)}, true
	}
	elemIv := BotInterval()
	elemCong := Congruence{}
	for _, el := range ex.Elems {
		evs := c.vraEval(el)
		if evs.Iv.Empty {
			elemIv = TopInterval()
			elemCong = TopCong()
			break
		}
		elemIv = elemIv.Join(evs.Iv)
		elemCong = elemCong.Join(evs.Cong)
	}
	return VarState{Iv: TopInterval(), Cong: TopCong(), ElemIv: elemIv, ElemCong: elemCong}, true
}

func (c *Checker) vraEvalCall(ex *syntax.CallExpr) (VarState, bool) {
	ct := c.prog.CallTargets[ex]
	if ct == nil {
		return VarState{}, false
	}
	switch ct.Kind {
	case CallBuiltinMethod:
		if ct.MethodName == "conv.StrBuf.len" || ct.MethodName == "io.Chunk.len" {
			if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
				if rt := c.prog.ExprTypes[me.Target]; rt != nil {
					base := rt
					if base.Kind == Pointer {
						base = base.Elem
					}
					if base.Len > 0 {
						return VarState{Iv: Interval{Lo: big.NewInt(0), Hi: new(big.Int).SetUint64(base.Len)}, Cong: TopCong()}, true
					}
				}
			}
		}
	case CallUserFunc, CallMethod:
		var contracts []syntax.ContractClause
		var params []ParamInfo
		var rets []ReturnInfo
		var calleeEnv map[string]GenArg
		var inferredRet *Interval
		switch {
		case ct.Kind == CallUserFunc && ct.FuncInst != nil && ct.FuncInst.Decl != nil:
			fi := ct.FuncInst
			contracts, params, rets, calleeEnv = fi.Decl.Body.Contracts, fi.Params, fi.Returns, fi.TypeEnv
			if fi.Decl.Vis != syntax.VisPublic {
				inferredRet = fi.InferredRet
			}
		case ct.Kind == CallMethod && ct.MethodInst != nil && ct.MethodInst.Decl != nil:
			mi := ct.MethodInst
			contracts, params, rets, calleeEnv = mi.Decl.Body.Contracts, mi.Params, mi.Returns, mi.TypeEnv
			if mi.Decl.Vis != syntax.VisPublic {
				inferredRet = mi.InferredRet
			}
		}
		hasWrittenEnsure := false
		for _, cc := range contracts {
			if cc.Kind == syntax.ENSURE {
				hasWrittenEnsure = true
				break
			}
		}
		if !hasWrittenEnsure && inferredRet != nil && !inferredRet.Empty {
			return VarState{Iv: *inferredRet, Cong: TopCong()}, true
		}
		if hasWrittenEnsure && len(rets) == 1 && rets[0].Name != "" && isVRAScalar(rets[0].Type) {
			tmpSt := NewState()
			tmpSt.Vars[rets[0].Name] = NewVarState(rets[0].Type)
			for i, p := range params {
				if i < len(ex.Args) && p.Name != "" && isVRAScalar(p.Type) {
					tmpSt.Vars[p.Name] = c.vraEval(ex.Args[i].Expr)
				}
			}
			c.withVRAState(tmpSt, calleeEnv, func() {
				for _, cc := range contracts {
					if cc.Kind == syntax.ENSURE {
						for _, cl := range cc.Clauses {
							c.vraRefineCond(tmpSt, cl, false)
						}
					}
				}
			})
			if rv, ok := tmpSt.Vars[rets[0].Name]; ok && !tmpSt.Bot {
				return rv.Clone(), true
			}
		}
	case CallStdFunc:
		if ct.StdFunc != nil && ct.StdFunc.Pkg == "math" {
			switch ct.StdFunc.Name {
			case "clamp", "clampToI32":
				if len(ex.Args) == 3 {
					loIv := c.vraEval(ex.Args[1].Expr).Iv
					hiIv := c.vraEval(ex.Args[2].Expr).Iv
					if loIv.Lo != nil && hiIv.Hi != nil && loIv.Lo.Cmp(hiIv.Hi) > 0 {
						return VarState{Iv: TopInterval(), Cong: TopCong()}, true
					}
					return VarState{Iv: Interval{Lo: loIv.Lo, Hi: hiIv.Hi}, Cong: TopCong()}, true
				}
			case "min":
				if len(ex.Args) == 2 {
					aIv := c.vraEval(ex.Args[0].Expr).Iv
					bIv := c.vraEval(ex.Args[1].Expr).Iv
					var lo *big.Int
					if aIv.Lo != nil && bIv.Lo != nil {
						lo = minBig(aIv.Lo, bIv.Lo)
					}
					return VarState{Iv: Interval{Lo: lo, Hi: minOpt(aIv.Hi, bIv.Hi)}, Cong: TopCong()}, true
				}
			case "max":
				if len(ex.Args) == 2 {
					aIv := c.vraEval(ex.Args[0].Expr).Iv
					bIv := c.vraEval(ex.Args[1].Expr).Iv
					var hi *big.Int
					if aIv.Hi != nil && bIv.Hi != nil {
						hi = maxBig(aIv.Hi, bIv.Hi)
					}
					return VarState{Iv: Interval{Lo: maxOpt(aIv.Lo, bIv.Lo), Hi: hi}, Cong: TopCong()}, true
				}
			}
		}
	}
	return VarState{}, false
}

func (c *Checker) vraEvalIndex(ex *syntax.IndexExpr, t *Type) VarState {
	var root syntax.Expr = ex.Target
	for {
		if ix, ok := root.(*syntax.IndexExpr); ok {
			root = ix.Target
		} else {
			break
		}
	}
	if id, ok := root.(*syntax.IdentExpr); ok {
		if gi, ok := c.globalCache[id.Name]; ok && gi.IsConst && gi.Val != nil && gi.Val.IsComp {
			if iv, ok := constArrayEnvelope(gi.Val); ok {
				return VarState{Iv: iv, Cong: TopCong()}
			}
		}
	}
	if lit, ok := root.(*syntax.CompositeLitExpr); ok && len(lit.Elems) > 0 {
		if iv, ok := c.litArrayEnvelope(lit); ok {
			return VarState{Iv: iv, Cong: TopCong()}
		}
	}
	return NewVarState(t)
}

func (c *Checker) vraEvalIdent(ex *syntax.IdentExpr, t *Type) VarState {
	if vs, ok := c.vraState.Vars[ex.Name]; ok {
		return vs.Clone()
	}
	if c.curTypeEnv != nil {
		if ga, ok := c.curTypeEnv[ex.Name]; ok && ga.HasInt && ga.IntVal != nil {
			return constVS(ga.IntVal)
		}
	}
	if gi, ok := c.globalCache[ex.Name]; ok && gi.IsConst && gi.Val != nil && gi.Val.IntVal != nil {
		return constVS(gi.Val.IntVal)
	}
	return NewVarState(t)
}

func (c *Checker) vraEvalMember(ex *syntax.MemberExpr, t *Type) (VarState, bool) {
	if ex.Name != "len" {
		if key := vraMemberKey(ex); key != "" {
			if vs, ok := c.vraState.Vars[key]; ok {
				return vs.Clone(), true
			}
		}
	}
	if ex.Name == "len" {
		targetT := c.prog.ExprTypes[ex.Target]
		if targetT != nil && targetT.Kind == Pointer && targetT.Elem != nil && targetT.Elem.Kind == Array {
			targetT = targetT.Elem
		}
		if targetT != nil && targetT.Kind == Array {
			return constVS(new(big.Int).SetUint64(targetT.Len)), true
		}
		if key := lenKey(ex.Target); key != "" {
			if vs, ok := c.vraState.Vars[key]; ok {
				return vs.Clone(), true
			}
		}
		iv := TypeInterval(TSizeT)
		if targetT != nil && targetT.Kind == View && targetT.Elem != nil {
			if sz, _, ok := typeSizeAlign(targetT.Elem); ok && sz > 0 {
				maxLen := new(big.Int).SetUint64(math.MaxUint64 / uint64(sz))
				if iv.Hi == nil || maxLen.Cmp(iv.Hi) < 0 {
					iv.Hi = maxLen
				}
			}
		}
		return VarState{Iv: iv, Cong: TopCong()}, true
	}
	// Fold stdlib module constants (e.g., time.MS, time.SEC) and imported package consts
	if id, ok := ex.Target.(*syntax.IdentExpr); ok {
		if mod := GetStdModule(id.Name); mod != nil {
			if scnst, ok := mod.Consts[ex.Name]; ok && !scnst.IsFloat {
				if scnst.Type != nil && scnst.Type.IsUnsignedInt() {
					return constVS(new(big.Int).SetUint64(uint64(scnst.IntVal))), true
				}
				return constVS(big.NewInt(scnst.IntVal)), true
			}
		}
		for _, dep := range c.prog.ImportedPkgs {
			if dep.PkgName == id.Name {
				for _, gi := range dep.Globals {
					if gi.Name == ex.Name && gi.IsConst && gi.Val != nil && gi.Val.IntVal != nil {
						return constVS(gi.Val.IntVal), true
					}
				}
			}
		}
	}
	// Propagate private field invariants, 11.1, 11.2)
	if vs, ok := c.refineMemberFieldInvariants(ex, NewVarState(t)); ok {
		return vs, true
	}
	return VarState{}, false
}

func (c *Checker) vraEvalUnary(ex *syntax.UnaryExpr) (VarState, bool) {
	ov := c.vraEval(ex.Operand)
	if ex.Op == syntax.MINUS {
		cong := Congruence{}
		if ov.Cong.Valid {
			cong = MakeCong(ov.Cong.Mod, new(big.Int).Neg(ov.Cong.Rem))
		}
		return VarState{Iv: ov.Iv.Neg(), Cong: cong}, true
	}
	if ex.Op == syntax.PLUS {
		return ov, true
	}
	if ex.Op == syntax.BANG {
		if cv, ok := ov.Iv.IsConst(); ok {
			nv := big.NewInt(1)
			if cv.Sign() != 0 {
				nv = big.NewInt(0)
			}
			return VarState{Iv: ConstInterval(nv), Cong: ConstCong(nv)}, true
		}
		return VarState{Iv: Int64Interval(0, 1), Cong: TopCong()}, true
	}
	return VarState{}, false
}

func (c *Checker) vraEvalBinary(ex *syntax.BinaryExpr, t *Type) (VarState, bool) {
	lv := c.vraEval(ex.Left)
	rv := c.vraEval(ex.Right)
	switch ex.Op {
	case syntax.PLUS, syntax.MINUS, syntax.STAR:
		if ex.Op == syntax.PLUS {
			// Sound midpoint transfer rule: lo + (hi - lo) / k or lo + diff / k
			if hiBound, ok := c.evalMidpointUpper(ex); ok {
				return VarState{Iv: Interval{Lo: lv.Iv.Lo, Hi: hiBound}, Cong: TopCong()}, true
			}
		}
		res, _ := evalAddSubMul(ex.Op, lv.Iv, rv.Iv)
		var cong Congruence
		switch ex.Op {
		case syntax.PLUS:
			cong = lv.Cong.Add(rv.Cong)
		case syntax.MINUS:
			// When DBM proves `a >= b` for unsigned `a - b`, clamp lower bound to 0.
			if t != nil && t.IsUnsignedInt() && (res.Lo == nil || res.Lo.Sign() < 0) && c.dbmProvesLe(ex.Right, ex.Left, Zero) {
				res = res.Meet(Interval{Lo: big.NewInt(0)})
			}
			cong = lv.Cong.Sub(rv.Cong)
		case syntax.STAR:
			cong = lv.Cong.Mul(rv.Cong)
		}
		return VarState{Iv: res, Cong: cong}, true
	case syntax.SLASH:
		return VarState{Iv: lv.Iv.Div(rv.Iv), Cong: TopCong()}, true
	case syntax.PERCENT:
		return VarState{Iv: lv.Iv.Mod(rv.Iv), Cong: TopCong()}, true
	case syntax.SHL:
		res := lv.Iv.Shl(rv.Iv)
		if t != nil && t.Kind == Bitset && t.Len <= 64 {
			bt := TypeInterval(t)
			if res.Empty || res.Lo == nil || res.Hi == nil || res.Lo.Cmp(bt.Lo) < 0 || res.Hi.Cmp(bt.Hi) > 0 {
				return VarState{Iv: bt, Cong: TopCong()}, true
			}
		}
		return VarState{Iv: res, Cong: TopCong()}, true
	case syntax.SHR:
		res := lv.Iv.Shr(rv.Iv)
		if t != nil && t.Kind == Bitset && t.Len <= 64 {
			res = res.Meet(TypeInterval(t))
		}
		return VarState{Iv: res, Cong: TopCong()}, true
	}
	return VarState{}, false
}

func (c *Checker) unpackSubExpr(e syntax.Expr) (hiName string, hiExpr syntax.Expr, loName string, subT *Type, ok bool) {
	if sub, isSub := e.(*syntax.BinaryExpr); isSub && sub.Op == syntax.MINUS {
		subRightId, okR := sub.Right.(*syntax.IdentExpr)
		if !okR {
			return "", nil, "", nil, false
		}
		if hiId, okL := sub.Left.(*syntax.IdentExpr); okL {
			hiName = hiId.Name
		}
		return hiName, sub.Left, subRightId.Name, c.prog.ExprTypes[sub], true
	}
	return "", nil, "", nil, false
}

func (c *Checker) evalMidpointUpper(ex *syntax.BinaryExpr) (*big.Int, bool) {
	if ex.Op != syntax.PLUS {
		return nil, false
	}
	div, ok := ex.Right.(*syntax.BinaryExpr)
	if !ok || div.Op != syntax.SLASH {
		return nil, false
	}
	kv := c.vraEval(div.Right)
	k, ok := kv.Iv.IsConst()
	if !ok || k.Cmp(big.NewInt(2)) < 0 {
		return nil, false
	}
	loId, ok1 := ex.Left.(*syntax.IdentExpr)
	if !ok1 {
		return nil, false
	}
	hiName, hiExpr, subLo, subT, ok := c.unpackSubExpr(div.Left)
	if !ok || subLo != loId.Name {
		return nil, false
	}
	var hiIv Interval
	if hiExpr != nil {
		hiIv = c.vraEval(hiExpr).Iv
	} else if vs, found := c.vraState.Vars[hiName]; found {
		hiIv = vs.Iv
	} else {
		return nil, false
	}
	loIv := c.vraEval(ex.Left).Iv
	// Precondition 1: prove lo < hi (via intervals or DBM).
	ltProved := (loIv.Hi != nil && hiIv.Lo != nil && loIv.Hi.Cmp(hiIv.Lo) < 0) ||
		(hiName != "" && c.vraState.diffLe(loId.Name, hiName, Neg1))
	if !ltProved {
		return nil, false
	}
	// Precondition 2: prove (hi - lo) cannot overflow sub's type.
	if subT == nil {
		subT = c.prog.ExprTypes[ex]
	}
	if subT == nil || !subT.IsInteger() || subT.IsSecret {
		return nil, false
	}
	noOverflow := subT.IsUnsignedInt() ||
		(loIv.Lo != nil && loIv.Lo.Sign() >= 0 && hiIv.FitsType(subT)) ||
		hiIv.Sub(loIv).FitsType(subT)
	if !noOverflow {
		return nil, false
	}
	if hiIv.Hi != nil {
		return new(big.Int).Sub(hiIv.Hi, One), true
	}
	return nil, true
}

func (c *Checker) withVRAState(tmp *State, env map[string]GenArg, fn func()) {
	prevSt := c.vraState
	prevEnv := c.curTypeEnv
	c.vraState = tmp
	c.curTypeEnv = env
	fn()
	c.vraState = prevSt
	c.curTypeEnv = prevEnv
}

func (c *Checker) refineFieldInvariants(env map[string]GenArg, fieldName string, initVS VarState, invs []any) (VarState, bool) {
	tmp := NewState()
	seedVRATypeEnv(tmp, env)
	tmp.SetVar(fieldName, initVS)
	c.withVRAState(tmp, env, func() {
		for _, rawInv := range invs {
			if invExpr, ok := rawInv.(syntax.Expr); ok {
				c.vraRefineCond(tmp, invExpr, false)
			}
		}
	})
	if rv, ok := tmp.Vars[fieldName]; ok && !tmp.Bot {
		return rv.Clone(), true
	}
	return initVS, false
}

func (c *Checker) refineMemberFieldInvariants(me *syntax.MemberExpr, initVS VarState) (VarState, bool) {
	if me == nil {
		return initVS, false
	}
	targetT := c.prog.ExprTypes[me.Target]
	if targetT != nil && targetT.Kind == Pointer {
		targetT = targetT.Elem
	}
	if targetT == nil || (targetT.Kind != Struct && targetT.Kind != Box) || targetT.StructInfo == nil {
		return initVS, false
	}
	var env map[string]GenArg
	fields := targetT.StructInfo.Fields
	if si := c.structCache[targetT.Canonical()]; si != nil {
		env = si.TypeEnv
		if si.Type != nil && si.Type.StructInfo != nil {
			fields = si.Type.StructInfo.Fields
		}
	}
	for _, f := range fields {
		if f.Name == me.Name && len(f.Invariants) > 0 {
			return c.refineFieldInvariants(env, f.Name, initVS, f.Invariants)
		}
	}
	return initVS, false
}

func (c *Checker) dbmProvesKeyLe(aKey, bKey string, maxDiff *big.Int) bool {
	return aKey != "" && bKey != "" && c.vraState.diffLe(aKey, bKey, maxDiff)
}

func (c *Checker) dbmProvesLe(a, b syntax.Expr, maxDiff *big.Int) bool {
	return c.dbmProvesKeyLe(dbmKey(a), dbmKey(b), maxDiff)
}

// normalizeLinearCmp normalizes `left op right` (each of form `base + const`) into
// `lBase - rBase op rhsOffset` where rhsOffset = rOff - lOff.
func (c *Checker) normalizeLinearCmp(left, right syntax.Expr) (lBase, rBase syntax.Expr, lKey, rKey string, rhsOffset *big.Int, lOff, rOff *big.Int, ok bool) {
	lBase, lOff = c.exprBaseAndOffset(left)
	rBase, rOff = c.exprBaseAndOffset(right)
	if lBase == nil || rBase == nil || lOff == nil || rOff == nil {
		return nil, nil, "", "", nil, nil, nil, false
	}
	return lBase, rBase, dbmKey(lBase), dbmKey(rBase), new(big.Int).Sub(rOff, lOff), lOff, rOff, true
}

func (c *Checker) dbmProvesExprRelOp(left, right syntax.Expr, op syntax.Kind) bool {
	if c.vraState == nil || c.vraState.Bot {
		return false
	}
	_, _, lk, rk, rhs, _, _, ok := c.normalizeLinearCmp(left, right)
	if !ok || lk == "" || rk == "" {
		return false
	}
	switch op {
	case syntax.LT:
		return c.vraState.diffLe(lk, rk, new(big.Int).Sub(rhs, One))
	case syntax.LE:
		return c.vraState.diffLe(lk, rk, rhs)
	case syntax.GT:
		return c.vraState.diffLe(rk, lk, new(big.Int).Sub(new(big.Int).Neg(rhs), One))
	case syntax.GE:
		return c.vraState.diffLe(rk, lk, new(big.Int).Neg(rhs))
	case syntax.EQ:
		return c.vraState.diffLe(lk, rk, rhs) && c.vraState.diffLe(rk, lk, new(big.Int).Neg(rhs))
	case syntax.NE:
		return c.vraState.diffLe(lk, rk, new(big.Int).Sub(rhs, One)) ||
			c.vraState.diffLe(rk, lk, new(big.Int).Sub(new(big.Int).Neg(rhs), One))
	}
	return false
}

func matchModCmp(ex *syntax.BinaryExpr) (modEx *syntax.BinaryExpr, remExpr syntax.Expr, ok bool) {
	if m, isMod := ex.Left.(*syntax.BinaryExpr); isMod && m.Op == syntax.PERCENT {
		return m, ex.Right, true
	}
	if m, isMod := ex.Right.(*syntax.BinaryExpr); isMod && m.Op == syntax.PERCENT {
		return m, ex.Left, true
	}
	return nil, nil, false
}

func refineIntervalByOp(iv Interval, relOp syntax.Kind, rv Interval) Interval {
	switch relOp {
	case syntax.LT:
		if rv.Hi != nil {
			return iv.Meet(Interval{Hi: new(big.Int).Sub(rv.Hi, One)})
		}
	case syntax.LE:
		if rv.Hi != nil {
			return iv.Meet(Interval{Hi: new(big.Int).Set(rv.Hi)})
		}
	case syntax.GT:
		if rv.Lo != nil {
			return iv.Meet(Interval{Lo: new(big.Int).Add(rv.Lo, One)})
		}
	case syntax.GE:
		if rv.Lo != nil {
			return iv.Meet(Interval{Lo: new(big.Int).Set(rv.Lo)})
		}
	case syntax.EQ:
		return iv.Meet(rv)
	case syntax.NE:
		if k, ok := rv.IsConst(); ok {
			if iv.Lo != nil && iv.Lo.Cmp(k) == 0 {
				iv = iv.Meet(Interval{Lo: new(big.Int).Add(k, One)})
			}
			if iv.Hi != nil && iv.Hi.Cmp(k) == 0 {
				iv = iv.Meet(Interval{Hi: new(big.Int).Sub(k, One)})
			}
		}
	}
	return iv
}

func containsLOR(e syntax.Expr) bool {
	found := false
	syntax.WalkExpr(e, func(n syntax.Expr) bool {
		if found {
			return false
		}
		if be, ok := n.(*syntax.BinaryExpr); ok && be.Op == syntax.LOR {
			found = true
			return false
		}
		return true
	})
	return found
}

func matchNilCmp(e syntax.Expr, allowFlipped bool) (name string, op syntax.Kind, ok bool) {
	b, isBin := e.(*syntax.BinaryExpr)
	if !isBin || (b.Op != syntax.EQ && b.Op != syntax.NE) {
		return "", 0, false
	}
	if id, isId := b.Left.(*syntax.IdentExpr); isId {
		if _, isNil := b.Right.(*syntax.NilExpr); isNil {
			return id.Name, b.Op, true
		}
	}
	if allowFlipped {
		if id, isId := b.Right.(*syntax.IdentExpr); isId {
			if _, isNil := b.Left.(*syntax.NilExpr); isNil {
				return id.Name, b.Op, true
			}
		}
	}
	return "", 0, false
}

// exprRefsVar reports whether e references the identifier varName
// (or "this.<field>" / "<x>.len" / "this.<field>.len" member expressions).
func exprRefsVar(e syntax.Expr, varName string) bool {
	if varName == "" {
		return false
	}
	found := false
	syntax.WalkExpr(e, func(n syntax.Expr) bool {
		if found {
			return false
		}
		switch ex := n.(type) {
		case *syntax.IdentExpr:
			if ex.Name == varName {
				found = true
				return false
			}
		case *syntax.MemberExpr:
			if ex.Name != "len" {
				if key := vraMemberKey(ex); key != "" && varName == key {
					found = true
					return false
				}
			}
			if ex.Name == "len" {
				if id, ok := ex.Target.(*syntax.IdentExpr); ok && varName == id.Name+".len" {
					found = true
					return false
				}
				if inner, ok := ex.Target.(*syntax.MemberExpr); ok {
					if _, isThis := inner.Target.(*syntax.ThisExpr); isThis && varName == "this."+inner.Name+".len" {
						found = true
						return false
					}
				}
			}
		}
		return true
	})
	return found
}

func clonePtr[T any](p *T) *T { cp := *p; return &cp }

// cloneExprShallow returns a shallow copy of e (and any child slice headers) so
// syntax.RewriteExpr can rewrite child pointers without mutating the input AST.
func cloneExprShallow(e syntax.Expr) syntax.Expr {
	switch ex := e.(type) {
	case *syntax.IdentExpr:
		return clonePtr(ex)
	case *syntax.DeclassifyExpr:
		return clonePtr(ex)
	case *syntax.TryExpr:
		return clonePtr(ex)
	case *syntax.BinaryExpr:
		return clonePtr(ex)
	case *syntax.UnaryExpr:
		return clonePtr(ex)
	case *syntax.ChainedCmpExpr:
		cp := clonePtr(ex)
		cp.Operands = append([]syntax.Expr(nil), ex.Operands...)
		return cp
	case *syntax.ConversionExpr:
		return clonePtr(ex)
	case *syntax.MemberExpr:
		return clonePtr(ex)
	case *syntax.IndexExpr:
		return clonePtr(ex)
	case *syntax.SliceExpr:
		return clonePtr(ex)
	case *syntax.CompositeLitExpr:
		cp := clonePtr(ex)
		cp.Elems = append([]syntax.Expr(nil), ex.Elems...)
		return cp
	case *syntax.RangeExpr:
		return clonePtr(ex)
	case *syntax.CallExpr:
		cp := clonePtr(ex)
		cp.Args = append([]syntax.CallArg(nil), ex.Args...)
		return cp
	default:
		return e
	}
}

// SubstExprVars returns a deep-cloned AST expression with identifier
// references substituted according to subst.
func SubstExprVars(e syntax.Expr, subst map[string]string) syntax.Expr {
	if e == nil || len(subst) == 0 {
		return e
	}
	return syntax.RewriteExpr(e, func(n syntax.Expr) syntax.Expr {
		cp := cloneExprShallow(n)
		if id, ok := cp.(*syntax.IdentExpr); ok {
			if repl, hit := subst[id.Name]; hit {
				id.Name = repl
			}
		}
		return cp
	})
}

// ClearGuardPredsReferencing clears GuardPred on any variable whose guarded-NIL
// predicate references varName (to avoid stale predicates after varName is mutated).
func ClearGuardPredsReferencing(st *State, varName string) {
	if st == nil || st.Bot || varName == "" {
		return
	}
	for k, vs := range st.Vars {
		if pred, ok := vs.GuardPred.(syntax.Expr); ok && exprRefsVar(pred, varName) {
			vs.GuardPred = nil
			st.Vars[k] = vs
		}
	}
}

func dbmKey(e syntax.Expr) string {
	for {
		if cv, ok := e.(*syntax.ConversionExpr); ok && cv.Type != nil {
			if ft, ok := cv.Type.(*syntax.FundamentalType); ok && (ft.Kind == syntax.KW_F32 || ft.Kind == syntax.KW_F64) {
				return ""
			}
			e = cv.Expr
			continue
		}
		break
	}
	if id, ok := e.(*syntax.IdentExpr); ok {
		return id.Name
	}
	if me, ok := e.(*syntax.MemberExpr); ok {
		if key := vraMemberKey(me); key != "" {
			return key
		}
	}
	return lenKey(e)
}

func (c *Checker) exprIsOrWrapsFloat(e syntax.Expr) bool {
	for {
		if t := c.prog.ExprTypes[e]; t != nil && t.IsFloat() {
			return true
		}
		if cv, ok := e.(*syntax.ConversionExpr); ok && cv.Type != nil {
			e = cv.Expr
			continue
		}
		return false
	}
}

func lenKey(e syntax.Expr) string {
	if me, ok := e.(*syntax.MemberExpr); ok && me.Name == "len" {
		e = me.Target
	}
	if id, ok := e.(*syntax.IdentExpr); ok {
		return id.Name + ".len"
	}
	if me, ok := e.(*syntax.MemberExpr); ok {
		if _, isThis := me.Target.(*syntax.ThisExpr); isThis {
			return "this." + me.Name + ".len"
		}
	}
	return ""
}

func isTerminatorCall(st syntax.Stmt) bool {
	es, ok := st.(*syntax.ExprStmt)
	if !ok {
		return false
	}
	ce, ok := es.Expr.(*syntax.CallExpr)
	if !ok {
		return false
	}
	me, ok := ce.Callee.(*syntax.MemberExpr)
	if !ok {
		return false
	}
	id, ok := me.Target.(*syntax.IdentExpr)
	if !ok {
		return false
	}
	return (id.Name == "os" && me.Name == "exit") || (id.Name == "metal" && me.Name == "halt")
}

func blockAlwaysReturns(st syntax.Stmt) bool {
	return blockAlwaysTerminates(st, false)
}

// blockAlwaysExits reports whether control always exits the enclosing block
// via return, break, continue, or a terminator call (for path-sensitive VRA narrowing after if/switch).
func blockAlwaysExits(st syntax.Stmt) bool {
	return blockAlwaysTerminates(st, true)
}

func blockAlwaysTerminates(st syntax.Stmt, includeLoopCtrl bool) bool {
	if st == nil {
		return false
	}
	if isTerminatorCall(st) {
		return true
	}
	switch s := st.(type) {
	case *syntax.ReturnStmt:
		return true
	case *syntax.BreakStmt, *syntax.ContinueStmt:
		return includeLoopCtrl
	case *syntax.BlockStmt:
		if len(s.Stmts) == 0 {
			return false
		}
		return blockAlwaysTerminates(s.Stmts[len(s.Stmts)-1], includeLoopCtrl)
	case *syntax.IfStmt:
		return s.Else != nil && blockAlwaysTerminates(s.Then, includeLoopCtrl) && blockAlwaysTerminates(s.Else, includeLoopCtrl)
	case *syntax.SwitchStmt:
		if s.Default == nil {
			return false
		}
		for _, cc := range s.Cases {
			if len(cc.Stmts) == 0 || !blockAlwaysTerminates(cc.Stmts[len(cc.Stmts)-1], includeLoopCtrl) {
				return false
			}
		}
		return len(s.Default.Stmts) > 0 && blockAlwaysTerminates(s.Default.Stmts[len(s.Default.Stmts)-1], includeLoopCtrl)
	}
	return false
}

// vraCheckBinary checks overflow/underflow and div/mod by zero obligations.
func (c *Checker) vraCheckBinary(ex *syntax.BinaryExpr, resT *Type) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot {
		return
	}
	if resT == nil || resT.IsSecret || !resT.IsInteger() {
		return
	}
	lv := c.vraEval(ex.Left)
	rv := c.vraEval(ex.Right)

	switch ex.Op {
	case syntax.PLUS, syntax.MINUS, syntax.STAR:
		if _, ok := c.evalMidpointUpper(ex); ok {
			return
		}
		// DBM check: unsigned subtraction `a - b` is underflow-free when DBM proves `b - a <= 0` (`a >= b`).
		if ex.Op == syntax.MINUS && resT.IsUnsignedInt() && c.dbmProvesLe(ex.Right, ex.Left, Zero) {
			return
		}
		if out, ok := evalAddSubMul(ex.Op, lv.Iv, rv.Iv); ok && !out.FitsType(resT) {
			c.err(ex.Pos, "VRA: possible %s overflow for type %s (computed range %s)", ex.Op, resT, out)
		}
	case syntax.SLASH, syntax.PERCENT:
		if rv.Iv.Contains(Zero) {
			c.err(ex.Pos, "VRA: cannot prove non-zero divisor for %s (divisor range %s)", ex.Op, rv.Iv)
		}
		if resT.IsSignedInt() {
			if lo, _, ok := resT.IntBounds(); ok {
				if lv.Iv.Contains(lo) && rv.Iv.Contains(Neg1) {
					c.err(ex.Pos, "VRA: possible signed %s MIN/-1 overflow for type %s", ex.Op, resT)
				}
			}
		}
	}
}

// vraCheckUnary checks unary negation overflow obligation.
func (c *Checker) vraCheckUnary(ex *syntax.UnaryExpr, opT *Type) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot {
		return
	}
	if ex.Op == syntax.MINUS && opT != nil && opT.IsSignedInt() && !opT.IsSecret {
		ov := c.vraEval(ex.Operand)
		if !ov.Iv.Neg().FitsType(opT) {
			c.err(ex.Pos, "VRA: possible unary '-' overflow for type %s (range %s)", opT, ov.Iv)
		}
	}
}

// vraCheckIndex checks 0 <= idx < len for [N]T, view[T], and bitset[N]).
func (c *Checker) vraCheckIndex(ex *syntax.IndexExpr, tt *Type) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || tt == nil {
		return
	}
	if tt.Kind == Vec || tt.Kind == Slot {
		return // checked at runtime
	}
	iv := c.vraEval(ex.Index).Iv
	if iv.Lo == nil || iv.Lo.Sign() < 0 {
		c.err(ex.Pos, "VRA: index may be negative (range %s)", iv)
		return
	}
	effT := tt
	if effT.Kind == Pointer && effT.Elem != nil && effT.Elem.Kind == Array {
		effT = effT.Elem
	}
	var upper *big.Int
	switch effT.Kind {
	case Array:
		upper = new(big.Int).SetUint64(effT.Len)
	case Bitset:
		upper = new(big.Int).SetUint64(effT.Len)
	case View:
		if key := lenKey(ex.Target); key != "" {
			if vs, ok := c.vraState.Vars[key]; ok {
				upper = vs.Iv.Lo
			}
			// Check DBM: idx - target.len <= -1 (including additive offsets like `off + c`)
			if c.dbmProvesKeyLe(dbmKey(ex.Index), key, Neg1) {
				return
			}
			if baseExpr, off := c.exprBaseAndOffset(ex.Index); off != nil {
				need := new(big.Int).Neg(new(big.Int).Add(off, One))
				if c.dbmProvesKeyLe(dbmKey(baseExpr), key, need) {
					return
				}
			}
		}
	}
	if upper != nil {
		if iv.Hi == nil || iv.Hi.Cmp(upper) >= 0 {
			c.err(ex.Pos, "VRA: index out of bounds (range %s, len %s)", iv, upper)
		}
	} else if effT.Kind == View {
		c.err(ex.Pos, "VRA: cannot prove view index within bounds (range %s)", iv)
	}
}

// vraCheckSlice checks 0 <= lo <= hi <= len).
func (c *Checker) vraCheckSlice(ex *syntax.SliceExpr, tt *Type) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || tt == nil {
		return
	}
	if tt.Kind == Vec {
		return // checked at runtime
	}
	loIv := ConstInterval(Zero)
	if ex.Low != nil {
		loIv = c.vraEval(ex.Low).Iv
	}
	effT := tt
	if effT.Kind == Pointer && effT.Elem != nil && effT.Elem.Kind == Array {
		effT = effT.Elem
	}
	var lenMin *big.Int
	lenIv := TopInterval()
	if effT.Kind == Array {
		lenMin = new(big.Int).SetUint64(effT.Len)
		lenIv = ConstInterval(lenMin)
	} else if key := lenKey(ex.Target); key != "" {
		if vs, ok := c.vraState.Vars[key]; ok {
			lenMin = vs.Iv.Lo
			lenIv = vs.Iv
		}
	}
	hiIv := TopInterval()
	if ex.High != nil {
		hiIv = c.vraEval(ex.High).Iv
	} else {
		hiIv = lenIv
	}
	if loIv.Lo == nil || loIv.Lo.Sign() < 0 {
		c.err(ex.Pos, "VRA: slice lower bound may be negative (range %s)", loIv)
	}
	hiLeLenProved := ex.High == nil || (lenMin != nil && hiIv.Hi != nil && hiIv.Hi.Cmp(lenMin) <= 0)
	if !hiLeLenProved && ex.High != nil {
		tLenKey := lenKey(ex.Target)
		hiLeLenProved = c.dbmProvesKeyLe(dbmKey(ex.High), tLenKey, Zero)
		if !hiLeLenProved && tLenKey != "" {
			if hiBase, hiOff := c.exprBaseAndOffset(ex.High); hiBase != nil && hiOff != nil {
				hiLeLenProved = c.dbmProvesKeyLe(dbmKey(hiBase), tLenKey, new(big.Int).Neg(hiOff))
			}
		}
	}
	if !hiLeLenProved {
		if lenMin != nil {
			c.err(ex.Pos, "VRA: slice upper bound may exceed length %s (range %s)", lenMin, hiIv)
		} else {
			c.err(ex.Pos, "VRA: cannot prove slice upper bound within length (range %s)", hiIv)
		}
	}
	loLeHiProved := (ex.Low == nil && ex.High == nil) || (loIv.Hi != nil && hiIv.Lo != nil && loIv.Hi.Cmp(hiIv.Lo) <= 0)
	if !loLeHiProved && ex.Low != nil && ex.High != nil {
		loLeHiProved = c.dbmProvesLe(ex.Low, ex.High, Zero)
		if !loLeHiProved {
			loBase, loOff := c.exprBaseAndOffset(ex.Low)
			hiBase, hiOff := c.exprBaseAndOffset(ex.High)
			if loBase != nil && hiBase != nil && exprsStructurallyEqual(loBase, hiBase) && loOff.Cmp(hiOff) <= 0 {
				loLeHiProved = true
			} else if loBase != nil && hiBase != nil {
				loLeHiProved = c.dbmProvesLe(loBase, hiBase, new(big.Int).Sub(hiOff, loOff))
			}
		}
		if !loLeHiProved {
			if hiBe, ok := ex.High.(*syntax.BinaryExpr); ok && hiBe.Op == syntax.PLUS && exprsStructurallyEqual(ex.Low, hiBe.Left) {
				if rIv := c.vraEval(hiBe.Right).Iv; rIv.Lo != nil && rIv.Lo.Sign() >= 0 {
					loLeHiProved = true
				}
			}
		}
	} else if !loLeHiProved && ex.Low != nil && ex.High == nil {
		loLeHiProved = c.dbmProvesKeyLe(dbmKey(ex.Low), lenKey(ex.Target), Zero)
	}
	if !loLeHiProved {
		c.err(ex.Pos, "VRA: slice lower bound %s may exceed upper bound %s", loIv, hiIv)
	}
}

// vraCheckCast verifies explicit integer conversion fits in target type.
func (c *Checker) vraCheckCast(pos syntax.Pos, src syntax.Expr, dst *Type) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot {
		return
	}
	if dst == nil {
		return
	}
	if dst.Kind == Bitset {
		srcT := c.prog.ExprTypes[src]
		if srcT == nil || (!srcT.IsInteger() && srcT.Kind != Char) {
			return
		}
		if !srcT.IsUnsignedInt() {
			c.err(pos, "VRA: cast from %s to %s requires an unsigned integer source", srcT, dst)
			return
		}
		if dst.Len > uint64(srcT.BitWidth()) {
			c.err(pos, "VRA: cast from %s to %s exceeds source bit width", srcT, dst)
			return
		}
		if dst.Len < uint64(srcT.BitWidth()) {
			if srcT.IsSecret {
				c.err(pos, "VRA: narrowing cast from secret %s to %s is prohibited", srcT, dst)
				return
			}
			iv := c.vraEval(src).Iv
			maxVal := new(big.Int).Lsh(One, uint(dst.Len))
			maxVal.Sub(maxVal, One)
			if iv.Lo == nil || iv.Lo.Sign() < 0 || iv.Hi == nil || iv.Hi.Cmp(maxVal) > 0 {
				c.err(pos, "VRA: cast from %s (range %s) to %s cannot be proved lossless (requires 0 <= v <= %s)", srcT, iv, dst, maxVal)
			}
		}
		return
	}
	if !dst.IsInteger() && dst.Kind != Char {
		return
	}
	srcT := c.prog.ExprTypes[src]
	if srcT == nil || (!srcT.IsInteger() && srcT.Kind != UntypedInt && srcT.Kind != Char && srcT.Kind != Bitset) {
		return
	}
	iv := c.vraEval(src).Iv
	if !iv.FitsType(dst) {
		c.err(pos, "VRA: cast from %s (range %s) to %s cannot be proved lossless", srcT, iv, dst)
	}
}

// vraRefineCond refines `st` assuming `cond` holds (or `!cond` when neg is true).
func (c *Checker) vraRefineCond(st *State, cond syntax.Expr, neg bool) {
	if st == nil || st.Bot || cond == nil {
		return
	}
	switch ex := cond.(type) {
	case *syntax.BinaryExpr:
		c.vraRefineBinary(st, ex, neg)
	case *syntax.IdentExpr:
		c.vraRefineBoolIdent(st, ex, neg)
	case *syntax.UnaryExpr:
		if ex.Op == syntax.BANG {
			c.vraRefineCond(st, ex.Operand, !neg)
		}
	case *syntax.ChainedCmpExpr:
		c.vraRefineChainedCmp(st, ex, neg)
	}
}

func (c *Checker) vraRefineBinary(st *State, ex *syntax.BinaryExpr, neg bool) {
	if ex.Op == syntax.LAND && !neg {
		c.vraRefineCond(st, ex.Left, false)
		c.vraRefineCond(st, ex.Right, false)
		return
	}
	if ex.Op == syntax.LOR && neg {
		c.vraRefineCond(st, ex.Left, true)
		c.vraRefineCond(st, ex.Right, true)
		return
	}
	// Guarded-NIL disjunction: `x == NIL || P(x)`
	if ex.Op == syntax.LOR && !neg {
		if name, eqOp, ok := matchNilCmp(ex.Left, false); ok && eqOp == syntax.EQ && !containsLOR(ex.Right) {
			if vs, ok := st.Vars[name]; ok {
				if vs.NotNil {
					c.vraRefineCond(st, ex.Right, false)
					return
				}
				if prev, ok := vs.GuardPred.(syntax.Expr); ok && prev != nil {
					vs.GuardPred = &syntax.BinaryExpr{Op: syntax.LAND, Left: prev, Right: ex.Right}
				} else {
					vs.GuardPred = ex.Right
				}
				st.Vars[name] = vs
			}
			return
		}
		// General disjunction: join refined left and right branch states.
		lSt, rSt := st.Clone(), st.Clone()
		c.vraRefineCond(lSt, ex.Left, false)
		c.vraRefineCond(rSt, ex.Right, false)
		*st = *lSt.Join(rSt)
		return
	}
	// De Morgan for negated conjunction: `!(A && B)` == `!A || !B`.
	if ex.Op == syntax.LAND && neg {
		lSt, rSt := st.Clone(), st.Clone()
		c.vraRefineCond(lSt, ex.Left, true)
		c.vraRefineCond(rSt, ex.Right, true)
		*st = *lSt.Join(rSt)
		return
	}
	op := ex.Op
	if neg {
		var ok bool
		if op, ok = negateCmpOpMap[op]; !ok {
			return
		}
	}
	// NIL narrowing: `x != NIL` / `x == NIL` and flipped `NIL != x` / `NIL == x`
	//
	if name, _, ok := matchNilCmp(ex, true); ok && (op == syntax.NE || op == syntax.EQ) {
		c.vraRefineNilCmp(st, name, op)
		return
	}
	// Congruence refinement: `x % m == r` or `r == x % m`
	if op == syntax.EQ || op == syntax.NE {
		if modEx, remExpr, ok := matchModCmp(ex); ok {
			c.vraRefineModCmp(st, modEx, remExpr, op)
			return
		}
	}
	// Relational refinement: `id op expr` (or `expr op id` by flipping op)
	// Also supports `.len` properties (`val.len <= 256`) and explicit casts (`size_t(c) < W`).
	leftExpr, rightExpr := ex.Left, ex.Right
	isFloatCmp := c.exprIsOrWrapsFloat(leftExpr) || c.exprIsOrWrapsFloat(rightExpr)
	// Record additive-offset DBM edges (e.g. `off + 3 < b.len` -> off - b.len <= -4,
	// `x + c op y + d`, `x - c >= bound`, and `x + c == y + d`) before targetKey selection flips relOp.
	if !isFloatCmp && (op == syntax.LT || op == syntax.LE || op == syntax.GT || op == syntax.GE || op == syntax.EQ) {
		c.vraRefineRelDiff(st, leftExpr, rightExpr, op)
	}
	var targetKey string
	var targetExpr syntax.Expr
	var other syntax.Expr
	relOp := op
	if lk := dbmKey(leftExpr); lk != "" {
		targetKey, targetExpr, other = lk, leftExpr, rightExpr
	} else if rk := dbmKey(rightExpr); rk != "" {
		targetKey, targetExpr, other = rk, rightExpr, leftExpr
		relOp = flipCmpOp(relOp)
	}
	if targetKey != "" {
		c.vraRefineRelTarget(st, targetKey, targetExpr, other, relOp, neg, isFloatCmp)
	}
}

func (c *Checker) vraRefineNilCmp(st *State, name string, op syntax.Kind) {
	vs, exists := st.Vars[name]
	if !exists {
		// Track non-scalar nullable locals (e.g., Struct?, [N]T?) for flow-sensitive narrowing
		vs = VarState{Iv: TopInterval(), Cong: TopCong(), MaybeNil: true}
	}
	if op == syntax.NE {
		if vs.Iv.Empty && vs.MaybeNil && !vs.NotNil {
			st.Bot = true
			return
		}
		vs.MaybeNil = false
		vs.NotNil = true
		gp := vs.GuardPred
		st.Vars[name] = vs
		if pred, ok := gp.(syntax.Expr); ok && pred != nil {
			c.vraRefineCond(st, pred, false)
		}
	} else if op == syntax.EQ {
		if vs.NotNil {
			st.Bot = true
			return
		}
		vs.MaybeNil = true
		vs.NotNil = false
		vs.GuardPred = nil
		st.Vars[name] = vs
	}
}

func (c *Checker) vraRefineModCmp(st *State, modEx *syntax.BinaryExpr, remExpr syntax.Expr, op syntax.Kind) {
	key := dbmKey(modEx.Left)
	if key == "" {
		return
	}
	mv, mok := c.vraEval(modEx.Right).Iv.IsConst()
	rv, rok := c.vraEval(remExpr).Iv.IsConst()
	if !mok || !rok || mv.Sign() <= 0 {
		return
	}
	vs, ok := st.Vars[key]
	if !ok {
		return
	}
	if op == syntax.EQ {
		negMv := new(big.Int).Neg(mv)
		if rv.Cmp(mv) >= 0 || rv.Cmp(negMv) <= 0 {
			st.Bot = true
			return
		}
		if rv.Sign() < 0 && vs.Iv.Lo != nil && vs.Iv.Lo.Sign() >= 0 {
			st.Bot = true
			return
		}
		if rv.Sign() > 0 && vs.Iv.Hi != nil && vs.Iv.Hi.Sign() <= 0 {
			st.Bot = true
			return
		}
		newCong := MakeCong(mv, rv)
		if vs.Cong.Valid {
			vs.Cong = vs.Cong.Meet(newCong)
			if !vs.Cong.Valid {
				st.Bot = true
				return
			}
		} else {
			vs.Cong = newCong
		}
		if rv.Sign() > 0 {
			vs.Iv = vs.Iv.Meet(Interval{Lo: rv})
		} else if rv.Sign() < 0 {
			vs.Iv = vs.Iv.Meet(Interval{Hi: rv})
		}
		if vs.Iv.Empty {
			st.Bot = true
			return
		}
		st.Vars[key] = vs
	} else if op == syntax.NE && rv.Sign() == 0 {
		if vs.Iv.Lo != nil && vs.Iv.Lo.Sign() >= 0 {
			vs.Iv = vs.Iv.Meet(Interval{Lo: big.NewInt(1)})
		}
		if vs.Iv.Empty {
			st.Bot = true
			return
		}
		st.Vars[key] = vs
	}
}

func (c *Checker) vraRefineRelDiff(st *State, leftExpr, rightExpr syntax.Expr, op syntax.Kind) {
	addRelDiff := func(offSide, boundSide syntax.Expr, strict bool) {
		if st.Bot {
			return
		}
		baseExpr, boundBase, baseKey, boundKey, cVal, off, boundOff, ok := c.normalizeLinearCmp(offSide, boundSide)
		if !ok || (off.Sign() == 0 && boundOff.Sign() == 0) {
			return
		}
		baseType := c.prog.ExprTypes[baseExpr]
		boundType := c.prog.ExprTypes[boundBase]
		if (baseType != nil && baseType.Kind == Array) || (boundType != nil && boundType.Kind == Array) {
			return
		}
		if baseKey == "" && boundKey == "" {
			return
		}
		if strict {
			cVal = new(big.Int).Sub(cVal, One)
		}
		if baseKey != "" && boundKey != "" {
			st.AddDiff(baseKey, boundKey, cVal)
		}
		// Tighten base's upper bound when boundBase has a finite Hi.
		if baseKey != "" {
			if bv := c.vraEval(boundBase).Iv; bv.Hi != nil {
				if vs, ok := st.Vars[baseKey]; ok {
					hi := new(big.Int).Add(bv.Hi, cVal)
					vs.Iv = vs.Iv.Meet(Interval{Hi: hi})
					if vs.Iv.Empty && !vs.MaybeNil {
						st.Bot = true
						return
					}
					st.Vars[baseKey] = vs
				}
			}
		}
		// Tighten boundBase's lower bound when base has a finite Lo.
		if boundKey != "" {
			if av := c.vraEval(baseExpr).Iv; av.Lo != nil {
				if vs, ok := st.Vars[boundKey]; ok {
					lo := new(big.Int).Sub(av.Lo, cVal)
					vs.Iv = vs.Iv.Meet(Interval{Lo: lo})
					if vs.Iv.Empty && !vs.MaybeNil {
						st.Bot = true
						return
					}
					st.Vars[boundKey] = vs
				}
			}
		}
	}
	switch op {
	case syntax.LT:
		addRelDiff(leftExpr, rightExpr, true)
	case syntax.LE:
		addRelDiff(leftExpr, rightExpr, false)
	case syntax.GT:
		addRelDiff(rightExpr, leftExpr, true)
	case syntax.GE:
		addRelDiff(rightExpr, leftExpr, false)
	case syntax.EQ:
		addRelDiff(leftExpr, rightExpr, false)
		addRelDiff(rightExpr, leftExpr, false)
	}
}

func (c *Checker) vraRefineRelTarget(st *State, targetKey string, targetExpr, other syntax.Expr, relOp syntax.Kind, neg, isFloatCmp bool) {
	rv := c.vraEval(other).Iv
	vs, ok := st.Vars[targetKey]
	if !ok && strings.HasSuffix(targetKey, ".len") {
		vs = NewVarState(TSizeT)
		ok = true
	} else if !ok && strings.ContainsRune(targetKey, '.') && targetExpr != nil {
		if ft := c.prog.ExprTypes[targetExpr]; ft != nil && (ft.IsInteger() || ft.Kind == Char || ft.Kind == Bool || ft.Kind == Enum) {
			vs = NewVarState(ft)
			if me, isME := targetExpr.(*syntax.MemberExpr); isME {
				if refined, refinedOk := c.refineMemberFieldInvariants(me, vs); refinedOk {
					vs = refined
				}
			}
			ok = true
		}
	}
	if !ok {
		return
	}
	var targetType *Type
	if targetExpr != nil {
		targetType = c.prog.ExprTypes[targetExpr]
	}
	var otherType *Type
	if other != nil {
		otherType = c.prog.ExprTypes[other]
	}
	targetIsArray := targetType != nil && targetType.Kind == Array
	otherIsArray := otherType != nil && otherType.Kind == Array
	if targetIsArray {
		if !neg && targetType.Elem != nil && targetType.Elem.Kind != Array && !otherIsArray {
			if vs.ElemIv.Lo == nil && vs.ElemIv.Hi == nil && !vs.ElemIv.Empty {
				vs.ElemIv = TypeInterval(targetType.Elem)
			}
			vs.ElemIv = refineIntervalByOp(vs.ElemIv, relOp, rv)
			st.Vars[targetKey] = vs
			if vs.ElemIv.Empty && targetType.Len > 0 {
				st.Bot = true
			}
		}
		return
	}
	if otherIsArray {
		if neg {
			return
		}
		// Element-wise array comparison against a scalar: do not add scalar DBM edges.
		// Refine target scalar interval only from a 1D array's known ElemIv.
		if otherType.Elem != nil && otherType.Elem.Kind != Array {
			if ok := dbmKey(other); ok != "" {
				if ovs, found := st.Vars[ok]; found && !ovs.ElemIv.Empty && (ovs.ElemIv.Lo != nil || ovs.ElemIv.Hi != nil) {
					rv = ovs.ElemIv
				} else {
					return
				}
			} else {
				return
			}
		} else {
			return
		}
	}
	noDBM := otherIsArray || isFloatCmp
	var otherKey string
	if !noDBM {
		otherKey = dbmKey(other)
	}
	vs.Iv = refineIntervalByOp(vs.Iv, relOp, rv)
	var diffA, diffB string
	var diffC *big.Int
	addRevZero := false
	switch relOp {
	case syntax.LT:
		if otherKey != "" {
			diffA, diffB, diffC = targetKey, otherKey, Neg1
		}
	case syntax.LE:
		if otherKey != "" {
			diffA, diffB, diffC = targetKey, otherKey, Zero
		}
	case syntax.GT:
		if otherKey != "" {
			diffA, diffB, diffC = otherKey, targetKey, Neg1
		}
	case syntax.GE:
		if otherKey != "" {
			diffA, diffB, diffC = otherKey, targetKey, Zero
		}
	case syntax.EQ:
		if c, ok := rv.IsConst(); ok {
			vs.Cong = vs.Cong.Meet(ConstCong(c))
		}
		if otherKey != "" {
			diffA, diffB, diffC, addRevZero = targetKey, otherKey, Zero, true
		}
	case syntax.NE:
		if otherKey != "" {
			if d, ok := st.GetDiff(targetKey, otherKey); ok && d.Sign() <= 0 {
				diffA, diffB, diffC = targetKey, otherKey, Neg1
			} else if d, ok := st.GetDiff(otherKey, targetKey); ok && d.Sign() <= 0 {
				diffA, diffB, diffC = otherKey, targetKey, Neg1
			}
		}
	}
	st.Vars[targetKey] = vs
	if vs.Iv.Empty && !vs.MaybeNil {
		st.Bot = true
	}
	if diffC != nil {
		st.AddDiff(diffA, diffB, diffC)
		if addRevZero {
			st.AddDiff(diffB, diffA, Zero)
		}
	}
}

func (c *Checker) vraRefineBoolIdent(st *State, ex *syntax.IdentExpr, neg bool) {
	if et := c.prog.ExprTypes[ex]; et != nil && et.Kind == Bool {
		if vs, ok := st.Vars[ex.Name]; ok {
			val := One
			if neg {
				val = Zero
			}
			vs.Iv = vs.Iv.Meet(ConstInterval(val))
			vs.Cong = vs.Cong.Meet(ConstCong(val))
			st.Vars[ex.Name] = vs
			if vs.Iv.Empty || !vs.Cong.Valid {
				st.Bot = true
			}
		}
	}
}

func (c *Checker) vraRefineChainedCmp(st *State, ex *syntax.ChainedCmpExpr, neg bool) {
	if !neg {
		for i := 0; i < len(ex.Ops); i++ {
			b := &syntax.BinaryExpr{Op: ex.Ops[i], Left: ex.Operands[i], Right: ex.Operands[i+1]}
			c.vraRefineCond(st, b, false)
		}
	} else if len(ex.Ops) > 0 {
		joined := NewState()
		joined.Bot = true
		for i := 0; i < len(ex.Ops); i++ {
			branch := st.Clone()
			b := &syntax.BinaryExpr{Op: ex.Ops[i], Left: ex.Operands[i], Right: ex.Operands[i+1]}
			c.vraRefineCond(branch, b, true)
			joined = joined.Join(branch)
		}
		*st = *joined
	}
}

// checkContractPurity enforces and 11.2 on require:/ensure:/invariants:
// no declassify, no secret values, no user calls, no float/double, no this.<field>.
func (c *Checker) checkContractPurity(pred syntax.Expr, isInvariant bool) {
	c.checkContractPurityAt(pred, isInvariant, true)
}

func (c *Checker) checkContractPurityAt(pred syntax.Expr, isInvariant, isTopLevel bool) {
	if pred == nil {
		return
	}
	checkType := func(n syntax.Expr) bool {
		t := c.prog.ExprTypes[n]
		if t == nil {
			return true
		}
		if t.ContainsSecret() {
			c.err(n.GetPos(), "secret value cannot appear in contract or invariant predicate")
			return false
		}
		if t.IsFloat() {
			c.err(n.GetPos(), "floating-point expression cannot appear in contract or invariant predicate")
			return false
		}
		return true
	}
	if !checkType(pred) {
		return
	}
	if be, ok := pred.(*syntax.BinaryExpr); ok {
		if be.Op == syntax.LAND && isTopLevel {
			c.checkContractPurityAt(be.Left, isInvariant, true)
			c.checkContractPurityAt(be.Right, isInvariant, true)
			return
		}
		if be.Op == syntax.LOR {
			if !isTopLevel {
				c.err(be.Pos, "nested '||' disjunction is prohibited inside contracts and invariants; guarded 'x == NIL || P(x)' is only permitted at top level")
				return
			}
			if _, eqOp, ok := matchNilCmp(be.Left, false); !ok || eqOp != syntax.EQ || containsLOR(be.Right) {
				c.err(be.Pos, "general '||' disjunction is prohibited inside contracts and invariants; only guarded 'x == NIL || P(x)' is permitted")
				return
			}
		}
	}
	syntax.WalkExpr(pred, func(n syntax.Expr) bool {
		if n != pred && !checkType(n) {
			return false
		}
		switch ex := n.(type) {
		case *syntax.IdentExpr:
			if !isInvariant {
				if tt := c.prog.ExprTypes[ex]; tt != nil && tt.Kind == Pointer {
					c.err(ex.Pos, "bare pointer %s is prohibited inside require/ensure contracts", tt)
					return false
				}
			}
		case *syntax.DeclassifyExpr:
			c.err(ex.Pos, "declassify(...) is strictly prohibited inside contracts and invariants")
			return false
		case *syntax.TryExpr:
			c.err(ex.Pos, "'try' is strictly prohibited inside contracts and invariants")
			return false
		case *syntax.CallExpr:
			c.err(ex.Pos, "function or method calls are prohibited inside contracts and invariants")
			return false
		case *syntax.MemberExpr:
			if _, isThis := ex.Target.(*syntax.ThisExpr); isThis && !isInvariant {
				c.err(ex.Pos, "this.%s is prohibited inside require/ensure contracts", ex.Name)
			}
			tt := c.prog.ExprTypes[ex.Target]
			if !isInvariant && tt != nil && tt.Kind == Pointer && (ex.Name != "len" || tt.Elem == nil || tt.Elem.Kind != Array) {
				c.err(ex.Pos, "dereferencing pointer %s.%s is prohibited inside require/ensure contracts", tt, ex.Name)
				return false
			}
			if ex.Name == "len" && tt != nil && (tt.Kind == View || tt.Kind == Array || (tt.Kind == Pointer && tt.Elem != nil && tt.Elem.Kind == Array)) {
				if _, isIdent := ex.Target.(*syntax.IdentExpr); isIdent {
					return false
				}
			}
		case *syntax.UnaryExpr:
			if ex.Op == syntax.STAR {
				c.err(ex.Pos, "pointer dereference is prohibited inside contracts and invariants")
				return false
			}
		case *syntax.BinaryExpr:
			if ex.Op == syntax.LOR && !(isTopLevel && n == pred) {
				c.err(ex.Pos, "nested '||' disjunction is prohibited inside contracts and invariants; guarded 'x == NIL || P(x)' is only permitted at top level")
				return false
			}
		case *syntax.IndexExpr:
			if tt := c.prog.ExprTypes[ex.Target]; tt != nil {
				if tt.Kind == Pointer || tt.Kind == View {
					c.err(ex.Pos, "dereferencing or indexing %s is prohibited inside contracts and invariants", tt)
					return false
				}
				if isInvariant && tt.Kind == Array {
					c.err(ex.Pos, "explicit array indexing %s[...] is prohibited inside private field invariants", tt)
					return false
				}
			}
		}
		return true
	})
}

// vraCheckFieldInvariantWrite verifies a write to `this.field = val` (or `this.arr[i] = val`)
// satisfies the field's declared private invariant.
func (c *Checker) vraCheckFieldInvariantWrite(pos syntax.Pos, si *StructType, fieldName string, rhs syntax.Expr) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || si == nil {
		return
	}
	for _, f := range si.Fields {
		if f.Name == fieldName && len(f.Invariants) > 0 {
			rhsVS := c.vraEval(rhs)
			tmp := c.vraState.Clone()
			var ownerEnv map[string]GenArg
			for _, inst := range c.structCache {
				if inst != nil && inst.Type != nil && inst.Type.StructInfo == si {
					ownerEnv = inst.TypeEnv
					break
				}
			}
			for k := range ownerEnv {
				delete(tmp.Vars, k)
			}
			seedVRATypeEnv(tmp, ownerEnv)
			if f.Type != nil && f.Type.Kind == Array && f.Type.Elem != nil {
				rt := c.prog.ExprTypes[rhs]
				if rt != nil && rt.Kind != Array {
					existing, has := tmp.Vars[f.Name]
					if !has {
						existing = NewVarState(f.Type)
					}
					existing.ElemIv = rhsVS.Iv
					existing.ElemCong = rhsVS.Cong
					tmp.SetVar(f.Name, existing)
				} else {
					if cl, ok := rhs.(*syntax.CompositeLitExpr); ok {
						if envIv, ok := c.litArrayEnvelope(cl); ok {
							rhsVS.ElemIv = envIv
						}
					}
					tmp.SetVar(f.Name, rhsVS)
				}
			} else {
				tmp.SetVar(f.Name, rhsVS)
			}
			c.withVRAState(tmp, ownerEnv, func() {
				for _, rawInv := range f.Invariants {
					if invExpr, ok := rawInv.(syntax.Expr); ok {
						c.vraCheckContract(pos, invExpr, "private field invariant on "+f.Name)
					}
				}
			})
			return
		}
	}
}

func (c *Checker) elemIvForArrayCompare(expr syntax.Expr, thisT, otherT *Type) (Interval, bool) {
	if (thisT == nil || (thisT.Kind == Array && thisT.Elem != nil && thisT.Elem.Kind != Array)) && (otherT == nil || otherT.Kind != Array) {
		if k := dbmKey(expr); k != "" {
			if vs, ok := c.vraState.Vars[k]; ok && !vs.ElemIv.Empty && (vs.ElemIv.Lo != nil || vs.ElemIv.Hi != nil) {
				return vs.ElemIv, true
			}
		}
	}
	return Interval{}, false
}

// vraCheckContract verifies a single predicate holds under current c.vraState.
func (c *Checker) vraCheckContract(pos syntax.Pos, pred syntax.Expr, desc string) {
	c.vraCheckContractMode(pos, pred, desc, true)
}

func (c *Checker) vraCheckContractMode(pos syntax.Pos, pred syntax.Expr, desc string, emit bool) bool {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || pred == nil {
		return true
	}
	// Evaluate relational predicates directly via interval/DBM/congruence
	switch ex := pred.(type) {
	case *syntax.BinaryExpr:
		if ex.Op == syntax.LAND {
			okL := c.vraCheckContractMode(pos, ex.Left, desc, emit)
			okR := c.vraCheckContractMode(pos, ex.Right, desc, emit)
			return okL && okR
		}
		if ex.Op == syntax.LOR {
			// Guarded-NIL disjunction: `x == NIL || P(x)`
			if _, eqOp, ok := matchNilCmp(ex.Left, false); ok && eqOp == syntax.EQ && !containsLOR(ex.Right) {
				tmp := c.vraState.Clone()
				c.vraRefineCond(tmp, ex.Left, true)
				var res bool
				c.withVRAState(tmp, c.curTypeEnv, func() {
					res = c.vraCheckContractMode(pos, ex.Right, desc, emit)
				})
				return res
			}
			// Defense-in-depth: reject non-guarded '||' in contracts.
			if emit {
				c.err(pos, "VRA: %s non-guarded '||' disjunction is prohibited; only 'x == NIL || P(x)' is permitted", desc)
			}
			return false
		}
		if ex.Op == syntax.EQ || ex.Op == syntax.NE {
			if modEx, remExpr, ok := matchModCmp(ex); ok {
				mv, mok := c.vraEval(modEx.Right).Iv.IsConst()
				rv, rok := c.vraEval(remExpr).Iv.IsConst()
				if mok && rok && mv.Sign() != 0 {
					vs := c.vraEval(modEx.Left)
					absM := new(big.Int).Abs(mv)
					if ex.Op == syntax.EQ {
						signOk := rv.Sign() == 0 ||
							(rv.Sign() > 0 && rv.Cmp(absM) < 0 && vs.Iv.Lo != nil && vs.Iv.Lo.Sign() >= 0) ||
							(rv.Sign() < 0 && new(big.Int).Abs(rv).Cmp(absM) < 0 && vs.Iv.Hi != nil && vs.Iv.Hi.Sign() <= 0)
						if signOk && vs.Cong.Satisfies(mv, rv) {
							return true
						}
						if emit {
							c.err(pos, "VRA: %s congruence predicate %s %% %s == %s not proved", desc, modEx.Left, mv, rv)
						}
						return false
					} else if rv.Sign() == 0 {
						g := new(big.Int).GCD(nil, nil, vs.Cong.Mod, absM)
						if !vs.Cong.Valid || (g.Sign() > 0 && new(big.Int).Mod(vs.Cong.Rem, g).Sign() != 0) {
							return true
						}
					}
				}
			}
		}
		if name, op, ok := matchNilCmp(ex, true); ok {
			vs, exists := c.vraState.Vars[name]
			proved := false
			if exists {
				if op == syntax.NE {
					proved = vs.NotNil || !vs.MaybeNil
				} else if op == syntax.EQ {
					proved = vs.Iv.Empty && vs.MaybeNil && !vs.NotNil
				}
			}
			if !proved && emit {
				c.err(pos, "VRA: %s NIL predicate not proved (%s %s NIL)", desc, name, op)
			}
			return proved
		}
		lv := c.vraEval(ex.Left).Iv
		rv := c.vraEval(ex.Right).Iv
		lt := c.prog.ExprTypes[ex.Left]
		rt := c.prog.ExprTypes[ex.Right]
		if eiv, ok := c.elemIvForArrayCompare(ex.Left, lt, rt); ok {
			lv = eiv
		} else if eiv, ok := c.elemIvForArrayCompare(ex.Right, rt, lt); ok {
			rv = eiv
		}
		if c.vraState.Bot {
			return true
		}
		if lv.Empty || rv.Empty {
			if emit {
				c.err(pos, "VRA: %s not proved (%s %s %s)", desc, lv, ex.Op, rv)
			}
			return false
		}
		isFloatCmp := c.exprIsOrWrapsFloat(ex.Left) || c.exprIsOrWrapsFloat(ex.Right)
		hasDBM := !isFloatCmp && (lt == nil || lt.Kind != Array) && (rt == nil || rt.Kind != Array)
		proved := ivProvesRelOp(lv, rv, ex.Op) || (hasDBM && c.dbmProvesExprRelOp(ex.Left, ex.Right, ex.Op))
		if !proved && emit {
			c.err(pos, "VRA: %s not proved (%s %s %s)", desc, lv, ex.Op, rv)
		}
		return proved
	case *syntax.ChainedCmpExpr:
		allOk := true
		for i := 0; i < len(ex.Ops); i++ {
			b := &syntax.BinaryExpr{Op: ex.Ops[i], Left: ex.Operands[i], Right: ex.Operands[i+1]}
			if !c.vraCheckContractMode(pos, b, desc, emit) {
				allOk = false
			}
		}
		return allOk
	case *syntax.BoolLitExpr:
		if ex.Value {
			return true
		}
		if emit {
			c.err(pos, "VRA: %s boolean literal false", desc)
		}
		return false
	case *syntax.IdentExpr, *syntax.UnaryExpr:
		vs := c.vraEval(pred)
		if cv, ok := vs.Iv.IsConst(); ok && cv.Sign() != 0 {
			return true
		}
		if emit {
			c.err(pos, "VRA: %s not proved (boolean predicate range %s)", desc, vs.Iv)
		}
		return false
	}
	if emit {
		c.err(pos, "VRA: %s predicate not proved", desc)
	}
	return false
}

// exprBaseAndOffset decomposes an expression of the form `base + c` or `base - c`
// (where c is a constant integer literal) into (base, c).
func (c *Checker) exprBaseAndOffset(e syntax.Expr) (syntax.Expr, *big.Int) {
	if e == nil {
		return nil, nil
	}
	if be, ok := e.(*syntax.BinaryExpr); ok && (be.Op == syntax.PLUS || be.Op == syntax.MINUS) {
		if rv, ok := c.vraEval(be.Right).Iv.IsConst(); ok {
			off := new(big.Int).Set(rv)
			if be.Op == syntax.MINUS {
				off.Neg(off)
			}
			return be.Left, off
		}
		if be.Op == syntax.PLUS {
			if lv, ok := c.vraEval(be.Left).Iv.IsConst(); ok {
				return be.Right, new(big.Int).Set(lv)
			}
		}
	}
	return e, big.NewInt(0)
}

func exprsStructurallyEqual(a, b syntax.Expr) bool {
	if a == nil || b == nil {
		return a == b
	}
	switch ae := a.(type) {
	case *syntax.IdentExpr:
		be, ok := b.(*syntax.IdentExpr)
		return ok && ae.Name == be.Name
	case *syntax.IntLitExpr:
		be, ok := b.(*syntax.IntLitExpr)
		return ok && ae.Lexeme == be.Lexeme
	case *syntax.BoolLitExpr:
		be, ok := b.(*syntax.BoolLitExpr)
		return ok && ae.Value == be.Value
	case *syntax.CharLitExpr:
		be, ok := b.(*syntax.CharLitExpr)
		return ok && ae.Lexeme == be.Lexeme
	case *syntax.StringLitExpr:
		be, ok := b.(*syntax.StringLitExpr)
		return ok && ae.Lexeme == be.Lexeme
	case *syntax.NilExpr:
		_, ok := b.(*syntax.NilExpr)
		return ok
	case *syntax.ThisExpr:
		_, ok := b.(*syntax.ThisExpr)
		return ok
	case *syntax.TypeBoundExpr:
		be, ok := b.(*syntax.TypeBoundExpr)
		return ok && ae.Kind == be.Kind && ae.Bound == be.Bound
	case *syntax.UnaryExpr:
		be, ok := b.(*syntax.UnaryExpr)
		return ok && ae.Op == be.Op && exprsStructurallyEqual(ae.Operand, be.Operand)
	case *syntax.DeclassifyExpr:
		be, ok := b.(*syntax.DeclassifyExpr)
		return ok && exprsStructurallyEqual(ae.Expr, be.Expr)
	case *syntax.TryExpr:
		be, ok := b.(*syntax.TryExpr)
		return ok && exprsStructurallyEqual(ae.Expr, be.Expr)
	case *syntax.MemberExpr:
		be, ok := b.(*syntax.MemberExpr)
		return ok && ae.Name == be.Name && exprsStructurallyEqual(ae.Target, be.Target)
	case *syntax.BinaryExpr:
		be, ok := b.(*syntax.BinaryExpr)
		return ok && ae.Op == be.Op && exprsStructurallyEqual(ae.Left, be.Left) && exprsStructurallyEqual(ae.Right, be.Right)
	case *syntax.ConversionExpr:
		be, ok := b.(*syntax.ConversionExpr)
		return ok && exprsStructurallyEqual(ae.Expr, be.Expr)
	case *syntax.IndexExpr:
		be, ok := b.(*syntax.IndexExpr)
		return ok && exprsStructurallyEqual(ae.Target, be.Target) && exprsStructurallyEqual(ae.Index, be.Index)
	case *syntax.SliceExpr:
		be, ok := b.(*syntax.SliceExpr)
		return ok && exprsStructurallyEqual(ae.Target, be.Target) && exprsStructurallyEqual(ae.Low, be.Low) && exprsStructurallyEqual(ae.High, be.High)
	case *syntax.RangeExpr:
		be, ok := b.(*syntax.RangeExpr)
		return ok && exprsStructurallyEqual(ae.Low, be.Low) && exprsStructurallyEqual(ae.High, be.High)
	case *syntax.ChainedCmpExpr:
		be, ok := b.(*syntax.ChainedCmpExpr)
		if !ok || len(ae.Ops) != len(be.Ops) || len(ae.Operands) != len(be.Operands) {
			return false
		}
		for i := range ae.Ops {
			if ae.Ops[i] != be.Ops[i] {
				return false
			}
		}
		for i := range ae.Operands {
			if !exprsStructurallyEqual(ae.Operands[i], be.Operands[i]) {
				return false
			}
		}
		return true
	}
	return false
}

// recordAdditiveDiff adds exact DBM edges for `lhs = x + c` / `lhs = x - c` (constant c).
func (c *Checker) recordAdditiveDiff(lhs string, rhs syntax.Expr) {
	if c.vraState == nil || c.vraState.Bot || lhs == "" || rhs == nil {
		return
	}
	if xKey := dbmKey(rhs); xKey != "" && xKey != lhs {
		c.vraState.AddDiff(lhs, xKey, Zero)
		c.vraState.AddDiff(xKey, lhs, Zero)
		return
	}
	be, ok := rhs.(*syntax.BinaryExpr)
	if !ok {
		return
	}
	// Sound division bound: when x >= 0 and const k >= 1, `lhs = x / k` implies `lhs <= x`.
	if be.Op == syntax.SLASH {
		if xKey := dbmKey(be.Left); xKey != "" && xKey != lhs && !c.exprIsOrWrapsFloat(be.Left) && !c.exprIsOrWrapsFloat(be) {
			xIv := c.vraEval(be.Left).Iv
			kVal, kOk := c.vraEval(be.Right).Iv.IsConst()
			if kOk && kVal.Cmp(One) >= 0 && xIv.Lo != nil && xIv.Lo.Sign() >= 0 {
				c.vraState.AddDiff(lhs, xKey, Zero)
			}
		}
		return
	}
	if be.Op != syntax.PLUS && be.Op != syntax.MINUS {
		return
	}
	base, off := c.exprBaseAndOffset(rhs)
	if base == nil || off == nil {
		return
	}
	if xKey := dbmKey(base); xKey != "" && xKey != lhs {
		c.vraState.AddDiff(lhs, xKey, off)
		c.vraState.AddDiff(xKey, lhs, new(big.Int).Neg(off))
	}
	// Sound midpoint DBM edges: when `lhs = lo + (hi - lo) / k` (or `lo + diff / k`)
	// with `lo < hi` and `k >= 2`, record `lo <= lhs` and `lhs < hi`.
	if _, ok := c.evalMidpointUpper(be); ok {
		if loId, ok1 := be.Left.(*syntax.IdentExpr); ok1 && loId.Name != lhs {
			c.vraState.AddDiff(loId.Name, lhs, Zero)
		}
		if div, ok2 := be.Right.(*syntax.BinaryExpr); ok2 && div.Op == syntax.SLASH {
			if hiKey, hiExpr, _, _, ok3 := c.unpackSubExpr(div.Left); ok3 {
				if hiKey == "" && hiExpr != nil {
					hiKey = dbmKey(hiExpr)
				}
				if hiKey != "" && hiKey != lhs {
					c.vraState.AddDiff(lhs, hiKey, Neg1)
				}
			}
		}
	}
}

// recordCallBounds adds DBM edges for `lhs = math.clamp(x, lo, hi)`, `math.min(a, b)`, and `math.max(a, b)`.
func (c *Checker) recordCallBounds(lhs string, rhs syntax.Expr) {
	if c.vraState == nil || c.vraState.Bot || lhs == "" || rhs == nil {
		return
	}
	call, ok := rhs.(*syntax.CallExpr)
	if !ok || c.exprIsOrWrapsFloat(call) {
		return
	}
	ct := c.prog.CallTargets[call]
	if ct == nil || ct.Kind != CallStdFunc || ct.StdFunc == nil || ct.StdFunc.Pkg != "math" {
		return
	}
	addLower := func(arg syntax.Expr) {
		if c.exprIsOrWrapsFloat(arg) {
			return
		}
		if base, off := c.exprBaseAndOffset(arg); base != nil && off != nil {
			if k := dbmKey(base); k != "" && k != lhs {
				// base + off <= lhs  <==>  base - lhs <= -off
				c.vraState.AddDiff(k, lhs, new(big.Int).Neg(off))
			}
		}
	}
	addUpper := func(arg syntax.Expr) {
		if c.exprIsOrWrapsFloat(arg) {
			return
		}
		if base, off := c.exprBaseAndOffset(arg); base != nil && off != nil {
			if k := dbmKey(base); k != "" && k != lhs {
				// lhs <= base + off  <==>  lhs - base <= off
				c.vraState.AddDiff(lhs, k, off)
			}
		}
	}
	switch ct.StdFunc.Name {
	case "clamp":
		if len(call.Args) == 3 {
			addLower(call.Args[1].Expr)
			addUpper(call.Args[2].Expr)
		}
	case "min":
		if len(call.Args) == 2 {
			addUpper(call.Args[0].Expr)
			addUpper(call.Args[1].Expr)
		}
	case "max":
		if len(call.Args) == 2 {
			addLower(call.Args[0].Expr)
			addLower(call.Args[1].Expr)
		}
	}
}

// constArrayEnvelope computes the tight [min, max] integer interval across all leaf elements
// of a compile-time constant array (including nested [M][N]T).
func constArrayEnvelope(cv *ConstVal) (Interval, bool) {
	if cv == nil {
		return TopInterval(), false
	}
	if !cv.IsComp {
		if cv.IntVal != nil {
			return ConstInterval(cv.IntVal), true
		}
		return TopInterval(), false
	}
	if len(cv.Elems) == 0 {
		return TopInterval(), false
	}
	acc := BotInterval()
	for _, el := range cv.Elems {
		iv, ok := constArrayEnvelope(el)
		if !ok || iv.Lo == nil || iv.Hi == nil {
			return TopInterval(), false
		}
		acc = acc.Join(iv)
	}
	if acc.Empty {
		return TopInterval(), false
	}
	return acc, true
}

// litArrayEnvelope computes the tight [min, max] integer interval across all elements
// of a composite array literal (e.g., [4]int{1, -1, 0, 0}[i]).
func (c *Checker) litArrayEnvelope(lit *syntax.CompositeLitExpr) (Interval, bool) {
	if lit == nil || len(lit.Elems) == 0 {
		return TopInterval(), false
	}
	acc := BotInterval()
	for _, el := range lit.Elems {
		var iv Interval
		var ok bool
		if sub, isLit := el.(*syntax.CompositeLitExpr); isLit {
			iv, ok = c.litArrayEnvelope(sub)
		} else {
			iv = c.vraEval(el).Iv
			ok = !iv.Empty && iv.Lo != nil && iv.Hi != nil
		}
		if !ok {
			return TopInterval(), false
		}
		acc = acc.Join(iv)
	}
	if acc.Empty {
		return TopInterval(), false
	}
	return acc, true
}

// vraMemberKey returns a dotted VRA tracking key (e.g., "this.count", "ctx.w",
// "eng.player.hp") for a pure member-access chain rooted at `this` or an identifier.
// Returns "" for `.len` (handled by lenKey) or chains containing indexing/calls/etc.
func vraMemberKey(me *syntax.MemberExpr) string {
	if me == nil || me.Name == "" || me.Name == "len" {
		return ""
	}
	var parts []string
	cur := syntax.Expr(me)
	for {
		switch ex := cur.(type) {
		case *syntax.MemberExpr:
			if ex.Name == "" || ex.Name == "len" {
				return ""
			}
			parts = append(parts, ex.Name)
			cur = ex.Target
		case *syntax.ThisExpr:
			var b strings.Builder
			b.WriteString("this")
			for i := len(parts) - 1; i >= 0; i-- {
				b.WriteByte('.')
				b.WriteString(parts[i])
			}
			return b.String()
		case *syntax.IdentExpr:
			var b strings.Builder
			b.WriteString(ex.Name)
			for i := len(parts) - 1; i >= 0; i-- {
				b.WriteByte('.')
				b.WriteString(parts[i])
			}
			return b.String()
		default:
			return ""
		}
	}
}

// havocFieldsPrefix clears all tracked VRA facts whose key starts with prefix.
// Immutable `.len` keys are preserved when called from widenExprRoot (views cannot
// resize through a borrowed parameter), while direct reassignment clears them via
// clearFieldsPrefix.
func (c *Checker) havocFieldsPrefix(prefix string) {
	c.clearFieldsPrefix(prefix, true)
}

func (c *Checker) clearFieldsPrefix(prefix string, keepLen bool) {
	if c.vraState == nil || c.vraState.Bot || prefix == "" {
		return
	}
	for k := range c.vraState.Vars {
		if strings.HasPrefix(k, prefix) {
			if keepLen && strings.HasSuffix(k, ".len") {
				continue
			}
			delete(c.vraState.Vars, k)
			c.vraState.ClearDBM(k)
			ClearGuardPredsReferencing(c.vraState, k)
		}
	}
}

// havocThisFields clears all tracked `this.<field>` facts upon mutation or non-immut call.
func (c *Checker) havocThisFields() {
	c.havocFieldsPrefix("this.")
}
