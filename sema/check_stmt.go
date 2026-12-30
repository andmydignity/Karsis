package sema

import (
	"fmt"
	"math/big"
	"sort"
	"os"
	"strings"

	"karsis/syntax"
)

func (c *Checker) checkFnBlock(fb syntax.FnBlock, sc *scope, rets []ReturnInfo, typeEnv map[string]GenArg) {
	prevVRA := c.vraState
	prevEnv := c.curTypeEnv
	prevScope := c.curScope
	prevInfRet := c.curInferredRet
	prevHasInf := c.hasInferredRet
	c.curInferredRet = nil
	c.hasInferredRet = false
	c.vraState = NewState()
	c.curTypeEnv = typeEnv
	c.curScope = sc
	prevSvcCalls := c.mainSvcCalls
	if sc.inMain {
		c.mainSvcCalls = nil
	}
	defer func() {
		c.vraState = prevVRA
		c.curTypeEnv = prevEnv
		c.curScope = prevScope
		c.curInferredRet = prevInfRet
		c.hasInferredRet = prevHasInf
		if sc.inMain {
			c.mainSvcCalls = prevSvcCalls
		}
	}()

	// Seed VRA state with generic const value parameters from typeEnv
	seedVRATypeEnv(c.vraState, typeEnv)

	// Seed VRA state with parameter type bounds
	if sc.fn != nil {
		for _, p := range sc.fn.Params {
			seedVRAParam(c.vraState, p.Name, p.Type)
		}
	} else if sc.method != nil {
		for _, p := range sc.method.Params {
			seedVRAParam(c.vraState, p.Name, p.Type)
		}
		if sc.method.Owner != nil {
			seedVRATypeEnv(c.vraState, sc.method.Owner.TypeEnv)
		}
	} else if sc.isCtor {
		for _, b := range sc.vars {
			if b.IsParam {
				seedVRAParam(c.vraState, b.Name, b.Type)
			}
		}
	}

	for _, cr := range fb.ConstRequires {
		c.checkConstRequires(cr.Clauses, sc, typeEnv, "const require failed")
	}
	for _, cc := range fb.Contracts {
		if cc.Kind == syntax.REQUIRE {
			prevC := c.inContract
			c.inContract = true
			for _, cl := range cc.Clauses {
				ct := c.checkExpr(cl, sc, TBool, typeEnv)
				if ct.Kind != Invalid && ct.Kind != Bool {
					c.err(cl.GetPos(), "require condition must be bool, got %s", ct)
				}
				c.checkContractPurity(cl, false)
				// Refine left-to-right so later require: clauses (e.g. `off <= 1000, off + 3 < buf.len`)
				// benefit from bounds established by earlier ones.
				c.vraRefineCond(c.vraState, cl, false)
			}
			c.inContract = prevC
		}
	}
	ensureRefs := make(map[string]bool)
	for _, cc := range fb.Contracts {
		if cc.Kind != syntax.REQUIRE {
			prevC := c.inContract
			c.inContract = true
			for _, cl := range cc.Clauses {
				ct := c.checkExpr(cl, sc, TBool, typeEnv)
				if ct.Kind != Invalid && ct.Kind != Bool {
					c.err(cl.GetPos(), "ensure condition must be bool, got %s", ct)
				}
				c.checkContractPurity(cl, false)
				for idName := range collectExprIdents(cl) {
					ensureRefs[idName] = true
				}
			}
			c.inContract = prevC
		}
	}
	if len(ensureRefs) > 0 {
		for name, b := range sc.vars {
			if b.IsParam && ensureRefs[name] && b.Type != nil && !b.Type.IsSecondClass() && b.Type.Kind != Pointer && b.Type.Kind != View {
				b.IsImmut = true
			}
		}
	}
	for _, st := range fb.Stmts {
		c.checkStmt(st, sc, rets, typeEnv)
	}
	if sc.inMain && sc.fn != nil && sc.fn.HasSecret {
		for _, call := range c.mainSvcCalls {
			if !call.reported {
				c.err(call.pos, "service call %q is prohibited in main when main contains secret locals", call.name)
			}
		}
	}
	// Check ensure: postconditions on implicit fallthrough at end of named-return / void functions
	fallthroughExit := len(fb.Stmts) == 0 || !blockAlwaysReturns(fb.Stmts[len(fb.Stmts)-1])
	if fallthroughExit && !sc.isCtor && len(rets) > 0 && (c.vraState == nil || !c.vraState.Bot) {
		isVoid := len(rets) == 1 && rets[0].Type != nil && rets[0].Type.Kind == Void
		isProd := sc.fn != nil && sc.fn.IsProducer
		hasNamed := true
		for _, r := range rets {
			if r.Name == "" {
				hasNamed = false
				break
			}
		}
		if !isVoid && !isProd && !hasNamed {
			fnName := "<function>"
			if sc.fn != nil {
				fnName = sc.fn.Name
			} else if sc.method != nil {
				fnName = sc.method.Name
			}
			c.err(fb.Pos, "missing return statement at end of non-void function %q", fnName)
		}
	}
	if fallthroughExit && c.vraState != nil && !c.vraState.Bot {
		c.checkScopeDefers(sc, nil, rets, typeEnv, false, false, false, true)
		for _, cc := range fb.Contracts {
			if cc.Kind == syntax.ENSURE {
				for _, cl := range cc.Clauses {
					c.vraCheckContract(fb.Pos, cl, "ensure postcondition on fallthrough")
				}
			}
		}
		// Check private field invariants on constructor fallthrough exit
		c.checkCtorFieldInvariants(fb.Pos, sc, "at constructor exit")
	}
	// Always check definite field assignment in constructors (including early returns)
	if sc.isCtor {
		if b := sc.lookup("this"); b != nil && b.Type != nil && b.Type.StructInfo != nil {
			c.checkCtorDefiniteAssignment(fb.Pos, fb.Stmts, b.Type.StructInfo, fallthroughExit)
		}
	}
	// Check unused local variables declared in the function body
	c.checkUnusedVars(sc)
	// Store inferred scalar return interval for package-private callees with no written ensure:
	if len(rets) == 1 && isInferableScalarRet(rets[0].Type) {
		hasWrittenEnsure := false
		for _, cc := range fb.Contracts {
			if cc.Kind == syntax.ENSURE {
				hasWrittenEnsure = true
				break
			}
		}
		if !hasWrittenEnsure {
			if fallthroughExit && rets[0].Name != "" && c.vraState != nil && !c.vraState.Bot {
				if vs, ok := c.vraState.Vars[rets[0].Name]; ok && !vs.Iv.Empty {
					c.recordInferredRet(vs.Iv)
				}
			}
			if c.hasInferredRet && c.curInferredRet != nil && !c.curInferredRet.Empty {
				isPrivate := false
				var infName string
				if sc.fn != nil && sc.fn.Decl != nil && sc.fn.Decl.Vis != syntax.VisPublic {
					isPrivate = true
					infName = sc.fn.Name
					iv := *c.curInferredRet
					sc.fn.InferredRet = &iv
				} else if sc.method != nil && sc.method.Decl != nil && sc.method.Decl.Vis != syntax.VisPublic {
					isPrivate = true
					infName = sc.method.Name
					iv := *c.curInferredRet
					sc.method.InferredRet = &iv
				}
				if isPrivate && c.prog.Opts.ShowInferred && (c.curInferredRet.Lo != nil || c.curInferredRet.Hi != nil) {
					loStr := "-∞"
					if c.curInferredRet.Lo != nil {
						loStr = c.curInferredRet.Lo.String()
					}
					hiStr := "+∞"
					if c.curInferredRet.Hi != nil {
						hiStr = c.curInferredRet.Hi.String()
					}
					fmt.Fprintf(os.Stderr, "%s: inferred %s <= return <= %s\n", infName, loStr, hiStr)
				}
			}
		}
	}
}

func isInferableScalarRet(t *Type) bool {
	return t != nil && !t.ContainsSecret() && (t.IsInteger() || t.Kind == Char || t.Kind == Bool || t.Kind == Enum)
}

func (c *Checker) recordInferredRet(iv Interval) {
	if iv.Empty {
		return
	}
	if !c.hasInferredRet {
		cp := Interval{}
		if iv.Lo != nil {
			cp.Lo = new(big.Int).Set(iv.Lo)
		}
		if iv.Hi != nil {
			cp.Hi = new(big.Int).Set(iv.Hi)
		}
		c.curInferredRet = &cp
		c.hasInferredRet = true
		return
	}
	joined := c.curInferredRet.Join(iv)
	c.curInferredRet = &joined
}

// propagateCallEnsure applies a callee's `ensure:` postconditions onto caller
// receiving variables.
func (c *Checker) propagateCallEnsure(init syntax.Expr, lhsNames []string) {
	if c.vraState == nil || c.vraState.Bot {
		return
	}
	call, ok := init.(*syntax.CallExpr)
	if !ok {
		return
	}
	ct := c.prog.CallTargets[call]
	if ct == nil {
		return
	}
	var contracts []syntax.ContractClause
	var retInfos []ReturnInfo
	var paramInfos []ParamInfo
	var calleeEnv map[string]GenArg
	var inferredRet *Interval
	switch ct.Kind {
	case CallUserFunc:
		if ct.FuncInst != nil && ct.FuncInst.Decl != nil {
			contracts = ct.FuncInst.Decl.Body.Contracts
			retInfos = ct.FuncInst.Returns
			paramInfos = ct.FuncInst.Params
			calleeEnv = ct.FuncInst.TypeEnv
			if ct.FuncInst.Decl.Vis != syntax.VisPublic {
				inferredRet = ct.FuncInst.InferredRet
			}
		}
	case CallMethod:
		if ct.MethodInst != nil && ct.MethodInst.Decl != nil {
			contracts = ct.MethodInst.Decl.Body.Contracts
			retInfos = ct.MethodInst.Returns
			paramInfos = ct.MethodInst.Params
			calleeEnv = ct.MethodInst.TypeEnv
			if ct.MethodInst.Decl.Vis != syntax.VisPublic {
				inferredRet = ct.MethodInst.InferredRet
			}
		}
	}
	hasEnsure := false
	for _, cc := range contracts {
		if cc.Kind == syntax.ENSURE {
			hasEnsure = true
			break
		}
	}
	if !hasEnsure {
		if inferredRet != nil && !inferredRet.Empty && len(lhsNames) == 1 && lhsNames[0] != "" && lhsNames[0] != "_" {
			if vs, ok := c.vraState.Vars[lhsNames[0]]; ok {
				vs.Iv = vs.Iv.Meet(*inferredRet)
				c.vraState.Vars[lhsNames[0]] = vs
			}
		}
		return
	}
	tmp := NewState()
	seedVRATypeEnv(tmp, calleeEnv)
	paramToArg := make(map[string]string)
	for i, p := range paramInfos {
		if i < len(call.Args) {
			argExpr, idName, lk := c.seedCallArgParam(tmp, p, call.Args[i].Expr)
			if idName != "" {
				paramToArg[p.Name] = idName
			}
			if lk != "" {
				paramToArg[p.Name+".len"] = lk
			}
			_ = argExpr
		} else {
			tmp.SetVar(p.Name, NewVarState(p.Type))
		}
	}
	for _, r := range retInfos {
		if r.Name != "" {
			tmp.SetVar(r.Name, NewVarState(r.Type))
		}
	}
	for _, cc := range contracts {
		if cc.Kind == syntax.ENSURE {
			for _, cl := range cc.Clauses {
				c.vraRefineCond(tmp, cl, false)
			}
		}
	}
	if tmp.Bot {
		return
	}
	retToLHS := make(map[string]string)
	for i, name := range lhsNames {
		if name == "" || name == "_" || i >= len(retInfos) {
			continue
		}
		rn := retInfos[i].Name
		if rn != "" {
			retToLHS[rn] = name
			if vs, ok := tmp.Vars[rn]; ok {
				cloned := vs.Clone()
				if pred, ok := cloned.GuardPred.(syntax.Expr); ok {
					idents := collectExprIdents(pred)
					renames := make(map[string]string)
					canKeep := true
					for idName := range idents {
						if idName == rn {
							renames[idName] = name
							continue
						}
						if argName, ok := paramToArg[idName]; ok {
							renames[idName] = argName
							continue
						}
						if lhsName, ok := retToLHS[idName]; ok {
							renames[idName] = lhsName
							continue
						}
						// Check if it's a generic const parameter in calleeEnv.
						if ga, ok := calleeEnv[idName]; ok && ga.HasInt {
							continue
						}
						// Free variable not mapped to caller scope: drop GuardPred soundly.
						canKeep = false
						break
					}
					if canKeep && len(renames) > 0 {
						cloned.GuardPred = c.alphaRenameExpr(pred, renames)
					} else if !canKeep {
						cloned.GuardPred = nil
					}
				}
				c.vraState.SetVar(name, cloned)
			}
		}
	}
	// Propagate DBM constraints between returns and caller params/lengths.
	mapKey := func(k string) (string, bool) {
		if v, ok := retToLHS[k]; ok {
			return v, true
		}
		if v, ok := paramToArg[k]; ok {
			return v, true
		}
		return "", false
	}
	for dk, val := range tmp.DBM {
		_, aIsRet := retToLHS[dk.A]
		_, bIsRet := retToLHS[dk.B]
		if !aIsRet && !bIsRet {
			continue
		}
		ma, okA := mapKey(dk.A)
		mb, okB := mapKey(dk.B)
		if okA && okB && ma != mb {
			c.vraState.AddDiff(ma, mb, new(big.Int).Set(val))
		}
	}
}

// checkCallRequires checks callee `require:` preconditions at a call site.
func (c *Checker) checkCallRequires(pos syntax.Pos, contracts []syntax.ContractClause, params []ParamInfo, args []syntax.CallArg, typeEnv ...map[string]GenArg) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || len(contracts) == 0 {
		return
	}
	hasReq := false
	for _, cc := range contracts {
		if cc.Kind == syntax.REQUIRE {
			hasReq = true
			break
		}
	}
	if !hasReq {
		return
	}
	saved := c.vraState.Clone()
	tmp := NewState()
	for _, env := range typeEnv {
		seedVRATypeEnv(tmp, env)
	}
	argKeyToParam := make(map[string][]string)
	for i, p := range params {
		if i < len(args) {
			_, idName, lk := c.seedCallArgParam(tmp, p, args[i].Expr)
			if idName != "" {
				argKeyToParam[idName] = append(argKeyToParam[idName], p.Name)
			}
			if lk != "" {
				argKeyToParam[lk] = append(argKeyToParam[lk], p.Name+".len")
			}
		} else {
			tmp.SetVar(p.Name, NewVarState(p.Type))
		}
	}
	// Preserve caller DBM relations between mapped args / lengths.
	for dk, val := range saved.DBM {
		pAs := argKeyToParam[dk.A]
		pBs := argKeyToParam[dk.B]
		for _, pa := range pAs {
			for _, pb := range pBs {
				if pa != pb {
					tmp.AddDiff(pa, pb, new(big.Int).Set(val))
				}
			}
		}
	}
	c.vraState = tmp
	for _, cc := range contracts {
		if cc.Kind == syntax.REQUIRE {
			for _, cl := range cc.Clauses {
				c.vraCheckContract(pos, cl, "require precondition")
			}
		}
	}
	c.vraState = saved
}

func (c *Checker) seedCallArgParam(tmp *State, p ParamInfo, rawArg syntax.Expr) (unwrapped syntax.Expr, identName, lk string) {
	unwrapped = unwrapConv(rawArg)
	tmp.SetVar(p.Name, c.vraEval(rawArg))
	if id, ok := unwrapped.(*syntax.IdentExpr); ok {
		identName = id.Name
	}
	if p.Type != nil && p.Type.Kind == Array {
		lv := new(big.Int).SetUint64(p.Type.Len)
		tmp.SetVar(p.Name+".len", VarState{Iv: ConstInterval(lv), Cong: ConstCong(lv)})
	} else if p.Type != nil && p.Type.Kind == View {
		lk = lenKey(unwrapped)
		c.seedViewLenInto(tmp, p.Name, unwrapped)
	}
	return unwrapped, identName, lk
}

func (c *Checker) vraEvalOrDefault(expr syntax.Expr, t *Type) VarState {
	vs := c.vraEval(expr)
	if vs.Iv.Empty {
		base := NewVarState(t)
		if vs.MaybeNil {
			base.MaybeNil = true
			base.NotNil = false
		}
		return base
	}
	return vs
}

func (c *Checker) checkAssignTarget(pos syntax.Pos, lhs, rhs syntax.Expr, sc *scope, typeEnv map[string]GenArg) *Type {
	if !isLvalueExpr(lhs) {
		c.err(pos, "cannot assign to non-lvalue expression")
	} else if _, isThis := lhs.(*syntax.ThisExpr); isThis {
		c.err(pos, "cannot assign to 'this'")
	}
	lt := c.checkExpr(lhs, sc, nil, typeEnv)
	if ref, ok := c.extractBorrowRef(lhs, sc); ok {
		c.checkBorrowFreeze(pos, ref, true, false, sc)
	}
	c.checkAssignSiblingConflict(pos, lhs, rhs, sc)
	return lt
}

func (c *Checker) checkShiftOp(pos syntax.Pos, op syntax.Kind, lt, rt *Type, shiftExpr syntax.Expr) {
	if lt.Kind != Invalid && lt.Kind != Bitset {
		c.err(pos, "shift operator %s is prohibited on type %s; permitted only on bitset[N]", op, lt)
	}
	if rt.IsSecret {
		c.err(pos, "secret shift count is prohibited")
	} else if rt.Kind != Invalid && rt.Kind != UntypedInt && !rt.IsUnsignedInt() {
		c.err(pos, "shift count must be an unsigned integer, got %s", rt)
	} else if c.prog.Opts.VRACheck && lt.Kind == Bitset && c.vraState != nil && !c.vraState.Bot {
		ivs := c.vraEval(shiftExpr)
		if !ivs.Iv.Empty && (ivs.Iv.Lo == nil || ivs.Iv.Lo.Sign() < 0) {
			c.err(pos, "VRA: bitset[%d] shift count may be negative (interval %s)", lt.Len, ivs.Iv)
		}
		if !ivs.Iv.Empty && (ivs.Iv.Hi == nil || ivs.Iv.Hi.Cmp(new(big.Int).SetUint64(lt.Len)) >= 0) {
			c.err(pos, "VRA: bitset[%d] shift count may be >= %d (interval %s)", lt.Len, lt.Len, ivs.Iv)
		}
	}
}

func (c *Checker) checkVarDecl(pos syntax.Pos, names []string, explicitType syntax.TypeExpr, init syntax.Expr, isConst, isImmut bool, sc *scope, typeEnv map[string]GenArg) []*Type {
	var ty *Type
	var rhsTs []*Type
	if explicitType != nil {
		ty = c.resolveType(explicitType, sc, typeEnv)
		if isConst && ty.Kind == View {
			ty = WithImmut(ty, true)
		}
		rhsTs = c.checkExprMulti(init, sc, ty, typeEnv)
		if len(rhsTs) == 1 && !c.assignableExpr(init, rhsTs[0], ty) {
			c.err(pos, "cannot initialize variable %q of type %s with %s", names[0], ty, rhsTs[0])
		}
		rhsTs = []*Type{ty}
	} else {
		rhsTs = c.checkExprMulti(init, sc, nil, typeEnv)
		if len(rhsTs) != len(names) {
			c.err(pos, "short declaration expects %d value(s), got %d", len(names), len(rhsTs))
			return nil
		}
	}
	resolved := make([]*Type, len(names))
	for i, name := range names {
		t := ty
		if t == nil {
			if rhsTs[i] != nil && rhsTs[i].Kind == UntypedInt {
				if cv := c.evalConst(init, sc, typeEnv); cv != nil && cv.IntVal != nil && !TI32.FitsInt(cv.IntVal) {
					c.err(pos, "integer literal %s overflows default type i32", cv.IntVal.String())
				}
			}
			t = defaultLiteralType(rhsTs[i])
			if isImmut {
				t = WithImmut(t, true)
			} else if isConst && t != nil && t.Kind == View && !t.IsImmut {
				t = MakeView(t.Elem, true)
			}
		}
		resolved[i] = t
		if t != nil && t.Kind == Void {
			c.err(pos, "cannot declare variable %q of type void", name)
		}
		c.rejectInterfaceOutsideParam(pos, t, "local variable "+name)
		if explicitType != nil && (t.Kind == Vec || t.Kind == Slot) && !c.prog.Opts.IsKarex {
			c.err(pos, "Karex type %s is ill-formed in .krs mode", t)
		}
		if isConst && t.ContainsSecret() {
			c.err(pos, "const declaration %q cannot have secret type %s", name, t)
		}
		c.markHasSecret(sc, t)
		if name == "_" {
			continue
		}
		if sc.lookup(name) != nil {
			c.err(pos, "variable %q shadows or redeclares existing binding", name)
		}
		b := &varBinding{Name: name, Type: t, IsConst: isConst, IsImmut: isImmut, Pos: pos}
		if isConst {
			b.ConstVal = c.evalConst(init, sc, typeEnv)
			if b.ConstVal == nil {
				c.err(pos, "const declaration %q must be initialized with a compile-time constant", name)
			}
		}
		sc.vars[name] = b
		if len(names) == 1 {
			vs := c.vraEvalOrDefault(init, t)
			if explicitType != nil {
				if raw := c.vraEval(init); raw.Iv.Empty && raw.MaybeNil {
					vs = raw
				}
			}
			c.vraState.SetVar(name, vs)
			c.recordAdditiveDiff(name, init)
			c.recordCallBounds(name, init)
			c.recordBorrow(name, init, t, isImmut, pos, sc)
			if containsPtrOrViewType(t) {
				if srcName, noEsc := isNoEscapePtrExpr(init, sc); noEsc {
					if sb := sc.lookup(srcName); sb != nil {
						b.NoEscape = true
						b.NoEscapeScope = sb.NoEscapeScope
					}
				}
			}
			if t.Kind == Array {
				lv := new(big.Int).SetUint64(t.Len)
				c.vraState.SetVar(name+".len", VarState{Iv: ConstInterval(lv), Cong: ConstCong(lv)})
			} else if t.Kind == View {
				c.seedViewLen(name, init)
			}
			continue
		} else {
			c.vraState.SetVar(name, NewVarState(t))
			if call, ok := init.(*syntax.CallExpr); ok && len(call.Args) >= 2 {
				if ct := c.prog.CallTargets[call]; ct != nil && ct.Kind == CallStdFunc && ct.StdFunc != nil && ct.StdFunc.Pkg == "slice" && ct.StdFunc.Name == "splitAt" {
					if ref, ok := c.extractBorrowRef(call.Args[0].Expr, sc); ok && ref.root != name && sc.lookup(ref.root) != nil {
						ref.holder = name
						ref.isMut = !isImmut && !t.IsImmut
						ref.pos = pos
						if i == 0 {
							c.checkBorrowFreeze(pos, ref, ref.isMut, true, sc)
						}
						sc.borrows = append(sc.borrows, ref)
					}
					bufLenIv := c.vraEvalSliceLen(call.Args[0].Expr)
					midIv := c.vraEval(call.Args[1].Expr).Iv
					if i == 0 {
						c.vraState.SetVar(name+".len", VarState{Iv: midIv, Cong: TopCong()})
					} else if i == 1 && bufLenIv.Lo != nil && midIv.Hi != nil && bufLenIv.Hi != nil && midIv.Lo != nil {
						rightIv := Interval{Lo: new(big.Int).Sub(bufLenIv.Lo, midIv.Hi), Hi: new(big.Int).Sub(bufLenIv.Hi, midIv.Lo)}
						if rightIv.Lo.Sign() < 0 {
							rightIv.Lo = big.NewInt(0)
						}
						c.vraState.SetVar(name+".len", VarState{Iv: rightIv, Cong: TopCong()})
					}
					continue
				}
			}
		}
		if t.Kind == Array {
			lv := new(big.Int).SetUint64(t.Len)
			c.vraState.SetVar(name+".len", VarState{Iv: ConstInterval(lv), Cong: ConstCong(lv)})
		} else if t.Kind == View {
			c.seedViewLen(name, init)
		}
	}
	c.propagateCallEnsure(init, names)
	if explicitType == nil && len(names) == 2 && names[0] != "_" {
		if call, ok := init.(*syntax.CallExpr); ok {
			if ct := c.prog.CallTargets[call]; ct != nil && ct.Kind == CallStdFunc && ct.StdFunc.Pkg == "conv" {
				bufIdx := 1
				if ct.StdFunc.Name == "fmtFloat" || ct.StdFunc.Name == "fmtRadix" {
					bufIdx = 2
				}
				if bufIdx < len(call.Args) {
					if sl, ok := call.Args[bufIdx].Expr.(*syntax.SliceExpr); ok && sl.High != nil {
						span := c.vraEvalSliceLen(sl)
						c.vraState.SetVar(names[0], VarState{Iv: Interval{Lo: big.NewInt(0), Hi: span.Hi}, Cong: TopCong()})
					}
				}
			}
		}
	}
	return resolved
}

func (c *Checker) checkAssignStmt(s *syntax.AssignStmt, sc *scope, typeEnv map[string]GenArg) {
	single := len(s.LHS) == 1
	var rhsTs []*Type
	var lt0 *Type
	var compoundVS *VarState
	var shiftDelta *big.Int
	compoundOverflowFree := false
	if single {
		if id, ok := s.LHS[0].(*syntax.IdentExpr); ok && id.Name == "_" {
			c.checkExprMulti(s.RHS, sc, nil, typeEnv)
			return
		}
		lt0 = c.checkAssignTarget(s.Pos, s.LHS[0], s.RHS, sc, typeEnv)
		rhsTs = []*Type{c.checkExpr(s.RHS, sc, lt0, typeEnv)}
	} else {
		rhsTs = c.checkExprMulti(s.RHS, sc, nil, typeEnv)
		if len(rhsTs) != len(s.LHS) {
			c.err(s.Pos, "assignment expects %d value(s), got %d", len(s.LHS), len(rhsTs))
			return
		}
	}
	for i, lhs := range s.LHS {
		if id, ok := lhs.(*syntax.IdentExpr); ok && id.Name == "_" {
			continue
		}
		lt := lt0
		if !single {
			lt = c.checkAssignTarget(s.Pos, lhs, s.RHS, sc, typeEnv)
		}
		rt := rhsTs[i]
		if immut, reason := c.isImmutLValue(lhs, sc); immut {
			c.err(s.Pos, "cannot assign to %s", reason)
		}
		if s.Op == syntax.ASSIGN {
			if !c.assignableExpr(s.RHS, rt, lt) {
				c.err(s.Pos, "cannot assign %s to %s", rt, lt)
			}
			if containsPtrOrViewType(lt) {
				if srcName, noEsc := isNoEscapePtrExpr(s.RHS, sc); noEsc {
					if sb := sc.lookup(srcName); sb != nil && sb.NoEscapeScope != nil {
						root := unwrapAccessRoot(lhs)
						escapes := false
						if rid, ok := root.(*syntax.IdentExpr); ok {
							if _, declSc := sc.lookupWithScope(rid.Name); declSc == nil || !scopeContains(sb.NoEscapeScope, declSc) {
								escapes = true
							}
						} else if _, isThis := root.(*syntax.ThisExpr); isThis {
							escapes = true
						} else {
							escapes = true
						}
						if escapes {
							c.err(s.Pos, "with/try with element pointer %q cannot escape its guard scope", srcName)
						}
					}
				}
			}
		} else if single {
			if binOp, isCompound := compoundToBinaryOp(s.Op); isCompound {
				lval, rval := derefPtr(lt), derefPtr(rt)
				switch binOp {
				case syntax.PLUS, syntax.MINUS, syntax.STAR, syntax.SLASH, syntax.PERCENT:
					if lval.IsSecret || rval.IsSecret {
						c.err(s.Pos, "raw arithmetic operator %s on secret type is prohibited", s.Op)
					}
					if !c.assignableExpr(s.RHS, rt, lt) {
						c.err(s.Pos, "cannot apply %s with %s to %s", s.Op, rt, lt)
					}
					prevErrs := len(c.errors)
					c.vraCheckBinary(&syntax.BinaryExpr{Pos: s.Pos, Op: binOp, Left: lhs, Right: s.RHS}, lval)
					compoundOverflowFree = len(c.errors) == prevErrs && c.prog.Opts.VRACheck && lval != nil && lval.IsInteger() && !lval.IsSecret
				case syntax.AMP, syntax.PIPE, syntax.CARET:
					isBitset := lval.Kind == Bitset && rval.Kind == Bitset
					isSecretBoolLogic := lval.Kind == Bool && lval.IsSecret && rval.Kind == Bool
					if lval.Kind != Invalid && rval.Kind != Invalid && !isBitset && !isSecretBoolLogic {
						c.err(s.Pos, "bitwise operator %s is prohibited on types %s and %s; permitted only on bitset[N]", s.Op, lval, rval)
					} else if isBitset && lval.Len != rval.Len {
						c.err(s.Pos, "bitwise operator %s bitset width mismatch: %s vs %s", s.Op, lval, rval)
					}
					if !lval.IsSecret && rval.IsSecret {
						c.err(s.Pos, "cannot assign secret value of type %s to non-secret %s", rval, lval)
					} else if isSecretBoolLogic && !rval.IsSecret {
						if _, isLit := s.RHS.(*syntax.BoolLitExpr); !isLit {
							c.err(s.Pos, "compound logical operator %s on secret bool requires secret bool or bool literal RHS, got %s", s.Op, rval)
						}
					}
				case syntax.SHL, syntax.SHR:
					c.checkShiftOp(s.Pos, s.Op, lval, rval, s.RHS)
				}
				lvs, rvs := c.vraEval(lhs), c.vraEval(s.RHS)
				var vs VarState
				switch binOp {
				case syntax.PLUS:
					vs = VarState{Iv: lvs.Iv.Add(rvs.Iv), Cong: lvs.Cong.Add(rvs.Cong)}
					if rv, ok := rvs.Iv.IsConst(); ok && rv.Sign() != 0 {
						shiftDelta = new(big.Int).Set(rv)
					}
				case syntax.MINUS:
					vs = VarState{Iv: lvs.Iv.Sub(rvs.Iv), Cong: lvs.Cong.Sub(rvs.Cong)}
					if rv, ok := rvs.Iv.IsConst(); ok && rv.Sign() != 0 {
						shiftDelta = new(big.Int).Neg(rv)
					}
				case syntax.STAR:
					vs = VarState{Iv: lvs.Iv.Mul(rvs.Iv), Cong: lvs.Cong.Mul(rvs.Cong)}
				case syntax.SLASH:
					vs = VarState{Iv: lvs.Iv.Div(rvs.Iv), Cong: TopCong()}
				case syntax.PERCENT:
					vs = VarState{Iv: lvs.Iv.Mod(rvs.Iv), Cong: TopCong()}
				default:
					vs = NewVarState(lt)
				}
				if vs.Iv.Empty {
					vs = NewVarState(lt)
					shiftDelta = nil
				}
				vs.NotNil, vs.GuardPred = false, nil
				compoundVS = &vs
			}
		}
		if id, ok := lhs.(*syntax.IdentExpr); ok {
			if b := sc.lookup(id.Name); b != nil {
				if b.Type != nil && b.Type.IsSecondClass() {
					c.err(s.Pos, "cannot reassign second-class binding %q of type %s", id.Name, b.Type)
				}
				if b.IsRet {
					b.Assigned = true
				}
			}
			if c.vraState != nil && !c.vraState.Bot {
				vs := NewVarState(lt)
				usedShift := false
				if single {
					if s.Op == syntax.ASSIGN {
						vs = c.vraEvalOrDefault(s.RHS, lt)
					} else if compoundVS != nil {
						vs = *compoundVS
						if compoundOverflowFree && shiftDelta != nil {
							usedShift = true
						}
					}
				}
				if usedShift {
					c.vraState.Vars[id.Name] = vs
					c.vraState.ShiftDBM(id.Name, shiftDelta)
				} else {
					c.vraState.SetVar(id.Name, vs)
				}
				ClearGuardPredsReferencing(c.vraState, id.Name)
				c.clearFieldsPrefix(id.Name+".", false)
			}
			if single && s.Op == syntax.ASSIGN {
				c.recordAdditiveDiff(id.Name, s.RHS)
				c.recordCallBounds(id.Name, s.RHS)
				c.propagateCallEnsure(s.RHS, []string{id.Name})
			}
		} else if me, ok := lhs.(*syntax.MemberExpr); ok {
			if targetSI, isBox := c.resolveMemberStruct(me, sc, false); targetSI != nil {
				if isBox && !sc.isCtor {
					for _, f := range targetSI.Fields {
						if f.Name == me.Name && f.Type != nil && f.Type.Kind != Pointer && isOrContainsSecondClass(f.Type) {
							c.err(s.Pos, "cannot reassign second-class field %q of box", me.Name)
						}
					}
				}
				if single {
					if compoundVS != nil {
						c.checkFieldInvariantVS(s.Pos, targetSI, me.Name, *compoundVS)
					} else {
						c.vraCheckFieldInvariantWrite(s.Pos, targetSI, me.Name, s.RHS)
					}
					if key := vraMemberKey(me); key != "" && c.vraState != nil && !c.vraState.Bot {
						vs := c.vraEvalOrDefault(s.RHS, lt)
						if compoundVS != nil {
							vs = *compoundVS
						}
						if s.Op == syntax.ASSIGN {
							if cl, ok := s.RHS.(*syntax.CompositeLitExpr); ok {
								if envIv, ok := c.litArrayEnvelope(cl); ok {
									vs.ElemIv = envIv
								}
							}
						}
						c.clearFieldsPrefix(key+".", false)
						c.vraState.SetVar(key, vs)
						ClearGuardPredsReferencing(c.vraState, key)
						if s.Op == syntax.ASSIGN {
							c.recordAdditiveDiff(key, s.RHS)
							c.recordCallBounds(key, s.RHS)
						}
						if sc.isCtor {
							if _, isThis := me.Target.(*syntax.ThisExpr); isThis {
								c.vraState.SetVar(me.Name, vs)
							}
						}
					}
				} else {
					c.checkFieldInvariantVS(s.Pos, targetSI, me.Name, NewVarState(rt))
					if key := vraMemberKey(me); key != "" && c.vraState != nil && !c.vraState.Bot {
						c.clearFieldsPrefix(key+".", false)
						c.vraState.SetVar(key, NewVarState(lt))
						ClearGuardPredsReferencing(c.vraState, key)
						if sc.isCtor {
							if _, isThis := me.Target.(*syntax.ThisExpr); isThis {
								c.vraState.SetVar(me.Name, NewVarState(lt))
							}
						}
					}
				}
			}
		} else if single {
			if ix, ok := lhs.(*syntax.IndexExpr); ok {
				if me, ok := ix.Target.(*syntax.MemberExpr); ok {
					if targetSI, _ := c.resolveMemberStruct(me, sc, true); targetSI != nil {
						if compoundVS != nil {
							c.checkFieldInvariantVS(s.Pos, targetSI, me.Name, *compoundVS)
						} else {
							c.vraCheckFieldInvariantWrite(s.Pos, targetSI, me.Name, s.RHS)
						}
					}
				}
			}
		}
	}
	if !single && s.Op == syntax.ASSIGN {
		lhsNames := make([]string, len(s.LHS))
		for i, lhs := range s.LHS {
			if id, ok := lhs.(*syntax.IdentExpr); ok {
				lhsNames[i] = id.Name
			}
		}
		c.propagateCallEnsure(s.RHS, lhsNames)
	}
}

func (c *Checker) checkStmt(st syntax.Stmt, sc *scope, rets []ReturnInfo, typeEnv map[string]GenArg) {
	switch s := st.(type) {
	case *syntax.BlockStmt:
		inner := sc.child()
		for _, sub := range s.Stmts {
			c.checkStmt(sub, inner, rets, typeEnv)
		}
		if len(s.Stmts) == 0 || !blockAlwaysExits(s.Stmts[len(s.Stmts)-1]) {
			c.checkScopeDefers(inner, nil, rets, typeEnv, false, false, false, true)
		}
		c.checkUnusedVars(inner)
	case *syntax.LocalTypeAliasStmt:
		sc.aliases[s.Name] = c.resolveType(s.Type, sc, typeEnv)
	case *syntax.ConstRequireStmt:
		c.checkConstRequires(s.Clauses, sc, typeEnv, "const require failed")
	case *syntax.VarDeclStmt:
		c.prog.StmtTypes[s] = c.checkVarDecl(s.Pos, []string{s.Name}, s.Type, s.Init, s.IsConst, false, sc, typeEnv)
	case *syntax.ShortDeclStmt:
		if ts := c.checkVarDecl(s.Pos, s.Names, nil, s.Init, s.IsConst, s.IsImmut, sc, typeEnv); ts != nil {
			c.prog.StmtTypes[s] = ts
		}
	case *syntax.AssignStmt:
		c.checkAssignStmt(s, sc, typeEnv)
	case *syntax.IncDecStmt:
		if !isLvalueExpr(s.Target) {
			c.err(s.Pos, "cannot increment/decrement non-lvalue expression")
		} else if _, isThis := s.Target.(*syntax.ThisExpr); isThis {
			c.err(s.Pos, "cannot modify 'this'")
		}
		t := c.checkExpr(s.Target, sc, nil, typeEnv)
		if ref, ok := c.extractBorrowRef(s.Target, sc); ok {
			c.checkBorrowFreeze(s.Pos, ref, true, false, sc)
		}
		if isSecretOrPtrSecret(t) {
			c.err(s.Pos, "raw increment/decrement on secret type %s is prohibited", t)
		}
		if immut, reason := c.isImmutLValue(s.Target, sc); immut {
			c.err(s.Pos, "cannot modify %s", reason)
		}
		binOp := syntax.PLUS
		if s.Op == syntax.DEC {
			binOp = syntax.MINUS
		}
		valT := derefPtr(t)
		if valT.Kind != Invalid && !StripSecret(valT).IsNumeric() {
			c.err(s.Pos, "increment/decrement requires a numeric operand, got %s", valT)
		}
		prevErrs := len(c.errors)
		c.vraCheckBinary(&syntax.BinaryExpr{Pos: s.Pos, Op: binOp, Left: s.Target, Right: &syntax.IntLitExpr{Pos: s.Pos, Lexeme: "1"}}, valT)
		incDecOverflowFree := len(c.errors) == prevErrs && c.prog.Opts.VRACheck && valT != nil && valT.IsInteger() && !valT.IsSecret
		var newVS VarState
		hasNewVS := false
		if c.vraState != nil && !c.vraState.Bot {
			vs := c.vraEval(s.Target)
			one := ConstInterval(One)
			delta := One
			if s.Op == syntax.INC {
				vs.Iv = vs.Iv.Add(one)
				vs.Cong = vs.Cong.Add(ConstCong(One))
			} else {
				vs.Iv = vs.Iv.Sub(one)
				vs.Cong = vs.Cong.Sub(ConstCong(One))
				delta = Neg1
			}
			vs.NotNil = false
			vs.GuardPred = nil
			didReset := false
			if vs.Iv.Empty {
				vs = NewVarState(valT)
				didReset = true
			}
			newVS = vs
			hasNewVS = true
			if id, ok := s.Target.(*syntax.IdentExpr); ok {
				if incDecOverflowFree && !didReset {
					c.vraState.Vars[id.Name] = vs
					c.vraState.ShiftDBM(id.Name, delta)
				} else {
					c.vraState.SetVar(id.Name, vs)
				}
				ClearGuardPredsReferencing(c.vraState, id.Name)
				c.clearFieldsPrefix(id.Name+".", false)
			}
		}
		if hasNewVS {
			var me *syntax.MemberExpr
			isDirect := false
			if m, ok := s.Target.(*syntax.MemberExpr); ok {
				me = m
				isDirect = true
			} else if ix, ok := s.Target.(*syntax.IndexExpr); ok {
				me, _ = ix.Target.(*syntax.MemberExpr)
			}
			if me != nil {
				if targetSI, _ := c.resolveMemberStruct(me, sc, true); targetSI != nil {
					c.checkFieldInvariantVS(s.Pos, targetSI, me.Name, newVS)
				}
				if isDirect {
					if key := vraMemberKey(me); key != "" && c.vraState != nil && !c.vraState.Bot {
						c.clearFieldsPrefix(key+".", false)
						c.vraState.SetVar(key, newVS)
						ClearGuardPredsReferencing(c.vraState, key)
						if sc.isCtor {
							if _, isThis := me.Target.(*syntax.ThisExpr); isThis {
								c.vraState.SetVar(me.Name, newVS)
							}
						}
					}
				}
			}
		}
	case *syntax.StreamSendStmt:
		if sc.isDefer {
			c.err(s.Pos, "stream send is prohibited inside defer")
		}
		st := c.checkExpr(s.Stream, sc, nil, typeEnv)
		if st.Kind != Stream {
			c.err(s.Pos, "stream send requires stream[T, N], got %s", st)
			return
		}
		pktT := MakeArray(st.Elem, st.Len)
		vt := c.checkExpr(s.Value, sc, pktT, typeEnv)
		if !c.assignableExpr(s.Value, vt, pktT) {
			c.err(s.Pos, "cannot send %s on stream of %s", vt, pktT)
		}
	case *syntax.IfStmt:
		c.checkIfStmt(s, false, sc, rets, typeEnv)
	case *syntax.SwitchStmt:
		tagT := c.checkExpr(s.Tag, sc, nil, typeEnv)
		if isSecretOrPtrSecret(tagT) {
			c.err(s.Tag.GetPos(), "secret value cannot be used in switch")
		}
		if tagT.Kind != Invalid && !tagT.IsInteger() && tagT.Kind != Char && tagT.Kind != Bool && tagT.Kind != Enum {
			c.err(s.Tag.GetPos(), "invalid switch tag type %s; expected integer, char, bool, or enum", tagT)
		}
		seenCases := make(map[string]syntax.Pos)
		coveredEnums := make(map[string]bool)
		baseRet := snapshotRetAssigned(sc, rets)
		var retSets []map[string]bool
		base := c.vraState.Clone()
		joined := NewState()
		joined.Bot = true
		var swBreakStates []*State
		checkArm := func(stmts []syntax.Stmt, armSt *State) {
			restoreRetAssigned(sc, baseRet)
			c.vraState = armSt
			aScope := sc.child()
			aScope.inSwitch = true
			aScope.breakStates = &swBreakStates
			for _, sub := range stmts {
				c.checkStmt(sub, aScope, rets, typeEnv)
			}
			c.checkScopeDefers(aScope, nil, rets, typeEnv, false, false, false, true)
			c.checkUnusedVars(aScope)
			if len(stmts) == 0 || !blockAlwaysReturns(stmts[len(stmts)-1]) {
				joined = joined.Join(c.vraState)
				retSets = append(retSets, snapshotRetAssigned(sc, rets))
			}
		}
		var allCaseExprs []syntax.Expr
		tagIsSecret := isSecretOrPtrSecret(tagT)
		for _, cc := range s.Cases {
			var validCaseExprs []syntax.Expr
			for _, e := range cc.Exprs {
				et := c.checkExpr(e, sc, tagT, typeEnv)
				if tagT.Kind != Invalid && et.Kind != Invalid && !c.assignableExpr(e, et, tagT) {
					c.err(e.GetPos(), "switch case expression of type %s is not assignable to tag type %s", et, tagT)
				}
				cv := c.evalConst(e, sc, typeEnv)
				if cv == nil {
					c.err(e.GetPos(), "switch case expression must be a compile-time constant")
				} else {
					validCaseExprs = append(validCaseExprs, e)
					allCaseExprs = append(allCaseExprs, e)
					if key := switchConstKey(cv); key != "" {
						if prev, dup := seenCases[key]; dup {
							c.err(e.GetPos(), "duplicate case value in switch (previously at line %d)", prev.Line)
						} else {
							seenCases[key] = e.GetPos()
						}
					}
					if tagT.Kind == Enum && cv.EnumMem != "" {
						coveredEnums[cv.EnumMem] = true
					}
				}
			}
			armSt := base.Clone()
			if !tagIsSecret && len(validCaseExprs) > 0 {
				refined := NewState()
				refined.Bot = true
				for _, e := range validCaseExprs {
					branch := base.Clone()
					eq := &syntax.BinaryExpr{Pos: e.GetPos(), Op: syntax.EQ, Left: s.Tag, Right: e}
					c.vraRefineCond(branch, eq, false)
					refined = refined.Join(branch)
				}
				armSt = refined
			}
			checkArm(cc.Stmts, armSt)
		}
		exhaustive := false
		if s.Default != nil {
			exhaustive = true
			defaultSt := base.Clone()
			if !tagIsSecret {
				for _, e := range allCaseExprs {
					eq := &syntax.BinaryExpr{Pos: e.GetPos(), Op: syntax.EQ, Left: s.Tag, Right: e}
					c.vraRefineCond(defaultSt, eq, true)
				}
			}
			checkArm(s.Default.Stmts, defaultSt)
		} else {
			if tagT.Kind == Enum && tagT.EnumInfo != nil {
				var missing []string
				for _, m := range tagT.EnumInfo.Members {
					if !coveredEnums[m.Name] {
						missing = append(missing, m.Name)
					}
				}
				if len(missing) > 0 {
					c.err(s.Pos, "non-exhaustive switch on enum %s: missing case(s) %s", tagT.Name, strings.Join(missing, ", "))
				} else {
					exhaustive = true
				}
			} else if tagT.IsInteger() || tagT.Kind == Char {
				c.err(s.Pos, "switch on %s requires an explicit default: branch", tagT)
			}
			if !exhaustive {
				joined = joined.Join(base)
			}
		}
		if exhaustive && len(retSets) > 0 {
			merged := retSets[0]
			for _, rs := range retSets[1:] {
				merged = intersectRetAssigned(merged, rs)
			}
			restoreRetAssigned(sc, merged)
		} else {
			restoreRetAssigned(sc, baseRet)
		}
		for _, bs := range swBreakStates {
			joined = joined.Join(bs)
		}
		c.vraState = joined
	case *syntax.ForStmt:
		lScope := sc.child()
		lScope.isLoop = true
		lScope.loopLabel = c.registerLoopLabel(s.Pos, s.Label, sc)
		lScope.inSwitch = false
		lScope.breakStates = nil
		if s.Init != nil {
			c.checkStmt(s.Init, lScope, rets, typeEnv)
		}
		// Termination check for ordinary functions, 11.1)
		if !sc.inMain && !sc.inSvc && !sc.inProd {
			c.checkForTermination(s, lScope, typeEnv)
		}
		checkForCond := func() {
			if s.Cond != nil {
				prevNoTry := c.noTryReason
				c.noTryReason = "for loop condition"
				ct := c.checkExpr(s.Cond, lScope, TBool, typeEnv)
				c.noTryReason = prevNoTry
				if ct.Kind != Invalid && ct.Kind != Bool {
					c.err(s.Cond.GetPos(), "for loop condition must be bool, got %s", ct)
				}
				if isSecretOrPtrSecret(ct) {
					c.err(s.Cond.GetPos(), "secret value cannot be used in loop condition")
				}
			}
		}
		checkForCond()
		// Save pre-loop VRA state BEFORE checking s.Post so the loop body sees
		// initial variable values (e.g. i == 0), not post-incremented values (i == 1).
		preLoop := c.vraState.Clone()
		if s.Post != nil {
			c.checkStmt(s.Post, lScope, rets, typeEnv)
			c.vraState = preLoop.Clone()
		}
		header := c.runLoopFixpoint(preLoop, 8, true, collectLoopThresholds(s.Body), func() {
			if s.Cond != nil {
				c.vraRefineCond(c.vraState, s.Cond, false)
			}
			var contStates []*State
			lScope.continueStates = &contStates
			c.checkStmt(s.Body, lScope, rets, typeEnv)
			for _, cs := range contStates {
				c.vraState = c.vraState.Join(cs)
			}
			if s.Post != nil {
				c.checkStmt(s.Post, lScope, rets, typeEnv)
			}
		})
		// Restore diagnostics and run authoritative pass at converged header state
		var breakStates []*State
		contStates := []*State{}
		lScope.breakStates = &breakStates
		lScope.continueStates = &contStates
		c.vraState = header.Clone()
		checkForCond()
		if s.Cond != nil {
			c.vraRefineCond(c.vraState, s.Cond, false)
		}
		c.checkStmt(s.Body, lScope, rets, typeEnv)
		for _, cs := range contStates {
			c.vraState = c.vraState.Join(cs)
		}
		if s.Post != nil {
			c.checkStmt(s.Post, lScope, rets, typeEnv)
		}
		// Post-loop exit state: converged header with negated loop condition, joined with any break edges
		c.vraState = header.Clone()
		if s.Cond != nil {
			c.vraRefineCond(c.vraState, s.Cond, true)
		}
		for _, bs := range breakStates {
			c.vraState = c.vraState.Join(bs)
		}
		c.checkUnusedVars(lScope)
	case *syntax.ForRangeStmt:
		lScope := sc.child()
		lScope.isLoop = true
		lScope.loopLabel = c.registerLoopLabel(s.Pos, s.Label, sc)
		lScope.inSwitch = false
		lScope.breakStates = nil
		if r, ok := s.Iter.(*syntax.RangeExpr); ok {
			var keyT *Type
			if s.KeyType != nil {
				keyT = c.resolveType(s.KeyType, sc, typeEnv)
				if keyT.Kind != Invalid && !keyT.IsInteger() {
					c.err(s.KeyType.GetPos(), "for range variable type must be an integer type, got %s", keyT)
					keyT = nil
				} else if keyT.IsSecret {
					c.err(s.KeyType.GetPos(), "secret loop variable type is prohibited in for range")
					keyT = nil
				}
			}
			ltRaw := c.checkExpr(r.Low, sc, keyT, typeEnv)
			var hiHint *Type = keyT
			if hiHint == nil && ltRaw != nil && ltRaw.Kind != UntypedInt && ltRaw.Kind != Invalid {
				hiHint = ltRaw
			}
			htRaw := c.checkExpr(r.High, sc, hiHint, typeEnv)
			if keyT != nil {
				if ltRaw != nil && ltRaw.Kind != Invalid && !c.assignableExpr(r.Low, ltRaw, keyT) {
					c.err(r.Low.GetPos(), "for range lower bound %s is not assignable to %s", ltRaw, keyT)
				}
				if htRaw != nil && htRaw.Kind != Invalid && !c.assignableExpr(r.High, htRaw, keyT) {
					c.err(r.High.GetPos(), "for range upper bound %s is not assignable to %s", htRaw, keyT)
				}
			}
			if ltRaw != nil && ltRaw.Kind == UntypedInt && htRaw != nil && htRaw.IsInteger() && htRaw.Kind != UntypedInt {
				ltRaw = htRaw
			}
			lt := defaultLiteralType(ltRaw)
			ht := defaultLiteralType(htRaw)
			if lt.Kind != Invalid && !lt.IsInteger() {
				c.err(r.Low.GetPos(), "for range lower bound must be an integer type, got %s", lt)
			}
			if ht.Kind != Invalid && !ht.IsInteger() {
				c.err(r.High.GetPos(), "for range upper bound must be an integer type, got %s", ht)
			}
			if lt.IsSecret || ht.IsSecret {
				c.err(r.Pos, "secret bounds are prohibited in for range")
			}
			it := lt
			if keyT != nil {
				it = keyT
			} else if common, ok := CommonNumericType(lt, ht); ok {
				it = common
			}
			c.prog.ExprTypes[r] = it
			if s.Val != "" {
				c.err(s.Pos, "two-variable range over integer range literal is ill-formed")
			}
			if s.Key != "_" {
				if sc.lookup(s.Key) != nil {
					c.err(s.Pos, "loop variable %q shadows an existing declaration", s.Key)
				}
				lScope.vars[s.Key] = &varBinding{Name: s.Key, Type: it, IsImmut: true, Used: true, Pos: s.Pos}
				loIv := c.vraEval(r.Low).Iv
				hiIv := c.vraEval(r.High).Iv
				c.vraState.SetVar(s.Key, VarState{Iv: loIv.Join(hiIv), Cong: TopCong()})
				// Emit relational DBM edges `lo <= i` and `i <= hi` when VRA proves `lo <= hi`.
				if c.vraState != nil && !c.vraState.Bot && !c.exprIsOrWrapsFloat(r.Low) && !c.exprIsOrWrapsFloat(r.High) {
					if ivProvesRelOp(loIv, hiIv, syntax.LE) || c.dbmProvesExprRelOp(r.Low, r.High, syntax.LE) {
						if loBase, loOff := c.exprBaseAndOffset(r.Low); loBase != nil && loOff != nil {
							if loKey := dbmKey(loBase); loKey != "" && loKey != s.Key {
								c.vraState.AddDiff(loKey, s.Key, new(big.Int).Neg(loOff))
							}
						}
						if hiBase, hiOff := c.exprBaseAndOffset(r.High); hiBase != nil && hiOff != nil {
							if hiKey := dbmKey(hiBase); hiKey != "" && hiKey != s.Key {
								c.vraState.AddDiff(s.Key, hiKey, hiOff)
							}
						}
					}
				}
			}
			c.prog.StmtTypes[s] = []*Type{it}
		} else {
			if s.KeyType != nil {
				c.err(s.KeyType.GetPos(), "explicit loop variable type in 'for range' is only supported for integer range literals 'lo..hi'")
			}
			ct := c.checkExpr(s.Iter, sc, nil, typeEnv)
			if ct.Kind == Array || ct.Kind == View || ct.Kind == Vec || ct.Kind == Slot {
				if root := iterLockRoot(s.Iter); root != "" {
					if lScope.iterLock == nil {
						lScope.iterLock = make(map[string]bool)
					}
					lScope.iterLock[root] = true
				}
			}
			switch ct.Kind {
			case Array, View, Vec, Slot:
				keyT := TSizeT
				if ct.Kind == Slot {
					keyT = TSlotHandle
				} else if s.Key != "_" && c.vraState != nil && !c.vraState.Bot {
					if ct.Kind == Array && ct.Len > 0 {
						hi := new(big.Int).SetUint64(ct.Len - 1)
						c.vraState.SetVar(s.Key, VarState{Iv: Interval{Lo: big.NewInt(0), Hi: hi}, Cong: TopCong()})
					} else {
						c.vraState.SetVar(s.Key, VarState{Iv: TypeInterval(TSizeT), Cong: TopCong()})
					}
					if lk := lenKey(s.Iter); lk != "" {
						c.vraState.AddDiff(s.Key, lk, big.NewInt(-1))
					}
				}
				if s.Key != "_" {
					if sc.lookup(s.Key) != nil {
						c.err(s.Pos, "loop variable %q shadows an existing declaration", s.Key)
					}
					lScope.vars[s.Key] = &varBinding{Name: s.Key, Type: keyT, IsImmut: true, Used: true, Pos: s.Pos}
				}
				if s.Val == "" {
					c.prog.StmtTypes[s] = []*Type{keyT}
				} else {
					if s.Val != "_" {
						if sc.lookup(s.Val) != nil {
							c.err(s.Pos, "loop variable %q shadows an existing declaration", s.Val)
						} else if lScope.vars[s.Val] != nil {
							c.err(s.Pos, "loop variable %q redeclared in for-range statement", s.Val)
						}
						if ct.Kind == Array && ct.Elem != nil && ct.Elem.Kind == Box {
							c.err(s.Pos, "cannot copy non-copyable box element %s in for-range loop", ct.Elem)
						}
						if ct.Kind != Slot {
							c.markHasSecret(sc, ct)
						}
						lScope.vars[s.Val] = &varBinding{Name: s.Val, Type: ct.Elem, Used: true, Pos: s.Pos}
					}
					c.prog.StmtTypes[s] = []*Type{keyT, ct.Elem}
				}
			case Stream:
				if !sc.inMain && !sc.inSvc && !sc.inProd {
					c.err(s.Pos, "stream range loop is only permitted in main, service, or producer functions")
				}
				if s.Val != "" {
					c.err(s.Pos, "two-variable range over stream is ill-formed")
				}
				c.checkStreamMove(s.Iter.GetPos(), s.Iter, sc, "range")
				pktT := MakeArray(ct.Elem, ct.Len)
				if s.Key != "_" {
					if sc.lookup(s.Key) != nil {
						c.err(s.Pos, "loop variable %q shadows an existing declaration", s.Key)
					}
					lScope.vars[s.Key] = &varBinding{Name: s.Key, Type: pktT, Used: true, Pos: s.Pos}
				}
				c.prog.StmtTypes[s] = []*Type{pktT}
			default:
				c.err(s.Pos, "cannot range over type %s", ct)
			}
		}
		modVars := collectStmtModifiedVars(s.Body)
		preLoop := c.vraState.Clone()
		header := preLoop.Clone()
		if header != nil && !header.Bot {
			for mv := range modVars {
				if mv == s.Key || mv == s.Val {
					continue
				}
				if vs, ok := header.Vars[mv]; ok {
					vs.NotNil = false
					vs.GuardPred = nil
					header.Vars[mv] = vs
					header.ClearDBM(mv)
					ClearGuardPredsReferencing(header, mv)
				}
			}
		}
		header = c.runLoopFixpoint(header, 8, false, collectLoopThresholds(s.Body), func() {
			var contStates []*State
			lScope.continueStates = &contStates
			c.checkStmt(s.Body, lScope, rets, typeEnv)
			for _, cs := range contStates {
				c.vraState = c.vraState.Join(cs)
			}
		})
		// Run authoritative pass at converged header state
		var breakStates []*State
		lScope.breakStates = &breakStates
		lScope.continueStates = nil
		c.vraState = header.Clone()
		c.checkStmt(s.Body, lScope, rets, typeEnv)
		// Post-loop exit state: join converged header with break edges
		c.vraState = header.Clone()
		for _, bs := range breakStates {
			c.vraState = c.vraState.Join(bs)
		}
	case *syntax.LoopStmt:
		if !sc.inMain && !sc.inSvc && !sc.inProd {
			c.err(s.Pos, "infinite loop is only permitted in main, service, or producer functions")
		}
		lScope := sc.child()
		lScope.isLoop = true
		lScope.loopLabel = c.registerLoopLabel(s.Pos, s.Label, sc)
		lScope.inSwitch = false
		lScope.breakStates = nil
		preLoop := c.vraState.Clone()
		header := c.runLoopFixpoint(preLoop, 6, false, collectLoopThresholds(s.Body), func() {
			var contStates []*State
			lScope.continueStates = &contStates
			c.checkStmt(s.Body, lScope, rets, typeEnv)
			for _, cs := range contStates {
				c.vraState = c.vraState.Join(cs)
			}
		})
		var breakStates []*State
		lScope.breakStates = &breakStates
		lScope.continueStates = nil
		c.vraState = header.Clone()
		c.checkStmt(s.Body, lScope, rets, typeEnv)
		// Exit state of `loop` is solely the join of break edges (no natural fallthrough).
		if len(breakStates) > 0 {
			exit := breakStates[0].Clone()
			for _, bs := range breakStates[1:] {
				exit = exit.Join(bs)
			}
			c.vraState = exit
		} else {
			bot := NewState()
			bot.Bot = true
			c.vraState = bot
		}
	case *syntax.WithStmt:
		c.checkWithLike(s.Pos, s.Receiver, s.Handle, s.VarName, s.VarType, s.Body, nil, false, sc, rets, typeEnv)
	case *syntax.TryWithStmt:
		var elseStmt syntax.Stmt
		if s.Else != nil {
			elseStmt = s.Else
		}
		c.checkWithLike(s.Pos, s.Receiver, nil, s.VarName, s.VarType, s.Body, elseStmt, true, sc, rets, typeEnv)
	case *syntax.DeferStmt:
		if sc.isCtor {
			c.err(s.Pos, "defer is prohibited inside struct constructors")
		}
		saved := c.vraState.Clone()
		dScope := sc.child()
		dScope.isLoop = false
		dScope.inSwitch = false
		dScope.isDefer = true
		dScope.breakStates = nil
		c.checkStmt(s.Body, dScope, rets, typeEnv)
		c.vraState = saved
		sc.defers = append(sc.defers, s)
	case *syntax.ReturnStmt:
		if sc.isDefer {
			c.err(s.Pos, "return is prohibited inside defer")
		}
		if len(s.Values) == 0 && s.Braced {
			c.err(s.Pos, "empty braced return {} is ill-formed; use 'return'")
		}
		if len(s.Values) == 1 && s.Braced {
			c.err(s.Pos, "braced single-element return {x} is ill-formed; use 'return x'")
		}
		multiCall := false
		if len(s.Values) == 0 {
			// Bare return: allowed for void functions or when all return values are named.
			isVoid := len(rets) == 0 || (len(rets) == 1 && rets[0].Type.Kind == Void)
			if !isVoid && !sc.inProd {
				allNamed := true
				for _, r := range rets {
					if r.Name == "" {
						allNamed = false
						break
					}
				}
				if !allNamed {
					c.err(s.Pos, "return expects %d value(s), got 0", len(rets))
				} else {
					for _, r := range rets {
						if b := sc.lookup(r.Name); b != nil && b.IsRet && !b.Assigned {
							c.err(s.Pos, "named return variable %q is not assigned before bare return", r.Name)
						}
					}
				}
			}
		} else if len(s.Values) == 1 && len(rets) > 1 {
			multiCall = true
			ts := c.checkExprMulti(s.Values[0], sc, nil, typeEnv)
			if len(ts) != len(rets) {
				c.err(s.Pos, "return expects %d value(s), got %d", len(rets), len(ts))
			} else {
				for i, t := range ts {
					if !c.assignableExpr(s.Values[0], t, rets[i].Type) {
						c.err(s.Values[0].GetPos(), "cannot return %s as %s", t, rets[i].Type)
					}
				}
			}
		} else {
			if len(rets) == 1 && rets[0].Type.Kind == Void {
				c.err(s.Pos, "void function cannot return a value")
			} else if len(s.Values) != len(rets) {
				c.err(s.Pos, "return expects %d value(s), got %d", len(rets), len(s.Values))
			}
			for i, v := range s.Values {
				var hint *Type
				if i < len(rets) {
					hint = rets[i].Type
				}
				t := c.checkExpr(v, sc, hint, typeEnv)
				if hint != nil && !c.assignableExpr(v, t, hint) {
					c.err(v.GetPos(), "cannot return %s as %s", t, hint)
				}
				if containsPtrOrViewType(hint) || containsPtrOrViewType(t) {
					if srcName, noEsc := isNoEscapePtrExpr(v, sc); noEsc {
						c.err(v.GetPos(), "with/try with element pointer %q cannot escape its guard scope", srcName)
					}
				}
			}
		}
		// Run return-value binding, then active defers (keeping their VRA effects),
		// then infer scalar return range and verify `ensure:` postconditions.
		var contracts []syntax.ContractClause
		if sc.fn != nil && sc.fn.Decl != nil {
			contracts = sc.fn.Decl.Body.Contracts
		} else if sc.method != nil && sc.method.Decl != nil {
			contracts = sc.method.Decl.Body.Contracts
		}
		if c.vraState != nil && !c.vraState.Bot {
			saved := c.vraState.Clone()
			if multiCall {
				retNames := make([]string, len(rets))
				for i, r := range rets {
					retNames[i] = r.Name
					if r.Name != "" {
						c.vraState.SetVar(r.Name, NewVarState(r.Type))
					}
				}
				c.propagateCallEnsure(s.Values[0], retNames)
			} else if len(s.Values) > 0 {
				vals := make([]VarState, len(s.Values))
				written := make(map[string]bool, len(s.Values))
				for i, v := range s.Values {
					if i < len(rets) && rets[i].Name != "" {
						written[rets[i].Name] = true
						vs := c.vraEval(v)
						if vs.Iv.Empty {
							base := NewVarState(rets[i].Type)
							if vs.MaybeNil {
								base.MaybeNil = true
								base.NotNil = false
							}
							vs = base
						}
						vals[i] = vs
					}
				}
				for i := range s.Values {
					if i < len(rets) && rets[i].Name != "" {
						c.vraState.SetVar(rets[i].Name, vals[i])
					}
				}
				for i, v := range s.Values {
					if i < len(rets) && rets[i].Name != "" {
						refsWritten := false
						for id := range collectExprIdents(v) {
							if written[id] {
								refsWritten = true
								break
							}
						}
						if !refsWritten {
							c.recordAdditiveDiff(rets[i].Name, v)
						}
					}
				}
			}
			// Check active defers in all enclosing scopes on return without discarding
			// their mutations to c.vraState before checking `ensure:`.
			c.checkScopeDefers(sc, nil, rets, typeEnv, false, false, true, true)
			// Record returned scalar interval for package-private return range inference
			if len(rets) == 1 && isInferableScalarRet(rets[0].Type) && c.vraState != nil && !c.vraState.Bot {
				if rets[0].Name != "" {
					if vs, ok := c.vraState.Vars[rets[0].Name]; ok && !vs.Iv.Empty {
						c.recordInferredRet(vs.Iv)
					}
				} else if len(s.Values) == 1 {
					c.recordInferredRet(c.vraEval(s.Values[0]).Iv)
				}
			}
			// Verify callee `ensure:` postconditions at this return edge
			if len(contracts) > 0 && c.vraState != nil && !c.vraState.Bot {
				for _, cc := range contracts {
					if cc.Kind == syntax.ENSURE {
						for _, cl := range cc.Clauses {
							c.vraCheckContract(s.Pos, cl, "ensure postcondition")
						}
					}
				}
			}
			c.vraState = saved
		}
		c.checkCtorFieldInvariants(s.Pos, sc, "at constructor return")
	case *syntax.BreakStmt:
		if s.Label != "" {
			target, errMsg := resolveLoopLabel(sc, s.Label, "break")
			if errMsg != "" {
				c.err(s.Pos, "%s", errMsg)
			} else if target.breakStates != nil && c.vraState != nil && !c.vraState.Bot {
				saved := c.vraState.Clone()
				c.checkScopeDefers(sc, target, rets, typeEnv, false, false, false, true)
				*target.breakStates = append(*target.breakStates, c.vraState.Clone())
				c.vraState = saved
			}
		} else if !sc.isLoop && !sc.inSwitch {
			if sc.isDefer {
				c.err(s.Pos, "break cannot exit defer block")
			} else {
				c.err(s.Pos, "break statement outside loop or switch")
			}
		} else if sc.breakStates != nil && c.vraState != nil && !c.vraState.Bot {
			saved := c.vraState.Clone()
			c.checkScopeDefers(sc, nil, rets, typeEnv, true, true, false, true)
			*sc.breakStates = append(*sc.breakStates, c.vraState.Clone())
			c.vraState = saved
		}
	case *syntax.ContinueStmt:
		if s.Label != "" {
			target, errMsg := resolveLoopLabel(sc, s.Label, "continue")
			if errMsg != "" {
				c.err(s.Pos, "%s", errMsg)
			} else if c.vraState != nil && !c.vraState.Bot {
				c.checkScopeDefers(sc, target, rets, typeEnv, false, false, false, true)
				if target.continueStates != nil {
					*target.continueStates = append(*target.continueStates, c.vraState.Clone())
				}
				c.vraState = &State{Bot: true}
			}
		} else if !sc.isLoop {
			if sc.isDefer {
				c.err(s.Pos, "continue cannot exit defer block")
			} else {
				c.err(s.Pos, "continue statement outside loop")
			}
		} else if c.vraState != nil && !c.vraState.Bot {
			c.checkScopeDefers(sc, nil, rets, typeEnv, true, false, false, true)
			if sc.continueStates != nil {
				*sc.continueStates = append(*sc.continueStates, c.vraState.Clone())
			}
			c.vraState = &State{Bot: true}
		}
	case *syntax.ExprStmt:
		ts := c.checkExprMulti(s.Expr, sc, nil, typeEnv)
		if len(ts) > 0 {
			hasNonVoid := false
			for _, rt := range ts {
				if rt != nil && rt.Kind != Void && rt.Kind != Invalid {
					hasNonVoid = true
					break
				}
			}
			if hasNonVoid {
				c.err(s.Pos, "unused return value of type %s; assign to '_' to discard", ts[0])
			}
		}
	}
}

func (c *Checker) checkUnusedVars(sc *scope) {
	if sc == nil {
		return
	}
	for _, b := range sc.vars {
		if b == nil || b.Name == "_" || b.Name == "this" || b.IsParam || b.IsRet || b.Used {
			continue
		}
		c.err(b.Pos, "unused variable %q", b.Name)
	}
}

func (c *Checker) registerLoopLabel(pos syntax.Pos, label string, sc *scope) string {
	if label == "" {
		return ""
	}
	for cur := sc; cur != nil; cur = cur.parent {
		if cur.loopLabel == label {
			c.err(pos, "duplicate active loop label %q", label)
			break
		}
	}
	return label
}

func resolveLoopLabel(sc *scope, label, kw string) (*scope, string) {
	for cur := sc; cur != nil; cur = cur.parent {
		if cur.loopLabel == label {
			return cur, ""
		}
		if cur.isDefer {
			return nil, kw + " cannot exit defer block"
		}
	}
	return nil, "unknown loop label " + `"` + label + `"` + ""
}

func (c *Checker) checkCtorFieldInvariants(pos syntax.Pos, sc *scope, when string) {
	if !sc.isCtor || c.vraState == nil || c.vraState.Bot {
		return
	}
	b := sc.lookup("this")
	if b == nil || b.Type == nil || b.Type.StructInfo == nil {
		return
	}
	for _, f := range b.Type.StructInfo.Fields {
		for _, rawInv := range f.Invariants {
			if invExpr, ok := rawInv.(syntax.Expr); ok {
				c.vraCheckContract(pos, invExpr, "private field invariant on "+f.Name+" "+when)
			}
		}
	}
}

func (c *Checker) dedupErrorsSince(prevLen int) {
	if len(c.errors) <= prevLen {
		return
	}
	seen := make(map[string]bool, prevLen)
	for _, e := range c.errors[:prevLen] {
		seen[e.Error()] = true
	}
	kept := c.errors[:prevLen]
	for _, e := range c.errors[prevLen:] {
		if !seen[e.Error()] {
			kept = append(kept, e)
		}
	}
	c.errors = kept
}

func (c *Checker) checkScopeDefersToTarget(sc, target *scope, rets []ReturnInfo, typeEnv map[string]GenArg) {
	c.checkScopeDefers(sc, target, rets, typeEnv, false, false, false, true)
}

func (c *Checker) checkScopeDefersImpl(sc *scope, rets []ReturnInfo, typeEnv map[string]GenArg, walkToLoop, walkToSwitch, walkToFunc bool) {
	c.checkScopeDefers(sc, nil, rets, typeEnv, walkToLoop, walkToSwitch, walkToFunc, true)
}

func (c *Checker) checkScopeDefers(sc, target *scope, rets []ReturnInfo, typeEnv map[string]GenArg, walkToLoop, walkToSwitch, walkToFunc, applyState bool) {
	if c.vraState == nil || c.vraState.Bot {
		return
	}
	for cur := sc; cur != nil; cur = cur.parent {
		if len(cur.defers) > 0 {
			var saved *State
			if !applyState {
				saved = c.vraState.Clone()
			}
			for i := len(cur.defers) - 1; i >= 0; i-- {
				d := cur.defers[i]
				dScope := cur.child()
				dScope.isLoop = false
				dScope.inSwitch = false
				dScope.isDefer = true
				dScope.breakStates = nil
				prevLen := len(c.errors)
				c.checkStmt(d.Body, dScope, rets, typeEnv)
				// Deduplicate identical errors already emitted at defer declaration.
				c.dedupErrorsSince(prevLen)
			}
			if !applyState {
				c.vraState = saved
			}
		}
		if target != nil {
			if cur == target {
				break
			}
			continue
		}
		if walkToFunc {
			continue
		}
		if !walkToLoop && !walkToSwitch {
			break
		}
		if walkToSwitch && cur.inSwitch {
			break
		}
		if walkToLoop && cur.isLoop {
			break
		}
	}
}

func snapshotRetAssigned(sc *scope, rets []ReturnInfo) map[string]bool {
	var snap map[string]bool
	for _, r := range rets {
		if r.Name == "" {
			continue
		}
		if b := sc.lookup(r.Name); b != nil && b.IsRet {
			if snap == nil {
				snap = make(map[string]bool, len(rets))
			}
			snap[r.Name] = b.Assigned
		}
	}
	return snap
}

func restoreRetAssigned(sc *scope, snap map[string]bool) {
	for name, assigned := range snap {
		if b := sc.lookup(name); b != nil && b.IsRet {
			b.Assigned = assigned
		}
	}
}

func (c *Checker) resolveMemberStruct(me *syntax.MemberExpr, sc *scope, samePkgOnly bool) (*StructType, bool) {
	if _, isThis := me.Target.(*syntax.ThisExpr); isThis {
		if sc.method != nil && sc.method.Owner != nil && sc.method.Owner.Type.StructInfo != nil {
			return sc.method.Owner.Type.StructInfo, sc.method.Owner.Type.Kind == Box
		}
		if sc.isCtor {
			if b := sc.lookup("this"); b != nil && b.Type != nil && b.Type.StructInfo != nil {
				return b.Type.StructInfo, b.Type.Kind == Box
			}
		}
		return nil, false
	}
	if tt := c.prog.ExprTypes[me.Target]; tt != nil {
		base := derefPtr(tt)
		if (base.Kind == Struct || base.Kind == Box) && base.StructInfo != nil && (!samePkgOnly || base.PkgPath == c.prog.PkgPath) {
			return base.StructInfo, base.Kind == Box
		}
	}
	return nil, false
}

func collectLoopThresholds(body syntax.Stmt) []*big.Int {
	if body == nil {
		return nil
	}
	seen := make(map[string]*big.Int)
	addLit := func(e syntax.Expr) {
		if il, ok := e.(*syntax.IntLitExpr); ok {
			if v := parseIntLiteral(il.Lexeme); v != nil {
				seen[v.String()] = v
			}
		}
	}
	syntax.WalkStmt(body, func(st syntax.Stmt) bool {
		if ifs, ok := st.(*syntax.IfStmt); ok && ifs.Cond != nil {
			syntax.WalkExpr(ifs.Cond, func(e syntax.Expr) bool {
				switch x := e.(type) {
				case *syntax.BinaryExpr:
					switch x.Op {
					case syntax.LT, syntax.LE, syntax.GT, syntax.GE, syntax.EQ, syntax.NE:
						addLit(x.Left)
						addLit(x.Right)
					}
				case *syntax.ChainedCmpExpr:
					for _, op := range x.Operands {
						addLit(op)
					}
				}
				return true
			})
		}
		return true
	})
	if len(seen) == 0 {
		return nil
	}
	out := make([]*big.Int, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cmp(out[j]) < 0 })
	return out
}

func (c *Checker) runLoopFixpoint(preLoop *State, maxWiden int, narrow bool, thresholds []*big.Int, step func()) *State {
	header := preLoop.Clone()
	savedErrs := c.errors
	for iter := 0; iter < maxWiden; iter++ {
		c.vraState = header.Clone()
		step()
		var next *State
		if iter < 2 {
			next = header.Join(c.vraState)
		} else if iter < 4 {
			next = header.WidenWithThresholds(c.vraState, thresholds)
		} else {
			next = header.Widen(c.vraState)
		}
		if next.Equal(header) {
			break
		}
		header = next
	}
	if narrow {
		for iter := 0; iter < 2; iter++ {
			c.vraState = header.Clone()
			step()
			narrowed := header.Narrow(preLoop.Join(c.vraState))
			if narrowed.Equal(header) {
				break
			}
			header = narrowed
		}
	}
	c.errors = savedErrs
	return header
}

func (c *Checker) checkWithLike(pos syntax.Pos, receiver, handle syntax.Expr, varName string, varTypeExpr syntax.TypeExpr, body, elseBody syntax.Stmt, isTry bool, sc *scope, rets []ReturnInfo, typeEnv map[string]GenArg) {
	rt := c.checkExpr(receiver, sc, nil, typeEnv)
	isImmut := rt.IsImmut
	var varType *Type
	if varTypeExpr != nil {
		varType = c.resolveType(varTypeExpr, sc, typeEnv)
		if varType.IsImmut {
			isImmut = true
		}
	}
	if isTry && varName != "_" && sc.lookup(varName) != nil {
		c.err(pos, "variable %q shadows an existing declaration", varName)
	}
	var base *State
	if isTry {
		base = c.vraState.Clone()
	}
	var elemT *Type
	if rt.Kind == Slot {
		if isTry {
			c.err(pos, "try with is prohibited on slot[T]; use 'with' for slot handles")
		} else if handle == nil {
			c.err(pos, "with statement on slot[T] requires a slotHandle argument")
		} else {
			ht := c.checkExpr(handle, sc, TSlotHandle, typeEnv)
			if ht == nil || (ht.Kind != SlotHandle && ht.Kind != Invalid) {
				c.err(handle.GetPos(), "with statement on slot[T] requires a slotHandle argument, got %s", ht)
			}
		}
		elemT = MakePointer(rt.Elem, isImmut)
	} else if rt.Kind == Box && rt.PkgPath == EncodePkgPath("std/metal") && (rt.Name == "SpinLock" || rt.Name == "PerCpu") && rt.Elem != nil {
		elemT = MakePointer(rt.Elem, isImmut)
	} else if rt.Kind != Invalid {
		if isTry {
			c.err(pos, "try-with statement receiver must be metal.SpinLock[T] or metal.PerCpu[T], got %s", rt)
		} else {
			c.err(pos, "with statement receiver must be slot[T], metal.SpinLock[T], or metal.PerCpu[T], got %s", rt)
		}
		elemT = MakePointer(rt, isImmut)
	} else {
		elemT = TInvalid
	}
	label := "with"
	if isTry {
		label = "try-with"
	}
	if varType != nil && elemT.Kind != Invalid && !c.assignableExpr(nil, elemT, varType) {
		c.err(pos, "%s binding type %s is incompatible with %s", label, varType, elemT)
	}
	if !isTry && varName != "_" && sc.lookup(varName) != nil {
		c.err(pos, "variable %q shadows an existing declaration", varName)
	}
	wScope := sc.child()
	wScope.inWith = true
	wScope.vars[varName] = &varBinding{Name: varName, Type: elemT, Used: true, Pos: pos, NoEscape: true, NoEscapeScope: wScope}
	if ref, ok := c.extractBorrowRef(receiver, sc); ok && sc.lookup(ref.root) != nil {
		ref.holder = varName
		ref.isMut = !isImmut
		ref.pos = pos
		c.checkBorrowFreeze(pos, ref, ref.isMut, true, sc)
		wScope.borrows = append(wScope.borrows, ref)
	}
	c.checkStmt(body, wScope, rets, typeEnv)
	if !isTry {
		return
	}
	afterBody := c.vraState
	if blockAlwaysExits(body) {
		afterBody = NewState()
		afterBody.Bot = true
	}
	if elseBody != nil {
		c.vraState = base.Clone()
		c.checkStmt(elseBody, sc, rets, typeEnv)
		afterElse := c.vraState
		if blockAlwaysExits(elseBody) {
			afterElse = NewState()
			afterElse.Bot = true
		}
		c.vraState = afterBody.Join(afterElse)
	} else {
		c.vraState = afterBody.Join(base)
	}
}

func isPtrOrViewType(t *Type) bool {
	if t == nil {
		return false
	}
	return t.Kind == Pointer || t.Kind == View || (t.Kind == Nullable && t.Elem != nil && t.Elem.Kind == Pointer)
}

func containsPtrOrViewType(t *Type) bool {
	return containsPtrOrViewTypeVisited(t, make(map[*Type]bool))
}

func containsPtrOrViewTypeVisited(t *Type, visited map[*Type]bool) bool {
	if t == nil || visited[t] {
		return false
	}
	visited[t] = true
	switch t.Kind {
	case Pointer, View:
		return true
	case Nullable, Array, Vec, Slot:
		return containsPtrOrViewTypeVisited(t.Elem, visited)
	case Struct, Box:
		if t.StructInfo != nil {
			for _, f := range t.StructInfo.Fields {
				if containsPtrOrViewTypeVisited(f.Type, visited) {
					return true
				}
			}
		}
	}
	return false
}

func isNoEscapePtrExpr(e syntax.Expr, sc *scope) (string, bool) {
	if e == nil || sc == nil {
		return "", false
	}
	for {
		switch ex := e.(type) {
		case *syntax.IdentExpr:
			if b := sc.lookup(ex.Name); b != nil && b.NoEscape {
				return ex.Name, true
			}
			return "", false
		case *syntax.UnaryExpr:
			if ex.Op == syntax.AMP || ex.Op == syntax.STAR {
				e = ex.Operand
				continue
			}
			return "", false
		case *syntax.MemberExpr:
			e = ex.Target
		case *syntax.IndexExpr:
			e = ex.Target
		case *syntax.SliceExpr:
			e = ex.Target
		case *syntax.ConversionExpr:
			e = ex.Expr
		case *syntax.CompositeLitExpr:
			for _, elem := range ex.Elems {
				if name, ok := isNoEscapePtrExpr(elem, sc); ok {
					return name, true
				}
			}
			return "", false
		default:
			return "", false
		}
	}
}

func hasDisjunctionInCond(e syntax.Expr) bool {
	return hasDisjunctionInCondNeg(e, false)
}

func hasDisjunctionInCondNeg(e syntax.Expr, negated bool) bool {
	switch x := e.(type) {
	case *syntax.UnaryExpr:
		if x.Op == syntax.BANG {
			return hasDisjunctionInCondNeg(x.Operand, !negated)
		}
	case *syntax.BinaryExpr:
		if x.Op == syntax.LOR {
			if !negated {
				return true
			}
			return hasDisjunctionInCondNeg(x.Left, true) || hasDisjunctionInCondNeg(x.Right, true)
		}
		if x.Op == syntax.LAND {
			if negated {
				return true
			}
			return hasDisjunctionInCondNeg(x.Left, false) || hasDisjunctionInCondNeg(x.Right, false)
		}
	case *syntax.ChainedCmpExpr:
		if negated && len(x.Ops) > 1 {
			return true
		}
	}
	return false
}

func flattenConjunctCmps(e syntax.Expr, negated bool) []*syntax.BinaryExpr {
	var out []*syntax.BinaryExpr
	var walk func(syntax.Expr, bool)
	walk = func(cur syntax.Expr, neg bool) {
		switch x := cur.(type) {
		case *syntax.UnaryExpr:
			if x.Op == syntax.BANG {
				walk(x.Operand, !neg)
			}
		case *syntax.BinaryExpr:
			if (!neg && x.Op == syntax.LAND) || (neg && x.Op == syntax.LOR) {
				walk(x.Left, neg)
				walk(x.Right, neg)
				return
			}
			if x.Op == syntax.LT || x.Op == syntax.LE || x.Op == syntax.GT || x.Op == syntax.GE || x.Op == syntax.EQ || x.Op == syntax.NE {
				op := x.Op
				if neg {
					op = negateCmpOp(op)
				}
				out = append(out, &syntax.BinaryExpr{Op: op, Left: x.Left, Right: x.Right, Pos: x.Pos})
			}
		case *syntax.ChainedCmpExpr:
			if !neg {
				for i := range x.Ops {
					out = append(out, &syntax.BinaryExpr{Op: x.Ops[i], Left: x.Operands[i], Right: x.Operands[i+1], Pos: x.Pos})
				}
			} else if len(x.Ops) == 1 {
				out = append(out, &syntax.BinaryExpr{Op: negateCmpOp(x.Ops[0]), Left: x.Operands[0], Right: x.Operands[1], Pos: x.Pos})
			}
		}
	}
	walk(e, negated)
	return out
}

func negateCmpOp(op syntax.Kind) syntax.Kind {
	switch op {
	case syntax.LT:
		return syntax.GE
	case syntax.LE:
		return syntax.GT
	case syntax.GT:
		return syntax.LE
	case syntax.GE:
		return syntax.LT
	case syntax.EQ:
		return syntax.NE
	case syntax.NE:
		return syntax.EQ
	}
	return op
}

func flipCmpOp(op syntax.Kind) syntax.Kind {
	switch op {
	case syntax.LT:
		return syntax.GT
	case syntax.LE:
		return syntax.GE
	case syntax.GT:
		return syntax.LT
	case syntax.GE:
		return syntax.LE
	}
	return op
}

func (c *Checker) checkStepDirection(pos syntax.Pos, loopVar string, condOp, effOp syntax.Kind, step *big.Int, allowUnitNE bool) {
	if step.Sign() == 0 {
		c.err(pos, "VRA: cannot prove loop termination (loop variable %q step is 0)", loopVar)
	} else if (effOp == syntax.LT || effOp == syntax.LE) && step.Sign() < 0 {
		c.err(pos, "VRA: cannot prove loop termination (loop variable %q steps down with %s condition)", loopVar, condOp)
	} else if (effOp == syntax.GT || effOp == syntax.GE) && step.Sign() > 0 {
		c.err(pos, "VRA: cannot prove loop termination (loop variable %q steps up with %s condition)", loopVar, condOp)
	} else if allowUnitNE && effOp == syntax.NE && step.Cmp(One) != 0 && step.Cmp(Neg1) != 0 {
		c.err(pos, "VRA: cannot prove loop termination (loop variable %q with %s condition may overshoot with step %s)", loopVar, condOp, step.String())
	}
}

func (c *Checker) checkForTermination(s *syntax.ForStmt, lScope *scope, typeEnv map[string]GenArg) {
	if s.Cond == nil {
		c.err(s.Pos, "unbounded for loop without condition is prohibited in ordinary functions")
		return
	}
	condVars := collectExprIdents(s.Cond)
	modVars := collectStmtModifiedVars(s.Body)
	if s.Post != nil {
		for k := range collectStmtModifiedVars(s.Post) {
			modVars[k] = true
		}
	}
	advances := false
	for cv := range condVars {
		if modVars[cv] {
			advances = true
			break
		}
	}
	if len(condVars) == 0 {
		c.err(s.Pos, "VRA: cannot prove loop termination (constant condition in ordinary function)")
		return
	}
	if !advances {
		c.err(s.Pos, "VRA: cannot prove loop termination (no condition variable advances in loop body/post)")
		return
	}
	if hasDisjunctionInCond(s.Cond) {
		c.err(s.Pos, "VRA: cannot prove loop termination (disjunction || in loop condition)")
		return
	}
	atoms := flattenConjunctCmps(s.Cond, false)
	if s.Post == nil {
		// Reject bodies that only assign constant values or step wrong-way/zero on condition variables.
		if !bodyProgressesCondVar(s.Body, condVars) {
			c.err(s.Pos, "VRA: cannot prove loop termination (condition variable is only assigned constants in loop body)")
			return
		}
		if len(atoms) == 1 {
			cmpBE := atoms[0]
			loopVar, boundVar, effOp := extractLoopVarAndOp(cmpBE, modVars)
			allowMidBoundAssign := false
			if effOp == syntax.LT && loopVar != "" && boundVar != "" {
				if b := lScope.lookup(loopVar); b != nil && b.Type != nil && b.Type.IsUnsignedInt() {
					allowMidBoundAssign = true
				} else if c.vraState != nil && !c.vraState.Bot {
					if vs, ok := c.vraState.Vars[loopVar]; ok && !vs.Iv.Empty && vs.Iv.Lo != nil && vs.Iv.Lo.Sign() >= 0 {
						allowMidBoundAssign = true
					}
				}
			}
			if loopVar != "" && !bodyHasValidProgressWithMid(s.Body, loopVar, boundVar, effOp, allowMidBoundAssign) {
				c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q has no progressing update for %s condition)", loopVar, cmpBE.Op)
			}
		} else if len(atoms) > 1 {
			anyProgress := false
			for _, cmpBE := range atoms {
				loopVar, boundVar, effOp := extractLoopVarAndOp(cmpBE, modVars)
				if loopVar == "" {
					continue
				}
				allowMidBoundAssign := false
				if effOp == syntax.LT && boundVar != "" {
					if b := lScope.lookup(loopVar); b != nil && b.Type != nil && b.Type.IsUnsignedInt() {
						allowMidBoundAssign = true
					} else if c.vraState != nil && !c.vraState.Bot {
						if vs, ok := c.vraState.Vars[loopVar]; ok && !vs.Iv.Empty && vs.Iv.Lo != nil && vs.Iv.Lo.Sign() >= 0 {
							allowMidBoundAssign = true
						}
					}
				}
				if bodyHasValidProgressWithMid(s.Body, loopVar, boundVar, effOp, allowMidBoundAssign) {
					anyProgress = true
					break
				}
			}
			if !anyProgress {
				c.err(s.Pos, "VRA: cannot prove loop termination (no conjunct has a progressing update)")
			}
		}
		return
	}
	postVars := collectStmtModifiedVars(s.Post)
	for _, be := range atoms {
		if len(postVars) > 0 {
			refsPost := false
			for id := range collectExprIdents(be) {
				if postVars[id] {
					refsPost = true
					break
				}
			}
			if !refsPost {
				continue
			}
		}
		loopVar, boundVar, effOp := extractLoopVarAndOp(be, modVars)
		if loopVar == "" {
			continue
		}
		c.checkForBodyContradiction(s.Body, loopVar, boundVar, effOp, s.Pos)
		if inc, ok := s.Post.(*syntax.IncDecStmt); ok {
			if pid, ok := inc.Target.(*syntax.IdentExpr); ok {
				if pid.Name == loopVar {
					if (effOp == syntax.LT || effOp == syntax.LE) && inc.Op == syntax.DEC {
						c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q decrements with %s condition)", loopVar, be.Op)
					} else if (effOp == syntax.GT || effOp == syntax.GE) && inc.Op == syntax.INC {
						c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q increments with %s condition)", loopVar, be.Op)
					}
				} else if boundVar != "" && pid.Name == boundVar {
					if (effOp == syntax.LT || effOp == syntax.LE) && inc.Op == syntax.INC {
						c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q increments with %s condition)", boundVar, be.Op)
					} else if (effOp == syntax.GT || effOp == syntax.GE) && inc.Op == syntax.DEC {
						c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q decrements with %s condition)", boundVar, be.Op)
					} else if effOp == syntax.NE {
						c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q is modified in post statement with %s condition)", boundVar, be.Op)
					}
				}
			}
		} else if asgn, ok := s.Post.(*syntax.AssignStmt); ok {
			if len(asgn.LHS) != 1 {
				for _, lhs := range asgn.LHS {
					if pid, ok := lhs.(*syntax.IdentExpr); ok && (pid.Name == loopVar || (boundVar != "" && pid.Name == boundVar)) {
						c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q is modified in multi-assign post statement)", pid.Name)
						break
					}
				}
			} else if pid, ok := asgn.LHS[0].(*syntax.IdentExpr); ok && pid.Name == loopVar {
				if asgn.Op == syntax.PLUS_EQ || asgn.Op == syntax.MINUS_EQ {
					if cv := c.evalConst(asgn.RHS, lScope, typeEnv); cv != nil && cv.IntVal != nil {
						step := new(big.Int).Set(cv.IntVal)
						if asgn.Op == syntax.MINUS_EQ {
							step.Neg(step)
						}
						c.checkStepDirection(s.Pos, loopVar, be.Op, effOp, step, true)
					} else {
						stepIv := c.vraEval(asgn.RHS).Iv
						if asgn.Op == syntax.MINUS_EQ {
							stepIv = stepIv.Neg()
						}
						if (effOp == syntax.LT || effOp == syntax.LE) && (stepIv.Lo == nil || stepIv.Lo.Sign() <= 0) {
							c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q step is not proved > 0 for %s condition)", loopVar, be.Op)
						} else if (effOp == syntax.GT || effOp == syntax.GE) && (stepIv.Hi == nil || stepIv.Hi.Sign() >= 0) {
							c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q step is not proved < 0 for %s condition)", loopVar, be.Op)
						} else if effOp == syntax.NE {
							if stepIv.Lo != nil && stepIv.Hi != nil && stepIv.Lo.Cmp(stepIv.Hi) == 0 && stepIv.Lo.Sign() == 0 {
								c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q step is 0 for %s condition)", loopVar, be.Op)
							} else if stepIv.Lo == nil || stepIv.Hi == nil || stepIv.Lo.Cmp(stepIv.Hi) != 0 || (stepIv.Lo.Cmp(One) != 0 && stepIv.Lo.Cmp(Neg1) != 0) {
								c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q with %s condition may overshoot with non-unit step)", loopVar, be.Op)
							}
						}
					}
				} else if asgn.Op == syntax.ASSIGN {
					if isConstExprSyntax(asgn.RHS) {
						c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q is assigned a constant in post statement)", loopVar)
					} else if rbe, ok := asgn.RHS.(*syntax.BinaryExpr); ok && (rbe.Op == syntax.PLUS || rbe.Op == syntax.MINUS) {
						if rid, ok := rbe.Left.(*syntax.IdentExpr); ok && rid.Name == loopVar {
							if cv := c.evalConst(rbe.Right, lScope, typeEnv); cv != nil && cv.IntVal != nil {
								step := new(big.Int).Set(cv.IntVal)
								if rbe.Op == syntax.MINUS {
									step.Neg(step)
								}
								c.checkStepDirection(s.Pos, loopVar, be.Op, effOp, step, true)
							} else {
								c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q post assignment has non-constant step)", loopVar)
							}
						} else {
							c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q post assignment is not monotonic)", loopVar)
						}
					} else {
						c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q post assignment is not monotonic)", loopVar)
					}
				} else {
					c.err(s.Pos, "VRA: cannot prove loop termination (loop variable %q uses unsupported compound post assignment %s)", loopVar, asgn.Op)
				}
			} else if pid, ok := asgn.LHS[0].(*syntax.IdentExpr); ok && boundVar != "" && pid.Name == boundVar {
				if asgn.Op == syntax.PLUS_EQ || asgn.Op == syntax.MINUS_EQ {
					if cv := c.evalConst(asgn.RHS, lScope, typeEnv); cv != nil && cv.IntVal != nil {
						step := new(big.Int).Set(cv.IntVal)
						if asgn.Op == syntax.MINUS_EQ {
							step.Neg(step)
						}
						if effOp == syntax.NE {
							c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q is modified in post statement with %s condition)", boundVar, be.Op)
						} else if ((effOp == syntax.LT || effOp == syntax.LE) && step.Sign() >= 0) ||
							((effOp == syntax.GT || effOp == syntax.GE) && step.Sign() <= 0) {
							c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q advances away from loop variable for %s condition)", boundVar, be.Op)
						}
					} else {
						c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q post assignment has non-constant step)", boundVar)
					}
				} else if asgn.Op == syntax.ASSIGN {
					if rbe, ok := asgn.RHS.(*syntax.BinaryExpr); ok && (rbe.Op == syntax.PLUS || rbe.Op == syntax.MINUS) {
						if rid, ok := rbe.Left.(*syntax.IdentExpr); ok && rid.Name == boundVar {
							if cv := c.evalConst(rbe.Right, lScope, typeEnv); cv != nil && cv.IntVal != nil {
								step := new(big.Int).Set(cv.IntVal)
								if rbe.Op == syntax.MINUS {
									step.Neg(step)
								}
								if effOp == syntax.NE {
									c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q is modified in post statement with %s condition)", boundVar, be.Op)
								} else if ((effOp == syntax.LT || effOp == syntax.LE) && step.Sign() >= 0) ||
									((effOp == syntax.GT || effOp == syntax.GE) && step.Sign() <= 0) {
									c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q advances away from loop variable for %s condition)", boundVar, be.Op)
								}
							} else {
								c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q post assignment has non-constant step)", boundVar)
							}
						} else {
							c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q post assignment is not monotonic)", boundVar)
						}
					} else {
						c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q post assignment is not monotonic)", boundVar)
					}
				} else {
					c.err(s.Pos, "VRA: cannot prove loop termination (bound variable %q uses unsupported compound post assignment %s)", boundVar, asgn.Op)
				}
			}
		}
	}
}

func intersectRetAssigned(a, b map[string]bool) map[string]bool {
	if len(a) == 0 {
		return nil
	}
	out := make(map[string]bool, len(a))
	for k, va := range a {
		out[k] = va && b[k]
	}
	return out
}

func (c *Checker) checkIfStmt(s *syntax.IfStmt, isElseIf bool, sc *scope, rets []ReturnInfo, typeEnv map[string]GenArg) {
	prevNoTry := c.noTryReason
	if isElseIf {
		c.noTryReason = "else if condition"
	}
	ct := c.checkExpr(s.Cond, sc, TBool, typeEnv)
	c.noTryReason = prevNoTry
	if ct.Kind != Invalid && ct.Kind != Bool {
		c.err(s.Cond.GetPos(), "if condition must be bool, got %s", ct)
	}
	if isSecretOrPtrSecret(ct) {
		c.err(s.Cond.GetPos(), "secret value cannot be used in if condition")
	}
	checkElse := func() {
		if elseIf, ok := s.Else.(*syntax.IfStmt); ok {
			c.checkIfStmt(elseIf, true, sc, rets, typeEnv)
		} else {
			c.checkStmt(s.Else, sc, rets, typeEnv)
		}
	}
	if cv := c.evalConst(s.Cond, sc, typeEnv); cv != nil && cv.Type != nil && cv.Type.Kind == Bool {
		if cv.BoolVal {
			c.checkStmt(s.Then, sc, rets, typeEnv)
		} else if s.Else != nil {
			checkElse()
		}
		return
	}
	baseRet := snapshotRetAssigned(sc, rets)
	base := c.vraState.Clone()
	thenSt := base.Clone()
	elseSt := base.Clone()
	c.vraRefineCond(thenSt, s.Cond, false)
	c.vraRefineCond(elseSt, s.Cond, true)
	c.vraState = thenSt
	c.checkStmt(s.Then, sc, rets, typeEnv)
	thenRet := snapshotRetAssigned(sc, rets)
	thenExits := blockAlwaysExits(s.Then)
	afterThen := c.vraState
	if thenExits {
		afterThen = NewState()
		afterThen.Bot = true
	}

	if s.Else != nil {
		restoreRetAssigned(sc, baseRet)
		c.vraState = elseSt
		checkElse()
		elseRet := snapshotRetAssigned(sc, rets)
		elseExits := blockAlwaysExits(s.Else)
		afterElse := c.vraState
		if elseExits {
			afterElse = NewState()
			afterElse.Bot = true
		}
		if thenExits && !elseExits {
			restoreRetAssigned(sc, elseRet)
		} else if !thenExits && elseExits {
			restoreRetAssigned(sc, thenRet)
		} else if !thenExits && !elseExits {
			restoreRetAssigned(sc, intersectRetAssigned(thenRet, elseRet))
		} else {
			restoreRetAssigned(sc, baseRet)
		}
		c.vraState = afterThen.Join(afterElse)
	} else {
		restoreRetAssigned(sc, baseRet)
		c.vraState = afterThen.Join(elseSt)
	}
}
